package main

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

// Derive candidates and destinations solely from the current status. An IP
// or a port from the browser is never used for a request.
func fleetCandidates(snap M, acl fleetAccess) ([]M, []M) {
	rows, _ := lanServicePeerRows(snap)
	byID := map[string]M{}
	used := map[string]int{listIP(gm(snap, "self")).String(): 1}
	for _, p := range nativeMaps(snap["peers"]) {
		byID[idOf(p)] = p
		used[listIP(p).String()]++
	}
	choices, peers := []M{}, []M{}
	for _, row := range rows {
		id := gs(row, "id")
		p := byID[id]
		if used[gs(row, "ip")] != 1 || !lanServiceTunnelIP(listIP(p)) {
			continue
		}
		name := strings.ToLower(gs(p, "HostName"))
		named := strings.Contains(name, "keenetic") || strings.Contains(name, "netcraze") || strings.Contains(name, "router")
		routes := len(strList(p["PrimaryRoutes"])) > 0 || len(strList(p["AllowedIPs"])) > len(strList(p["TailscaleIPs"]))
		if acl.role(id) == "none" && !(strings.EqualFold(gs(p, "OS"), "linux") && (named || routes)) {
			continue
		}
		choices = append(choices, row)
		status := "offline"
		if gb(row, "online") {
			status = "unavailable"
		}
		peers = append(peers, M{"id": id, "name": row["name"], "ip": row["ip"], "port": fleetPort, "online": row["online"], "status": status, "role": "none", "version": ""})
	}
	// Prefer explicitly linked routers, then online nodes.
	rank := func(p M) int {
		r := 0
		if acl.role(gs(p, "id")) == "none" {
			r += 2
		}
		if !gb(p, "online") {
			r++
		}
		return r
	}
	slices.SortStableFunc(peers, func(a, b M) int { return rank(a) - rank(b) })
	return peers[:min(len(peers), fleetLimit)], choices
}

func fleetRequestFor(snap M, id, op, target string) fleetRequest {
	return fleetRequest{Protocol: fleetProtocol, Source: idOf(gm(snap, "self")), Target: id, Op: op, Nonce: randHex(16), Wake: target}
}
func (s *Service) fleetRead(ctx context.Context, snap, row M, local fleetReport, detail bool) {
	if !gb(row, "online") || ctx.Err() != nil {
		return
	}
	op := "summary"
	budget := 3 * time.Second
	if detail {
		op = "detail"
		budget = 14 * time.Second
	}
	id := gs(row, "id")
	child, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	v, e := fleetHTTP(child, snap, s.tun, catalogPeer(snap, id), fleetPort, fleetRequestFor(snap, id, op, ""))
	if e != nil {
		return
	}
	row["status"], row["role"], row["version"] = v.Status, v.Role, v.Version
	if v.Extras != nil {
		row["extras"] = *v.Extras
	}
	if v.Report != nil {
		row["updates"] = fleetCanUpdate(v.Role)
		row["official"] = fleetCanUpdate(v.Role) && !v.Modified
		row["report"] = v.Report
		row["compare"] = fleetCompare(local, *v.Report)
	}
}

func (s *Service) fleetView(parent context.Context, p M) (M, error) {
	if !s.profileGate.TryRLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.profileGate.RUnlock()
	detail := p != nil
	snap, e := s.ts.snapshot(detail)
	if e != nil {
		return nil, e
	}
	acl, e := s.fleetAccess(snap)
	if e != nil {
		return nil, e
	}
	if !detail {
		key := policyRevision(M{"realm": acl.Realm, "acl": acl.revision(), "ip": listIP(gm(snap, "self")).String()})
		return s.fleet.summary.read(parent, key, func() (M, error) {
			// One caller closing a tab must not cancel the shared poll.
			ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 17*time.Second)
			defer cancel()
			return s.buildFleetView(ctx, nil, snap, acl)
		})
	}
	return s.buildFleetView(parent, p, snap, acl)
}

