package main

import (
	"context"
	"encoding/json"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	segmentTrustFile = "/opt/etc/tsk-home-routes/panel-trust.json"
	segmentWork      = "/tmp/tsk-home-routes"
	segmentChanged   = "Состояние службы, сети или настроек изменилось. Проверьте источники и повторите просмотр."
	segmentUnsafe    = "Переход недоступен. Проверьте локальный файл доверия, права, PID службы и журнал правил."
	segmentManual    = "Переход прерван. Проверьте файл запуска, статус службы и правила LAN через локальный доступ."
)

// Neither command names, arguments, file paths nor trusted digests are
// accepted from HTTP. Tests use an isolated filesystem and simulated init.
type segmentHost struct {
	root    string
	uid     uint32
	control func(string, string) error
}

func segmentOnHost() segmentHost {
	return segmentHost{root: "/", control: func(path, action string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, path, action)
		cmd.Env = []string{"PATH=/opt/bin:/opt/sbin:/usr/sbin:/sbin:/usr/bin:/bin", "LANG=C"}
		cmd.Dir = "/"
		return cmd.Run()
	}}
}

func (h segmentHost) path(s string) string { return filepath.Join(h.root, s) }
func (h segmentHost) absent(p string) bool { _, e := os.Lstat(h.path(p)); return os.IsNotExist(e) }
func (h segmentHost) safe(p string, dir bool, perm os.FileMode, limit int64) bool {
	f, e := os.Lstat(h.path(p))
	if e != nil || f.IsDir() != dir || f.Mode()&0022 != 0 || f.Mode()&(os.ModeSetuid|os.ModeSetgid) != 0 || perm != 0 && f.Mode().Perm() != perm {
		return false
	}
	st, ok := f.Sys().(*syscall.Stat_t)
	return ok && st.Uid == h.uid && (dir || f.Mode().IsRegular() && st.Nlink == 1 && f.Size() <= limit)
}

type segmentTrust struct {
	Launcher   string   `json:"launcher_sha256"`
	Program    string   `json:"program_sha256"`
	Exclusions []string `json:"exclusions"`
}

func (h segmentHost) trusted(parked bool) (segmentTrust, bool) {
	var t segmentTrust
	src, other := segmentAdapter, segmentSavedLauncher
	if parked {
		src, other = other, src
	}
	if !h.safe("/opt/etc", true, 0, 0) || !h.safe(filepath.Dir(segmentAdapter), true, 0, 0) ||
		!h.safe(filepath.Dir(segmentProgram), true, 0700, 0) || !h.safe(segmentTrustFile, false, 0600, 16384) ||
		!h.safe(src, false, 0700, 65536) || !h.absent(other) || !h.safe(segmentProgram, false, 0700, 32<<20) {
		return t, false
	}
	raw, e := os.ReadFile(h.path(segmentTrustFile))
	var keys M
	if e != nil || json.Unmarshal(raw, &keys) != nil || len(keys) != 3 || json.Unmarshal(raw, &t) != nil ||
		keys["launcher_sha256"] == nil || keys["program_sha256"] == nil || keys["exclusions"] == nil || len(t.Exclusions) > 256 {
		return t, false
	}
	for _, x := range t.Exclusions {
		if !lanPrivateRoute(x) {
			return t, false
		}
	}
	if len(netUnique(t.Exclusions)) != len(t.Exclusions) {
		return t, false
	}
	a, e := digestFile(h.path(src))
	if e != nil || a != t.Launcher {
		return t, false
	}
	b, e := digestFile(h.path(segmentProgram))
	return t, e == nil && b == t.Program
}

func (h segmentHost) withTrust(v segmentChecks) segmentChecks {
	if h.absent(segmentTrustFile) {
		return v
	}
	v.Trust = "blocked"
	if t, ok := h.trusted(v.Transition == "parked"); ok {
		v.Trust = "verified"
		v.Reserves = t.Exclusions
	}
	return v
}

