package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

const (
	automationLimit = 8
	autoBusy        = "Автоматизация занята. Обновите страницу через минуту."
	autoChanged     = "Сеть, правила или списки изменились. Обновите страницу."
	autoInvalid     = "Проверьте время, дни недели, устройства и списки."
	autoBroken      = "Проверьте файл настроек автоматизации."
)

type automationRuntime struct {
	mu          sync.Mutex
	badge       atomic.Pointer[automationBadge]
	peers       map[string]autoObservation
	lastAttempt time.Time
}
type automationBadge struct {
	realm  string
	unread int
}
type autoObservation struct {
	online bool
	count  int
	at     time.Time
}
type autoRule struct {
	Kind  string `json:"kind"`
	Peer  string `json:"peer"`
	List  string `json:"list"`
	Alt   string `json:"alt"`
	Start string `json:"start"`
	End   string `json:"end"`
	Days  int    `json:"days"`
}
type autoConfig struct {
	Offset int        `json:"offset"`
	Backup string     `json:"backup"`
	Rules  []autoRule `json:"rules"`
}
type autoEvent struct {
	At   int64  `json:"at"`
	Kind string `json:"kind"`
	Rule int    `json:"rule"`
}
type autoState struct {
	Version  int             `json:"version"`
	Realm    string          `json:"realm"`
	Config   autoConfig      `json:"config"`
	Expected map[string]bool `json:"expected"`
	Seen     map[string]bool `json:"seen"`
	Events   []autoEvent     `json:"events"`
	Unread   int             `json:"unread"`
	Day      string          `json:"day"`
	Problem  string          `json:"problem"`
}

func (s *Service) automationPath() string { return filepath.Join(s.state, "automation.json") }
func (s *Service) automationUnread(snap ...M) int {
	b := s.automation.badge.Load()
	if b == nil || len(snap) > 0 && monitorRealm(snap[0]) != b.realm {
		return 0
	}
	return b.unread
}
func (ar *automationRuntime) mark(a autoState) {
	ar.badge.Store(&automationBadge{a.Realm, a.Unread})
}
func (a *autoState) notice(now time.Time, kind string, rule int) {
	a.Events = append([]autoEvent{{now.Unix(), kind, rule}}, a.Events...)
	a.Events = a.Events[:min(32, len(a.Events))]
	a.Unread = min(a.Unread+1, len(a.Events))
}
func (a *autoState) problem(now time.Time, kind string) {
	if a.Problem == kind {
		return
	}
	a.Problem = kind
	if kind == "" {
		kind = "recovered"
	}
	a.notice(now, kind, 0)
}
func (s *Service) readAutomation() (a autoState, err error) {
	b, e := readInitFile(s.automationPath(), 64<<10)
	if os.IsNotExist(e) {
		return autoState{Version: 1, Config: autoConfig{Rules: []autoRule{}}}, nil
	}
	if e != nil || len(b) > 64<<10 || json.Unmarshal(b, &a) != nil || a.Version != 1 || !serviceScopeRE.MatchString(a.Realm) || len(a.Events) > 32 || a.Unread < 0 || a.Unread > len(a.Events) || !a.Config.valid() || a.Seen == nil || a.Expected == nil {
		return autoState{}, E(autoBroken, 409)
	}
	return a, nil
}
func (s *Service) persistAutomation(a autoState) error {
	if err := writeJSON(s.automationPath(), a); err != nil {
		return E(autoBroken, 500)
	}
	s.automation.mark(a)
	return nil
}

