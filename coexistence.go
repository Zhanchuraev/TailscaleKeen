package main

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Read only fixed local facts. Never run third-party hooks or send raw shell
// output, rule bodies, process arguments or configuration paths to a client.
type coexistScan struct {
	signs   map[string][]string
	effects map[string][]string
	overlay []string
	hits    map[string]int
	unread  []string
}

// Installation markers alone are insufficient. Attribute a possible effect
// only to a reachable, explicitly named chain, never to an arbitrary process.
func coexistComponent(chain string) string {
	name, _, _ := strings.Cut(strings.ToLower(chain), "_")
	name, _, _ = strings.Cut(name, "-")
	switch name {
	case "hrneo", "hydraroute":
		return "hydraroute"
	case "xkeen", "neofit", "zerotier":
		return name
	}
	return ""
}

func (s *coexistScan) effect(id, kind string) {
	if id == "" {
		return
	}
	if s.effects == nil {
		s.effects = map[string][]string{}
	}
	if !slices.Contains(s.effects[id], kind) {
		s.effects[id] = append(s.effects[id], kind)
	}
}

func (s *coexistScan) mark(id, sign string) {
	if s.signs == nil {
		s.signs = make(map[string][]string)
	}
	if !slices.Contains(s.signs[id], sign) {
		s.signs[id] = append(s.signs[id], sign)
	}
}

func (s *coexistScan) hit(k string) {
	if s.hits == nil {
		s.hits = make(map[string]int)
	}
	s.hits[k]++
}

func (s *coexistScan) evidence(r *keenRouter, routing M) {
	for _, marker := range []struct{ id, kind, path string }{
		{"xkeen", "service", "/opt/etc/init.d/S05xkeen"},
		{"xkeen", "hook", "/opt/etc/ndm/netfilter.d/100-xkeen.sh"},
		{"xray", "binary", "/opt/sbin/xray"},
		{"xray", "binary", "/opt/bin/xray"},
		{"adguard", "service", "/opt/etc/init.d/S99AdGuardHome"},
		{"adguard", "binary", "/opt/bin/AdGuardHome"},
		{"zerotier", "service", "/opt/etc/init.d/S90zerotier-one"},
	} {
		if info, err := os.Stat(r.path(marker.path)); err == nil && info.Mode().IsRegular() {
			s.mark(marker.id, marker.kind)
		}
	}
	// monitorIntegrations supplies the same read-only hook and interface
	// observations used by the network map. Expose identifiers, never names.
	integrations, _ := routing["integrations"].([]M)
	for _, x := range integrations {
		for _, e := range strList(x["evidence"]) {
			s.mark(gs(x, "id"), e)
		}
	}
	if !gb(routing, "complete") {
		s.unread = append(s.unread, "routes")
	}
	rows, _ := routing["routes"].([]M)
	for _, row := range rows {
		if gs(row, "source") != "peer" {
			continue
		}
		for _, issue := range strList(row["issues"]) {
			switch issue {
			case "overlay-overlap", "local-overlap", "duplicate":
				s.hit(issue)
				if issue == "overlay-overlap" {
					s.effect("zerotier", "subnet")
					if p, ok := nativePrefix(gs(row, "prefix")); ok && len(s.overlay) < 4 && !slices.Contains(s.overlay, p.String()) {
						s.overlay = append(s.overlay, p.String())
					}
				}
			}
		}
	}
}

// A different selector sharing a priority is a reason for review when the
// panel manages that priority. It is not proof of a traffic drop. In
// particular, the bypass and the explicit LAN guards may both use 69.
func (s *coexistScan) rules(text, family string, owned keenOwned, lan M, tun string) {
	wanted := make(map[string]map[string]bool)
	if family == "-4" && (gs(lan, "mode") == "selected" || gs(lan, "mode") == "all") {
		for _, p := range []string{"66", "67", "69"} {
			wanted[p] = lanDesiredRules(lan, p)
		}
	}
	for _, args := range owned.Rules {
		if len(args) != 10 || args[1] != family {
			continue
		}
		p := args[5]
		if wanted[p] == nil {
			wanted[p] = map[string]bool{}
		}
		wanted[p]["from all "+strings.Join(args[6:], " ")] = true
	}
	active := map[string]bool{}
	for p, v := range wanted {
		active[p] = len(v) > 0
	}
	var bypass, exit int
	type marked struct {
		prio      int
		mask, iif string
	}
	var other []marked
	for line := range strings.SplitSeq(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		p := strings.TrimSuffix(f[0], ":")
		priority, err := strconv.Atoi(p)
		if err != nil || priority < 0 {
			continue
		}
		row := f[1:]
		if i := slices.Index(row, "to"); i >= 0 && i+1 < len(row) {
			if dst, err := netPrefix(row[i+1]); err == nil {
				row[i+1] = dst.String()
			}
		}
		selector := strings.Join(row, " ")
		isBypass := selector == "from all fwmark 0x80000/0xff0000 lookup main"
		if active[p] && !wanted[p][selector] && !(p == "69" && isBypass) {
			s.hit("priority-" + p)
		}
		if wanted[p] != nil {
			delete(wanted[p], selector)
		}
		mark := netArg(row, "fwmark")
		switch {
		case isBypass:
			if bypass == 0 || bypass > priority {
				bypass = priority
			}
		case mark == exitMark && netArg(row, "iif") == tun && p == "90" && len(row) == 8 && netArg(row, "from") == "all" && netArg(row, "lookup") != "":
			exit = priority
		case mark != "" && netArg(row, "lookup") != "" && netArg(row, "lookup") != "main" && !slices.Contains(row, "not"):
			other = append(other, marked{priority, mark, netArg(row, "iif")})
		}
	}
	for _, rules := range wanted {
		if len(rules) > 0 {
			s.hit("missing")
		}
	}
	for _, m := range other {
		if (m.iif == "" || m.iif == "lo") && m.prio <= bypass && bypass > 0 && coexistMarkMatches(m.mask, 0x80000) {
			s.hit("bypass-mark")
		}
		if (m.iif == "" || m.iif == tun) && m.prio <= exit && exit > 0 && coexistMarkMatches(m.mask, 0x5a000000) {
			s.hit("exit-mark")
		}
	}
}