// The daemon journal can legitimately be missing before its first accepted
// subnet. Only complete live pairs belonging to this journal may be moved.
func (h segmentHost) daemon(running bool, active []string) (string, bool) {
	if !running && h.absent(segmentWork) {
		return "", len(active) == 0
	}
	if !h.safe(segmentWork, true, 0700, 0) {
		return "", false
	}
	owned := segmentWork + "/owned"
	var prefixes []string
	if !h.absent(owned) {
		if !h.safe(owned, false, 0600, 65536) {
			return "", false
		}
		b, e := os.ReadFile(h.path(owned))
		if e != nil {
			return "", false
		}
		prefixes = strings.Fields(string(b))
	}
	if len(prefixes) != len(active) || !slices.Equal(netPrefixSort(prefixes), active) {
		return "", false
	}
	return h.process(running)
}

func (h segmentHost) process(running bool) (string, bool) {
	if !h.safe(segmentWork, true, 0700, 0) {
		return "", false
	}
	pidPath := segmentWork + "/pid"
	if !running {
		if !h.absent(pidPath) {
			return "", false
		}
		// A missing pidfile alone is not proof of a stopped process.
		// The adapter holds this advisory lock while running or clearing.
		lock := segmentWork + "/lock"
		if !h.safe(lock, false, 0600, 0) {
			return "", false
		}
		f, err := os.Open(h.path(lock))
		if err != nil {
			return "", false
		}
		defer f.Close()
		return "", syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil
	}
	if !h.safe(pidPath, false, 0600, 16) {
		return "", false
	}
	raw, e := os.ReadFile(h.path(pidPath))
	pid := strings.TrimSpace(string(raw))
	id, err := strconv.Atoi(pid)
	if e != nil || err != nil || id < 2 || strconv.Itoa(id) != pid {
		return "", false
	}
	file, err := os.Readlink(h.path("/proc/" + pid + "/exe"))
	return pid, err == nil && file == segmentProgram
}

// Use a non-overwriting move. A crash between link and unlink leaves two
// names with link count two; the trusted-file guard then requires inspection.
func (h segmentHost) move(restore bool, t segmentTrust) bool {
	before, ok := h.trusted(restore)
	if !ok || !netEqual(before, t) {
		return false
	}
	a, b := h.path(segmentAdapter), h.path(segmentSavedLauncher)
	if restore {
		a, b = b, a
	}
	if os.Link(a, b) != nil {
		return false
	}
	if os.Remove(a) != nil {
		if first, e := os.Lstat(a); e == nil {
			if other, e := os.Lstat(b); e == nil && os.SameFile(first, other) {
				_ = os.Remove(b)
			}
		}
		return false
	}
	return true
}

func (h segmentHost) controlChecked(m segmentMove, parked bool) bool {
	trusted, ok := h.trusted(parked)
	if !ok || !netEqual(m.Trust, trusted) {
		return false
	}
	if parked {
		if pid, ok := h.daemon(true, m.Active); !ok || pid != m.PID {
			return false
		}
		return h.control(segmentSavedLauncher, "stop") == nil
	}
	if _, ok := h.daemon(false, nil); !ok {
		return false
	}
	return h.control(segmentAdapter, "start") == nil
}

type segmentMove struct {
	Restore                       bool
	Trust                         segmentTrust
	PID, Realm, LAN               string
	Config, Prior, Params, Grants M
	Active                        []string
}

func (n *networkRuntime) segmentIdle() (M, M, bool) {
	h := segmentHost{root: n.hookRoot}
	current, e := netState(n.path("lan-access.json"))
	cfg, err := netState(n.path("config.json"))
	return current, cfg, e == nil && err == nil && cfg["managed_policy_sync"] == false && gs(current, "mode") == "off" &&
		h.absent(lanHook) && h.absent("/opt/etc/tailscale-panel/lan-access-pending.json")
}

