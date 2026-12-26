package main

import (
	"context"
	"encoding/json"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Wall-clock rules have one explicit fixed UTC offset. They remain stable
// on Entware installations that ship without a time-zone database.
func (c autoConfig) local(now time.Time) time.Time {
	return now.UTC().Add(time.Duration(c.Offset) * time.Minute)
}
func (r autoRule) active(local time.Time) bool {
	h := local.Format("15:04")
	day := int(local.Weekday())
	if r.Start < r.End {
		if h < r.Start || h >= r.End {
			return false
		}
	} else if h < r.End {
		day = (day + 6) % 7
	} else if h < r.Start {
		return false
	}
	return r.Days&(1<<day) != 0
}
func (c autoConfig) due(now time.Time, day string) bool {
	local := c.local(now)
	return c.Backup != "" && local.Format("2006-01-02") > day && local.Format("15:04") >= c.Backup
}
func validAutoPayload(raw any, cfg autoConfig) bool {
	var canonical M
	return json.Unmarshal(jsonBytes(cfg), &canonical) == nil && netEqual(raw, canonical)
}

// An absent peer, stale profile or failed query is never an offline sample.
// Three consecutive consistent readings are required in each direction.
func (ar *automationRuntime) observe(now time.Time, id string, peers map[string]bool) (bool, bool) {
	if ar.peers == nil {
		ar.peers = map[string]autoObservation{}
	}
	v, ok := peers[id]
	if !ok {
		delete(ar.peers, id)
		return false, false
	}
	prior := ar.peers[id]
	gap := now.Sub(prior.at)
	if v != prior.online || gap > 95*time.Second || gap < 0 {
		prior = autoObservation{}
	}
	if prior.count == 0 || gap >= 25*time.Second {
		prior = autoObservation{online: v, count: min(prior.count+1, 3), at: now}
		ar.peers[id] = prior
	}
	return v, prior.count >= 3
}

func (ar *automationRuntime) targets(a *autoState, snap M, now time.Time) (map[string]bool, string) {
	targets := map[string]bool{}
	peers := autoPeers(snap)
	problem := ""
	for i, r := range a.Config.Rules {
		if r.Kind == "schedule" {
			targets[r.List] = r.active(a.Config.local(now))
			continue
		}
		online, ready := ar.observe(now, r.Peer, peers)
		if _, ok := peers[r.Peer]; !ok {
			problem = "missing"
		}
		if !ready {
			continue
		}
		last, known := a.Seen[r.Peer]
		if !known || last != online {
			a.Seen[r.Peer] = online
			if !online {
				a.notice(now, "offline", i+1)
			} else if known {
				a.notice(now, "online", i+1)
			}
		}
		if r.Kind == "switch" {
			if r.List != "" {
				targets[r.List] = online
			}
			targets[r.Alt] = !online
		}
	}
	return targets, problem
}

func autoCatalog(pub M, expected, targets map[string]bool) (M, []string, error) {
	if pub == nil || gb(pub, "pending") || gb(pub, "drift") {
		return nil, nil, E(autoChanged, 409)
	}
	rows := slices.Clone(gl(pub, "catalog"))
	found := map[string]bool{}
	changed := []string{}
	for i, raw := range rows {
		row, _ := raw.(M)
		id := autoListID(row)
		wanted, owned := targets[id]
		if !owned {
			continue
		}
		old, ok := expected[id]
		if !ok || found[id] || old != gb(row, "enabled") {
			return nil, nil, E(autoChanged, 409)
		}
		found[id] = true
		if old == wanted {
			continue
		}
		next := maps.Clone(row)
		next["enabled"] = wanted
		rows[i] = next
		changed = append(changed, id)
	}
	if len(found) != len(targets) {
		return nil, nil, E(autoChanged, 409)
	}
	if len(changed) == 0 {
		return nil, nil, nil
	}
	entries, e := catalogProjection(rows)
	if e != nil {
		return nil, nil, e
	}
	return M{"catalog": rows, "enabled": len(entries) > 0, "entries": entries, "revision": pub["revision"]}, changed, nil
}

func (s *Service) autoMayWrite() bool {
	if s.fleetControlBusy() || s.recoveryChanging() {
		return false
	}
	_, e := os.Lstat(filepath.Join(s.state, "lan-access-pending.json"))
	return os.IsNotExist(e)
}

// Missing AdvertiseRoutes in a truncated preferences response is not a
// declaration of zero routes. Do not lose manual routes or one exit default.
func autoRouteReady(snap M) bool {
	prefs := gm(snap, "prefs")
	raw, present := prefs["AdvertiseRoutes"]
	current, ok := netStrings(raw)
	on, known := appConnectorRole(snap)
	if !present || raw != nil && !ok || !gb(prefs, "WantRunning") || !known || on {
		return false
	}
	active := routeSet(current)
	if len(active) != len(current) || active["::/0"] != active["0.0.0.0/0"] || active["::/0"] != gb(snap, "exit_advertised") {
		return false
	}
	for _, s := range current {
		p, e := netip.ParsePrefix(s)
		if e != nil || p != p.Masked() || p.String() != s {
			return false
		}
	}
	return true
}

// Never queue a delayed overwrite. The user's operation wins and a future
// scan must independently resolve current preferences and list ownership.
func (s *Service) automaticWrite(ctx context.Context, snap M, fn func(M) error) error {
	if !s.jobs.lock.TryLock() {
		return E(autoBusy, 409)
	}
	defer s.jobs.lock.Unlock()
	if !s.profileGate.TryLock() {
		return E(autoBusy, 409)
	}
	defer s.profileGate.Unlock()
	return withOpLock(s.state, func() error {
		if ctx.Err() != nil || !s.autoMayWrite() {
			return E(autoBusy, 409)
		}
		fresh, err := s.ts.snapshot(true)
		if err != nil || !autoReady(fresh) || monitorRealm(fresh) != monitorRealm(snap) ||
			policyRevision(gm(snap, "prefs")) != policyRevision(gm(fresh, "prefs")) {
			return E(autoChanged, 409)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fn(fresh)
	})
}

func (s *Service) automaticRoutes(ctx context.Context, snap M, a *autoState, targets map[string]bool, now time.Time) string {
	if len(targets) == 0 {
		return ""
	}
	pub, e := s.publicView(snap)
	if e != nil || !autoRouteReady(snap) {
		return "edited"
	}
	args, changed, e := autoCatalog(pub, a.Expected, targets)
	if e != nil {
		return "edited"
	}
	if len(changed) == 0 {
		return ""
	}
	if delta := now.Sub(s.automation.lastAttempt); delta >= 0 && delta < time.Minute {
		return "waiting"
	}
	s.automation.lastAttempt = now
	record := M{"action": "public_routes", "prefs_revision": policyRevision(gm(snap, "prefs")), "params": M{"revision": pub["revision"]}}
	if s.planPublic(args, snap, record, nil) != nil {
		return "routes_failed"
	}
	// Withdrawing a working list in favour of an unresolved one can leave
	// the subnet without a route. Wait for a complete replacement instead.
	if gb(gm(record, "route_after"), "degraded") && slices.ContainsFunc(changed, func(id string) bool { return targets[id] }) {
		return "routes_failed"
	}
	err := s.automaticWrite(ctx, snap, func(fresh M) error {
		// Resolve the final live peer state after the possibly slow DNS pass.
		peers := autoPeers(fresh)
		for _, r := range a.Config.Rules {
			if r.Kind == "switch" && (slices.Contains(changed, r.List) || slices.Contains(changed, r.Alt)) {
				if online, ok := peers[r.Peer]; !ok || online == targets[r.Alt] {
					return E(autoChanged, 409)
				}
			}
			if r.Kind == "schedule" && slices.Contains(changed, r.List) && r.active(a.Config.local(time.Now())) != targets[r.List] {
				return E(autoChanged, 409)
			}
		}
		_, err := s.applyPublic(record)
		return err
	})
	if err != nil {
		return "routes_failed"
	}
	for _, id := range changed {
		a.Expected[id] = targets[id]
	}
	for i, r := range a.Config.Rules {
		switch {
		case r.Kind == "schedule" && slices.Contains(changed, r.List):
			if targets[r.List] {
				a.notice(now, "published", i+1)
			} else {
				a.notice(now, "withdrawn", i+1)
			}
		case r.Kind == "switch" && (slices.Contains(changed, r.List) || slices.Contains(changed, r.Alt)):
			if targets[r.Alt] {
				a.notice(now, "reserve", i+1)
			} else {
				a.notice(now, "normal", i+1)
			}
		}
	}
	s.event("automation_routes", M{"count": len(changed)})
	return ""
}

func (s *Service) watchAutomation(ctx context.Context) {
	timer := time.NewTimer(20 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		s.automationTick(ctx, time.Now())
		timer.Reset(30 * time.Second)
	}
}
func (s *Service) automationTick(ctx context.Context, now time.Time) {
	ar := &s.automation
	if !ar.mu.TryLock() {
		return
	}
	defer ar.mu.Unlock()
	a, e := s.readAutomation()
	if e != nil || a.Realm == "" || ctx.Err() != nil || now.Year() < 2024 {
		return
	}
	due := a.Config.due(now, a.Day)
	if !due && len(a.Config.Rules) == 0 {
		ar.mark(a)
		return
	}
	if !s.autoMayWrite() {
		ar.peers = nil
		return
	}
	snap, e := s.ts.snapshot(true)
	if e != nil || !autoReady(snap) || monitorRealm(snap) != a.Realm {
		ar.peers = nil
		ar.badge.Store(nil)
		return
	}
	ar.mark(a)
	before := policyRevision(M{"state": a})
	targets, problem := ar.targets(&a, snap, now)
	if !due && a.Problem == "backup_failed" && a.Config.Backup != "" && problem == "" {
		problem = "backup_failed"
	}
	if due {
		// Reserve the date on disk before creating a copy. A crash or uncertain
		// command may miss one run but cannot fill flash by replaying the job.
		e = s.automaticWrite(ctx, snap, func(_ M) error {
			if err := s.fleetBackupAllowed(); err != nil {
				return err
			}
			a.Day = a.Config.local(now).Format("2006-01-02")
			if err := s.persistAutomation(a); err != nil {
				return err
			}
			_, err := s.backupSettings()
			return err
		})
		if e != nil {
			problem = "backup_failed"
		} else {
			a.notice(now, "backup", 0)
		}
	}
	if issue := s.automaticRoutes(ctx, snap, &a, targets, now); issue != "" {
		if issue == "waiting" {
			problem = a.Problem
		} else {
			problem = issue
		}
	}
	a.problem(now, problem)
	if policyRevision(M{"state": a}) != before {
		if e = s.persistAutomation(a); e != nil {
			s.event("automation_write_failed", nil)
		}
	}
}
