package main

import (
	"context"
	"net"
	"net/netip"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"tailscalekeen/internal/lanlimits"
)

// A FIB lookup sends no test packet. In particular it cannot replay TPROXY,
// marks or changes to a connection made in PREROUTING. Keep its result
// separate from saved LAN permissions and the native policy table.
type trafficQuery struct {
	source, destination, protocol string
	port                          int
}

func parseTrafficQuery(data M) (trafficQuery, error) {
	var q trafficQuery
	q.source, _ = data["source"].(string)
	q.destination, _ = data["destination"].(string)
	q.protocol, _ = data["protocol"].(string)
	port, ok := nativeInteger(data["port"], 1, 65535)
	if len(data) != 4 || !ok || (q.protocol != "tcp" && q.protocol != "udp") {
		return q, E("invalid_request")
	}
	q.port = port
	if q.source != "router" {
		ip, err := netip.ParseAddr(q.source)
		if err != nil || !ip.Is4() || !ip.IsGlobalUnicast() {
			return q, E("invalid_source")
		}
	}
	if len(q.destination) > 254 {
		return q, E("invalid_destination")
	}
	if ip, err := netip.ParseAddr(strings.TrimSpace(q.destination)); err == nil {
		if ip.Zone() != "" || !ip.Unmap().IsGlobalUnicast() {
			return q, E("invalid_destination")
		}
		q.destination = ip.Unmap().String()
	} else {
		q.destination = siteDomain(q.destination)
		if q.destination == "" {
			return q, E("invalid_destination")
		}
	}
	return q, nil
}

type trafficResolver func(context.Context, string, string) ([]netip.Addr, error)

func trafficAddresses(ctx context.Context, name string, lookup trafficResolver) ([]netip.Addr, int, error) {
	if ip, err := netip.ParseAddr(name); err == nil {
		return []netip.Addr{ip}, 1, nil
	}
	// Absolute names only: never append the router's search domains.
	ctx, cancel := context.WithTimeout(ctx, 3500*time.Millisecond)
	defer cancel()
	ips, err := lookup(ctx, "ip", name+".")
	if err != nil {
		return nil, 0, E("dns")
	}
	var v4, v6 []netip.Addr
	seen := map[netip.Addr]bool{}
	for _, ip := range ips {
		ip = ip.Unmap()
		if ip.Zone() != "" || !ip.IsGlobalUnicast() || seen[ip] {
			continue
		}
		seen[ip] = true
		if ip.Is4() {
			v4 = append(v4, ip)
		} else {
			v6 = append(v6, ip)
		}
	}
	if len(seen) == 0 {
		return nil, 0, E("dns")
	}
	// Preserve both families when a CDN supplies many addresses.
	n4 := min(len(v4), max(4, 8-len(v6)))
	return append(v4[:n4:n4], v6[:min(len(v6), 8-n4)]...), len(seen), nil
}

func trafficSource(rows []routerClient, ip string) (routerClient, error) {
	var found routerClient
	for _, row := range rows {
		if row.IP != ip {
			continue
		}
		if found.IP != "" || !lanMAC.MatchString(row.MAC) || !lanBridgeRE.MatchString(row.Bridge) {
			return routerClient{}, E("invalid_source")
		}
		found = row
	}
	if found.IP == "" {
		return found, E("invalid_source")
	}
	return found, nil
}

func readTrafficSource(ctx context.Context, ip string) (routerClient, error) {
	select {
	case routerReads <- struct{}{}:
		defer func() { <-routerReads }()
	default:
		return routerClient{}, E("busy", 503)
	}
	cmd := exec.CommandContext(ctx, "ndmc", "-c", "show ip hotspot")
	cmd.WaitDelay = 200 * time.Millisecond
	var out hotspotOutput
	cmd.Stdout = &out
	if cmd.Run() != nil {
		return routerClient{}, E("unavailable", 503)
	}
	rows, err := parseRouterClients(out.text.String())
	if err != nil {
		return routerClient{}, E("unavailable", 503)
	}
	return trafficSource(rows, ip)
}

type trafficRead func(...string) (string, bool)