func (n *networkRuntime) segmentPrepare(h segmentHost, data M) (segmentMove, error) {
	var m segmentMove
	changed := E(segmentChanged, 409)
	var ok bool
	m.Prior, m.Config, ok = n.segmentIdle()
	if !ok || !netTun.MatchString(n.tun) {
		return m, changed
	}
	m.Restore = gs(data, "direction") == "restore"
	if !m.Restore && gs(data, "direction") != "migrate" {
		return m, E("invalid_request")
	}
	m.Trust, ok = h.trusted(m.Restore)
	if !ok {
		return m, E(segmentUnsafe, 409)
	}
	snap, e := n.ts.snapshot(true)
	if e != nil || idOf(gm(snap, "self")) == "" || gs(gm(snap, "prefs"), "ControlURL") == "" || gb(gm(snap, "self"), "Expired") {
		return m, changed
	}
	m.Realm = lanPeerRealm(snap)
	addresses, e := n.addresses()
	if e != nil {
		return m, changed
	}
	for _, a := range addresses {
		if a.dev == "br0" {
			if m.LAN != "" {
				return m, changed
			}
			m.LAN = a.addr.String()
		}
	}
	view := n.segmentRead(m.Prior, snap, addresses, true)
	if m.LAN == "" || view.Block != "adapter" || view.PreviewBlock != "" || m.Restore && len(view.Active) > 0 {
		return m, changed
	}
	m.Active = view.Active
	m.PID, ok = h.daemon(!m.Restore, view.Active)
	if !ok {
		return m, E(segmentUnsafe, 409)
	}
	if m.Restore {
		if len(data) != 2 {
			return m, E("invalid_request")
		}
		return m, nil
	}
	if len(data) != 4 {
		return m, E("invalid_request")
	}
	m.Params = M{"mode": "all", "bridges": []string{"br0"}, "subnets": []string{}, "devices": []string{}, "segment_sources": data["sources"], "segment_exclusions": data["exclusions"]}
	c, e := lanNormalize(m.Params)
	if e != nil {
		return m, e
	}
	if !lanSegmentAuto(c) {
		return m, E(lanInvalidPeers)
	}
	for _, x := range m.Trust.Exclusions {
		if !slices.Contains(strList(c["segment_exclusions"]), x) {
			return m, changed
		}
	}
	peers := map[string]bool{}
	for _, p := range nativeMaps(snap["peers"]) {
		peers[idOf(p)] = true
	}
	for _, id := range strList(c["segment_sources"]) {
		if !peers[id] || id == idOf(gm(snap, "self")) {
			return m, changed
		}
	}
	m.Grants = segmentMoveGrants(c, view.Rows)
	c["peer_routes"] = m.Grants
	for _, x := range m.Active {
		if !slices.Contains(segmentDestinations(c), x) {
			return m, E("Выберите все источники действующих правил службы. Проверьте конфликты и исключения.", 409)
		}
	}
	addr, _ := netip.ParsePrefix(m.LAN)
	c["lan_sources_by_bridge"] = M{"br0": []string{addr.Masked().String()}}
	return m, lanCheckCapacity(c)
}

func segmentMoveGrants(c M, rows []segmentRouteCheck) M {
	var excluded []netip.Prefix
	for _, x := range strList(c["segment_exclusions"]) {
		if p, e := netip.ParsePrefix(x); e == nil {
			excluded = append(excluded, p)
		}
	}
	skip := routeOverlapCheck(excluded)
	selected := routeSet(strList(c["segment_sources"]))
	grants := M{}
	for _, r := range rows {
		if r.Reason == "" && selected[r.ID] && lanPrivateRoute(r.Prefix) && !skip(netip.MustParsePrefix(r.Prefix)) {
			grants[r.ID] = append(strList(grants[r.ID]), r.Prefix)
		}
	}
	return grants
}

func (m segmentMove) verify(old, c, snap M) error {
	lan, _ := netip.ParsePrefix(m.LAN)
	if !netEqual(old, m.Prior) || gs(c, "peer_realm") != m.Realm || !netEqual(c["peer_routes"], m.Grants) ||
		!netEqual(gm(c, "lan_sources_by_bridge")["br0"], []string{lan.Masked().String()}) ||
		!gb(gm(snap, "prefs"), "RouteAll") || gs(gm(snap, "prefs"), "ExitNodeID") != "" || gs(gm(snap, "prefs"), "ExitNodeIP") != "" || gb(gm(snap, "self"), "Expired") {
		return E(segmentChanged, 409)
	}
	return nil
}

