package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"
)

// HA election belongs to the controller. An observer names the expected
// pair, but cannot override PrimaryRoutes or send traffic via an arbitrary peer.
type subnetHARule struct {
	Prefix  string `json:"prefix"`
	Primary string `json:"primary"`
	Backup  string `json:"backup"`
	Target  string `json:"target"`
	Auto    bool   `json:"auto"`
	Port    uint16 `json:"port,omitempty"` // Existing rules use ICMP.
}
type subnetHAConfig struct {
	Revision string         `json:"revision"`
	Rules    []subnetHARule `json:"rules"`
}
type subnetHAResult struct {
	Owner  string `json:"owner"`
	Status string `json:"state"`
	At     int64  `json:"at"`
}
type subnetHARuntime struct {
	mu       sync.Mutex
	realm    string
	results  map[string]subnetHAResult
	owners   map[string]string
	watches  map[string]*haWatch
	lastPing time.Time
}

const haMaxRules = 16

func (r subnetHARule) valid() bool {
	if !fleetNetPrivate(r.Prefix) || r.Primary == r.Backup || !lanPeerID.MatchString(r.Primary) || !lanPeerID.MatchString(r.Backup) {
		return false
	}
	if r.Target == "" {
		return !r.Auto && r.Port == 0
	}
	p := netip.MustParsePrefix(r.Prefix)
	addr, err := netip.ParseAddr(r.Target)
	if err != nil || addr.Is4In6() || addr.Zone() != "" || !p.Contains(addr) || addr.String() != r.Target {
		return false
	}
	if addr.Is6() {
		return addr.IsPrivate() && (p.Bits() >= 127 || p.Addr() != addr)
	}
	// Never probe the subnet identifier or directed broadcast.
	return p.Bits() >= 31 || (p.Addr() != addr && p.Contains(addr.Next()))
}

func (s *Service) haPath(realm string) string {
	return filepath.Join(s.state, "monitor-ha-"+realm+".json")
}
func (s *Service) haConfig(realm string) (subnetHAConfig, error) {
	empty := subnetHAConfig{Revision: policyRevision(M{"empty": realm}), Rules: []subnetHARule{}}
	file := s.haPath(realm)
	info, e := os.Lstat(file)
	if errors.Is(e, os.ErrNotExist) {
		return empty, nil
	}
	bad := E("Повреждены настройки резерва подсетей", 409)
	if e != nil || !info.Mode().IsRegular() || info.Size() > 64<<10 {
		return empty, bad
	}
	raw, e := os.ReadFile(file)
	var c subnetHAConfig
	if e != nil || json.Unmarshal(raw, &c) != nil || c.Rules == nil || len(c.Rules) > haMaxRules || c.Revision == "" {
		return empty, bad
	}
	seen := map[string]bool{}
	for _, r := range c.Rules {
		if !r.valid() || seen[r.Prefix] {
			return empty, bad
		}
		seen[r.Prefix] = true
	}
	return c, nil
}

type subnetHAStatus struct {
	subnetHARule
	Active     string          `json:"active"`
	State      string          `json:"state"`
	FirstSeen  bool            `json:"primary_visible"`
	SecondSeen bool            `json:"backup_visible"`
	Issues     []string        `json:"issues"`
	Last       *subnetHAResult `json:"last,omitempty"`
	Watch      *haWatch        `json:"watch,omitempty"`
}