func autoTime(v string) bool { _, e := time.Parse("15:04", v); return len(v) == 5 && e == nil }
func (c autoConfig) valid() bool {
	if c.Offset < -720 || c.Offset > 840 || c.Offset%15 != 0 || c.Rules == nil || len(c.Rules) > automationLimit || c.Backup != "" && !autoTime(c.Backup) {
		return false
	}
	lists := map[string]bool{}
	peers := map[string]bool{}
	for _, r := range c.Rules {
		switch r.Kind {
		case "schedule":
			if r.List == "" || r.Alt != "" || r.Peer != "" || !autoTime(r.Start) || !autoTime(r.End) || r.Start == r.End || r.Days < 1 || r.Days > 127 {
				return false
			}
		case "watch", "switch":
			if !lanPeerID.MatchString(r.Peer) || peers[r.Peer] || r.Start != "" || r.End != "" || r.Days != 0 {
				return false
			}
			if r.Kind == "watch" && (r.List != "" || r.Alt != "") || r.Kind == "switch" && r.Alt == "" {
				return false
			}
			peers[r.Peer] = true
		default:
			return false
		}
		for _, id := range []string{r.List, r.Alt} {
			if id == "" {
				continue
			}
			if lists[id] || !serviceScopeRE.MatchString(id) {
				return false
			}
			lists[id] = true
		}
	}
	return true
}
func autoListID(row M) string {
	// Pin the entries and egress policy as well as the name. An edit must
	// never authorize a new target via an old schedule.
	v := maps.Clone(row)
	delete(v, "enabled")
	return policyRevision(v)
}
func autoLists(pub M) ([]M, map[string]bool) {
	rows := []M{}
	enabled := map[string]bool{}
	for _, row := range nativeMaps(pub["catalog"]) {
		if !fleetNetListAllowed(row) && gs(row, "kind") != "ipv4" {
			continue
		}
		name := gs(row, "name")
		if gs(row, "kind") == "ipv4" {
			if ips := strList(row["entries"]); len(ips) == 1 {
				name = ips[0]
			}
		}
		id := autoListID(row)
		enabled[id] = gb(row, "enabled")
		rows = append(rows, M{"id": id, "name": name, "enabled": enabled[id]})
	}
	return rows, enabled
}
func autoPeers(snap M) map[string]bool {
	out := map[string]bool{}
	seen := map[string]bool{}
	for _, p := range peersOf(snap) {
		id := idOf(p)
		if !lanPeerID.MatchString(id) || id == idOf(gm(snap, "self")) {
			continue
		}
		if seen[id] {
			delete(out, id)
			continue
		}
		seen[id] = true
		if online, ok := p["Online"].(bool); ok {
			out[id] = online && !gb(p, "Expired")
		}
	}
	return out
}
func autoReady(snap M) bool {
	return gs(snap, "backend_state") == "Running" && gb(snap, "online") && monitorRealm(snap) != "" && gs(gm(snap, "prefs"), "ControlURL") != "" && !gb(gm(snap, "self"), "Expired")
}
func (s *Service) automationView() (M, error) { return s.automationQuery(nil) }
func (s *Service) automationSave(q M) (M, error) {
	if len(q) == 0 {
		return nil, E(autoInvalid)
	}
	return s.automationQuery(q)
}
func (s *Service) automationQuery(q M) (M, error) {
	if !s.automation.mu.TryLock() {
		return nil, E(autoBusy, 409)
	}
	defer s.automation.mu.Unlock()
	if !s.profileGate.TryRLock() {
		return nil, E(autoBusy, 409)
	}
	defer s.profileGate.RUnlock()
	a, err := s.readAutomation()
	if err != nil {
		return nil, err
	}
	snap, err := s.ts.snapshot(q != nil)
	if err != nil {
		return nil, err
	}
	realm := monitorRealm(snap)
	if realm == "" || gs(gm(snap, "prefs"), "ControlURL") == "" {
		return nil, E(autoChanged, 409)
	}
	// No network names or events are exposed across profiles. An explicit
	// replacement is required to take over the panel's single schedule.
	foreign := a.Realm != "" && a.Realm != realm
	pub, e := s.publicView(snap)
	if e != nil || gb(pub, "drift") || gb(pub, "pending") || !autoRouteReady(snap) {
		pub = nil
	}
	rows, enabled := autoLists(pub)
	peers := autoPeers(snap)
	revision := func() string {
		return policyRevision(M{"realm": realm, "owner": a.Realm, "config": a.Config, "lists": enabled})
	}
	receipt := func() string { return policyRevision(M{"events": a.Events, "realm": a.Realm}) }
	if q != nil {
		if gs(q, "revision") != revision() {
			return nil, E(autoChanged, 409)
		}
		switch gs(q, "action") {
		case "read":
			if foreign || len(q) != 3 || gs(q, "receipt") != receipt() {
				return nil, E(autoChanged, 409)
			}
			if a.Unread > 0 {
				a.Unread = 0
				if err = s.persistAutomation(a); err != nil {
					return nil, err
				}
			}
		case "save":
			if len(q) != 5 || !gb(q, "confirm") || q["replace"] != foreign {
				return nil, E(autoInvalid)
			}
			var cfg autoConfig
			raw := jsonBytes(q["config"])
			d := json.NewDecoder(bytes.NewReader(raw))
			d.DisallowUnknownFields()
			if len(raw) > 8192 || d.Decode(&cfg) != nil || !cfg.valid() || !validAutoPayload(q["config"], cfg) {
				return nil, E(autoInvalid)
			}
			if (len(cfg.Rules) > 0 || cfg.Backup != "") && !autoReady(snap) {
				return nil, E(autoChanged, 409)
			}
			expected := map[string]bool{}
			for _, r := range cfg.Rules {
				if _, ok := peers[r.Peer]; r.Peer != "" && !ok {
					return nil, E(autoChanged, 409)
				}
				for _, id := range []string{r.List, r.Alt} {
					if id == "" {
						continue
					}
					v, ok := enabled[id]
					if !ok {
						return nil, E(autoChanged, 409)
					}
					expected[id] = v
				}
			}
			next := autoState{Version: 1, Realm: realm, Config: cfg, Expected: expected, Seen: map[string]bool{}}
			now := time.Now()
			if !foreign {
				next.Day = a.Day
				next.Events = a.Events
				next.Unread = a.Unread
			}
			if cfg.Backup != "" && (foreign || cfg.Backup != a.Config.Backup || cfg.Offset != a.Config.Offset) {
				local := cfg.local(now)
				if local.Format("15:04") >= cfg.Backup {
					next.Day = local.Format("2006-01-02")
				}
			}
			if err = s.persistAutomation(next); err != nil {
				return nil, err
			}
			a = next
			foreign = false
			s.automation.peers = nil
			s.automation.lastAttempt = time.Time{}
			s.event("automation_saved", M{"rules": len(cfg.Rules), "backup": cfg.Backup != ""})
		default:
			return nil, E(autoInvalid)
		}
	}
	view := M{"foreign": foreign, "limit": automationLimit, "revision": revision(), "lists": rows, "catalog_ok": pub != nil, "ready": autoReady(snap), "peers": peers, "epoch": monitorEpoch(snap)}
	if foreign {
		view["config"] = autoConfig{Rules: []autoRule{}}
		view["events"] = []autoEvent{}
		view["unread"] = 0
		s.automation.badge.Store(nil)
		return view, nil
	}
	view["config"] = a.Config
	view["configured"] = a.Realm != ""
	view["events"] = a.Events
	view["problem"] = a.Problem
	view["receipt"] = receipt()
	view["unread"] = a.Unread
	s.automation.mark(a)
	return view, nil
}
