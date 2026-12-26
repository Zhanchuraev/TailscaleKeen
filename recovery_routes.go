package main

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"time"
)

// Inspect the last committed publication for this node and controller. A
// missing LAN route, peer approval or exit default is never a recovery target.
func (s *Service) recoveryRouteCheck(snap M) string {
	_, state := s.recoveryRouteRecord(snap)
	return state
}

// Count consecutive missing samples only for the same publication and the
// same set of live advertisements, regardless of CLI output ordering.
func (s *Service) recoveryRouteIdentity(snap M) string {
	cfg, err := s.publicConfig(snap)
	if err != nil || cfg["pending"] != nil || !gb(cfg, "enabled") {
		return ""
	}
	live := publicLive(snap)
	active := routeSet(live)
	for _, route := range strList(cfg["owned"]) {
		if !active[route] {
			return policyRevision(M{"publication": cfg, "routes": live, "exit": gb(snap, "exit_advertised")})
		}
	}
	return ""
}

func (s *Service) recoveryRouteRecord(snap M) (M, string) {
	if !s.catalogOnline(snap) {
		return nil, "unavailable"
	}
	cfg, err := s.publicConfig(snap)
	if err != nil {
		return nil, "unavailable"
	}
	if cfg["pending"] != nil || cfg["policies"] != nil && gm(cfg, "policies") == nil {
		return nil, "conflict"
	}
	owned := strList(cfg["owned"])
	if !gb(cfg, "enabled") || len(owned) == 0 {
		return nil, "off"
	}
	prefs := gm(snap, "prefs")
	// AdvertiseRoutes can be JSON null when the last route disappears.
	raw, present := prefs["AdvertiseRoutes"]
	current, ok := netStrings(raw)
	if !present || raw != nil && !ok || !gb(prefs, "WantRunning") {
		return nil, "unavailable"
	}
	active := routeSet(current)
	if len(active) != len(current) || len(routeSet(owned)) != len(owned) ||
		active["0.0.0.0/0"] != active["::/0"] || active["::/0"] != gb(snap, "exit_advertised") {
		return nil, "conflict"
	}
	for _, route := range current {
		p, e := netip.ParsePrefix(route)
		if e != nil || p != p.Masked() || p.String() != route {
			return nil, "unavailable"
		}
	}

	var missing []netip.Prefix
	for _, route := range owned {
		if !active[route] {
			// publicConfig already checked that each owned prefix is public IPv4.
			p, _ := netip.ParsePrefix(route)
			missing = append(missing, p)
		}
	}
	if len(missing) == 0 {
		return nil, "ok"
	}
	if on, known := appConnectorRole(snap); !known || on || s.fleetControlBusy() {
		return nil, "conflict"
	}
	// Keep every live prefix, including all manually advertised ones. Never
	// replace a more/less specific route with a remembered advertisement.
	desired, err := publicMerge(publicLive(snap), nil, missing)
	if err != nil {
		return nil, "conflict"
	}
	// Include the preserved exit defaults in the single CLI argument budget.
	if _, _, err = setArgs(M{"routes": publicList(desired)}, snap); err != nil {
		return nil, "conflict"
	}
	if err = s.validatePublicRoutes(snap, missing); err != nil {
		if errMsg(err) == publicRouteConflict {
			return nil, "conflict"
		}
		return nil, "unavailable"
	}
	return M{"route_before": cfg, "route_after": cfg, "route_desired": desired,
		"prefs_revision": policyRevision(prefs)}, "missing"
}

// Reconfirm the exact missing CIDRs and their original egress policies.
// A new DNS answer is not permission to add a different route here. Normal
// DNS refresh remains responsible for additions, removals and discoveries.
func recoveryRouteProof(cfg M, live []string, lookup routeLookup) error {
	var r listResolution
	var err error
	if hasLists(cfg["catalog"]) {
		ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
		defer cancel()
		r, err = resolveLists(ctx, cfg["catalog"], lookup, true)
	} else {
		r.routes, err = publicResolve(strList(cfg["entries"]), lookup)
	}
	if err != nil {
		return err
	}
	confirmed := make(map[string]string, len(r.routes))
	for _, p := range r.routes {
		confirmed[p.String()] = "system"
	}
	for policy, rows := range r.byPolicy {
		for _, route := range strList(rows) {
			confirmed[route] = policy
		}
	}
	previous := map[string]string{}
	for policy, rows := range gm(cfg, "policies") {
		routes, ok := netStrings(rows)
		if !ok || policy == "" {
			return E(publicStale, 409)
		}
		for _, route := range routes {
			if previous[route] != "" {
				return E(publicStale, 409)
			}
			previous[route] = policy
		}
	}
	active := routeSet(live)
	for _, route := range strList(cfg["owned"]) {
		if active[route] {
			continue
		}
		policy := previous[route]
		if policy == "" {
			policy = "system"
		}
		if confirmed[route] != policy {
			return E(publicStale, 409)
		}
	}
	return nil
}

// Caller holds the profile, jobs and operation locks. Do not call refreshPublic
// here: it acquires these locks itself and declines to repair withdrawn routes.
func (s *Service) recoveryRouteRepair(snap M) error {
	record, state := s.recoveryRouteRecord(snap)
	if state != "missing" {
		return E(publicStale, 409)
	}
	if err := recoveryRouteProof(gm(record, "route_before"), publicLive(snap), net.DefaultResolver.LookupNetIP); err != nil {
		return err
	}
	fresh, err := s.ts.snapshot(true)
	if err != nil || !s.catalogOnline(fresh) || s.fleetControlBusy() || lanPeerRealm(fresh) != lanPeerRealm(snap) ||
		policyRevision(gm(fresh, "prefs")) != gs(record, "prefs_revision") {
		return E(publicStale, 409)
	}
	// Recovery must not alter firewall policy to make an advertisement fit.
	change, err := s.prepareListPolicies(record)
	if err != nil {
		return err
	}
	if change != nil {
		if len(change.after) == 0 || !slices.Equal(change.before, change.after) {
			return E(listFirewall, 409)
		}
		record["policy_digest"] = policyRevision(M{"rules": change.after})
	}
	// Reuse the normal final profile, prefs, receipt, overlap and size checks,
	// journal, single set call, read-back and rollback on a verified failure.
	_, err = s.applyPublicMode(record, true)
	return err
}

func recoveryPolicyReady(change *listChange, expected string) bool {
	if change == nil {
		return expected == ""
	}
	if expected == "" || len(change.after) == 0 || !slices.Equal(change.before, change.after) ||
		gs(change.old, "rules") != expected || policyRevision(M{"rules": change.after}) != expected {
		return false
	}
	current, err := change.n.output(true, "iptables", "-t", "mangle", "-S")
	if err != nil {
		return false
	}
	// Equal bodies alone do not prove that PREROUTING still uses the chain.
	script, _, err := listRestore(change.n.tun, current, change.after, true)
	return err == nil && script == ""
}
