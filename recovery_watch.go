package main

import (
	"context"
	"net"
	"time"
)

func recoveryLogName(event string) bool {
	switch event {
	case "recovery_settings", "recovery_client_alert", "recovery_client_ok", "recovery_client_start", "recovery_client_done", "recovery_client_failed",
		"recovery_routes_alert", "recovery_routes_ok", "recovery_routes_start", "recovery_routes_done", "recovery_routes_failed",
		"recovery_dns_alert", "recovery_dns_ok", "recovery_thermal_alert", "recovery_thermal_ok",
		"exit_return_trial", "exit_return_failed", "exit_backup_unconfirmed", "exit_backup_ok",
		"exit_smart_trial", "exit_smart_confirmed", "exit_smart_failed", "exit_smart_rollback",
		"exit_failover_attempt", "exit_failover_selected", "exit_failover_blocked", "exit_return_selected", "exit_return_rollback", "exit_failover_limited":
		return true
	}
	return false
}

// The monitor already has a minute clock and a single sampler. Use that
// clock instead of introducing a second daemon, cron jobs or firewall hooks.
func (s *Service) sampleRecovery(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	s.monitor.historyMu.Lock()
	realm := s.monitor.history.realm
	s.monitor.historyMu.Unlock()
	if realm == "" || !fileExists(s.recoveryPath(realm)) {
		if !s.profileGate.TryRLock() {
			return
		}
		defer s.profileGate.RUnlock()
		if realm != "" && fileExists(s.recoveryPath(realm)) {
			return
		}
		s.recovery.mu.Lock()
		bound := s.recovery.realm != ""
		s.recovery.mu.Unlock()
		if bound {
			s.resetRecovery(recoverySettings{})
		}
		return
	}
	if cfg, err := s.readRecovery(realm); err == nil && !cfg.Config.enabled() {
		s.recovery.mu.Lock()
		inactive := s.recovery.realm == realm && s.recovery.revision == cfg.Revision && !s.recovery.status.Enabled
		s.recovery.mu.Unlock()
		if inactive {
			return
		}
	}
	cfg, op := s.measureRecovery(ctx)
	if op == "" || ctx.Err() != nil {
		return
	}
	s.attemptRecovery(ctx, cfg, op)
}

func (s *Service) measureRecovery(ctx context.Context) (recoverySettings, string) {
	var none recoverySettings
	if !s.profileGate.TryRLock() {
		return none, ""
	}
	defer s.profileGate.RUnlock()
	r := &s.recovery
	r.mu.Lock()
	bound, revision, before, previousRouteID := r.realm, r.revision, r.status, r.routeID
	r.mu.Unlock()
	snap, err := s.ts.snapshot(true)
	if ctx.Err() != nil {
		return none, ""
	}
	realm := monitorRealm(snap)
	if err != nil {
		// Client recovery requires a recently validated baseline, including
		// profile identity. An unbound worker never guesses from saved files.
		snap = nil
		if bound == "" || !before.Enabled || before.At == 0 || time.Since(time.Unix(before.At, 0)) > 150*time.Second {
			s.resetRecovery(none)
			return none, ""
		}
		realm = bound
	} else if realm == "" || gs(gm(snap, "prefs"), "ControlURL") == "" {
		s.resetRecovery(none)
		return none, ""
	}
	cfg, e := s.readRecovery(realm)
	if e != nil {
		s.resetRecovery(none)
		return none, ""
	}
	if bound != realm || revision != cfg.Revision {
		s.resetRecovery(cfg)
		if snap == nil {
			return none, ""
		}
		before = recoverySummary{}
	}
	c := cfg.Config
	if !c.enabled() {
		return none, ""
	}
	state := map[string]string{"client": "off", "routes": "off", "dns": "off", "thermal": "off"}
	if c.Client {
		state["client"] = s.recoveryClientCheck(snap)
	}
	if c.Routes {
		state["routes"] = "unavailable"
		if snap != nil && s.catalogOnline(snap) {
			state["routes"] = s.recoveryRouteCheck(snap)
		}
	}
	routeID := ""
	if state["routes"] == "missing" {
		routeID = s.recoveryRouteIdentity(snap)
		if routeID == "" {
			state["routes"] = "unavailable"
		}
		if routeID != previousRouteID {
			before.Routes = recoverySignal{}
		}
	}
	if c.DNS {
		state["dns"] = "unavailable"
		if snap != nil {
			state["dns"] = recoveryDNS(ctx, gs(gm(snap, "prefs"), "ControlURL"), net.DefaultResolver.LookupNetIP)
		}
	}
	if c.Thermal {
		state["thermal"] = recoveryTemperature(routerThermal("/sys/class/thermal"), c.Threshold, before.Thermal.Alert)
	}
	if ctx.Err() != nil {
		return none, ""
	}
	now := time.Now().Unix()
	next, op := recoveryNext(before, state, now)
	r.mu.Lock()
	r.status, r.routeID = next, routeID
	r.mu.Unlock()
	for _, item := range []struct {
		key      string
		old, new recoverySignal
	}{
		{"client", before.Client, next.Client}, {"routes", before.Routes, next.Routes},
		{"dns", before.DNS, next.DNS}, {"thermal", before.Thermal, next.Thermal},
	} {
		if item.new.Alert && !item.old.Alert {
			s.event("recovery_"+item.key+"_alert", M{"realm": realm})
		} else if item.old.Alert && !item.new.Alert && item.new.State == "ok" {
			s.event("recovery_"+item.key+"_ok", M{"realm": realm})
		}
	}
	return cfg, op
}

