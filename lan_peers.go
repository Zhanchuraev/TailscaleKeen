package main

import (
	"context"
	"errors"
	"maps"
	"net/netip"
	"regexp"
	"slices"
	"tailscalekeen/internal/peerfeed"
)

const lanInvalidPeers = "Проверьте выбор источников подсетей"
const lanChangedRealm = "Сменился сервер Tailscale. Выберите источники заново"

var lanPeerID = regexp.MustCompile("^[A-Za-z0-9_-]{1,128}$")

// Only operator edits invalidate an open editor. A phone roaming between
// networks can change the resolved routes while the user reviews a rule.
func lanRevision(c M) string {
	settings := maps.Clone(c)
	delete(settings, "peer_routes")
	delete(settings, "capacity_warning")
	return policyRevision(settings)
}

// Only peer IDs are editable. Resolved routes are derived from the local
// Tailscale client and never accepted from a browser or from CLI input.
func lanPeerGrants(raw any, devices []string) (M, error) {
	rows, ok := raw.(M)
	if !ok || len(rows) > len(devices) {
		return nil, E(lanInvalidPeers)
	}
	out := M{}
	for row, value := range rows {
		ids, ok := netStrings(value)
		if !ok || !slices.Contains(devices, row) || len(ids) > 64 {
			return nil, E(lanInvalidPeers)
		}
		for _, id := range ids {
			if !lanPeerID.MatchString(id) {
				return nil, E(lanInvalidPeers)
			}
		}
		if len(ids) > 0 {
			out[row] = netUnique(ids)
		}
	}
	return out, nil
}

func lanWithAdvertised(local []netip.Prefix, prefs M) []netip.Prefix {
	for _, route := range strList(prefs["AdvertiseRoutes"]) {
		if p, e := netPrefix(route); e == nil && p.Addr().Is4() && p.Bits() > 0 {
			local = append(local, p.Masked())
		}
	}
	return local
}

func lanPeerRealm(snap M) string {
	return policyRevision(M{"control": gs(gm(snap, "prefs"), "ControlURL"), "self": idOf(gm(snap, "self"))})
}

func lanBindPeers(c, snap, prior M, local []netip.Prefix, tun string) error {
	if lanHasAll(c) && idOf(gm(snap, "self")) == "" {
		return E("Не удалось определить текущую сеть Tailscale", 409)
	}
	realm := lanPeerRealm(snap)
	if lanDynamic(prior) && gs(prior, "peer_realm") != realm {
		return E(lanChangedRealm, 409)
	}
	known := map[string]bool{}
	for _, p := range nativeMaps(snap["peers"]) {
		known[idOf(p)] = true
	}
	for row, raw := range gm(c, "peer_grants") {
		for _, id := range strList(raw) {
			if !known[id] && !slices.Contains(strList(gm(prior, "peer_grants")[row]), id) {
				return E("Источник подсетей отсутствует в этой сети Tailscale", 409)
			}
		}
	}
	if err := lanBindPublicSources(c, prior, snap, known); err != nil {
		return err
	}
	c["peer_realm"] = realm
	c["peer_routes"] = lanResolvePeers(c, snap, local, tun)
	return nil
}

var lanReserved = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("224.0.0.0/3"),
}

// PrimaryRoutes identifies the actual owner. AllowedIPs may contain fallback
// peers, exit routes and the node's own address, none of which is a grant.
func lanResolvePeers(c, snap M, local []netip.Prefix, tun ...string) M {
	out := M{}
	for _, raw := range gm(c, "peer_grants") {
		for _, id := range strList(raw) {
			out[id] = []string{}
		}
	}
	sources := map[string]bool{}
	for _, raw := range gm(c, "public_sources") {
		for _, id := range strList(raw) {
			sources[id] = true
			out["@"+id] = []string{}
		}
	}
	all := lanHasAll(c)
	if all {
		out["*"] = []string{}
	}
	if gs(snap, "backend_state") != "Running" || !gb(snap, "online") || lanPeerRealm(snap) != gs(c, "peer_realm") || (all && idOf(gm(snap, "self")) == "") {
		return out
	}
	manual := strList(c["subnets"])
	excluded := append(slices.Clone(local), lanReserved...)
	owners := map[netip.Prefix]string{}
	for _, peer := range nativeMaps(snap["peers"]) {
		if !gb(peer, "Online") || gb(peer, "Expired") || idOf(peer) == idOf(gm(snap, "self")) {
			continue
		}
		id := idOf(peer)
		if !lanPeerID.MatchString(id) {
			continue
		}
		for _, raw := range strList(peer["PrimaryRoutes"]) {
			p, e := netPrefix(raw)
			if e != nil || !p.Addr().Is4() || p.Bits() <= 1 || p != p.Masked() {
				continue
			}
			if prev, ok := owners[p]; ok && prev != id {
				owners[p] = ""
			} else {
				owners[p] = id
			}
		}
	}
	unfiltered := map[string]bool{}
	for row, raw := range gm(c, "peer_grants") {
		if _, chosen := gm(c, "public_sources")[row]; !chosen {
			for _, id := range strList(raw) {
				unfiltered[id] = true
			}
		}
	}
	if all {
		for row, mode := range gm(c, "device_modes") {
			if _, chosen := gm(c, "public_sources")[row]; mode == "all" && !chosen {
				unfiltered["*"] = true
			}
		}
	}
	// A fixed grant cannot be broadened by a subscription. Public sources
	// must additionally be unambiguous in both directions of containment.
	manualConflict := lanManualConflict(manual)
	var budget lanPeerBudget
	var allRoutes []string
	for id, candidates := range lanOwnedRoutes(owners, excluded) {
		_, explicit := out[id]
		if !all && !explicit && !sources[id] {
			continue
		}
		selected, external := []string{}, []string{}
		for _, candidate := range candidates {
			p := candidate.prefix
			public := sources[id] && publicPrefix(p)
			if (!all && !explicit && !public) || (public && candidate.foreignParent) || manualConflict(p) {
				continue
			}
			raw := p.String()
			if !unfiltered["*"] && !unfiltered[id] && !public && !lanPrivateRoute(raw) {
				continue
			}
			if public {
				if !budget.charge(raw) {
					return M{"!overflow": true}
				}
				external = append(external, raw)
			}
			if explicit {
				if !budget.charge(raw) {
					return M{"!overflow": true}
				}
				selected = append(selected, raw)
			}
			if all {
				if !budget.charge(raw) {
					return M{"!overflow": true}
				}
				allRoutes = append(allRoutes, raw)
			}
		}
		if sources[id] {
			out["@"+id] = external
		}
		if explicit {
			out[id] = selected
		}
	}
	if all {
		out["*"] = netPrefixSort(allRoutes)
	}
	if len(tun) == 1 {
		lanListRoutes(c, out, owners, excluded, manual, func(ctx context.Context, id string) ([]peerfeed.List, error) {
			return remoteLists(ctx, tun[0], snap, id)
		})
	}
	return out
}

