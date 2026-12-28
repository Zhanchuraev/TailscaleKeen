package main

import (
	"context"
	"maps"
	"time"
)

// Funnel uses a different capability and ticket namespace from private
// Serve rules. A Serve review cannot be replayed as a public HTTPS grant.
func (s *Service) fleetFunnel(ctx context.Context, owner [2]string, snap, p M) (M, error) {
	if ctx.Err() != nil || lanPeerRealm(snap) != owner[0] {
		return nil, E(fleetStale, 409)
	}
	key := "fleet-funnel:" + owner[0] + ":" + owner[1]
	switch gs(p, "action") {
	case "list":
		if len(p) != 1 {
			return nil, E(fleetStale, 409)
		}
		return s.readFunnel(snap, newTaildropAPI()).view(), nil
	case "plan":
		rule := maps.Clone(gm(p, "rule"))
		if len(p) != 2 || rule == nil || s.fleetControlBusy() {
			return nil, E(fleetStale, 409)
		}
		target := funnelNumber(rule["target_port"])
		if target >= 18100 && target < 18400 {
			return nil, E(fleetDenied, 403)
		}
		id := randHex(16)
		record := M{"ticket": id, "params": rule, "realm": owner[0]}
		preview := M{}
		if e := s.planServiceFunnel(rule, snap, record, preview); e != nil {
			return nil, e
		}
		if e := s.rememberPlan(key, &Plan{record: record, expires: time.Now().Add(90 * time.Second)}); e != nil {
			return nil, e
		}
		change := preview["changes"].([]M)[0]
		change["ticket"] = id
		return change, nil
	case "apply":
		id := gs(p, "ticket")
		if len(p) != 3 || p["confirm"] != true || !planIDRE.MatchString(id) {
			return nil, E(fleetStale, 409)
		}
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
			reviewed := s.plans[key]
			if reviewed == nil || gs(reviewed.record, "ticket") != id || gs(reviewed.record, "realm") != owner[0] || !reviewed.expires.After(time.Now()) {
				s.plansMu.Unlock()
				return E(fleetStale, 409)
			}
			delete(s.plans, key)
			s.plansMu.Unlock()
			_, e := s.applyServiceFunnel(reviewed.record)
			return e
		})
		if err != nil {
			return nil, err
		}
		return M{"ok": true}, nil
	}
	return nil, E(fleetDenied, 403)
}