func recoveryNext(before recoverySummary, states map[string]string, now int64) (recoverySummary, string) {
	continuous := now-before.At >= 30 && now-before.At <= 150
	next := recoverySummary{Enabled: true, At: now,
		Client:  recoveryObserve(before.Client, states["client"], continuous),
		Routes:  recoveryObserve(before.Routes, states["routes"], continuous),
		DNS:     recoveryObserve(before.DNS, states["dns"], continuous),
		Thermal: recoveryObserve(before.Thermal, states["thermal"], continuous),
	}
	if before.Next > now {
		next.Next = before.Next
	}
	op := ""
	if next.Client.State == "stalled" && next.Client.Consecutive == 3 {
		op = "client"
	} else if next.Routes.State == "missing" && next.Routes.Consecutive == 3 {
		op = "routes"
	}
	if op != "" && next.Next > now {
		next.Action = "limited"
		op = ""
	}
	return next, op
}

func (s *Service) attemptRecovery(ctx context.Context, cfg recoverySettings, op string) {
	if op != "client" && op != "routes" {
		return
	}
	r := &s.recovery
	if !r.changing.CompareAndSwap(false, true) {
		return
	}
	defer r.changing.Store(false)
	result := "busy"
	var next int64
	defer func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if cfg.Realm == r.realm && cfg.Revision == r.revision {
			r.status.Action = result
			r.status.Next = next
		}
	}()
	if !s.profileGate.TryLock() {
		return
	}
	defer s.profileGate.Unlock()
	if !s.jobs.lock.TryLock() {
		return
	}
	defer s.jobs.lock.Unlock()
	_ = withOpLock(s.state, func() error {
		if ctx.Err() != nil || s.fleetControlBusy() {
			return nil
		}
		current, e := s.readRecovery(cfg.Realm)
		if e != nil || current != cfg {
			result = "blocked"
			return nil
		}
		var snap M
		if op == "routes" {
			r.mu.Lock()
			expected := r.routeID
			r.mu.Unlock()
			if !cfg.Config.Routes || expected == "" {
				return nil
			}
			snap, e = s.ts.snapshot(true)
			if e != nil || monitorRealm(snap) != cfg.Realm || !s.catalogOnline(snap) || s.recoveryRouteCheck(snap) != "missing" || s.recoveryRouteIdentity(snap) != expected {
				return nil
			}
		} else if !cfg.Config.Client {
			return nil
		}
		if ctx.Err() != nil {
			return nil
		}
		now := time.Now().Unix()
		next, e = s.reserveRecovery(now)
		if e != nil {
			result = "blocked"
			next = 0
			return nil
		}
		if next != 0 {
			result = "limited"
			return nil
		}
		next, e = s.recoveryBudget(now, false)
		if e != nil || next <= now {
			result = "blocked"
			return nil
		}
		s.event("recovery_"+op+"_start", M{"realm": cfg.Realm})
		if op == "client" {
			e = s.recoveryClientRepair(nil)
		} else {
			e = s.recoveryRouteRepair(snap)
		}
		result = op
		event := "_done"
		if e != nil {
			result = "failed"
			event = "_failed"
		}
		s.event("recovery_"+op+event, M{"realm": cfg.Realm})
		return nil
	})
}
