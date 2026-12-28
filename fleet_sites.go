package main

import (
	"maps"
	"net/netip"
	"slices"
)

const (
	fleetSiteReady   = "Обе настройки и объявление этой площадки уже действуют."
	fleetSiteBlocked = "Проверьте локальный мост, пересечения сетей, доступность второго роутера и пересылку IPv4."
)

// A site request can add exactly one attached private prefix. Recreate it
// from the LAN on the target, both on preview and just before application.
func (s *Service) fleetSiteParams(snap, view, values M) (M, error) {
	if len(values) != 3 || gb(view, "routes_locked") {
		return nil, E(fleetNetInvalid)
	}
	a, b, id := gs(values, "local"), gs(values, "remote"), gs(values, "peer")
	if !fleetSiteNetworks(a, b) || id == idOf(gm(snap, "self")) || !lanPeerID.MatchString(id) {
		return nil, E(fleetNetRoutes)
	}
	found := false
	for _, peer := range peersOf(snap) {
		if idOf(peer) == id && gb(peer, "Online") && !gb(peer, "Expired") {
			found = true
			break
		}
	}
	if !found {
		return nil, E(fleetSiteBlocked, 409)
	}
	route, err := s.routingState(M{"mode": "site", "local": a, "remote": b}, snap)
	if err != nil {
		return nil, E(fleetSiteBlocked, 409)
	}
	return fleetSiteEdit(snap, view, route, id)
}

func fleetSiteNetworks(a, b string) bool {
	local, ok := siteNetwork(a)
	other, ok2 := siteNetwork(b)
	return ok && ok2 && fleetNetPrivate(a) && fleetNetPrivate(b) && !local.Overlaps(other)
}

func fleetSiteEdit(snap, view M, v routingView, id string) (M, error) {
	if v.Mode != "site" || !fleetSiteNetworks(v.Local, v.Remote) || v.Block != "" && v.Block != routeSame {
		return nil, E(fleetSiteBlocked, 409)
	}
	remote, _ := netip.ParsePrefix(v.Remote)
	for _, g := range v.Groups {
		p, err := netip.ParsePrefix(g.Prefix)
		if err != nil {
			return nil, E(fleetSiteBlocked, 409)
		}
		if p.Bits() == 0 || !p.Overlaps(remote) {
			continue
		}
		for _, source := range g.Sources {
			if source.Kind == "peer" && (source.ID != id || p != remote) {
				return nil, E(fleetSiteBlocked, 409)
			}
		}
	}
	if v.Block == routeSame {
		return nil, E(fleetSiteReady, 409)
	}
	out := M{}
	if !v.Already {
		current, _ := fleetNetRoutesOf(snap)
		settings, e := fleetNetEditedRoutes(snap, view, M{"routes": append(current, v.Local)})
		if e != nil {
			return nil, e
		}
		maps.Copy(out, settings)
	}
	if !v.Accept {
		out["accept_routes"] = true
	}
	if !v.NoSNAT {
		out["snat"] = false
	}
	return out, nil
}

// Only invoked with the stored inverse selected by ID from the authenticated
// change history. Fleet "settings" still rejects route lists from the wire.
func fleetSiteInverse(snap, view, values M) (M, error) {
	fields := maps.Clone(values)
	private := []string{}
	for _, p := range strList(fields["routes"]) {
		if fleetNetPrivate(p) {
			private = append(private, p)
		}
	}
	delete(fields, "routes")
	for k := range fields {
		if k != "accept_routes" && k != "snat" {
			return nil, E(fleetNetInvalid)
		}
	}
	flags, e := fleetNetEditedPrefs(snap, view, fields)
	if e != nil {
		return nil, e
	}
	routes, e := fleetNetEditedRoutes(snap, view, M{"routes": private})
	if e != nil || !slices.Equal(strList(routes["routes"]), strList(values["routes"])) {
		return nil, E(fleetStale, 409)
	}
	maps.Copy(flags, routes)
	return flags, nil
}
