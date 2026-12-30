package main

import (
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const segmentAdapter = "/opt/etc/init.d/S99tsk-home-routes"
const segmentAdapterWarning = "Установлен S99tsk-home-routes. Скрипт и автоприём сегментов нельзя включать одновременно."

func lanSegmentAuto(c M) bool {
	return gs(c, "mode") == "all" && len(strList(c["segment_sources"])) > 0
}

// Resolved prefixes belong to the live policy, never to the editable list.
func segmentDestinations(c M) []string {
	if !lanSegmentAuto(c) {
		return nil
	}
	var nets []string
	for _, id := range strList(c["segment_sources"]) {
		for _, dst := range strList(gm(c, "peer_routes")[id]) {
			if lanPrivateRoute(dst) {
				nets = append(nets, dst)
			}
		}
	}
	return netPrefixSort(nets)
}

func segmentSourceLabels(c, snap M) []string {
	peers := map[string]string{}
	if gs(c, "peer_realm") == lanPeerRealm(snap) {
		for _, p := range nativeMaps(snap["peers"]) {
			peers[idOf(p)] = lanLabel(gs(p, "HostName"))
		}
	}
	labels := []string{}
	for _, id := range strList(c["segment_sources"]) {
		labels = append(labels, strings.TrimSpace(peers[id]+" #"+id))
	}
	return labels
}

type segmentRouteCheck struct {
	ID     string `json:"id"`
	Prefix string `json:"prefix"`
	Reason string `json:"reason"`
}
type segmentChecks struct {
	Block        string              `json:"block"`
	Rows         []segmentRouteCheck `json:"rows"`
	Grants       M                   `json:"-"`
	Transition   string              `json:"transition,omitempty"`
	Active       []string            `json:"active,omitempty"`
	PreviewBlock string              `json:"previewBlock,omitempty"`
}

func segmentScanError(reason string) error {
	switch reason {
	case "adapter":
		return E(segmentAdapterWarning, 409)
	case "profile":
		return E(lanChangedRealm, 409)
	case "source":
		return E(lanInvalidPeers, 409)
	case "bridge":
		return E("Адрес сегмента LAN изменился. Проверьте сегменты и сохраните настройки заново.", 409)
	case "capacity":
		return E(lanCapacityMessage, 409)
	}
	return E("Не удалось проверить маршруты и правила автоприёма сегментов.", 409)
}

func (n *networkRuntime) bindSegmentSources(c, snap, prior M, addresses []lanAddress) error {
	self := idOf(gm(snap, "self"))
	if self == "" || gs(gm(snap, "prefs"), "ControlURL") == "" || lanDynamic(prior) && gs(prior, "peer_realm") != lanPeerRealm(snap) {
		return segmentScanError("profile")
	}
	known := map[string]bool{}
	for _, p := range nativeMaps(snap["peers"]) {
		known[idOf(p)] = true
	}
	for _, id := range strList(c["segment_sources"]) {
		if id == self || !known[id] && !slices.Contains(strList(prior["segment_sources"]), id) {
			return segmentScanError("source")
		}
	}
	c["peer_realm"] = lanPeerRealm(snap)
	scan := n.segmentScan(c, snap, addresses)
	if scan.Block != "" {
		return segmentScanError(scan.Block)
	}
	c["peer_routes"] = scan.Grants
	return nil
}

// The separate Entware adapter owns different priorities. Do not edit its
// service, remove its routes, or race it even if it is temporarily stopped.
func (n *networkRuntime) segmentScan(c, snap M, addresses []lanAddress) segmentChecks {
	if segmentAdapterPresent(n.hookRoot) {
		return segmentChecks{Block: "adapter"}
	}
	if lanSegmentAuto(c) && gs(c, "peer_realm") != lanPeerRealm(snap) {
		return segmentChecks{Block: "profile"}
	}
	if len(addresses) == 0 || !netTun.MatchString(n.tun) {
		return segmentChecks{Block: "unknown"}
	}
	// Never reuse a previous DHCP segment after an interface renumber.
	for bridge, saved := range gm(c, "lan_sources_by_bridge") {
		var current []string
		for _, a := range addresses {
			if a.dev == bridge {
				current = append(current, a.addr.Masked().String())
			}
		}
		if !slices.Equal(netPrefixSort(current), netPrefixSort(strList(saved))) {
			return segmentChecks{Block: "bridge"}
		}
	}
	return n.segmentRead(c, snap, addresses, false)
}

func (n *networkRuntime) segmentRead(c, snap M, addresses []lanAddress, preview bool) segmentChecks {
	var raw [4]string
	for i, args := range [][]string{{"ip", "-4", "route", "show", "table", "all"}, {"ip", "-4", "rule", "show"}, {"iptables", "-t", "mangle", "-S"}, {"iptables", "-t", "nat", "-S"}} {
		text, err := n.output(true, args...)
		if err != nil || len(text) > 4<<20 || strings.TrimSpace(text) == "" {
			return segmentChecks{Block: "unknown"}
		}
		raw[i] = text
	}
	if preview {
		return segmentTransitionPreview(c, snap, addresses, n.tun, raw)
	}
	return evaluateSegmentRoutes(c, snap, addresses, n.tun, raw)
}

func segmentAdapterPresent(root string) bool {
	_, err := os.Lstat(filepath.Join(root, segmentAdapter))
	return !os.IsNotExist(err)
}

// Report exact, paired selectors only. Do not execute third-party scripts,
// trust a pidfile under /tmp, or confuse an installation with a process.
func segmentAdapterRoutes(rules, tables, tun string) []string {
	active, _ := segmentLegacySelectors(rules, tables, tun)
	return active
}

func segmentLegacySelectors(rules, tables, tun string) ([]string, map[string]bool) {
	live := map[string]bool{}
	for line := range strings.SplitSeq(tables, "\n") {
		f := strings.Fields(line)
		if nativeWord(f, "table") != "52" || slices.Contains(f, "linkdown") {
			continue
		}
		for _, row := range keenRoutes(line) {
			if row.kind == "unicast" && row.device == tun && row.gateway == "" {
				live[row.prefix.String()] = true
			}
		}
	}
	pairs := map[string]uint8{}
	lines := map[string][]string{}
	for line := range strings.SplitSeq(rules, "\n") {
		f := strings.Fields(line)
		if len(f) < 8 || f[1] != "from" || f[3] != "to" || f[5] != "iif" || f[6] != "br0" {
			continue
		}
		p, ok := nativePrefix(f[4])
		if !ok || !lanPrivateRoute(p.String()) || !lanPrivateRoute(f[2]) || !live[p.String()] {
			continue
		}
		key := f[2] + " " + p.String()
		if f[0] == "64:" && slices.Equal(f[7:], []string{"lookup", "52", "suppress_prefixlength", strconv.Itoa(p.Bits() - 1)}) {
			lines[key] = append(lines[key], line)
			pairs[key] |= 1
		}
		if f[0] == "65:" && slices.Equal(f[7:], []string{"unreachable"}) {
			lines[key] = append(lines[key], line)
			pairs[key] |= 2
		}
	}
	out := []string{}
	owned := map[string]bool{}
	for key, mask := range pairs {
		if mask == 3 && len(lines[key]) == 2 {
			for _, line := range lines[key] {
				owned[line] = true
			}
			out = append(out, strings.Fields(key)[1])
		}
	}
	return netPrefixSort(out), owned
}

func (s *Service) segmentReport() (any, error) {
	n := networkRuntime{Service: s, exec: run, hookRoot: "/"}
	adapter := segmentAdapterPresent(n.hookRoot)
	parked := !adapter && segmentParked(n.hookRoot)
	// Keep the rollback instructions available even while control is
	// unreachable. Never suggest applying a subscription on a failed scan.
	unavailable := func(err error) (any, error) {
		if parked {
			return segmentChecks{Block: "unknown", Transition: "parked"}, nil
		}
		if adapter {
			return segmentChecks{Block: "adapter", PreviewBlock: "unknown", Transition: "manual"}, nil
		}
		return nil, err
	}
	snap, err := s.ts.snapshot(false)
	if err != nil {
		return unavailable(err)
	}
	addresses, err := n.addresses()
	if err != nil {
		return unavailable(err)
	}
	current := s.lanCurrent()
	if adapter {
		view := n.segmentRead(current, snap, addresses, true)
		if view.Block != "adapter" {
			view = segmentChecks{Block: "adapter", PreviewBlock: "unknown"}
		}
		if !segmentCanPark(n.hookRoot) {
			view.Transition = "manual"
		}
		return view, nil
	}
	view := n.segmentScan(current, snap, addresses)
	if parked && view.Block != "adapter" {
		view.Transition = "parked"
	}
	return view, nil
}

type segmentConflicts struct {
	routes                           map[netip.Prefix]bool
	local, zt, manual, policy, other []netip.Prefix
	proxy                            []func(netip.Prefix) bool
	segments                         map[string][]netip.Prefix
}

func (v *segmentConflicts) readKernel(tun string, raw [4]string) {
	v.routes = map[netip.Prefix]bool{}
	for line := range strings.SplitSeq(raw[0], "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		rows := keenRoutes(line)
		if len(rows) != 1 {
			continue
		}
		r := rows[0]
		p := r.prefix
		if !p.Addr().Is4() || p.Bits() == 0 {
			continue
		}
		switch {
		case lanZT.MatchString(r.device):
			v.zt = append(v.zt, p)
		case nativeWord(f, "table") == "52" && r.kind == "unicast" && r.device == tun && r.gateway == "" && !slices.Contains(f, "linkdown") && !v.routes[p]:
			v.routes[p] = true
		case lanBridgeRE.MatchString(r.device) || r.kind == "local" || r.kind == "broadcast":
			v.local = append(v.local, p)
		default:
			v.other = append(v.other, p)
		}
	}
	for line := range strings.SplitSeq(raw[1], "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		prio, err := strconv.Atoi(strings.TrimSuffix(f[0], ":"))
		// 67 and 69 are verified separately by ruleChanges, including prior
		// selectors. General client rules at 70 and above cannot preempt ours.
		if err != nil || prio <= 0 || prio >= 67 {
			continue
		}
		bridge := nativeWord(f, "iif")
		if bridge != "" && len(v.segments) > 0 && v.segments[bridge] == nil {
			continue
		}
		if p, ok := nativePrefix(nativeWord(f, "to")); ok && p.Addr().Is4() && p.Bits() > 0 {
			v.policy = append(v.policy, p)
			continue
		}
		// An earlier catch-all lookup for a LAN source can silently select
		// a WAN default before the scoped rule. Do not flag unrelated
		// source addresses or dedicated marked traffic (e.g. Tailscale).
		if nativeWord(f, "fwmark") != "" || nativeWord(f, "lookup") == "local" {
			continue
		}
		source := nativeWord(f, "from")
		src, known := nativePrefix(source)
		for segment, addresses := range v.segments {
			if bridge != "" && segment != bridge {
				continue
			}
			if source == "all" || !known || slices.Contains(f, "not") || slices.ContainsFunc(addresses, src.Overlaps) {
				v.policy = append(v.policy, netip.MustParsePrefix("0.0.0.0/0"))
				break
			}
		}
	}
	for _, dump := range raw[2:] {
		v.proxy = append(v.proxy, segmentProxyChecks(dump)...)
	}
}

// Inspect ingress chains only. A matching destination RETURN must precede
// forwarding to a proxy. More restrictive matches do not exempt a subnet.
func segmentProxyChecks(raw string) []func(netip.Prefix) bool {
	chains := map[string][][]string{}
	for line := range strings.SplitSeq(raw, "\n") {
		f := strings.Fields(line)
		if len(f) >= 3 && f[0] == "-A" {
			chains[f[1]] = append(chains[f[1]], f)
		}
	}
	var checks []func(netip.Prefix) bool
	seen := map[string]bool{}
	queue := []string{"PREROUTING"}
	for len(queue) > 0 {
		parent := queue[0]
		queue = queue[1:]
		if seen[parent] {
			continue
		}
		seen[parent] = true
		for _, f := range chains[parent] {
			dst := netArg(f, "-j")
			if dst == "" {
				dst = netArg(f, "-g")
			}
			label := strings.ToLower(dst)
			if dst == "" {
				continue
			}
			if !strings.Contains(label, "xkeen") && !strings.Contains(label, "xray") {
				if chains[dst] != nil && !seen[dst] {
					queue = append(queue, dst)
				}
				continue
			}
			var bypass []netip.Prefix
			for _, r := range chains[dst] {
				target := netArg(r, "-j")
				if target == "CONNMARK" && slices.Contains(r, "--restore-mark") {
					continue
				}
				if target != "RETURN" {
					break
				}
				if len(r) < 6 || r[2] != "-d" {
					continue
				}
				tail := r[4:]
				if len(tail) == 6 && tail[0] == "-m" && tail[1] == "comment" && tail[2] == "--comment" {
					tail = tail[4:]
				}
				if !slices.Equal(tail, []string{"-j", "RETURN"}) {
					continue
				}
				if p, ok := nativePrefix(r[3]); ok && p.Addr().Is4() {
					bypass = append(bypass, p)
				}
			}
			checks = append(checks, func(p netip.Prefix) bool {
				return slices.ContainsFunc(bypass, func(q netip.Prefix) bool { return q.Bits() <= p.Bits() && q.Contains(p.Addr()) })
			})
		}
	}
	return checks
}

func evaluateSegmentRoutes(c, snap M, addresses []lanAddress, tun string, raw [4]string) segmentChecks {
	v := segmentConflicts{segments: map[string][]netip.Prefix{}}
	for _, a := range addresses {
		if slices.Contains(lanBridges(c), a.dev) {
			v.segments[a.dev] = append(v.segments[a.dev], a.addr.Masked())
		}
	}
	v.readKernel(tun, raw)
	for _, a := range addresses {
		if lanZT.MatchString(a.dev) {
			v.zt = append(v.zt, a.addr.Masked())
		} else {
			v.local = append(v.local, a.addr.Masked())
		}
	}
	v.local = lanWithAdvertised(v.local, gm(snap, "prefs"))
	for _, p := range strList(c["subnets"]) {
		if q, ok := nativePrefix(p); ok {
			v.manual = append(v.manual, q)
		}
	}
	zt, local, manual, policy, other := routeOverlapCheck(v.zt), routeOverlapCheck(v.local), routeOverlapCheck(v.manual), routeOverlapCheck(v.policy), routeOverlapCheck(v.other)
	var exclusions []netip.Prefix
	for _, rawNet := range strList(c["segment_exclusions"]) {
		if !lanPrivateRoute(rawNet) {
			return segmentChecks{Block: "unknown"}
		}
		exclusions = append(exclusions, netip.MustParsePrefix(rawNet))
	}
	excluded := routeOverlapCheck(exclusions)
	trusted := routeSet(strList(c["segment_sources"]))
	out := segmentChecks{Rows: []segmentRouteCheck{}, Grants: M{}}
	owners := map[netip.Prefix]string{}
	self := idOf(gm(snap, "self"))
	seen := map[netip.Prefix]bool{}
	for p := range v.routes {
		seen[p] = true
	}
	peers := nativeMaps(snap["peers"])
	for _, peer := range peers {
		id := idOf(peer)
		if !lanPeerID.MatchString(id) || id == self || !gb(peer, "Online") || gb(peer, "Expired") {
			continue
		}
		for _, raw := range strList(peer["PrimaryRoutes"]) {
			p, ok := nativePrefix(raw)
			if !ok || !p.Addr().Is4() || p.Bits() <= 1 {
				continue
			}
			if previous, exists := owners[p]; exists && previous != id {
				owners[p] = ""
			} else {
				owners[p] = id
			}
			seen[p] = true
		}
	}
	// Disallow nested paths. The selected owner of an enclosing subnet does
	// not imply permission to reach a more specific route through another peer.
	prefixes := make([]netip.Prefix, 0, len(seen))
	for p := range seen {
		prefixes = append(prefixes, p)
	}
	slices.SortFunc(prefixes, netip.Prefix.Compare)
	nested := map[netip.Prefix]bool{}
	for i, p := range prefixes {
		for _, q := range prefixes[i+1:] {
			if !p.Contains(q.Addr()) {
				break
			}
			nested[p] = true
			nested[q] = true
		}
	}
	var budget lanPeerBudget
	for _, peer := range peers {
		id := idOf(peer)
		if !lanPeerID.MatchString(id) || id == self {
			continue
		}
		primary, allowed := routeSet(strList(peer["PrimaryRoutes"])), routeSet(strList(peer["AllowedIPs"]))
		rows := netPrefixSort(append(slices.Clone(strList(peer["PrimaryRoutes"])), strList(peer["AllowedIPs"])...))
		var accepted []string
		for _, text := range rows {
			if !lanPrivateRoute(text) {
				continue
			}
			if !budget.charge(text) {
				return segmentChecks{Block: "capacity"}
			}
			p := netip.MustParsePrefix(text)
			reason := ""
			switch {
			case gs(snap, "backend_state") != "Running" || !gb(snap, "online") || gb(gm(snap, "self"), "Expired"):
				reason = "offline"
			case gb(peer, "Expired"):
				reason = "expired"
			case !gb(peer, "Online"):
				reason = "peer-offline"
			case !primary[text]:
				reason = "standby"
			case !allowed[text]:
				reason = "not-allowed"
			case owners[p] != id:
				reason = "multiple"
			case excluded(p):
				reason = "excluded"
			case manual(p):
				reason = "manual"
			case zt(p):
				reason = "zerotier"
			case local(p):
				reason = "local"
			case policy(p):
				reason = "policy"
			case other(p):
				reason = "other"
			case nested[p]:
				reason = "nested"
			case !gb(gm(snap, "prefs"), "RouteAll"):
				reason = "accept"
			case !v.routes[p]:
				reason = "absent"
			case slices.ContainsFunc(v.proxy, func(check func(netip.Prefix) bool) bool { return !check(p) }):
				reason = "proxy"
			}
			out.Rows = append(out.Rows, segmentRouteCheck{id, text, reason})
			if reason == "" && trusted[id] {
				accepted = append(accepted, text)
			}
		}
		if len(accepted) > 0 {
			out.Grants[id] = accepted
		}
	}
	return out
}
