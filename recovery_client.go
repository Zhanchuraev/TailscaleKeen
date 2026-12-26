package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// A successful sample only arms this running panel. Never infer intent
// across a reboot, a panel restart, an account switch or a missing sample.
type clientRecoveryState struct {
	mu   sync.Mutex
	last *clientWitness
}

type clientWitness struct {
	at, expires    time.Time
	realm, control string
	socket         string
	pid            string
	// No state file contents, keys or client JSON are kept in the watchdog.
	files map[string]os.FileInfo
}

func (s *Service) clearRecoveryClient() {
	s.recoveryClient.set(nil)
}

func (c *clientRecoveryState) set(w *clientWitness) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.last = w
}

func (c *clientRecoveryState) get() *clientWitness {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last
}

// Use the same supported Entware service as the existing client installer.
// Unknown service layouts, disabled scripts and ambiguous state locations
// need human attention. Never source the script to discover these values.
var recoveryStateFlag = regexp.MustCompile("(?:^|[\\s\"'])--state(?:=|\\s+)[\"']?([^\\s\"';\\\\]+)")

func recoveryStatePath(script, tun string) string {
	var enabled, procs, states, tuns []string
	for _, line := range strings.Split(script, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if name, v, ok := strings.Cut(line, "="); ok {
			switch name {
			case "ENABLED":
				enabled = append(enabled, strings.Trim(v, "\"'"))
			case "PROCS":
				procs = append(procs, strings.Trim(v, "\"'"))
			}
		}
		for _, x := range recoveryStateFlag.FindAllStringSubmatch(line, -1) {
			states = append(states, x[1])
		}
		for _, x := range initTUNRE.FindAllStringSubmatch(line, -1) {
			tuns = append(tuns, x[1])
		}
	}
	if len(enabled) != 1 || enabled[0] != "yes" || len(procs) != 1 || procs[0] != "tailscaled" || len(states) != 1 || !contains(clientStates, states[0]) || len(tuns) != 1 || tuns[0] != tun || !tunRE.MatchString(tun) {
		return ""
	}
	return states[0]
}

const recoveryDaemon = "/opt/bin/tailscaled"

// A missing process and a failed PID query are different observations.
// Refuse multiple processes, a stale executable, or PID reuse.
func recoveryProcess() (id string, ok bool) {
	p, e := run([]string{"pidof", "tailscaled"}, 3*time.Second, false, "")
	if e != nil {
		return "", false
	}
	pid := strings.TrimSpace(p.Stdout)
	if p.Code == 1 && pid == "" && p.Stderr == "" {
		return "", true
	}
	n, e := strconv.ParseInt(pid, 10, 32)
	if p.Code != 0 || e != nil || n < 2 || strconv.FormatInt(n, 10) != pid {
		return "", false
	}
	dir := filepath.Join("/proc", pid)
	exe, e := os.Stat(filepath.Join(dir, "exe"))
	expected, err := os.Stat(recoveryDaemon)
	if e != nil || err != nil || !os.SameFile(exe, expected) {
		return "", false
	}
	raw, e := readInitFile(filepath.Join(dir, "stat"), 4096)
	end := strings.LastIndexByte(string(raw), ')')
	if e != nil || end < 0 || len(raw) > 4096 {
		return "", false
	}
	fields := strings.Fields(string(raw[end+1:]))
	if len(fields) < 20 {
		return "", false
	}
	if _, err := strconv.ParseUint(fields[19], 10, 64); err != nil {
		return "", false
	}
	return pid + "-" + fields[19], true
}

func recoveryRunning(snap M) bool {
	return gs(snap, "backend_state") == "Running" && gb(snap, "online") && gb(gm(snap, "prefs"), "WantRunning") &&
		gs(snap, "auth_url") == "" && !gb(gm(snap, "self"), "Expired") && monitorRealm(snap) != ""
}

func (s *Service) clientWitness(snap M) *clientWitness {
	if !recoveryRunning(snap) || s.state != liveState || s.ts == nil || s.ts.bin != "/opt/bin/tailscale" {
		return nil
	}
	control, e := adminOrigin("headscale", gs(gm(snap, "prefs"), "ControlURL"))
	if e != nil {
		return nil
	}
	script, e := readInitFile(clientInit, 32<<10)
	if e != nil || len(script) > 32<<10 {
		return nil
	}
	state := recoveryStatePath(string(script), s.tun)
	if state == "" {
		return nil
	}
	pid, ok := recoveryProcess()
	if !ok || pid == "" {
		return nil
	}
	socket, e := awgSocket(idOf(gm(snap, "self")))
	if e != nil {
		return nil
	}
	w := &clientWitness{at: time.Now(), realm: monitorRealm(snap), control: control, socket: socket, pid: pid, files: map[string]os.FileInfo{}}
	if expiry := gs(gm(snap, "self"), "KeyExpiry"); expiry != "" {
		w.expires, e = time.Parse(time.RFC3339, expiry)
		if e != nil || !w.expires.IsZero() && !w.at.Before(w.expires) {
			return nil
		}
	}
	for _, path := range []string{clientInit, state, socket, recoveryDaemon, s.ts.bin} {
		info, err := os.Lstat(path)
		if err != nil {
			return nil
		}
		switch path {
		case socket:
			if info.Mode().Type() != os.ModeSocket {
				return nil
			}
		case state:
			if !info.Mode().IsRegular() || info.Size() == 0 {
				return nil
			}
		default:
			if !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
				return nil
			}
		}
		w.files[path] = info
	}
	return w
}

