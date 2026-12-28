package main

import (
	"net/netip"
	"slices"
	"strings"
)

const ipv6Unavailable = "Для публикации IPv6 нужны внешний адрес и маршрут IPv6 на роутере. Проверьте подключение и общий выход."
const ipv6Policy = "Для IPv6 выберите «Как настроено в роутере» и укажите публичную сеть /32–/128."

var routeV6Range = netip.MustParsePrefix("2000::/3")
var routeV6Reserved = []netip.Prefix{
	netip.MustParsePrefix("2001::/23"), // IETF protocol assignments
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"), // 6to4
	netip.MustParsePrefix("3fff::/20"),
}

// Keep listPrefix IPv4-only. It gates IPv4 netfilter and the LAN feed.
// Both static IPv6 and DNS AAAA need an explicit, independent opt-in.
func publicV6Prefix(p netip.Prefix) bool {
	return p.IsValid() && p.Bits() >= 32 && p.Addr().Is6() && p == p.Masked() && routeV6Range.Contains(p.Addr()) && !slices.ContainsFunc(routeV6Reserved, p.Overlaps)
}

const aaaaPolicy = "Для AAAA добавьте домен и выберите «Как настроено в роутере»."

// Separate opt-in: existing static IPv6 lists never start following AAAA.
func aaaaNames(raw any) map[string]bool {
	names := map[string]bool{}
	for _, row := range nativeMaps(raw) {
		if !gb(row, "enabled") || !gb(row, "aaaa") || gs(row, "policy") != "system" {
			continue
		}
		for _, v := range strList(row["entries"]) {
			if !strings.Contains(v, "/") {
				names[v] = true
			}
		}
	}
	return names
}

func allowedListOrigin(p netip.Prefix, values map[string]bool, aaaa bool) bool {
	return listPrefix(p) || publicV6Prefix(p) && (values[p.String()] || aaaa && p.Bits() == 128)
}

func (n *networkRuntime) checkPublicV6(intersects func(netip.Prefix) bool) error {
	if gs(n.exitCurrent(), "target") != "system" {
		return E(ipv6Unavailable, 409)
	}
	addresses, e := n.output(true, "ip", "-6", "-o", "addr", "show")
	if e != nil {
		return E(ipv6Unavailable, 409)
	}
	available := map[string]bool{}
	for line := range strings.SplitSeq(addresses, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[2] != "inet6" {
			continue
		}
		addr, err := netip.ParsePrefix(f[3])
		if err != nil || !addr.Addr().Is6() || addr.Bits() == 0 {
			return E(publicRouteUnknown, 409)
		}
		if intersects(addr.Masked()) {
			return E(publicRouteConflict, 409)
		}
		dev, _, _ := strings.Cut(f[1], "@")
		if dev != n.tun && dev != "tailscale0" && !slices.Contains(f, "tentative") && !slices.Contains(f, "dadfailed") && !slices.Contains(f, "deprecated") && publicV6Prefix(netip.PrefixFrom(addr.Addr(), 128)) {
			available[dev] = true
		}
	}
	raw, e := n.output(true, "ip", "-6", "route", "show", "table", "all")
	if e != nil {
		return E(ipv6Unavailable, 409)
	}
	hasDefault := false
	for line := range strings.SplitSeq(raw, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if f[0] == "default" || f[0] == "::/0" {
			table := netArg(f, "table")
			if (table == "" || table == "main" || table == "254") && available[netArg(f, "dev")] && !slices.Contains(f, "linkdown") {
				hasDefault = true
			}
			continue
		}
		if len(f) > 1 && slices.Contains([]string{"local", "unicast", "throw", "blackhole", "prohibit", "unreachable", "anycast", "multicast"}, f[0]) {
			f = f[1:]
		}
		if f[0] == "default" {
			continue
		}
		p, err := netPrefix(f[0])
		if err != nil || !p.Addr().Is6() {
			return E(publicRouteUnknown, 409)
		}
		if p.Bits() > 0 && intersects(p.Masked()) {
			return E(publicRouteConflict, 409)
		}
	}
	if !hasDefault {
		return E(ipv6Unavailable, 409)
	}
	return nil
}

// These public prefixes are reported by the controller. LAN forwarding
// is configured separately under device access.
func primaryIPv6(snap M) []M {
	var rows []M
	for _, peer := range nativeMaps(snap["peers"]) {
		if !gb(peer, "Online") || gb(peer, "Expired") {
			continue
		}
		for _, s := range strList(peer["PrimaryRoutes"]) {
			if p, err := netip.ParsePrefix(s); err == nil && publicV6Prefix(p) {
				rows = append(rows, M{"name": gs(peer, "HostName"), "route": s})
			}
		}
	}
	return rows
}