func (r subnetHARule) inspect(snap, routing M) subnetHAStatus {
	v := subnetHAStatus{subnetHARule: r, Issues: []string{}, State: "unavailable"}
	if !r.valid() || !gb(routing, "complete") || gb(routing, "truncated") {
		return v
	}
	prefix := netip.MustParsePrefix(r.Prefix)
	dst, _ := netip.ParseAddr(r.Target)
	conflict, online, installed, known, multiple := false, false, false, false, false
	for _, row := range nativeMaps(routing["routes"]) {
		p, ok := nativePrefix(gs(row, "prefix"))
		if !ok || p.Bits() == 0 || !p.Overlaps(prefix) {
			continue
		}
		issue := ""
		switch gs(row, "source") {
		case "local":
			if lanZT.MatchString(gs(row, "via")) {
				issue = "zerotier"
			} else {
				issue = "local"
				conflict = true
			}
		case "advertised":
			issue = "self"
			conflict = true
		case "peer":
			id := gs(row, "via")
			if p != prefix {
				issue = "nested"
				if dst.IsValid() && p.Bits() > prefix.Bits() && p.Contains(dst) {
					conflict = true
					issue = "specific"
				}
			} else {
				switch id {
				case r.Primary:
					v.FirstSeen = true
				case r.Backup:
					v.SecondSeen = true
				default:
					issue = "other"
				}
				if gb(row, "primary") {
					if v.Active != "" && v.Active != id {
						multiple = true
					}
					v.Active = id
					online = gb(row, "online")
					installed, known = row["installed"].(bool)
				}
			}
		}
		if issue != "" && !slices.Contains(v.Issues, issue) {
			v.Issues = append(v.Issues, issue)
		}
	}
	switch {
	case !gb(snap, "online") || gs(snap, "backend_state") != "Running":
		v.State = "offline"
	case !gb(gm(snap, "prefs"), "RouteAll"):
		v.State = "disabled"
	case multiple:
		v.Active = ""
		v.State = "ambiguous"
	case conflict:
		v.State = "conflict"
	case v.Active == "":
		v.State = "missing"
	case v.Active != r.Primary && v.Active != r.Backup:
		v.State = "unexpected"
	case !online:
		v.State = "down"
	case !known:
		v.State = "unavailable"
	case !installed:
		v.State = "absent"
	case v.Active == r.Primary:
		v.State = "primary"
	default:
		v.State = "backup"
	}
	return v
}
func (v subnetHAStatus) ready() bool { return v.State == "primary" || v.State == "backup" }

// Unselected peers may be hidden in Headscale. Keep an explicitly named
// standby as unverified, never infer an approved route from online status.
func haEdit(c subnetHAConfig, body, snap, routing M) (subnetHAConfig, error) {
	if gs(body, "epoch") != monitorEpoch(snap) || gs(body, "revision") != c.Revision {
		return c, E("Обновите список маршрутов", 409)
	}
	prefix := gs(body, "prefix")
	i := slices.IndexFunc(c.Rules, func(r subnetHARule) bool { return r.Prefix == prefix })
	bad := E("Проверьте подсеть, узлы и адрес проверки", 400)
	out := subnetHAConfig{Revision: b64Token(), Rules: append([]subnetHARule{}, c.Rules...)}
	switch gs(body, "action") {
	case "remove":
		if len(body) != 4 || i < 0 {
			return c, bad
		}
		out.Rules = slices.Delete(out.Rules, i, i+1)
	case "set":
		auto, a := body["auto"].(bool)
		target, b := body["target"].(string)
		r := subnetHARule{prefix, gs(body, "primary"), gs(body, "backup"), target, auto, 0}
		fields := 9
		if raw, hasPort := body["port"]; hasPort {
			value, _ := raw.(string)
			port, err := strconv.ParseUint(value, 10, 16)
			if err != nil || port == 0 || strconv.FormatUint(port, 10) != value {
				return c, bad
			}
			r.Port = uint16(port)
			fields++
		}
		if len(body) != fields || !gb(body, "same_site") || !a || !b || !r.valid() {
			return c, bad
		}
		for _, id := range []string{r.Primary, r.Backup} {
			if peer, _ := monitorPeer(snap, id); peer == nil {
				return c, bad
			}
		}
		v := r.inspect(snap, routing)
		if !v.FirstSeen && !v.SecondSeen {
			return c, E("Подсеть не найдена у выбранных узлов", 409)
		}
		if v.State == "conflict" || v.State == "ambiguous" || v.State == "unexpected" {
			return c, E("Проверьте пересечения маршрутов", 409)
		}
		if i < 0 {
			if len(out.Rules) >= haMaxRules {
				return c, E("Можно наблюдать до 16 пар маршрутизаторов")
			}
			out.Rules = append(out.Rules, r)
		} else {
			out.Rules[i] = r
		}
	default:
		return c, bad
	}
	return out, nil
}

// Called with ha.mu. Only user edits are written to flash. Probe results
// and notifications share the lifetime of the panel's in-memory monitor.
func (a *subnetHARuntime) bind(realm string) {
	if a.realm != realm {
		a.realm = realm
		a.results = make(map[string]subnetHAResult)
		a.owners = make(map[string]string)
		a.watches = make(map[string]*haWatch)
	}
}