func (w *clientWitness) unchanged(now time.Time) bool {
	if w == nil || w.realm == "" || w.pid == "" || now.Before(w.at) || now.Sub(w.at) > 15*time.Minute || len(w.files) == 0 {
		return false
	}
	if !w.expires.IsZero() && !now.Before(w.expires) {
		return false
	}
	for path, prior := range w.files {
		st, e := os.Lstat(path)
		if e != nil || !os.SameFile(prior, st) || prior.Mode() != st.Mode() || prior.Size() != st.Size() || !prior.ModTime().Equal(st.ModTime()) {
			return false
		}
	}
	return true
}

// Only a LocalAPI timeout or a refused *previously authenticated* socket is
// evidence of a daemon failure. Even an HTTP error proves the API responded.
func recoverySocket(path string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	tr := &http.Transport{DisableKeepAlives: true, MaxResponseHeaderBytes: 8192, DialContext: func(c context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(c, "unix", path)
	}}
	defer tr.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, "GET", dropBase+"status?peers=false", nil)
	if err != nil {
		return err
	}
	res, err := tr.RoundTrip(req)
	if res != nil {
		res.Body.Close()
		return nil
	}
	return err
}

// Use only the configured controller. DNS, certificate or WAN failure
// suppresses recovery. No fallback to a third-party connectivity endpoint.
func recoveryControl(control string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	client, err := adminClient(ctx, control, net.DefaultResolver.LookupNetIP)
	if err != nil {
		return false
	}
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, "HEAD", control+"/health", nil)
	if err != nil {
		return false
	}
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	// Tailscale Cloud may not implement Headscale's health endpoint.
	return res.StatusCode >= 200 && res.StatusCode < 500
}

func recoveryServiceAction(prior, current string, identified bool, socketErr error) string {
	if !identified || prior == "" {
		return ""
	}
	if current == prior && errors.Is(socketErr, context.DeadlineExceeded) {
		return "restart"
	}
	if current == "" && errors.Is(socketErr, syscall.ECONNREFUSED) {
		return "start"
	}
	return ""
}

func (w *clientWitness) action(pid string, ok bool, checkControl func(string) bool) string {
	if !ok || pid != "" && pid != w.pid {
		return ""
	}
	action := recoveryServiceAction(w.pid, pid, ok, recoverySocket(w.socket, 4*time.Second))
	if action == "" || !checkControl(w.control) {
		return ""
	}
	return action
}

func (s *Service) clientRecoveryAction(w *clientWitness) string {
	if !w.unchanged(time.Now()) || !s.fleetRestartAvailable() || s.fleetControlBusy() || s.dropSaving.Load() {
		return ""
	}
	pid, ok := recoveryProcess()
	return w.action(pid, ok, recoveryControl)
}

// snap must come from a fresh status+prefs read. A valid reply, including
// Stopped, Starting, expired, logged out or offline, is never a stuck CLI.
func (s *Service) recoveryClientCheck(snap M) string {
	if snap != nil {
		w := s.clientWitness(snap)
		s.recoveryClient.set(w)
		if !recoveryRunning(snap) {
			return "offline"
		}
		if w == nil {
			return "unavailable"
		}
		return "ok"
	}
	if len(clientToolSlot) == 0 && s.clientRecoveryAction(s.recoveryClient.get()) != "" {
		return "stalled"
	}
	return "unavailable"
}

// Caller owns profileGate exclusively, the job lock and the interprocess
// operation lock. Consume the sample before dispatch, including on failure.
// A fresh healthy observation is required before any later intervention.
func (s *Service) recoveryClientRepair(snap M) error {
	blocked := E(fleetRestartWait, 409)
	w := s.recoveryClient.get()
	if snap != nil || w == nil || !s.fleet.mu.TryLock() {
		return blocked
	}
	defer s.fleet.mu.Unlock()
	select {
	case clientToolSlot <- struct{}{}:
		defer func() { <-clientToolSlot }()
	default:
		return blocked
	}
	action := s.clientRecoveryAction(w)
	if action == "" || !s.fleetRestartAvailable() || s.fleetControlBusy() || s.dropSaving.Load() {
		return blocked
	}
	release, e := s.reserveFleetRestart()
	if e != nil {
		return blocked
	}
	defer release()
	socketErr := recoverySocket(w.socket, 4*time.Second)
	pid, ok := recoveryProcess()
	if !w.unchanged(time.Now()) || recoveryServiceAction(w.pid, pid, ok, socketErr) != action {
		return blocked
	}
	s.recoveryClient.mu.Lock()
	if s.recoveryClient.last != w {
		s.recoveryClient.mu.Unlock()
		return blocked
	}
	s.recoveryClient.last = nil
	s.recoveryClient.mu.Unlock()
	defer s.ts.invalidate()
	failed := E("Восстановление клиента не подтверждено.", 503)
	if localService(clientInit, action, 100*time.Second) != nil {
		return failed
	}
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		var st struct {
			BackendState string
			Self         struct {
				Online bool
				ID     string
			}
		}
		if awgLocal(w.socket, http.MethodGet, "status?peers=false", nil, &st) == nil {
			if st.BackendState == "Stopped" || st.BackendState == "NeedsLogin" || st.BackendState == "NeedsMachineAuth" {
				return failed
			}
			if st.BackendState == "Running" && st.Self.Online {
				after, err := s.ts.snapshot(true)
				current, ok := recoveryProcess()
				if err != nil || !ok || current == "" || current == w.pid || !recoveryRunning(after) || monitorRealm(after) != w.realm || idOf(gm(after, "self")) != st.Self.ID {
					return failed
				}
				return nil
			}
		}
		time.Sleep(2 * time.Second)
	}
	return failed
}
