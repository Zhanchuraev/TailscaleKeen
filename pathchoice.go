package main

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Desired rules and the temporary trial live in the same atomic record. Owned
// is a write-ahead list of selectors. A selector belonging to an earlier boot
// can never authorize a deletion in the new kernel.
type pathChoiceRuntime struct {
	mu           sync.Mutex
	run          choiceCommand
	snapshot     func() (M, error)
	plan         *choicePlan
	trial        string
	started      time.Time
	nextCheck    time.Time
	stopping     bool
	applyFilter  func(string, bool) error
	applyFilter6 func(string, bool) error
	health       map[choiceProbe]choiceHealth
}
type choicePreference struct {
	Mode   string `json:"mode"`
	Device string `json:"device"`
}
type choiceTrial struct {
	Monitor  choiceMonitor     `json:"monitor,omitzero"`
	Nested   string            `json:"nested,omitempty"`
	Group    string            `json:"group,omitempty"`
	ID       string            `json:"id"`
	Owner    string            `json:"owner"`
	Prefix   string            `json:"prefix"`
	Target   string            `json:"target"`
	Next     choicePreference  `json:"next"`
	Clients  map[string]string `json:"clients,omitempty"`
	Prior    map[string]string `json:"prior,omitempty"`
	Failover bool              `json:"failover,omitempty"`
}
type choiceState struct {
	Nested         map[string]string           `json:"nested,omitempty"`
	Groups         map[string]choiceGroup      `json:"groups,omitempty"`
	Boot           string                      `json:"boot"`
	Realm          string                      `json:"realm"`
	Saved          map[string]choicePreference `json:"saved"`
	Owned          map[string]string           `json:"owned"`
	Trial          *choiceTrial                `json:"trial,omitempty"`
	LAN            map[string]choiceClient     `json:"lan,omitempty"`
	Filter6Pending bool                        `json:"filter6_pending,omitempty"`
	FilterPending  bool                        `json:"filter_pending,omitempty"`
}
type choicePlan struct {
	trial            choiceTrial
	revision, ticket string
	at               time.Time
}

const choiceTimeout = 45 * time.Second