func trafficIP(ctx context.Context, args ...string) (string, bool) {
	cmd := exec.CommandContext(ctx, "ip", args...)
	cmd.WaitDelay = 200 * time.Millisecond
	out := monitorCommandBuffer{limit: monitorRouteTableSize}
	cmd.Stdout = &out
	if cmd.Run() != nil || out.overflow || ctx.Err() != nil {
		return "", false
	}
	return out.text.String(), true
}

type trafficLookup struct{ dev, gateway, table, mode string }

func lookupTraffic(read trafficRead, source routerClient, ip netip.Addr) trafficLookup {
	family := "-4"
	if ip.Is6() {
		family = "-6"
	}
	args := []string{family, "route", "get", ip.String()}
	mode := "local"
	if source.IP != "" {
		if ip.Is6() || !lanBridgeRE.MatchString(source.Bridge) {
			return trafficLookup{mode: "unavailable"}
		}
		args = append(args, "from", source.IP, "iif", source.Bridge)
		mode = "forward"
	}
	raw, ok := read(args...)
	line, _, _ := strings.Cut(strings.TrimSpace(raw), "\n")
	f := strings.Fields(line)
	rows := keenRoutes(line)
	if !ok || len(rows) != 1 || !rows[0].prefix.IsSingleIP() || rows[0].prefix.Addr() != ip ||
		(rows[0].kind != "unicast" && rows[0].kind != "local") || !ifaceRE.MatchString(rows[0].device) ||
		slices.Contains(f, "linkdown") || slices.Contains(f, "nexthop") || slices.Contains(f, "dead") {
		return trafficLookup{mode: "unavailable"}
	}
	result := trafficLookup{dev: rows[0].device, mode: mode}
	if gw, err := netip.ParseAddr(rows[0].gateway); err == nil && gw.Zone() == "" {
		result.gateway = gw.String()
	}
	if table := nativeWord(f, "table"); ifaceRE.MatchString(table) {
		result.table = table
	}
	return result
}

// The default in a native policy is not proof of the effective route. Report
// only unambiguous longest matches; reject multipart and down routes.
func trafficPolicyRoute(text string, ip netip.Addr) keenRoute {
	best := -1
	var selected keenRoute
	for line := range strings.Lines(text) {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if slices.Contains(f, "nexthop") {
			return keenRoute{}
		}
		if f[0] == "default" || (len(f) > 1 && f[1] == "default") {
			line = strings.Replace(line, "default", "0.0.0.0/0", 1)
		}
		routes := keenRoutes(line)
		if len(routes) != 1 {
			return keenRoute{}
		}
		rt := routes[0]
		if !rt.prefix.Contains(ip) || rt.prefix.Bits() < best {
			continue
		}
		if rt.prefix.Bits() == best || rt.kind != "unicast" || !ifaceRE.MatchString(rt.device) ||
			slices.Contains(f, "linkdown") || slices.Contains(f, "dead") {
			selected = keenRoute{}
		} else {
			if gateway, err := netip.ParseAddr(rt.gateway); err != nil || !gateway.Is4() {
				rt.gateway = ""
			}
			selected = rt
		}
		best = rt.prefix.Bits()
	}
	return selected
}

func trafficLimit(raw any, q trafficQuery, now time.Time) string {
	l, err := lanlimits.Parse(raw)
	if err != nil {
		return "limited"
	}
	if l.Protocol != "all" && l.Protocol != "tcpudp" && l.Protocol != q.protocol {
		return "port"
	}
	if l.Ports != "" {
		matched := false
		for span := range strings.SplitSeq(l.Ports, ",") {
			start, end, pair := strings.Cut(span, "-")
			a, _ := strconv.Atoi(start)
			b, _ := strconv.Atoi(end)
			matched = matched || q.port == a || pair && q.port > a && q.port <= b
		}
		if !matched {
			return "port"
		}
	}
	if w := l.Schedule; w != nil {
		if now.Year() < 2020 {
			return "limited"
		}
		offset, _ := time.Parse("-07:00", w.Offset)
		_, seconds := offset.Zone()
		local := now.In(time.FixedZone("", seconds))
		clock := local.Format("15:04")
		if w.End < w.Start && clock < w.End {
			local = local.AddDate(0, 0, -1)
		}
		weekday := (int(local.Weekday())+6)%7 + 1
		if !strings.Contains(w.Days, strconv.Itoa(weekday)) ||
			(w.End > w.Start && (clock < w.Start || clock >= w.End)) ||
			(w.End < w.Start && clock < w.Start && clock >= w.End) {
			return "schedule"
		}
	}
	return ""
}