func (h segmentHost) start(m segmentMove) bool {
	if !h.move(true, m.Trust) || !h.controlChecked(m, false) {
		return false
	}
	// start-stop-daemon backgrounds the process before it writes its pidfile.
	for i := 0; i < 30; i++ {
		if pid, ok := h.process(true); ok {
			time.Sleep(150 * time.Millisecond)
			again, alive := h.process(true)
			return alive && pid == again
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

func (h segmentHost) execute(m segmentMove, idle func() bool, apply func() error) error {
	if !idle() {
		return E(segmentChanged, 409)
	}
	pid, ok := h.daemon(!m.Restore, m.Active)
	if !ok || pid != m.PID {
		return E(segmentChanged, 409)
	}
	if m.Restore {
		if h.start(m) {
			return nil
		}
		return E(segmentManual, 409)
	}
	if !h.move(false, m.Trust) {
		return E(segmentManual, 409)
	}
	if !h.controlChecked(m, true) {
		// Unknown stop result: leave autostart in place, never start a second copy.
		_ = h.move(true, m.Trust)
		return E(segmentManual, 409)
	}
	if _, ok := h.daemon(false, nil); !ok || !idle() {
		return E(segmentManual, 409)
	}
	if e := apply(); e != nil {
		if _, ok := h.daemon(false, nil); ok && idle() && h.start(m) {
			return E("Переход отменён. Прежняя служба снова запущена. Проверьте доступ.", 409)
		}
		return E(segmentManual, 409)
	}
	return nil
}

// Prefixing the plan key isolates these tickets from the generic action API.
// Consume before the second scan, including on failure, to prevent replay.
func (s *Service) takeSegmentPlan(id, session string, now time.Time) *Plan {
	s.plansMu.Lock()
	defer s.plansMu.Unlock()
	p := s.plans["lan-"+id]
	if p == nil || gs(p.record, "owner") != session || !now.Before(p.expires) {
		return nil
	}
	delete(s.plans, "lan-"+id)
	return p
}

func (s *Service) segmentHandover(data M, session string, valid func() bool) (any, error) {
	if session == "" || !s.profileGate.TryRLock() {
		return nil, E(segmentChanged, 409)
	}
	defer s.profileGate.RUnlock()
	var out M
	h := segmentOnHost()
	n := networkRuntime{Service: s, exec: run, hookRoot: h.root}
	e := withOpLock(s.state, func() error {
		if s.updateActive() || s.state != "/opt/etc/tailscale-panel" {
			return E(segmentChanged, 409)
		}
		if gs(data, "action") == "preview" {
			m, e := n.segmentPrepare(h, data)
			if e != nil {
				return e
			}
			id := randHex(16)
			out = M{"ticket": id, "active": m.Active, "routes": m.Grants}
			return s.rememberPlan("lan-"+id, &Plan{record: M{"params": data, "owner": session, "state": policyRevision(M{"move": m})}, expires: time.Now().Add(time.Minute)})
		}
		id := gs(data, "ticket")
		if len(data) != 3 || gs(data, "action") != "apply" || data["confirm"] != true || !planIDRE.MatchString(id) {
			return E("invalid_request")
		}
		p := s.takeSegmentPlan(id, session, time.Now())
		if p == nil {
			return E(segmentChanged, 409)
		}
		m, e := n.segmentPrepare(h, gm(p.record, "params"))
		if e != nil || policyRevision(M{"move": m}) != gs(p.record, "state") || !valid() || !time.Now().Before(p.expires) {
			return E(segmentChanged, 409)
		}
		out = M{"ok": true}
		return h.execute(m, func() bool {
			old, cfg, idle := n.segmentIdle()
			return idle && netEqual(old, m.Prior) && netEqual(cfg, m.Config)
		}, func() error {
			_, err := n.changeLANChecked(m.Params, func(old, c, snap M) error {
				// Recheck after the service has relinquished its selectors.
				// Never race a resumed adapter or altered LAN configuration.
				trusted, ok := h.trusted(true)
				if _, stopped := h.daemon(false, nil); !stopped || !ok || !netEqual(trusted, m.Trust) {
					return E(segmentChanged, 409)
				}
				return m.verify(old, c, snap)
			})
			return err
		})
	})
	return out, e
}