func (a *subnetHARuntime) probe(ctx context.Context, s *Service, snap M, v subnetHAStatus) string {
	if !v.ready() || v.Target == "" || !v.valid() {
		return "skipped"
	}
	dst := netip.MustParseAddr(v.Target)
	src := haSource(gm(snap, "self"), dst.Is6())
	if !src.IsValid() || !netTun.MatchString(s.tun) {
		return "unsupported"
	}
	if v.Port != 0 {
		return haTCP(ctx, s.tun, src, dst, v.Port)
	}
	if dst.Is6() {
		return haEcho6(ctx, s.tun, src, dst)
	}
	ans := diagnosticSingle(ctx, s.tun, src, dst)
	return gs(ans, "state")
}
func (s *Service) haReadout(snap, routing M, c subnetHAConfig) M {
	var choices []M
	for _, row := range nativeMaps(routing["routes"]) {
		if gs(row, "source") == "peer" && fleetNetPrivate(gs(row, "prefix")) {
			choices = append(choices, pick(row, []string{"prefix", "via", "primary", "online"}))
		}
	}
	rows := []subnetHAStatus{}
	for _, r := range c.Rules {
		v := r.inspect(snap, routing)
		if q, ok := s.monitor.ha.results[r.Prefix]; ok {
			v.Last = &q
		}
		if q := s.monitor.ha.watches[r.Prefix]; q != nil {
			copy := *q
			v.Watch = &copy
		}
		rows = append(rows, v)
	}
	return M{"epoch": monitorEpoch(snap), "revision": c.Revision, "rules": rows, "choices": choices, "complete": gb(routing, "complete") && !gb(routing, "truncated"), "limit": haMaxRules, "now": time.Now().Unix()}
}

func (s *Service) subnetHAView(ctx context.Context, body M) (M, error) {
	if !s.profileGate.TryRLock() {
		return nil, E("Дождитесь смены профиля", 409)
	}
	defer s.profileGate.RUnlock()
	a := &s.monitor.ha
	if !a.mu.TryLock() {
		return nil, E("busy", 429)
	}
	defer a.mu.Unlock()
	snap, err := s.ts.snapshot(body != nil)
	if err != nil {
		return nil, err
	}
	realm := monitorRealm(snap)
	if realm == "" {
		return nil, E("Нет данных о сети Tailscale", 409)
	}
	a.bind(realm)
	c, err := s.haConfig(realm)
	if err != nil {
		return nil, err
	}
	stale := E("Обновите список маршрутов", 409)
	if body != nil && (c.Revision != gs(body, "revision") || monitorEpoch(snap) != gs(body, "epoch")) {
		return nil, stale
	}
	routeMap := func() M { return M{"routing": s.monitorRoutes(snap), "metrics": s.monitorMetrics()} }
	var routing M
	if body == nil {
		routing = gm(gm(s.monitor.passive.read(monitorEpoch(snap), 20*time.Second, routeMap), "data"), "routing")
	} else {
		routing = s.monitorRoutes(snap)
	}
	if ctx.Err() != nil {
		return nil, E("busy", 409)
	}
	if body == nil {
		return s.haReadout(snap, routing, c), nil
	}
	key := gs(body, "prefix")
	if gs(body, "action") == "test" {
		i := slices.IndexFunc(c.Rules, func(r subnetHARule) bool { return r.Prefix == key })
		if len(body) != 4 || i < 0 {
			return nil, stale
		}
		v := c.Rules[i].inspect(snap, routing)
		if !v.ready() || v.Target == "" {
			return nil, E("Нет однозначного маршрута к адресу проверки", 409)
		}
		if time.Since(a.lastPing) < 3*time.Second {
			return nil, E("busy", 429)
		}
		a.lastPing = time.Now()
		status := a.probe(ctx, s, snap, v)
		if ctx.Err() != nil {
			return nil, stale
		}
		snap, err = s.ts.snapshot(true)
		if err != nil || monitorEpoch(snap) != gs(body, "epoch") {
			return nil, stale
		}
		routing = s.monitorRoutes(snap)
		if current := c.Rules[i].inspect(snap, routing); !current.ready() || current.Active != v.Active {
			return nil, stale
		}
		at := time.Now().Unix()
		a.results[key] = subnetHAResult{v.Active, status, at}
		a.recordHA(at, v, status, true)
	} else {
		c, err = haEdit(c, body, snap, routing)
		if err != nil {
			return nil, err
		}
		if writeJSON(s.haPath(realm), c) != nil {
			return nil, E("Не удалось сохранить настройки", 500)
		}
		delete(a.results, key)
		delete(a.owners, key)
		delete(a.watches, key)
		s.monitor.historyMu.Lock()
		if h := &s.monitor.history; h.realm == realm {
			for _, kind := range []string{"ha_route", "ha_standby", "ha_probe", "ha_backup_down"} {
				delete(h.events.issues, monitorSignal{kind, key})
			}
		}
		s.monitor.historyMu.Unlock()
	}
	return s.haReadout(snap, routing, c), nil
}