func lanBaseDestinations(c M, row string) []string {
	if lanDeviceMode(c, row) == "all" {
		return strList(gm(c, "peer_routes")["*"])
	}
	var routes []string
	for _, id := range strList(gm(c, "peer_grants")[row]) {
		routes = append(routes, strList(gm(c, "peer_routes")[id])...)
	}
	return netPrefixSort(routes)
}

func lanManagedSubnets(c M) []string {
	nets := slices.Clone(strList(c["subnets"]))
	nets = append(nets, segmentDestinations(c)...)
	for row := range gm(c, "peer_grants") {
		nets = append(nets, lanOrdinaryDestinations(c, row)...)
	}
	return netPrefixSort(nets)
}

func lanActiveSubnets(c M) []string {
	nets := lanManagedSubnets(c)
	if len(gm(c, "public_sources")) == 0 {
		return netPrefixSort(append(nets, strList(gm(c, "peer_routes")["*"])...))
	}
	for _, row := range strList(c["devices"]) {
		nets = append(nets, lanPeerDestinations(c, row)...)
	}
	return netPrefixSort(nets)
}

func lanPeerLabels(c M, row string, snap M) []string {
	names := []string{}
	for _, id := range strList(gm(c, "peer_grants")[row]) {
		label := "#" + id
		for _, peer := range nativeMaps(snap["peers"]) {
			if idOf(peer) == id && gs(peer, "HostName") != "" && gs(c, "peer_realm") == lanPeerRealm(snap) {
				label = lanLabel(gs(peer, "HostName")) + " (" + label + ")"
				break
			}
		}
		names = append(names, label)
	}
	return names
}

// Refresh only the derived part. A sleeping LAN client need not answer ARP
// for a remote route withdrawal to take effect. The saved MAC remains enforced.
func (n *networkRuntime) refreshLANPeers(old M, blockTimed bool) (M, error) {
	snap, err := n.ts.snapshot(true)
	var local []netip.Prefix
	var addresses []lanAddress
	if err == nil {
		addresses, err = n.addresses()
		for _, row := range addresses {
			local = append(local, row.addr.Masked())
		}
		local = lanWithAdvertised(local, gm(snap, "prefs"))
		if gs(snap, "backend_state") == "Running" && gb(snap, "online") && lanPeerRealm(snap) != gs(old, "peer_realm") {
			err = E(lanChangedRealm, 409)
		}
	}
	if err != nil {
		snap = nil
	}
	var routes M
	if lanSegmentAuto(old) {
		routes = M{}
		if err == nil {
			scan := n.segmentScan(old, snap, addresses)
			if scan.Block != "" {
				err = segmentScanError(scan.Block)
			} else {
				routes = scan.Grants
			}
		}
	} else {
		routes = lanResolvePeers(old, snap, local, n.tun)
	}
	if err == nil {
		n.Service.markStandby(old, routes)
	}
	c, capacityErr := lanRefreshedPolicy(old, routes)
	err = errors.Join(err, capacityErr)
	if c == nil {
		return nil, err
	}
	if netEqual(c["peer_routes"], old["peer_routes"]) && gb(c, "capacity_warning") == gb(old, "capacity_warning") {
		return old, err
	}
	// Reuse the exact journal and rollback path used by the editor. Changes
	// to route ownership must never toggle accept-routes or replace hooks.
	render := c
	if blockTimed {
		render = lanWithoutTimedPermits(c)
	}
	if e := n.syncLAN(render, old, true); e != nil {
		return nil, e
	}
	journal := n.path("lan-access-pending.json")
	if e := writeJSON(journal, M{"prior": old, "wanted": c, "accepted": true, "new_accept": true, "had_hook": true}); e != nil {
		return nil, e
	}
	if e := n.syncLAN(render, old, false); e != nil {
		return nil, errors.Join(e, n.pendingLAN())
	}
	if e := writeJSON(n.path("lan-access.json"), c); e != nil {
		return nil, errors.Join(e, n.pendingLAN())
	}
	if e := netUnlink(journal); e != nil {
		return nil, e
	}
	return c, err
}
