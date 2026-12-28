package main

import (
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"tailscalekeen/internal/via"
)

// Each row is [stable IPv6 source, exact peer subnet, ...]. Never extend
// existing IPv4 grants, wildcard subscriptions or exit routes to IPv6.
const lan6Invalid = "Проверьте IPv6 устройства и маршруты IPv6 или 4via6."
const lan6Busy = "Обнаружены сторонние цепочки или правила доступа IPv6."

var ts6Space = netip.MustParsePrefix("fd7a:115c:a1e0::/48")

func lan6Network(p netip.Prefix) bool {
	if !p.IsValid() || !p.Addr().Is6() || p != p.Masked() {
		return false
	}
	if v4, _, ok := via.Decode(p); ok {
		a := v4.Addr().As4()
		return v4.Addr().IsPrivate() && v4.Bits() >= map[byte]int{10: 8, 172: 12, 192: 16}[a[0]]
	}
	return publicV6Prefix(p) || p.Addr().IsPrivate() && !p.Addr().Is4In6() && p.Bits() >= 48 && !ts6Space.Overlaps(p)
}

func parseLAN6(c M, raw any) error {
	bad := E(lan6Invalid)
	rows, ok := raw.(M)
	if !ok || len(rows) > 16 {
		return bad
	}
	if len(rows) == 0 {
		return nil
	}
	if gs(c, "mode") != "selected" || c["bridges"] == nil || c["grants"] == nil {
		return bad
	}
	seen := map[netip.Addr]bool{}
	out := M{}
	for row, raw := range rows {
		v, ok := netStrings(raw)
		if !ok || len(v) < 2 || len(v) > 17 || !slices.Contains(strList(c["devices"]), row) || lanDeviceMode(c, row) == "deny" {
			return bad
		}
		ip, e := netip.ParseAddr(v[0])
		if e != nil || ip.Zone() != "" || !ip.Is6() || ip.Is4In6() || ts6Space.Contains(ip) || !(ip.IsPrivate() || publicV6Prefix(netip.PrefixFrom(ip, 128))) || seen[ip] {
			return bad
		}
		seen[ip] = true
		var nets []netip.Prefix
		var dest []string
		for _, s := range v[1:] {
			p, e := netip.ParsePrefix(s)
			if e != nil || !lan6Network(p) || p.Contains(ip) || slices.ContainsFunc(nets, p.Overlaps) {
				return bad
			}
			nets = append(nets, p)
			dest = append(dest, p.String())
		}
		slices.Sort(dest)
		out[row] = append([]string{ip.String()}, dest...)
	}
	c["ipv6_grants"] = out
	return nil
}

func (n *networkRuntime) validateLAN6(c, prior, snap M) error {
	rows := gm(c, "ipv6_grants")
	if len(rows) == 0 {
		return nil
	}
	routes := map[string]bool{}
	for _, p := range nativeMaps(snap["peers"]) {
		if gb(p, "Online") && !gb(p, "Expired") {
			for _, r := range strList(p["PrimaryRoutes"]) {
				routes[r] = true
			}
		}
	}
	local, e := n.output(true, "ip", "-6", "-o", "addr", "show")
	if e != nil {
		return e
	}
	var occupied []netip.Prefix
	for line := range strings.SplitSeq(local, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		p, err := netip.ParsePrefix(netArg(f, "inet6"))
		if err != nil {
			return E(lan6Invalid)
		}
		if len(f) > 1 && strings.TrimSuffix(f[1], ":") != n.tun {
			occupied = append(occupied, p.Masked())
		}
	}
	for _, s := range strList(gm(snap, "prefs")["AdvertiseRoutes"]) {
		if p, err := netip.ParsePrefix(s); err == nil && p.Bits() > 0 {
			occupied = append(occupied, p)
		}
	}
	for row, raw := range rows {
		values := strList(raw)
		old := strList(gm(prior, "ipv6_grants")[row])
		br := lanDevBridge(c, row)
		if !lanBridgeRE.MatchString(br) {
			return E(lan6Invalid)
		}
		if len(old) < 2 || lanDevBridge(prior, row) != br || old[0] != values[0] {
			old = nil
		}
		neigh, e := n.output(true, "ip", "-6", "neigh", "show", "dev", br)
		if e != nil {
			return e
		}
		seen := false
		for line := range strings.SplitSeq(neigh, "\n") {
			f := strings.Fields(line)
			if len(f) < 3 || f[0] != values[0] || slices.Contains(f, "FAILED") || slices.Contains(f, "INCOMPLETE") {
				continue
			}
			if !strings.EqualFold(netArg(f, "lladdr"), strings.Fields(row)[1]) {
				return E(lan6Invalid, 409)
			}
			seen = true
		}
		for _, dst := range values[1:] {
			p, _ := netip.ParsePrefix(dst)
			if slices.ContainsFunc(occupied, p.Overlaps) {
				return E("Маршрут пересекается с локальной сетью IPv6 · "+dst, 409)
			}
			if !slices.Contains(old, dst) && (!seen || !routes[dst]) {
				return E("Не подтверждены IPv6 и MAC устройства или маршрут Tailscale · "+dst, 409)
			}
		}
	}
	return nil
}