func trafficContains(routes []string, ip netip.Addr) bool {
	for _, r := range routes {
		if p, ok := nativePrefix(r); ok && p.Contains(ip) {
			return true
		}
	}
	return false
}

// Expand dynamic subscriptions at most once per query, not for each DNS
// answer. A missing grant is an explicit refusal only for destinations
// covered by the panel's guard, never a blanket statement about WAN access.
type trafficGrants struct {
	c                           M
	source                      routerClient
	managed, granted            []string
	managedLoaded, grantsLoaded bool
}

func (g *trafficGrants) permission(ip netip.Addr, q trafficQuery, now time.Time) (string, string) {
	c, source := g.c, g.source
	if source.IP == "" {
		return "router", ""
	}
	if ip.Is6() || len(c) == 0 || gs(c, "mode") == "off" {
		return "unknown", ""
	}
	row := source.IP + " " + source.MAC
	if gs(c, "mode") == "all" {
		if slices.Contains(lanBridges(c), source.Bridge) && trafficContains(strList(c["subnets"]), ip) {
			sources := c["lan_sources"]
			if c["bridges"] != nil {
				sources = gm(c, "lan_sources_by_bridge")[source.Bridge]
			}
			if addr, err := netip.ParseAddr(source.IP); err == nil && trafficContains(strList(sources), addr) {
				return "allowed", ""
			}
		}
	} else if gs(c, "mode") == "selected" {
		for k, v := range gm(c, "device_modes") {
			if v == "deny" && strings.HasSuffix(k, " "+source.MAC) && lanDevBridge(c, k) == source.Bridge {
				return "denied", "blocked"
			}
		}
		if slices.Contains(strList(c["devices"]), row) && lanDevBridge(c, row) == source.Bridge {
			if !g.grantsLoaded {
				g.granted = slices.Concat(strList(lanGrants(c)[row]), lanPeerDestinations(c, row))
				g.grantsLoaded = true
			}
			if trafficContains(g.granted, ip) {
				if v, set := gm(c, "limits")[row]; set {
					if cause := trafficLimit(v, q, now); cause != "" {
						if cause == "limited" {
							return "unknown", cause
						}
						return "denied", cause
					}
				} else if c["limits"] != nil && gm(c, "limits") == nil {
					return "unknown", "limited"
				}
				return "allowed", ""
			}
		}
	} else {
		return "unknown", "limited"
	}
	if !g.managedLoaded {
		g.managed = lanManagedSubnets(c)
		g.managedLoaded = true
	}
	if trafficContains(g.managed, ip) && (c["bridges"] != nil || slices.Contains(lanBridges(c), source.Bridge)) {
		return "denied", "no_grant"
	}
	return "unknown", ""
}

type trafficEvidence struct {
	routes                    monitorRouteMap
	installed                 map[netip.Prefix]bool
	peers                     map[string]M
	policyTable, policyRoutes string
	providers                 map[string]string
	snapshot                  M
	source                    routerClient
	tun                       string
}

func (e *trafficEvidence) collect(read trafficRead, meta M, ips []netip.Addr) {
	e.policyTable, e.policyRoutes = "", ""
	e.routes = monitorRouteMap{rows: make(map[monitorRouteKey]*monitorRoute), complete: true}
	e.routes.snapshot(e.snapshot)
	e.peers = map[string]M{}
	for _, p := range monitorRouteList[M](&e.routes, e.snapshot["peers"], monitorRoutePeerLimit) {
		id := idOf(p)
		if !lanPeerID.MatchString(id) {
			continue
		}
		e.peers[id] = p
		for _, own := range monitorRouteList[string](&e.routes, p["TailscaleIPs"], 256) {
			a, err := netip.ParseAddr(own)
			if err == nil && slices.Contains(ips, a) {
				e.routes.add(netip.PrefixFrom(a, a.BitLen()), "node", id, gb(p, "Online"), true)
			}
		}
	}
	table := func(family, name string) (string, bool, bool) {
		text, ok := read(family, "route", "show", "table", name)
		return text, ok, false
	}
	for _, family := range []string{"-4", "-6"} {
		if slices.ContainsFunc(ips, func(ip netip.Addr) bool { return ip.Is4() == (family == "-4") }) {
			if text, ok := e.routes.table(table, family, "main"); ok {
				e.routes.local(text)
			}
		}
	}
	e.installed = e.routes.installed(table, e.tun)
	if id := e.source.Policy; id != "" {
		m := gm(meta, id)
		if name := routerClientLabel(gs(m, "description")); name != "" {
			e.source.Policy = name
		}
		if n, ok := nativeInteger(m["table4"], 1, 2147483647); ok {
			e.policyTable = strconv.Itoa(n)
			e.policyRoutes, _ = e.routes.table(table, "-4", e.policyTable)
		} else {
			e.routes.complete = false
		}
	}
}