func coexistMarkMatches(s string, value uint64) bool {
	n, m, ok := strings.Cut(s, "/")
	v, e := strconv.ParseUint(n, 0, 32)
	if e != nil {
		return false
	}
	mask := uint64(0xffffffff)
	if ok {
		mask, e = strconv.ParseUint(m, 0, 32)
	}
	return e == nil && mask != 0 && value&mask == v
}

// Only count jumps reachable from the relevant built-in chains. A reachable
// redirect may still have extra selectors, so it remains a hint, not a verdict.
func (s *coexistScan) filter(table, text, tun string) {
	type edge struct {
		target                            string
		dns, tunnel, excludesTunnel, mark bool
	}
	routes := map[string][]edge{}
	for line := range strings.SplitSeq(text, "\n") {
		if !strings.HasPrefix(line, "-A ") {
			continue
		}
		row := netWords(line)
		if len(row) < 4 {
			continue
		}
		chain := row[1]
		target := netChainTarget(row)
		if target == "" {
			continue
		}
		if id := coexistComponent(chain); id != "" {
			s.mark(id, "chain")
		}
		positive := func(flag string) string {
			i := slices.Index(row, flag)
			if i < 1 || i+1 >= len(row) || row[i-1] == "!" {
				return ""
			}
			return row[i+1]
		}
		tunnel, excludes := false, false
		if i := slices.Index(row, "-i"); i > 0 && i+1 < len(row) {
			iface := row[i+1]
			matches := iface == tun || strings.HasSuffix(iface, "+") && strings.HasPrefix(tun, strings.TrimSuffix(iface, "+"))
			tunnel = matches && row[i-1] != "!"
			excludes = matches == (row[i-1] == "!")
		}
		dns := positive("--dport") == "53" || slices.Contains(strings.Split(positive("--dports"), ","), "53")
		mark := (target == "MARK" || target == "CONNMARK") && slices.ContainsFunc(row, func(flag string) bool {
			switch flag {
			case "--set-mark", "--set-xmark", "--or-mark", "--and-mark", "--xor-mark", "--restore-mark":
				return true
			}
			return false
		})
		routes[chain] = append(routes[chain], edge{target, dns, tunnel, excludes, mark})
	}
	for _, pair := range [][2]string{{"FORWARD", "TSK_FORWARD"}, {"POSTROUTING", "TSK_SNAT"}} {
		first := false
		for _, e := range routes[pair[0]] {
			if e.target == pair[1] {
				first = true
			}
			if first && slices.Contains([]string{"TSKL_FWD", "TSKL_NAT", "TSP_EXIT_FWD", "TSP_EXIT_NAT"}, e.target) {
				s.hit("order")
				break
			}
		}
	}
	// Inherit selectors and the nearest component through helper chains.
	// Never infer a packet match from a graph path. Bound shared chains,
	// cycles and duplicate jumps even if a third party generates huge sets.
	type step struct {
		chain, owner                string
		dns, tunnel, excludesTunnel bool
	}
	q := []step{{chain: "PREROUTING"}, {chain: "OUTPUT"}}
	if table == "filter" {
		q = []step{{chain: "FORWARD"}}
	}
	seen := map[step]bool{}
	visits := 0
	for len(q) != 0 {
		c := q[0]
		q = q[1:]
		if seen[c] {
			continue
		}
		seen[c] = true
		for _, e := range routes[c.chain] {
			visits++
			if visits > 32768 || len(q) >= 8192 {
				if !slices.Contains(s.unread, "chains") {
					s.unread = append(s.unread, "chains")
				}
				return
			}
			dns := c.dns || e.dns
			tunnel := c.tunnel || e.tunnel
			excludes := c.excludesTunnel || e.excludesTunnel
			if tunnel && excludes {
				continue
			}
			if len(routes[e.target]) > 0 {
				owner := coexistComponent(e.target)
				if owner == "" {
					owner = c.owner
				}
				q = append(q, step{e.target, owner, dns, tunnel, excludes})
			}
			if table == "filter" {
				if tunnel && (e.target == "DROP" || e.target == "REJECT") {
					s.effect(c.owner, "block")
				}
				continue
			}
			if e.mark {
				s.effect(c.owner, "mark")
			}
			switch e.target {
			case "TPROXY", "DNAT", "REDIRECT":
				if dns {
					s.hit("dns")
					s.effect(c.owner, "dns")
				}
				if tunnel {
					s.hit("tunnel")
					s.effect(c.owner, "tunnel")
				}
				if e.target == "TPROXY" {
					s.hit("proxy")
					s.effect(c.owner, "proxy")
				} else if !dns && !tunnel {
					s.effect(c.owner, "redirect")
				}
			}
		}
	}
}

