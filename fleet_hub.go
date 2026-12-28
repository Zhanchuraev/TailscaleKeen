package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"
)

// A hub does nothing until the owner selects both targets and fields.
// It is bound to the peer identity as well as the current control plane.
type fleetHubRuntime struct {
	mu, packages, mirror sync.Mutex
	nextMirrorCheck      time.Time // guarded by mirror
}
type hubNotice struct {
	Source    string `json:"source"`
	At        int64  `json:"at"`
	Kind      string `json:"kind"`
	Recovered bool   `json:"recovered,omitempty"`
}
type hubConfig struct {
	Realm   string   `json:"realm"`
	Self    string   `json:"self"`
	Fields  []string `json:"fields"`
	Targets []string `json:"targets"`
	Auto    bool     `json:"auto"`
	Archive bool     `json:"archive"`
}
type hubRecord struct {
	Config  hubConfig         `json:"config"`
	Updated int64             `json:"updated"`
	State   map[string]string `json:"state"`
	History []hubNotice       `json:"history"`
}

func (c hubConfig) valid() bool {
	if !serviceScopeRE.MatchString(c.Realm) || !lanPeerID.MatchString(c.Self) || len(c.Targets) > 16 || len(c.Fields) > 4 || c.Auto && (len(c.Fields) == 0 || len(c.Targets) == 0) || !c.Archive && len(c.Targets) > 0 && len(c.Fields) == 0 {
		return false
	}
	for i, id := range c.Targets {
		if !lanPeerID.MatchString(id) || id == c.Self || slices.Contains(c.Targets[:i], id) {
			return false
		}
	}
	for i, f := range c.Fields {
		if !slices.Contains([]string{"accept_dns", "accept_routes", "stateful", "snat"}, f) || slices.Contains(c.Fields[:i], f) {
			return false
		}
	}
	return true
}
func (c hubConfig) revision() string { return policyRevision(M{"sync": c}) }
func (s *Service) hubFile(realm, self string) string {
	return filepath.Join(s.state, "fleet-hub-"+policyRevision(M{"realm": realm, "self": self})+".json")
}
func (s *Service) loadHub(realm, self string) (hubRecord, error) {
	v := hubRecord{Config: hubConfig{Realm: realm, Self: self}}
	b, e := os.ReadFile(s.hubFile(realm, self))
	if os.IsNotExist(e) {
		return v, nil
	}
	if e != nil || len(b) > 512<<10 || json.Unmarshal(b, &v) != nil || v.Config.Realm != realm || v.Config.Self != self || !v.Config.valid() || len(v.History) > 1024 {
		return hubRecord{}, E(fleetStale, 409)
	}
	return v, nil
}
func (s *Service) fleetHub(ctx context.Context, p M) (M, error) {
	if !s.hub.mu.TryLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.hub.mu.Unlock()
	if !s.profileGate.TryRLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.profileGate.RUnlock()
	snap, e := s.ts.snapshot(true)
	if e != nil || !lanServiceReady(snap) || lanPeerRealm(snap) != gs(p, "realm") || !s.catalogOnline(snap) {
		return nil, E(fleetStale, 409)
	}
	realm, self := lanPeerRealm(snap), idOf(gm(snap, "self"))
	v, e := s.loadHub(realm, self)
	if e != nil {
		return nil, e
	}
	cfg := v.Config
	switch gs(p, "action") {
	case "view":
		if len(p) != 2 {
			return nil, E(fleetNetInvalid)
		}
	case "save":
		a, ok := p["auto"].(bool)
		b, ok2 := p["archive"].(bool)
		fields, fieldsOK := netStrings(p["fields"])
		targets, targetsOK := netStrings(p["targets"])
		c := hubConfig{Realm: realm, Self: self, Fields: fields, Targets: targets, Auto: a, Archive: b}
		if !ok || !ok2 || !fieldsOK || !targetsOK || len(p) != 8 || p["confirm"] != true || !c.valid() || cfg.revision() != gs(p, "revision") {
			return nil, E(fleetStale, 409)
		}
		for _, id := range c.Targets {
			if slices.Contains(cfg.Targets, id) && (!c.Auto || cfg.Auto) {
				continue
			}
			item, err := s.fleetRemote(ctx, snap, id, fleetControlCommand{Step: "read"})
			if err != nil || item.Pending != nil {
				return nil, E(fleetStale, 409)
			}
		}
		v.Config = c
		v.State = nil
		v.Updated = 0
		if !b {
			v.History = nil
		}
		if e = writeJSON(s.hubFile(realm, self), v); e != nil {
			return nil, E(fleetBusy, 409)
		}
		s.event("fleet_hub_saved", M{"realm": monitorRealm(snap)})
	case "check":
		if len(p) != 3 || cfg.revision() != gs(p, "revision") {
			return nil, E(fleetStale, 409)
		}
		if e = s.runHub(ctx, snap, &v, false); e != nil {
			return nil, e
		}
	default:
		return nil, E(fleetNetInvalid)
	}
	return M{"hub": v, "revision": v.Config.revision(), "settings": fleetNetSettings(snap)}, nil
}
func hubPatch(fields []string, want, have M) M {
	p := M{}
	for _, f := range fields {
		b, ok := want[f].(bool)
		other, ok2 := have[f].(bool)
		if !ok || !ok2 {
			return nil
		}
		if b != other {
			p[f] = b
		}
	}
	return p
}
func hubSettings(snap M, fields []string) M {
	keys := map[string]string{"accept_dns": "CorpDNS", "accept_routes": "RouteAll", "stateful": "NoStatefulFiltering", "snat": "NoSNAT"}
	for _, field := range fields {
		if _, ok := gm(snap, "prefs")[keys[field]].(bool); !ok {
			return nil
		}
	}
	return fleetNetSettings(snap)
}
func (s *Service) syncHubTarget(ctx context.Context, snap M, c hubConfig, id string, apply bool, checkpoint func() bool) string {
	call := func(cmd fleetControlCommand) (*fleetControlResponse, error) { return s.fleetRemote(ctx, snap, id, cmd) }
	view, e := call(fleetControlCommand{Step: "read"})
	if e != nil {
		return "offline"
	}
	if view.Pending != nil {
		return "trial"
	}
	want := hubSettings(snap, c.Fields)
	if want == nil {
		return "blocked"
	}
	delta := hubPatch(c.Fields, want, gm(view.Network, "settings"))
	if delta == nil {
		return "offline"
	}
	if len(delta) == 0 {
		return "ok"
	}
	if !apply || !c.Auto {
		return "drift"
	}
	stable := func() bool {
		if ctx.Err() != nil || s.fleetControlBusy() {
			return false
		}
		fresh, err := s.ts.snapshot(true)
		return err == nil && lanServiceReady(fresh) && s.catalogOnline(fresh) && idOf(gm(fresh, "self")) == c.Self && lanPeerRealm(fresh) == c.Realm && catalogPeer(fresh, id) == catalogPeer(snap, id) && hubMatches(c.Fields, want, hubSettings(fresh, c.Fields))
	}
	if !stable() {
		return "blocked"
	}
	plan, e := call(fleetControlCommand{Step: "plan", Action: "settings", Values: delta, Revision: view.Revision})
	if e != nil || !plan.Trial || len(plan.Changes) != len(delta) || !stable() || !checkpoint() {
		return "blocked"
	}
	// The existing 120 second trial on the receiving router remains the
	// authority. A missing ACK must never cause a second apply.
	result, e := call(fleetControlCommand{Step: "apply", ID: plan.Ticket})
	if e != nil || !hubPending(result, plan.Ticket) {
		return "review"
	}
	for range 2 {
		select {
		case <-ctx.Done():
			return "review"
		case <-time.After(4 * time.Second):
		}
		if !stable() {
			return "review"
		}
		test, err := call(fleetControlCommand{Step: "read"})
		if err != nil || !hubPending(test, plan.Ticket) || !hubMatches(c.Fields, want, gm(test.Network, "settings")) {
			return "review"
		}
	}
	if !stable() {
		return "review"
	}
	if _, e = call(fleetControlCommand{Step: "confirm", ID: plan.Ticket}); e != nil {
		return "review"
	}
	after, e := call(fleetControlCommand{Step: "read"})
	if e != nil || after.Pending != nil || !hubMatches(c.Fields, want, gm(after.Network, "settings")) {
		return "review"
	}
	return "applied"
}
func hubMatches(fields []string, want, got M) bool {
	d := hubPatch(fields, want, got)
	return d != nil && len(d) == 0
}
func hubPending(v *fleetControlResponse, id string) bool {
	return v != nil && v.Pending != nil && v.Pending.Owner && !v.Pending.Failed && v.Pending.ID == id && v.Pending.Seconds >= 15 && v.Pending.Action == "settings"
}

