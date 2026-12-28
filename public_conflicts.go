package main

import (
	"net/netip"
	"strings"
)

const (
	publicRouteConflict = "Маршрут пересекается с локальной или удалённой сетью. Проверьте адреса и подсети."
	publicRouteUnknown  = "Не удалось проверить маршруты роутера. Обновите список."
)

func (s *Service) validatePublicRoutes(snap M, prefixes []netip.Prefix) error {
	n := networkRuntime{Service: s, exec: run}
	return n.checkPublicDestinations(snap, prefixes)
}

func (n *networkRuntime) checkPublicDestinations(snap M, prefixes []netip.Prefix) error {
	if len(prefixes) == 0 {
		return nil
	}
	if !netTun.MatchString(n.tun) || snap["peers"] == nil {
		return E(publicRouteUnknown, 409)
	}
	ipv4, ipv6 := false, false
	for _, p := range prefixes {
		if publicV6Prefix(p) {
			ipv6 = true
			continue
		}
		ipv4 = true
		if !p.Addr().Is4() || p != p.Masked() || p.Bits() < 14 || !p.Addr().IsGlobalUnicast() || p.Addr().IsPrivate() {
			return E(publicRouteConflict, 409)
		}
	}
	intersects := routeOverlapCheck(prefixes)
	overlaps := func(p netip.Prefix) bool {
		return p.Bits() > 0 && intersects(p)
	}
	for _, peer := range nativeMaps(snap["peers"]) {
		for _, key := range []string{"PrimaryRoutes", "AllowedIPs"} {
			if peer[key] == nil {
				continue
			}
			items, ok := netStrings(peer[key])
			if !ok {
				return E(publicRouteUnknown, 409)
			}
			for _, raw := range items {
				p, err := netPrefix(raw)
				if err != nil {
					return E(publicRouteUnknown, 409)
				}
				if overlaps(p) {
					return E(publicRouteConflict, 409)
				}
			}
		}
	}
	if ipv6 {
		if err := n.checkPublicV6(intersects); err != nil {
			return err
		}
	}
	if !ipv4 {
		return nil
	}
	addresses, err := n.addresses()
	if err != nil || len(addresses) == 0 {
		return E(publicRouteUnknown, 409)
	}
	for _, addr := range addresses {
		if overlaps(addr.addr.Masked()) {
			return E(publicRouteConflict, 409)
		}
	}
	raw, err := n.output(true, "ip", "-4", "route", "show", "table", "all")
	if err != nil || strings.TrimSpace(raw) == "" {
		return E(publicRouteUnknown, 409)
	}
	for _, cidr := range n.exitNetworks(exitFamilies[0], raw) {
		p, err := netPrefix(cidr)
		if err != nil {
			return E(publicRouteUnknown, 409)
		}
		if overlaps(p) {
			return E(publicRouteConflict, 409)
		}
	}
	return nil
}
