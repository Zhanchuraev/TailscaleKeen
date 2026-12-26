package main

import (
	"context"
	"maps"
	"strings"
	"time"
)

// Set by the verified fleet transport, never taken from the submitted rule.
type fleetServicesSource struct{}

const (
	fleetServeTarget  = "Укажите свободный локальный порт приложения от 1024 до 65535. Служебные порты недоступны."
	fleetServeUnknown = "Результат не подтверждён. Обновите список правил на роутере перед повтором."
)

// Restrict remote service edits to a single private endpoint. A paused
// service may be resumed only if every one of its targets is eligible.
func (s *Service) fleetServeTarget(target string) bool {
	parts := serveTargetRE.FindStringSubmatch(target)
	if parts == nil || parts[4] != "" {
		return false
	}
	port := servePort(parts[3])
	return !(port >= 18100 && port < 18400) && s.funnelTargetFree(port)
}

func (s *Service) fleetServeState(st *serveState) {
	panel := s.lanServicePort()
	for i := range st.rules {
		r := &st.rules[i]
		if !r.Editable || r.Public || r.Service == "" && lanServiceManagementPort(r.Port, panel) || !s.fleetServeTarget(r.Target) {
			if r.Service != "" && st.vips[r.Service] != nil {
				st.vips[r.Service]["editable"] = false
			}
			key := servePortID{r.Service, r.Port}
			if st.locked[key] == "" {
				st.locked[key] = serveReadOnly
			}
		}
	}
	for i := range st.rules {
		r := &st.rules[i]
		if st.locked[servePortID{r.Service, r.Port}] != "" || r.Service != "" && !gb(st.vips[r.Service], "editable") {
			r.Editable = false
			r.Target = ""
			if r.Reason == "" {
				r.Reason = serveReadOnly
			}
		}
	}
}

func (s *Service) fleetServeChange(st *serveState, snap, rule M) (serveChange, error) {
	// Reject ranges, free-form CLI parameters, and non-numeric destinations.
	r, err := parseServeRule(rule)
	if err != nil {
		return serveChange{}, err
	}
	if r.Service == "" && lanServiceManagementPort(r.Port, s.lanServicePort()) {
		return serveChange{}, E(serveReadOnly, 409)
	}
	if r.Target != "" && (servePort(gs(rule, "target")) == 0 || !s.fleetServeTarget(r.Target)) {
		return serveChange{}, E(fleetServeTarget)
	}
	changes, err := s.serveChanges(st, snap, rule)
	if err != nil {
		return serveChange{}, err
	}
	if len(changes) != 1 {
		return serveChange{}, E(serveBadRequest)
	}
	return changes[0], nil
}

// Keep one short-lived review per trusted source. The non-hex key cannot
// be redeemed via the local panel's generic /apply or /cancel endpoints.
func (s *Service) fleetServicesAction(ctx context.Context, p M) (any, error) {
	owner, ok := ctx.Value(fleetServicesSource{}).([2]string)
	if !ok || !serviceScopeRE.MatchString(owner[0]) || !lanPeerID.MatchString(owner[1]) || ctx.Err() != nil {
		return nil, E(fleetDenied, 403)
	}
	key := "fleet-serve:" + owner[0] + ":" + owner[1]
	action := gs(p, "action")
	switch action {
	case "list":
		if len(p) != 1 {
			return nil, E(serveBadRequest)
		}
	case "plan":
		if len(p) != 2 || gm(p, "rule") == nil {
			return nil, E(serveBadRequest)
		}
	case "apply":
		if len(p) != 3 || p["confirm"] != true || !planIDRE.MatchString(gs(p, "ticket")) {
			return nil, E(serveBadRequest)
		}
		return s.applyFleetService(ctx, key, gs(p, "ticket"))
	default:
		return nil, E(serveBadRequest)
	}
	snap, st, err := s.readServe()
	if err != nil || ctx.Err() != nil {
		return nil, E(serveUnavailable, 409)
	}
	if lanPeerRealm(snap) != owner[0] {
		return nil, E(fleetStale, 409)
	}
	s.fleetServeState(st)
	if action == "list" {
		v := st.view()
		control := strings.TrimSuffix(strings.ToLower(gs(gm(snap, "prefs"), "ControlURL")), "/")
		v["custom_controller"] = control != "https://controlplane.tailscale.com" && control != "https://login.tailscale.com"
		return v, nil
	}
	if s.fleetControlBusy() {
		return nil, E(fleetBusy, 409)
	}
	rule := maps.Clone(gm(p, "rule"))
	c, err := s.fleetServeChange(st, snap, rule)
	if err != nil {
		// Transport errors hide all backend text. Only these static validation
		// messages are safe to display in the remote review form.
		switch err.Error() {
		case serveChanged, serveUnavailable, serveReadOnly, serveConflict, serveVIPUnavailable, serveDrained, serveTLSUnavailable, serveBadService, serveBadPath, servePublic, serveForeground, serveDrainFirst, serveNoProxy, serveBadProxy, fleetServeTarget, lanServiceBusy:
			return M{"problem": err.Error()}, nil
		}
		return nil, err
	}
	id := randHex(16)
	record := M{"ticket": id, "params": rule, "serve_revision": st.revision, "realm": lanPeerRealm(snap)}
	if err = s.rememberPlan(key, &Plan{record: record, expires: time.Now().Add(90 * time.Second)}); err != nil {
		return nil, err
	}
	return M{"ticket": id, "name": c.name, "before": c.before, "after": c.after}, nil
}

func (s *Service) applyFleetService(ctx context.Context, key, id string) (any, error) {
	if !s.jobs.lock.TryLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.jobs.lock.Unlock()
	err := withOpLock(s.state, func() error {
		if ctx.Err() != nil || s.fleetControlBusy() {
			return E(fleetBusy, 409)
		}
		s.plansMu.Lock()
		s.prunePlansLocked()
		plan := s.plans[key]
		if plan == nil || gs(plan.record, "ticket") != id {
			s.plansMu.Unlock()
			return E(serveChanged, 409)
		}
		delete(s.plans, key)
		s.plansMu.Unlock()
		snap, st, e := s.readServe()
		if e != nil || ctx.Err() != nil || lanPeerRealm(snap) != gs(plan.record, "realm") || st.revision != gs(plan.record, "serve_revision") {
			return E(serveChanged, 409)
		}
		s.fleetServeState(st)
		change, e := s.fleetServeChange(st, snap, gm(plan.record, "params"))
		if e != nil {
			return e
		}
		if ctx.Err() != nil || !plan.expires.After(time.Now()) {
			return E(serveChanged, 409)
		}
		// applyServe takes a fresh snapshot, saves a local backup, runs the
		// validated command and reads back the result. Never replay on timeout.
		_, e = s.applyServe(plan.record, func(string) {})
		s.event("fleet_serve", M{"operation": change.op, "ok": e == nil})
		if e != nil {
			return E(fleetServeUnknown, 409)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return M{"ok": true}, nil
}