func coexistCommand(ctx context.Context, name string, args ...string) (string, bool) {
	if ctx.Err() != nil {
		return "", false
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = 200 * time.Millisecond
	buf := monitorCommandBuffer{limit: monitorRouteTableSize}
	cmd.Stdout = &buf
	if err := cmd.Run(); err != nil || buf.overflow || ctx.Err() != nil {
		return "", false
	}
	return buf.text.String(), true
}

func (s *Service) scanRuleState(ctx context.Context, routing M, realm string) M {
	stamps := ruleScan{}
	started := time.Now().Unix()
	scan := coexistScan{signs: map[string][]string{}, hits: map[string]int{}, unread: []string{}}
	r := routerAt(s, "/")
	scan.evidence(r, routing)
	for _, cmd := range [][2]string{{"xray", "xray"}, {"zerotier", "zerotier-one"}, {"adguard", "AdGuardHome"}} {
		if raw, ok := coexistCommand(ctx, "pidof", cmd[1]); ok && len(strings.Fields(raw)) > 0 {
			scan.mark(cmd[0], "running")
		}
	}
	owned, _, err := r.ruleRecord()
	if err != nil {
		scan.unread = append(scan.unread, "ownership")
		owned = keenOwned{}
	}
	lan := s.lanCurrent()
	for _, family := range []string{"-4", "-6"} {
		if raw, ok := coexistCommand(ctx, "ip", family, "rule", "show"); ok && strings.TrimSpace(raw) != "" {
			stamps.capture("rules"+family, raw)
			scan.rules(raw, family, owned, lan, s.tun)
		} else {
			scan.unread = append(scan.unread, "rules"+family)
		}
		tool, names := "iptables", "/proc/net/ip_tables_names"
		if family == "-6" {
			tool, names = "ip6tables", "/proc/net/ip6_tables_names"
		}
		loaded, err := os.ReadFile(names)
		if err != nil || len(loaded) == 0 {
			scan.unread = append(scan.unread, "filter"+family)
			continue
		}
		for _, t := range []string{"filter", "nat", "mangle"} {
			if !slices.Contains(strings.Fields(string(loaded)), t) {
				continue
			}
			raw, ok := coexistCommand(ctx, tool, "-t", t, "-S")
			if !ok || !strings.Contains(raw, "-P ") {
				scan.unread = append(scan.unread, t+family)
				continue
			}
			stamps.capture(t+family, raw)
			scan.filter(t, raw, s.tun)
		}
	}
	if ctx.Err() == nil {
		s.ruleHistory.record(realm, started, stamps, M{"findings": scan.hits, "effects": scan.effects, "partial": len(scan.unread) > 0})
	}
	return M{"components": scan.signs, "effects": scan.effects, "overlay_prefixes": scan.overlay, "findings": scan.hits, "unread": scan.unread}
}

func (s *Service) coexistence(ctx context.Context) (M, error) {
	net, err := s.networkSnapshot(false)
	if err != nil {
		return nil, E("unavailable", 503)
	}
	epoch := gs(net, "epoch")
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	scan := &s.monitor.coexist
	scan.mu.Lock()
	defer scan.mu.Unlock()
	if scan.key != epoch || scan.value == nil || time.Since(scan.at) >= 15*time.Second {
		if !s.profileGate.TryRLock() {
			return nil, E("changed", 409)
		}
		defer s.profileGate.RUnlock()
		snap, err := s.ts.snapshot(false)
		if err != nil || gs(snap, "monitor_epoch") != epoch && monitorEpoch(snap) != epoch {
			return nil, E("changed", 409)
		}
		result := s.scanRuleState(ctx, gm(gm(gm(net, "sample"), "data"), "routing"), monitorRealm(snap))
		if ctx.Err() != nil {
			return nil, E("unavailable", 503)
		}
		scan.key, scan.at = epoch, time.Now()
		scan.value = M{"at": scan.at.Unix(), "data": result, "route_at": gm(net, "sample")["at"]}
	}
	return M{"epoch": epoch, "sample": scan.value, "route_at": scan.value["route_at"]}, nil
}