func (s *Service) choiceFile() string { return filepath.Join(s.state, "path-choices.json") }
func choiceValidPref(p choicePreference) bool {
	return (p.Mode == "ts" || p.Mode == "zt") && len(p.Device) <= 15 && lanZT.MatchString(p.Device)
}
func (s *Service) readChoices() (*choiceState, error) {
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil || len(strings.TrimSpace(string(boot))) != 36 {
		return nil, E("path_read", 503)
	}
	cfg := &choiceState{Saved: map[string]choicePreference{}, Owned: map[string]string{}}
	b, e := os.ReadFile(s.choiceFile())
	invalid := E("path_record", 409)
	if !os.IsNotExist(e) {
		if e != nil || len(b) > 65536 || json.Unmarshal(b, cfg) != nil || cfg.Saved == nil || cfg.Owned == nil || len(cfg.Saved) > choiceMaxRules || len(cfg.Owned) > choiceMaxRules+1 {
			return nil, invalid
		}
		if !cfg.validClients() || !cfg.validNested() {
			return nil, invalid
		}
		if cfg.count() > 0 || cfg.Trial != nil {
			if len(cfg.Realm) != 64 {
				return nil, invalid
			}
		}
		for key, p := range cfg.Saved {
			if !choicePrefix(key) || !choiceValidPref(p) {
				return nil, invalid
			}
		}
		if t := cfg.Trial; t != nil {
			if len(t.ID) != 32 || len(t.Owner) != 64 || !choiceTarget(t.Prefix, t.Target) || t.Next.Mode != "auto" && !choiceValidPref(t.Next) {
				return nil, invalid
			}
		}
		for key, mode := range cfg.Owned {
			if len(choiceSelector(key, mode)) == 0 {
				return nil, invalid
			}
		}
	}
	if id := strings.TrimSpace(string(boot)); id != cfg.Boot {
		cfg.Owned = map[string]string{}
		cfg.Boot = id
	}
	return cfg, nil
}
func (s *Service) saveChoices(cfg *choiceState) error {
	if writeJSON(s.choiceFile(), cfg) != nil {
		return E("path_record", 503)
	}
	return nil
}
func (p *pathChoiceRuntime) runner() choiceCommand {
	if p.run != nil {
		return p.run
	}
	return choiceExec
}
func (s *Service) choiceSnapshot() (M, error) {
	if f := s.pathChoice.snapshot; f != nil {
		return f()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	run := s.pathChoice.runner()
	st, e := run(ctx, s.ts.bin, "status", "--json")
	if e != nil {
		return nil, e
	}
	prefs, e := run(ctx, s.ts.bin, "debug", "prefs")
	var m struct {
		BackendState string
		Self         struct {
			ID     string
			Online bool
		}
	}
	var p struct {
		ControlURL string
		RouteAll   bool
	}
	if e != nil || json.Unmarshal([]byte(st), &m) != nil || json.Unmarshal([]byte(prefs), &p) != nil {
		return nil, E("path_read", 503)
	}
	return M{"backend_state": m.BackendState, "online": m.Self.Online, "self": M{"ID": m.Self.ID}, "prefs": M{"ControlURL": p.ControlURL, "RouteAll": p.RouteAll}}, nil
}

func (cfg *choiceState) desired(scan *choiceScan) map[string]string {
	result := map[string]string{}
	if scan == nil || scan.realm == "" || scan.realm != cfg.Realm || scan.truncated {
		return result
	}
	for key, p := range cfg.Saved {
		if scan.pair(key) == cfg.Nested[key] && scan.routerDevice(key) == p.Device {
			result[key] = scan.selectorMode(key, p.Mode)
		}
	}
	for key, c := range cfg.effective(scan) {
		if mode := scan.clientMode(key, c, cfg); mode != "" {
			result[key] = mode
		}
	}
	if t := cfg.Trial; t != nil && len(t.Clients) == 0 {
		delete(result, t.Prefix)
		if t.Next.Mode != "auto" && scan.pair(t.Prefix) == t.Nested && scan.routerDevice(t.Prefix) == t.Next.Device {
			result[t.Prefix] = scan.selectorMode(t.Prefix, t.Next.Mode)
		}
	}
	return result
}

// Never delete by priority, flush a table or adopt a rule found at first installation.
func (s *Service) reconcileChoices(ctx context.Context, cfg *choiceState, scan *choiceScan) error {
	before := maps.Clone(cfg.Owned)
	if scan != nil {
		scan.setAccess(s.lanCurrent())
	}
	err := s.reconcileSelectors(ctx, cfg, scan)
	if err != nil {
		return err
	}
	if cfg.Filter6Pending {
		if e := s.syncChoiceFilter6(cfg); e != nil {
			return e
		}
		cfg.Filter6Pending = false
		if e := s.saveChoices(cfg); e != nil {
			return e
		}
	}
	if cfg.FilterPending || !maps.Equal(choiceZeroTier(before), choiceZeroTier(cfg.Owned)) {
		cfg.FilterPending = true
		if e := s.saveChoices(cfg); e != nil {
			return e
		}
		if e := s.syncChoiceFilter(cfg); e != nil {
			return e
		}
		cfg.FilterPending = false
		if e := s.saveChoices(cfg); e != nil {
			return e
		}
	}
	return err
}
func (s *Service) reconcileSelectors(ctx context.Context, cfg *choiceState, scan *choiceScan) error {
	run := s.pathChoice.runner()
	live, err := choiceRead(ctx, run, scan, cfg)
	if err != nil {
		return err
	}
	wanted := cfg.desired(scan)
	occupied := live.occupied(cfg.Owned)
	old := maps.Clone(cfg.Owned)
	for key, mode := range cfg.Owned {
		actual := live.entries[key]
		if actual == "ambiguous" {
			return E("path_busy", 409)
		}
		if actual == mode && wanted[key] == mode {
			continue
		}
		if actual == mode {
			if e := choiceWrite(ctx, run, "del", key, mode); e != nil {
				return e
			}
			delete(live.entries, key)
		}
		delete(cfg.Owned, key)
	}
	if occupied {
		if !maps.Equal(old, cfg.Owned) {
			cfg.noteFilter6(old)
			if !maps.Equal(choiceZeroTier(old), choiceZeroTier(cfg.Owned)) {
				cfg.FilterPending = true
			}
			if err := s.saveChoices(cfg); err != nil {
				return err
			}
		}
		if len(wanted) != 0 {
			return E("path_busy", 409)
		}
		return nil
	}
	var additions []string
	for key, mode := range wanted {
		if live.entries[key] != mode {
			cfg.Owned[key] = mode
			additions = append(additions, key)
		}
	}
	if len(additions) == 0 && maps.Equal(old, cfg.Owned) {
		return nil
	}
	cfg.noteFilter6(old)
	if !maps.Equal(choiceZeroTier(old), choiceZeroTier(cfg.Owned)) {
		cfg.FilterPending = true
	}
	if err = s.saveChoices(cfg); err != nil {
		return err
	}
	for _, key := range additions {
		mode := wanted[key]
		if err = choiceWrite(ctx, run, "add", key, mode); err != nil {
			for _, added := range additions {
				if added == key {
					break
				}
				_ = choiceWrite(context.Background(), run, "del", added, wanted[added])
			}
			return err
		}
	}
	actual, err := choiceRead(ctx, run, scan, cfg)
	if err != nil || actual.occupied(cfg.Owned) || !maps.Equal(actual.entries, wanted) || !maps.Equal(wanted, cfg.desired(scan)) {
		// If iproute2 displays a selector differently, immediately undo the exact
		// additions made by this process, without trusting the ambiguous listing.
		for _, key := range additions {
			_ = choiceWrite(context.Background(), run, "del", key, wanted[key])
		}
		return E("path_rule", 409)
	}
	return nil
}

func (s *Service) choiceRestore(cfg *choiceState, v *choiceScan) error {
	rt := &s.pathChoice
	rt.trial = ""
	rt.nextCheck = time.Time{}
	if v != nil && cfg.Trial != nil {
		v.overrides = cfg.Trial.Prior
	}
	cfg.Trial = nil
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	if err := s.reconcileChoices(ctx, cfg, v); err != nil {
		return err
	}
	if err := s.saveChoices(cfg); err != nil {
		return err
	}
	s.event("path_choice_rollback", nil)
	return nil
}

func choiceVerify(ctx context.Context, run choiceCommand, v *choiceScan, t *choiceTrial) bool {
	if v == nil || v.truncated || v.realm == "" || v.pair(t.Prefix) != t.Nested || v.routerDevice(t.Prefix) != t.Next.Device {
		return false
	}
	if len(t.Clients) > 0 {
		return t.verifyClients(ctx, run, v)
	}
	dev := choiceDevice(ctx, run, t.Target)
	return dev != "" && (t.Next.Mode == "auto" || t.Next.Mode == "ts" && dev == v.tun || t.Next.Mode == "zt" && dev == t.Next.Device) && choicePing(ctx, run, t.Target)
}

func choiceInfo(cfg *choiceState, live choiceLive, v *choiceScan, rt *pathChoiceRuntime, owner string) M {
	for i := range v.rows {
		row := &v.rows[i]
		if row.TS != row.ZT && row.Scope == "" {
			continue
		}
		key := row.TS
		if row.Scope != "" {
			key = row.Scope
		}
		p := cfg.Saved[key]
		row.Mode = p.Mode
		desired := v.selectorMode(key, p.Mode)
		row.Applied = p.Mode != "" && cfg.Owned[key] == desired && live.entries[key] == desired
		if p.Device != "" && (p.Device != row.Device || cfg.Nested[key] != v.pair(key)) {
			row.Reason = "device"
		}
	}
	inactive := M{}
	for key, p := range cfg.Saved {
		if v.routerDevice(key) != p.Device || cfg.Nested[key] != v.pair(key) {
			inactive[key] = p.Mode
		}
	}
	reason := ""
	switch {
	case v.truncated:
		reason = "path_limit"
	case live.occupied(cfg.Owned):
		reason = "path_busy"
	case v.realm == "":
		reason = "path_offline"
	case cfg.count() > 0 && cfg.Realm != v.realm:
		reason = "path_realm"
	}
	result := M{"rows": v.rows, "saved": cfg.count(), "limit": choiceMaxRules, "inactive": inactive, "blocked": reason, "ipv6": v.ipv6,
		"revision": policyRevision(M{"rows": v.rows, "realm": v.realm, "tun": v.tun, "saved": cfg.Saved, "rules": live.entries, "lan": cfg.LAN, "groups": cfg.Groups, "access": policyRevision(v.lan)})}
	cfg.clientInfo(v, rt, live, result)
	result["groups"] = cfg.groupInfo(v)
	// Only report prerequisites. Creating a namespace on a managed router
	// would change the host and is not a capability probe.
	_, nsErr := os.Readlink("/proc/self/ns/net")
	tunDev, tunErr := os.Stat("/dev/net/tun")
	result["exit_host"] = M{"netns": nsErr == nil, "tun": tunErr == nil && tunDev.Mode()&os.ModeCharDevice != 0}
	if t := cfg.Trial; t != nil {
		result["trial"] = M{"id": t.ID, "prefix": t.Prefix, "mode": t.Next.Mode, "target": t.Target, "mine": t.Owner == owner && rt.trial == t.ID, "seconds": max(0, int((choiceTimeout-time.Since(rt.started))/time.Second))}
		gm(result, "trial")["clients"] = len(t.Clients)
		gm(result, "trial")["monitor"] = t.Monitor
	}
	return result
}

func (s *Service) pathChoiceRequest(r *http.Request, data M) (M, error) {
	action := gs(data, "action")
	size := len(data)
	if _, present := data["monitor"]; present && (action == "preview_lan" || action == "preview_group") {
		size--
	}
	if r.URL.RawQuery != "" || r.ContentLength > 4096 || size == 0 || map[string]int{"view": 1, "check_client": 3, "preview": 5, "preview_lan": 7, "preview_group": 7, "forget_group": 3, "try": 2, "confirm": 2, "cancel": 2, "forget": 3}[action] != size {
		return nil, E("invalid_request")
	}
	if !s.profileGate.TryRLock() {
		return nil, E("path_changed", 409)
	}
	defer s.profileGate.RUnlock()
	p := &s.pathChoice
	if !p.mu.TryLock() {
		return nil, E("busy", 429)
	}
	defer p.mu.Unlock()
	if p.stopping {
		return nil, E("path_changed", 409)
	}
	cfg, err := s.readChoices()
	if err != nil {
		return nil, err
	}
	owner := policyRevision(M{"session": r.Header.Get("X-CSRF-Token")})
	run := p.runner()
	snap, err := s.choiceSnapshot()
	if err != nil && action != "cancel" {
		return nil, E("path_read", 503)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 7*time.Second)
	defer cancel()
	v, err := choiceRoutes(ctx, run, s.tun, snap)
	if v != nil {
		v.lan = s.lanCurrent()
	}
	if err != nil && action != "cancel" {
		return nil, err
	}
	if action == "cancel" {
		if t := cfg.Trial; t == nil || t.ID != gs(data, "id") {
			return nil, E("path_changed", 409)
		}
		return M{"ok": true}, withOpLock(s.state, func() error { return s.choiceRestore(cfg, v) })
	}
	live, err := choiceRead(ctx, run, v, cfg)
	if err != nil {
		return nil, err
	}
	view := choiceInfo(cfg, live, v, p, owner)
	revision := gs(view, "revision")
	if action == "view" {
		return view, nil
	}
	if action == "confirm" {
		return M{"ok": true}, withOpLock(s.state, func() error {
			t := cfg.Trial
			if t == nil || t.ID != gs(data, "id") || p.trial != t.ID || t.Owner != owner {
				return E("path_changed", 409)
			}
			v.setAccess(s.lanCurrent())
			if !cfg.stableTrial(v) || v.realm != cfg.Realm || live.occupied(cfg.Owned) || !maps.Equal(live.entries, cfg.desired(v)) || !choiceVerify(ctx, run, v, t) || time.Since(p.started) >= choiceTimeout {
				if err := s.choiceRestore(cfg, v); err != nil {
					return err
				}
				return E("path_rollback", 409)
			}
			if t.Group != "" {
				cfg.Groups = cfg.groups()
			} else if len(t.Clients) > 0 {
				cfg.LAN = cfg.clients()
			} else if t.Next.Mode == "auto" {
				delete(cfg.Saved, t.Prefix)
				delete(cfg.Nested, t.Prefix)
			} else {
				cfg.Saved[t.Prefix] = t.Next
				if t.Nested != "" {
					if cfg.Nested == nil {
						cfg.Nested = map[string]string{}
					}
					cfg.Nested[t.Prefix] = t.Nested
				}
			}
			cfg.Trial = nil
			if err = s.saveChoices(cfg); err != nil {
				return err
			}
			p.trial = ""
			s.event("path_choice_confirm", nil)
			return nil
		})
	}
	if cfg.Trial != nil {
		return nil, E("path_changed", 409)
	}
	if action == "forget_group" {
		if revision != gs(data, "revision") || cfg.FilterPending || cfg.Filter6Pending || v.truncated {
			return nil, E("path_changed", 409)
		}
		return M{"ok": true}, withOpLock(s.state, func() error {
			if policyRevision(v.lan) != policyRevision(s.lanCurrent()) {
				return E("path_changed", 409)
			}
			for _, g := range cfg.groupInfo(v) {
				if gs(g, "key") == gs(data, "key") && gb(g, "inactive") {
					delete(cfg.Groups, gs(g, "key"))
					return s.saveChoices(cfg)
				}
			}
			return E("path_changed", 409)
		})
	}
	if action == "forget" {
		key := gs(data, "prefix")
		if gs(data, "revision") != revision || gs(gm(view, "inactive"), key) == "" || live.entries[key] != "" || cfg.FilterPending || cfg.Filter6Pending {
			return nil, E("path_changed", 409)
		}
		delete(cfg.Saved, key)
		delete(cfg.Nested, key)
		delete(cfg.LAN, key)
		return M{"ok": true}, s.saveChoices(cfg)
	}
	if gs(view, "blocked") != "" {
		return nil, E(gs(view, "blocked"), 409)
	}
	if action == "check_client" {
		if gs(data, "revision") != revision || policyRevision(v.lan) != policyRevision(s.lanCurrent()) {
			return nil, E("path_changed", 409)
		}
		return v.checkClient(ctx, run, cfg, live, gs(data, "key"))
	}
	if action == "preview" || action == "preview_lan" || action == "preview_group" {
		key, mode, ip := gs(data, "prefix"), gs(data, "mode"), gs(data, "target")
		saved := cfg.Saved[key]
		device := v.routerDevice(key)
		if gs(data, "revision") != revision || device == "" || saved.Device != "" && (saved.Device != device || cfg.Nested[key] != v.pair(key)) {
			return nil, E("path_changed", 409)
		}
		if !choiceTarget(key, ip) || mode != "ts" && mode != "zt" && mode != "auto" {
			return nil, E("invalid_request")
		}
		if action == "preview_lan" || action == "preview_group" {
			return p.previewClients(ctx, run, v, cfg, data, owner)
		}
		if mode == "auto" && saved.Mode == "" || mode == saved.Mode {
			return nil, E("invalid_request")
		}
		if saved.Mode == "" && (cfg.count() >= choiceMaxRules || len(cfg.Saved)+len(cfg.effective(v)) >= choiceMaxRules) {
			return nil, E("path_limit", 409)
		}
		dev := choiceDevice(ctx, run, ip)
		if dev == "" || !choicePing(ctx, run, ip) {
			return nil, E("path_target", 409)
		}
		plan := &choicePlan{revision: revision, ticket: randHex(16), at: time.Now(), trial: choiceTrial{Nested: v.pair(key), ID: randHex(16), Owner: owner, Prefix: key, Target: ip, Next: choicePreference{mode, device}}}
		p.plan = plan
		return M{"ticket": plan.ticket, "before": dev, "after": map[string]string{"ts": v.tun, "zt": device}[mode]}, nil
	}
	plan := p.plan
	if plan == nil || plan.ticket != gs(data, "ticket") || plan.trial.Owner != owner || plan.revision != revision || time.Since(plan.at) > time.Minute {
		return nil, E("path_changed", 409)
	}
	p.plan = nil
	t := &plan.trial
	if len(t.Clients) == 0 && !choicePing(ctx, run, t.Target) {
		return nil, E("path_target", 409)
	}
	err = withOpLock(s.state, func() error {
		if policyRevision(v.lan) != policyRevision(s.lanCurrent()) {
			return E("path_changed", 409)
		}
		cfg.Trial = t
		cfg.Realm = v.realm
		if err := s.saveChoices(cfg); err != nil {
			return err
		}
		p.trial = t.ID
		p.started = time.Now()
		if e := s.reconcileChoices(ctx, cfg, v); e != nil || !choiceVerify(ctx, run, v, t) {
			if e := s.choiceRestore(cfg, v); e != nil {
				return e
			}
			return E("path_rollback", 409)
		}
		s.event("path_choice_trial", nil)
		return nil
	})
	return M{"ok": true}, err
}