var hubCode = regexp.MustCompile("^[a-zA-Z0-9_-]{1,60}$")

func (v *hubRecord) remember(rows []hubNotice, now int64) {
	seen := map[hubNotice]bool{}
	saved := make([]hubNotice, 0, len(v.History))
	for _, set := range [][]hubNotice{v.History, rows} {
		for _, r := range set {
			if seen[r] || r.At < now-30*86400 || r.At > now+90 || !hubCode.MatchString(r.Kind) || r.Source != v.Config.Self && !slices.Contains(v.Config.Targets, r.Source) {
				continue
			}
			seen[r] = true
			saved = append(saved, r)
		}
	}
	slices.SortStableFunc(saved, func(a, b hubNotice) int { return int(b.At - a.At) })
	v.History = saved[:min(len(saved), 1024)]
}
func (s *Service) readHubNotices(ctx context.Context, snap M, id string) []hubNotice {
	c := fleetExtraCommand{Kind: "journal", Params: M{"action": "recent"}}
	var result *fleetExtraResult
	if id == idOf(gm(snap, "self")) {
		result = s.runFleetExtra(ctx, snap, id, c, fleetLocalExtras)
	} else {
		q := fleetRequestFor(snap, id, "extra", "")
		q.Extra = &c
		target := catalogPeer(snap, id)
		if !lanServiceTunnelIP(target) {
			return nil
		}
		answer, e := fleetHTTP(ctx, snap, s.tun, target, fleetPort, q)
		if e != nil || answer.Role != "admin" {
			return nil
		}
		result = answer.Result
	}
	if result == nil || result.Error != "" || !result.valid() {
		return nil
	}
	var journal struct {
		Events, Alerts []struct {
			At          int64
			Kind, State string
		}
	}
	if json.Unmarshal(result.Data, &journal) != nil {
		return nil
	}
	rows := []hubNotice{}
	for _, entry := range append(journal.Alerts, journal.Events...) {
		rows = append(rows, hubNotice{id, entry.At, entry.Kind, entry.State == "recovered"})
	}
	return rows
}
func (s *Service) runHub(ctx context.Context, snap M, v *hubRecord, apply bool) error {
	c := v.Config
	now := time.Now().Unix()
	rows := []hubNotice{}
	if v.State == nil {
		v.State = map[string]string{}
	}
	if c.Archive {
		rows = s.readHubNotices(ctx, snap, c.Self)
	}
	for _, id := range c.Targets {
		if ctx.Err() != nil || s.updateActive() {
			break
		}
		prior := v.State[id]
		status := s.syncHubTarget(ctx, snap, c, id, apply && prior != "review", func() bool {
			// A power failure before the reply must leave this target paused.
			v.State[id] = "review"
			return writeJSON(s.hubFile(c.Realm, c.Self), v) == nil
		})
		if prior == "review" && status != "ok" {
			status = "review"
		}
		if status != prior {
			rows = append(rows, hubNotice{id, now, "sync_" + status, status == "ok"})
		}
		v.State[id] = status
		if c.Archive && status != "offline" {
			rows = append(rows, s.readHubNotices(ctx, snap, id)...)
		}
		if status == "review" && prior != "review" {
			break
		}
	}
	if c.Archive {
		v.remember(rows, now)
	}
	v.Updated = now
	if writeJSON(s.hubFile(c.Realm, c.Self), v) != nil {
		return E(fleetBusy, 409)
	}
	return nil
}
func (s *Service) watchFleetHub(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.tickHub(ctx)
		}
	}
}
func (s *Service) tickHub(ctx context.Context) {
	if !s.hub.mu.TryLock() {
		return
	}
	defer s.hub.mu.Unlock()
	paths, _ := filepath.Glob(filepath.Join(s.state, "fleet-hub-*.json"))
	if len(paths) == 0 || s.updateActive() || !s.profileGate.TryRLock() {
		return
	}
	defer s.profileGate.RUnlock()
	snap, e := s.ts.snapshot(true)
	if e != nil || !lanServiceReady(snap) || !s.catalogOnline(snap) {
		return
	}
	v, e := s.loadHub(lanPeerRealm(snap), idOf(gm(snap, "self")))
	if e != nil || !v.Config.Archive && len(v.Config.Targets) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	_ = s.runHub(ctx, snap, &v, true)
}