// Resolve equal candidates only when the controller names one primary.
// Exit defaults never conflict with a more specific subnet or a local LAN.
func (e *trafficEvidence) peerRoute(ip netip.Addr) (best *monitorRoute, local, duplicate bool) {
	longest, owners, primaries := -1, 0, 0
	for _, r := range e.routes.rows {
		bits := r.prefix.Bits()
		if bits == 0 || !r.prefix.Contains(ip) {
			continue
		}
		if r.source == "local" {
			local = true
			continue
		}
		if r.source != "peer" && r.source != "node" || bits < longest {
			continue
		}
		if bits > longest {
			longest, owners, primaries = bits, 0, 0
			best = nil
		}
		owners++
		if r.primary {
			primaries++
		}
		if best == nil || r.primary {
			best = r
		}
	}
	if owners > 1 && primaries != 1 {
		best = nil
	}
	return best, local, owners > 1
}

func (e *trafficEvidence) describe(ip netip.Addr, rt trafficLookup, access, cause string) M {
	notes := []string{}
	if e.source.IP != "" && !e.source.Online {
		notes = append(notes, "offline")
	}
	if e.source.IP != "" && ip.Is6() {
		notes = append(notes, "ipv6")
	}
	if cause != "" {
		notes = append(notes, cause)
	}
	if (!e.routes.complete || e.routes.truncated || !gb(e.snapshot, "online")) && cause != "limited" {
		notes = append(notes, "limited")
	}
	kind := "direct"
	switch {
	case rt.dev == "":
		kind = "unknown"
		if e.source.IP == "" || ip.Is4() {
			notes = append(notes, "lookup")
		}
	case rt.dev == e.tun:
		kind = "tailscale"
	case lanBridgeRE.MatchString(rt.dev) || rt.dev == "lo":
		kind = "lan"
	case lanZT.MatchString(rt.dev) || strings.HasPrefix(rt.dev, "tun") || strings.HasPrefix(rt.dev, "opkgtun") || strings.HasPrefix(rt.dev, "ppp") || strings.HasPrefix(rt.dev, "wg") || strings.HasPrefix(rt.dev, "nwg"):
		kind = "other"
	}
	route, local, multiple := e.peerRoute(ip)
	if multiple {
		notes = append(notes, "multiple")
	}
	if local && (route != nil || multiple) {
		notes = append(notes, "overlap")
		for _, r := range e.routes.rows {
			if r.source == "local" && r.prefix.Contains(ip) && lanZT.MatchString(r.via) {
				notes = append(notes, "zerotier")
				break
			}
		}
	}
	var peer M
	prefix := ""
	if route != nil {
		prefix = route.prefix.String()
		peer = e.peers[route.via]
		if !route.primary {
			notes = append(notes, "candidate")
		}
		if route.source == "peer" {
			if !gb(gm(e.snapshot, "prefs"), "RouteAll") {
				notes = append(notes, "not_accepted")
			}
			if present, known := e.installed[route.prefix]; known && !present {
				notes = append(notes, "not_installed")
			}
		}
		if rt.dev != "" && rt.dev != e.tun {
			notes = append(notes, "other_path")
		}
	} else if !multiple && kind == "tailscale" && e.routes.complete && !e.routes.truncated && exitReady(e.snapshot) {
		peer = exitPeer(e.snapshot, exitSelected(e.snapshot))
		kind = "exit"
		notes = append(notes, "exit")
	}
	label := ""
	var online any
	if peer != nil {
		label = routerClientLabel(gs(peer, "HostName"))
		if label == "" {
			label = idOf(peer)
		}
		if b, ok := peer["Online"].(bool); ok {
			online = b
			if !b {
				notes = append(notes, "peer_offline")
			}
		}
	}
	var policy keenRoute
	policyPrefix := ""
	if ip.Is4() && e.source.Policy != "" {
		policy = trafficPolicyRoute(e.policyRoutes, ip)
		if policy.device == "" {
			notes = append(notes, "policy_unknown")
		} else {
			policyPrefix = policy.prefix.String()
			if rt.dev != "" && (rt.dev != policy.device || rt.gateway != policy.gateway) {
				notes = append(notes, "policy_differs")
			}
		}
	}
	return M{"ip": ip.String(), "dev": rt.dev, "gateway": rt.gateway, "table": rt.table, "lookup": rt.mode, "kind": kind,
		"prefix": prefix, "peer": label, "peer_online": online, "access": access, "notes": notes, "provider": e.providers[rt.dev],
		"policy": e.source.Policy, "policy_table": e.policyTable, "policy_dev": policy.device,
		"policy_prefix": policyPrefix, "policy_gateway": policy.gateway, "policy_provider": e.providers[policy.device]}
}