func (s *Service) buildFleetView(parent context.Context, p, snap M, acl fleetAccess) (M, error) {
	detail := p != nil
	source := gs(p, "source")
	if detail && (len(p) != 2 || gs(p, "realm") != acl.Realm || !lanPeerID.MatchString(source)) {
		return nil, E(fleetStale, 409)
	}
	me := gm(snap, "self")
	id := idOf(me)
	local, e := s.fleetReport(snap, detail && source == id)
	if e != nil {
		return nil, e
	}
	self := M{"id": id, "name": routerClientLabel(gs(me, "HostName")), "ip": listIP(me).String(), "port": fleetPortOf(s), "online": gb(snap, "online"), "version": Version, "role": "wake", "status": "ready", "report": local}
	ready := s.catalogOnline(snap) && lanServiceReady(snap)
	self["updates"] = ready
	self["extras"] = fleetLocalExtras
	self["official"] = currentAWG(s) == ""
	peers, choices := fleetCandidates(snap, acl)
	out := M{"realm": acl.Realm, "revision": acl.revision(), "ready": ready, "self": self, "peers": peers, "choices": choices, "access": acl.Grants, "truncated": len(choices) > len(peers)}
	if detail {
		out = nil
		if source == id {
			out = self
		} else if ready {
			for _, row := range peers {
				if gs(row, "id") == source {
					s.fleetRead(parent, snap, row, local, true)
					out = row
					break
				}
			}
		}
		if out == nil {
			return nil, E(fleetStale, 409)
		}
	} else if ready && len(peers) > 0 {
		ctx, cancel := context.WithTimeout(parent, 12*time.Second)
		defer cancel()
		var wg sync.WaitGroup
		workers := min(4, len(peers))
		for i := range workers {
			wg.Go(func() {
				for j := i; j < len(peers) && ctx.Err() == nil; j += workers {
					s.fleetRead(ctx, snap, peers[j], local, false)
				}
			})
		}
		wg.Wait()
	}
	// Never present a late response as belonging to a different profile.
	after, e := s.ts.snapshot(true)
	if e != nil || parent.Err() != nil || lanPeerRealm(after) != acl.Realm || listIP(gm(after, "self")) != listIP(me) || ready && (!s.catalogOnline(after) || !lanServiceReady(after)) {
		return nil, E(fleetStale, 409)
	}
	if current, err := s.fleetAccess(after); err != nil || current.revision() != acl.revision() {
		return nil, E(fleetStale, 409)
	}
	for _, row := range peers {
		if gs(row, "status") == "ready" && catalogPeer(after, gs(row, "id")).String() != gs(row, "ip") {
			return nil, E(fleetStale, 409)
		}
	}
	return out, nil
}

func (s *Service) fleetWakePeer(snap, p M) (netip.Addr, string, error) {
	id := gs(p, "source")
	addr := catalogPeer(snap, id)
	if len(p) != 3 || !serviceScopeRE.MatchString(gs(p, "target")) || !s.catalogOnline(snap) || !lanServiceReady(snap) || gs(p, "realm") != lanPeerRealm(snap) || !addr.IsValid() {
		return netip.Addr{}, "", E(fleetStale, 409)
	}
	return addr, policyRevision(M{"ip": addr.String(), "params": p}), nil
}
func (s *Service) planFleetWake(p, snap, record, preview M) error {
	addr, check, e := s.fleetWakePeer(snap, p)
	if e != nil {
		return e
	}
	id := gs(p, "source")
	ctx, cancel := context.WithTimeout(context.Background(), 14*time.Second)
	defer cancel()
	v, e := fleetHTTP(ctx, snap, s.tun, addr, fleetPort, fleetRequestFor(snap, id, "detail", ""))
	if e != nil {
		return e
	}
	if fleetCanWake(v.Role) && v.Report != nil {
		for _, c := range v.Report.Clients {
			if c.Wake == gs(p, "target") && !c.Online {
				_, labels := lanServicePeerRows(snap)
				record["fleet_check"] = check
				preview["message"] = fleetWakeNotice
				preview["changes"] = []M{{"name": labels[id], "before": strings.TrimSpace(c.Name + " " + c.MAC), "after": "Wake-on-LAN"}}
				return nil
			}
		}
	}
	return E(fleetDenied, 409)
}
func (s *Service) applyFleetWake(r M) (any, error) {
	snap, e := s.ts.snapshot(true)
	if e != nil {
		return nil, e
	}
	p := gm(r, "params")
	addr, check, e := s.fleetWakePeer(snap, p)
	if e != nil || check != gs(r, "fleet_check") || gs(r, "realm") != lanPeerRealm(snap) {
		return nil, E(fleetStale, 409)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 14*time.Second)
	defer cancel()
	v, e := fleetHTTP(ctx, snap, s.tun, addr, fleetPort, fleetRequestFor(snap, gs(p, "source"), "wake", gs(p, "target")))
	if e != nil {
		return nil, E(fleetWakeUnknown, 502)
	}
	if v.Status != "sent" {
		return nil, E(fleetDenied, 409)
	}
	return M{"ok": true, "message": fleetWakeSent}, nil
}