type lan6Plan struct {
	rules        map[string]bool
	filter, nat  []string
	destinations map[string]bool
}

func renderLAN6(c M, tun string) (lan6Plan, error) {
	plan := lan6Plan{rules: map[string]bool{}, destinations: map[string]bool{}}
	if c["ipv6_grants"] == nil {
		return plan, nil
	}
	checked := M{}
	for _, k := range []string{"mode", "devices", "bridges", "grants", "device_modes"} {
		checked[k] = c[k]
	}
	if parseLAN6(checked, c["ipv6_grants"]) != nil || !netTun.MatchString(tun) {
		return plan, E(lan6Invalid)
	}
	rows := gm(checked, "ipv6_grants")
	for _, row := range netSorted(rows) {
		f, br := strings.Fields(row), lanDevBridge(c, row)
		if len(f) != 2 || !lanMAC.MatchString(f[1]) || !lanBridgeRE.MatchString(br) || !slices.Contains(lanBridges(c), br) {
			return plan, E(lan6Invalid)
		}
		v := strList(rows[row])
		src := v[0]
		matches := lanTables[1].lanMatches(c, lanSource{address: f[0], mac: f[1]})
		for _, dst := range v[1:] {
			prefix, _ := netip.ParsePrefix(dst)
			plan.destinations[dst] = true
			target := dst
			if prefix.Bits() == 128 {
				target = prefix.Addr().String()
			}
			rule := "from " + src + " to " + target + " iif " + br + " lookup 52 suppress_prefixlength " + strconv.Itoa(prefix.Bits()-1)
			plan.rules[rule] = true
			scope := " -s " + src + " -d " + dst
			base := "-A TSKL6_FWD -i " + br + scope
			for _, match := range matches {
				m := strings.Replace(match, "-p icmp", "-p ipv6-icmp", 1)
				if m != "" {
					m = " " + m
				}
				plan.filter = append(plan.filter, base+" -o "+tun+" -m mac --mac-source "+f[1]+m+" -j ACCEPT")
			}
			plan.filter = append(plan.filter, base+" -j DROP", "-A TSKL6_FWD -i "+tun+" -o "+br+" -s "+dst+" -d "+src+" -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT")
			plan.nat = append(plan.nat, "-A TSKL6_NAT -o "+tun+scope+" -j MASQUERADE")
		}
	}
	// Other LAN addresses, including temporary SLAAC addresses, cannot inherit access.
	for _, dst := range netSorted(plan.destinations) {
		plan.filter = append(plan.filter, "-A TSKL6_FWD -i br+ -o "+tun+" -d "+dst+" -j DROP")
	}
	if len(plan.filter) > 4096 {
		return plan, E(lan6Invalid)
	}
	return plan, nil
}

func (n *networkRuntime) checkLAN6Routes(c, prior M) error {
	if c["ipv6_grants"] == nil {
		return nil
	}
	desired, e := renderLAN6(c, n.tun)
	if e != nil {
		return e
	}
	old, e := renderLAN6(prior, n.tun)
	if e != nil {
		return e
	}
	for key := range old.destinations {
		delete(desired.destinations, key)
	}
	if len(desired.destinations) == 0 {
		return nil
	}
	for i := 0; i < 5; i++ {
		out, e := n.output(true, "ip", "-6", "route", "show", "table", "52")
		if e != nil {
			return e
		}
		ready := map[string]bool{}
		for line := range strings.SplitSeq(out, "\n") {
			f := strings.Fields(line)
			if len(f) > 1 && netArg(f, "dev") == n.tun {
				if p, e := netPrefix(f[0]); e == nil {
					ready[p.String()] = true
				}
			}
		}
		if !slices.ContainsFunc(netSorted(desired.destinations), func(s string) bool { return !ready[s] }) {
			return nil
		}
		time.Sleep(300 * time.Millisecond)
	}
	return E("Не подтверждён маршрут IPv6 через Tailscale.", 409)
}