func (s *Service) checkTrafficPath(ctx context.Context, data M) (M, error) {
	q, err := parseTrafficQuery(data)
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil || s.ts == nil || !netTun.MatchString(s.tun) {
		return nil, E("unavailable", 503)
	}
	snap, err := s.ts.snapshot(false)
	if err != nil || ctx.Err() != nil {
		return nil, E("unavailable", 503)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ev := trafficEvidence{snapshot: snap, tun: s.tun}
	var meta, config M
	if q.source != "router" {
		ev.source, err = readTrafficSource(ctx, q.source)
		if err != nil {
			return nil, err
		}
		config, err = netState(filepath.Join(s.state, "lan-access.json"))
		if err != nil || fileExists(filepath.Join(s.state, "lan-access-pending.json")) ||
			(lanDynamic(config) && gs(config, "peer_realm") != lanPeerRealm(snap)) {
			return nil, E("changed", 409)
		}
		if ev.source.Policy != "" {
			meta, _ = nativeExitPolicies()
		}
	}
	ips, total, err := trafficAddresses(ctx, q.destination, net.DefaultResolver.LookupNetIP)
	if err != nil {
		return nil, err
	}
	read := func(args ...string) (string, bool) { return trafficIP(ctx, args...) }
	ev.collect(read, meta, ips)
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) > 2*time.Second && s.state == liveState {
		ev.providers = readTrafficProviders(ctx)
	}
	now := time.Now()
	paths := make([]M, 0, len(ips))
	grants := trafficGrants{c: config, source: ev.source}
	for _, ip := range ips {
		if ctx.Err() != nil {
			return nil, E("unavailable", 503)
		}
		access, cause := grants.permission(ip, q, now)
		paths = append(paths, ev.describe(ip, lookupTraffic(read, ev.source, ip), access, cause))
	}
	if q.source != "router" {
		if s.state == liveState {
			readObservedTraffic(ctx, q, ips, paths)
		}
		latest, err := netState(filepath.Join(s.state, "lan-access.json"))
		if err != nil || !netEqual(config, latest) || fileExists(filepath.Join(s.state, "lan-access-pending.json")) {
			return nil, E("changed", 409)
		}
	}
	if ctx.Err() != nil {
		return nil, E("unavailable", 503)
	}
	// A simultaneous refresh or switch must not associate results with the
	// wrong tailnet. Never force a second Tailscale status/debug pair here.
	if !s.ts.mu.TryLock() {
		return nil, E("changed", 409)
	}
	after := s.ts.cache
	s.ts.mu.Unlock()
	if after == nil || gs(after, "monitor_epoch") != gs(snap, "monitor_epoch") || exitSelected(after) != exitSelected(snap) {
		return nil, E("changed", 409)
	}
	return M{"source": q.source, "destination": q.destination, "protocol": q.protocol, "port": q.port,
		"epoch": gs(snap, "monitor_epoch"), "checked_at": now.Unix(), "resolved": total, "truncated": total > len(paths), "paths": paths}, nil
}