func (a *subnetHARuntime) observe(e *monitorEvents, at int64, v subnetHAStatus, snap M, probe string) {
	prefix := v.Prefix
	a.recordHA(at, v, probe, false)
	if v.State == "unavailable" || v.State == "offline" {
		return
	}
	e.update(at, "ha_route", prefix, prefix, !v.ready(), false)
	if !v.ready() {
		for _, kind := range []string{"ha_standby", "ha_probe", "ha_backup_down"} {
			delete(e.issues, monitorSignal{kind, prefix})
		}
		return
	}
	last := a.owners[prefix]
	if last != "" && last != v.Active {
		source, _ := monitorPeer(snap, last)
		dest, _ := monitorPeer(snap, v.Active)
		label := func(peer M, id string) string {
			if peer != nil {
				return monitorEventName(peer)
			}
			return id
		}
		e.appendNotice(monitorNotice{at: at, kind: "ha_switch", subject: prefix + " · " + label(source, last) + " → " + label(dest, v.Active), state: "changed"})
	}
	a.owners[prefix] = v.Active
	e.update(at, "ha_standby", prefix, prefix, v.State == "backup", true)
	spare := v.Backup
	if v.State == "backup" {
		spare = v.Primary
	}
	peer, _ := monitorPeer(snap, spare)
	e.update(at, "ha_backup_down", prefix, prefix, peer == nil || !gb(peer, "Online"), false)
	if probe != "" {
		a.results[prefix] = subnetHAResult{v.Active, probe, at}
		if ok, known := haOutcome(probe); known {
			e.update(at, "ha_probe", prefix, prefix, !ok, false)
		}
	}
}

// Sample only saved pairs. Reuse the same route snapshot as the main
// monitor, keep raw sockets bounded and never hold historyMu over network I/O.
func (s *Service) sampleSubnetHA(ctx context.Context, at time.Time, snap, routing M) {
	realm := monitorRealm(snap)
	a := &s.monitor.ha
	if realm == "" || !a.mu.TryLock() {
		return
	}
	defer a.mu.Unlock()
	a.bind(realm)
	cfg, err := s.haConfig(realm)
	if err != nil || len(cfg.Rules) == 0 {
		return
	}
	rows := make([]subnetHAStatus, len(cfg.Rules))
	results := make([]string, len(rows))
	batch, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i, r := range cfg.Rules {
		rows[i] = r.inspect(snap, routing)
		if !r.Auto || !rows[i].ready() {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-batch.Done():
				return
			}
			results[i] = a.probe(batch, s, snap, rows[i])
		}()
	}
	wg.Wait()
	// Resolve each probe against its original and final owner. Changes of
	// profile, route or receiver invalidate a measurement in flight.
	if batch.Err() == nil && slices.ContainsFunc(results, func(s string) bool { return s != "" }) {
		fresh, err := s.ts.snapshot(true)
		if err != nil || monitorEpoch(fresh) != monitorEpoch(snap) {
			return
		}
		routes := s.monitorRoutes(fresh)
		for i, v := range rows {
			now := v.subnetHARule.inspect(fresh, routes)
			if !now.ready() || now.Active != v.Active {
				results[i] = ""
			}
			rows[i] = now
		}
		snap = fresh
	}
	if ctx.Err() != nil {
		return
	}
	s.monitor.historyMu.Lock()
	defer s.monitor.historyMu.Unlock()
	if s.monitor.history.realm != realm {
		return
	}
	for i, v := range rows {
		if batch.Err() != nil {
			results[i] = ""
		}
		a.observe(&s.monitor.history.events, at.Unix(), v, snap, results[i])
	}
}
