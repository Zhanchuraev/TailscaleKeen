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
	signs  map[string][]string
	hits   map[string]int
	unread []string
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
		target, iface string
		dns           bool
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
		switch strings.ToLower(chain) {
		case "xkeen", "xkeen_force":
			s.mark("xkeen", "chain")
		case "hrneo", "hydraroute":
			s.mark("hydraroute", "chain")
		case "neofit":
			s.mark("neofit", "chain")
		}
		positive := func(flag string) string {
			i := slices.Index(row, flag)
			if i < 1 || i+1 >= len(row) || row[i-1] == "!" {
				return ""
			}
			return row[i+1]
		}
		iface := positive("-i")
		dns := positive("--dport") == "53" || slices.Contains(strings.Split(positive("--dports"), ","), "53")
		routes[chain] = append(routes[chain], edge{target, iface, dns})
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
	if table == "filter" {
		return
	}
	// Each chain has at most four visits, even in a cyclic fixture. A
	// selector can be on the jump or in the destination chain.
	type step struct {
		chain       string
		dns, tunnel bool
	}
	q := []step{{chain: "PREROUTING"}, {chain: "OUTPUT"}}
	seen := map[step]bool{}
	for len(q) != 0 {
		c := q[0]
		q = q[1:]
		if seen[c] {
			continue
		}
		seen[c] = true
		for _, e := range routes[c.chain] {
			dns := c.dns || e.dns
			tunnel := c.tunnel || e.iface != "" && e.iface == tun
			if c.tunnel && e.iface != "" && e.iface != tun {
				continue
			}
			if len(routes[e.target]) > 0 {
				q = append(q, step{e.target, dns, tunnel})
			}
			switch e.target {
			case "TPROXY", "DNAT", "REDIRECT":
				if dns {
					s.hit("dns")
				}
				if tunnel {
					s.hit("tunnel")
				}
				if e.target == "TPROXY" {
					s.hit("proxy")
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

func (s *Service) scanCoexistence(ctx context.Context, routing M) M {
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
			scan.filter(t, raw, s.tun)
		}
	}
	return M{"components": scan.signs, "findings": scan.hits, "unread": scan.unread}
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
		result := s.scanCoexistence(ctx, gm(gm(gm(net, "sample"), "data"), "routing"))
		if ctx.Err() != nil {
			return nil, E("unavailable", 503)
		}
		scan.key, scan.at = epoch, time.Now()
		scan.value = M{"at": scan.at.Unix(), "data": result, "route_at": gm(net, "sample")["at"]}
	}
	return M{"epoch": epoch, "sample": scan.value, "route_at": scan.value["route_at"]}, nil
}
