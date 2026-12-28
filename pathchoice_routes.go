package main

import (
	"context"
	"net/netip"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Only unmarked traffic from lo or an explicitly authorized address/bridge pair.
const (
	choicePref     = "6"
	choiceMaxRules = 64
	choiceMaxRows  = 1024
)

type choiceCommand func(context.Context, ...string) (string, error)

func choiceExec(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.WaitDelay = 150 * time.Millisecond
	buf := monitorCommandBuffer{limit: monitorRouteTableSize}
	cmd.Stdout = &buf
	if err := cmd.Run(); err != nil || buf.overflow || ctx.Err() != nil {
		return "", E("path_read", 503)
	}
	return buf.text.String(), nil
}

type choiceRow struct {
	Scope   string `json:"scope,omitempty"`
	TS      string `json:"ts"`
	ZT      string `json:"zt"`
	Device  string `json:"device"`
	Reason  string `json:"reason,omitempty"`
	Mode    string `json:"mode,omitempty"`
	Applied bool   `json:"applied"`
}
type choiceScan struct {
	nested          map[string]choiceRow
	rows            []choiceRow
	eligible        map[string]string // exact private prefix -> ZeroTier device
	truncated, ipv6 bool
	tun, realm      string
	lan             M
	paths           map[string]choicePaths
	overrides       map[string]string
	grants          map[string]string
	sources6        map[string]choiceSource6
	deferred6       map[string]bool
}

func choiceMinBits(ip netip.Addr) int {
	if ip.Is6() {
		return 48
	}
	return 16
}
func choiceFamily(key string) string {
	if strings.Contains(key, ":") {
		return "-6"
	}
	return "-4"
}

var choiceTailscaleULA = netip.MustParsePrefix("fd7a:115c:a1e0::/48")

func choicePrefix(key string) bool {
	p, e := netip.ParsePrefix(key)
	if e != nil || p.String() != key || p != p.Masked() || !p.Addr().IsPrivate() || p.Bits() < choiceMinBits(p.Addr()) {
		return false
	}
	// Locally assigned ULA only. Never intercept tailnet peers or 4via6.
	return p.Addr().Is4() || p.Addr().As16()[0] == 0xfd && !p.Overlaps(choiceTailscaleULA)
}

func choiceTarget(key, target string) bool {
	ip, err := netip.ParseAddr(target)
	p, ok := nativePrefix(key)
	if err != nil || !ok || !choicePrefix(key) || !p.Contains(ip) || ip.String() != target {
		return false
	}
	if ip.Is6() {
		return p.Bits() >= 127 || ip != p.Addr()
	}
	if p.Bits() >= 31 {
		return true
	}
	a := ip.As4()
	host := (uint32(a[2])<<8 | uint32(a[3]))
	mask := uint32(1)<<(32-p.Bits()) - 1
	return host&mask != 0 && host&mask != mask
}

// Each pair is found once, by walking the ancestors of its narrower prefix.
// Never compare the Cartesian product of two full routing tables.
func (v *choiceScan) collect(tsText, mainText string, ipv6 bool) {
	ts, zt := map[netip.Prefix]string{}, map[netip.Prefix]string{}
	bad, children := map[netip.Prefix]bool{}, map[netip.Prefix]bool{}
	local := []netip.Prefix{}
	prefixes := []netip.Prefix{}
	var all []netip.Prefix
	for table, text := range []string{tsText, mainText} {
		for line := range strings.Lines(text) {
			for _, r := range keenRoutes(line) {
				p := r.prefix
				if p.Addr().Is6() != ipv6 || p.Bits() == 0 {
					continue
				}
				if len(all) >= monitorRouteLimit {
					v.truncated = true
					return
				}
				good := r.kind == "unicast" && !strings.Contains(line, "linkdown") && !strings.Contains(line, "nexthop") && !strings.Contains(line, "dead")
				overlay := table == 0 && r.device == v.tun || table == 1 && len(r.device) <= 15 && lanZT.MatchString(r.device)
				all = append(all, p)
				if !overlay {
					if table == 1 && (lanBridgeRE.MatchString(r.device) || r.gateway == "" && r.device != "" && r.device != v.tun) {
						local = append(local, p)
					}
					bad[p] = true
					continue
				}
				pool := ts
				if table == 1 {
					pool = zt
				}
				if _, present := pool[p]; present || !good {
					bad[p] = true
				}
				if ts[p] == "" && zt[p] == "" {
					prefixes = append(prefixes, p)
				}
				pool[p] = r.device
			}
		}
	}
	for _, p := range all {
		for b := p.Bits() - 1; b >= choiceMinBits(p.Addr()); b-- {
			q := netip.PrefixFrom(p.Addr(), b).Masked()
			if ts[q] != "" || zt[q] != "" {
				children[q] = true
			}
		}
	}
	localConflict := routeOverlapCheck(local)
	if v.paths == nil {
		v.paths = make(map[string]choicePaths)
	}
	for _, p := range prefixes {
		if choicePrefix(p.String()) && !bad[p] && !children[p] && !localConflict(p) {
			v.paths[p.String()] = choicePaths{ts[p], zt[p]}
		}
	}
	// Only the common (narrower) destination is selectable. Both
	// participating routes must be the actual longest matches there.
	if v.nested == nil {
		v.nested = map[string]choiceRow{}
	}
	closest := func(pool map[netip.Prefix]string, p, expected netip.Prefix) bool {
		for i := p.Bits(); i > expected.Bits(); i-- {
			q := netip.PrefixFrom(p.Addr(), i).Masked()
			if pool[q] != "" || bad[q] {
				return false
			}
		}
		return true
	}
	add := func(t, z netip.Prefix) {
		if len(v.rows) >= choiceMaxRows {
			v.truncated = true
			return
		}
		key := t.String()
		row := choiceRow{TS: key, ZT: z.String(), Device: zt[z]}
		switch {
		case t != z:
			row.Reason = "nested"
			p := t
			if z.Bits() > p.Bits() {
				p = z
			}
			if choicePrefix(key) && choicePrefix(row.ZT) && !bad[t] && !bad[z] && !children[p] && !localConflict(p) && closest(ts, p, t) && closest(zt, p, z) {
				row.Scope = p.String()
				row.Reason = ""
				v.nested[row.Scope] = row
				v.paths[row.Scope] = choicePaths{ts[t], zt[z]}
			}
		case !choicePrefix(key):
			row.Reason = "scope"
		case bad[t] || children[t]:
			row.Reason = "ambiguous"
		case localConflict(t):
			row.Reason = "local"
		default:
			v.eligible[key] = zt[z]
		}
		v.rows = append(v.rows, row)
	}
	for _, p := range prefixes {
		for b := p.Bits(); b > 0 && !v.truncated; b-- {
			q := netip.PrefixFrom(p.Addr(), b).Masked()
			if ts[p] != "" && zt[q] != "" {
				add(p, q)
			}
			if p != q && ts[q] != "" && zt[p] != "" {
				add(q, p)
			}
		}
	}
}

func choiceRoutes(ctx context.Context, run choiceCommand, tun string, snap M) (*choiceScan, error) {
	if !netTun.MatchString(tun) {
		return nil, E("path_read", 503)
	}
	v := &choiceScan{eligible: map[string]string{}, rows: []choiceRow{}, tun: tun}
	if gs(snap, "backend_state") == "Running" && gb(snap, "online") && idOf(gm(snap, "self")) != "" && gs(gm(snap, "prefs"), "ControlURL") != "" && gb(gm(snap, "prefs"), "RouteAll") {
		v.realm = lanPeerRealm(snap)
	}
	for _, family := range []string{"-4", "-6"} {
		ts, e := run(ctx, "ip", family, "route", "show", "table", "52")
		main, f := run(ctx, "ip", family, "route", "show", "table", "main")
		if e != nil || f != nil {
			if family == "-4" {
				return nil, E("path_read", 503)
			}
			continue
		}
		if family == "-6" {
			v.ipv6 = true
		}
		v.collect(ts, main, family == "-6")
	}
	slices.SortFunc(v.rows, func(a, b choiceRow) int {
		if a.TS == b.TS {
			return strings.Compare(a.ZT, b.ZT)
		}
		return strings.Compare(a.TS, b.TS)
	})
	return v, nil
}

func choiceSelector(key, mode string) []string {
	dst, source, bridge := choiceParts(key)
	mode, bits, nested := strings.Cut(mode, "/")
	if !choicePrefix(dst) || mode != "ts" && mode != "zt" {
		return nil
	}
	p, _ := nativePrefix(dst)
	threshold := p.Bits() - 1
	if nested {
		width, e := strconv.Atoi(bits)
		if e != nil || strconv.Itoa(width) != bits || width < choiceMinBits(p.Addr()) || width >= p.Bits() {
			return nil
		}
		threshold = width - 1
	}
	table := "52"
	if mode == "zt" {
		table = "main"
	}
	args := []string{"pref", choicePref}
	if bridge != "lo" {
		args = append(args, "from", source)
	}
	return append(args, "to", dst, "iif", bridge, "fwmark", "0x0/0xffffffff", "lookup", table, "suppress_prefixlength", strconv.Itoa(threshold))
}

type choiceLive struct {
	entries  map[string]string
	foreign  bool
	reserved []netip.Prefix
}

func choiceRules(text string) choiceLive {
	current := choiceLive{entries: map[string]string{}}
	for line := range strings.Lines(text) {
		f := strings.Fields(line)
		if len(f) == 0 || f[0] != choicePref+":" {
			continue
		}
		// Keenetic can use the same priority for an unrelated destination.
		// Only a positive, exact "from all to prefix lookup numeric-table"
		// has an unambiguous scope. Never claim it in the ownership journal.
		if len(f) == 7 && f[1] == "from" && f[2] == "all" && f[3] == "to" && f[5] == "lookup" {
			p, ok := nativePrefix(f[4])
			table, e := strconv.ParseUint(f[6], 10, 32)
			if ok && p.Bits() > 0 && e == nil && table > 0 {
				current.reserved = append(current.reserved, p.Masked())
				continue
			}
		}
		// iproute2 and busybox can format the same selector in different orders.
		if len(f) != 13 {
			current.foreign = true
			continue
		}
		tags := map[string]string{}
		for i := 1; i < len(f); i += 2 {
			tags[f[i]] = f[i+1]
		}
		p, ok := nativePrefix(tags["to"])
		key := p.String()
		mark := tags["fwmark"]
		mode := map[string]string{"52": "ts", "main": "zt", "254": "zt"}[tags["lookup"]]
		limit, err := strconv.Atoi(tags["suppress_prefixlength"])
		if !ok || len(tags) != 6 ||
			!slices.Contains([]string{"0", "0x0", "0/0xffffffff", "0x0/0xffffffff"}, mark) ||
			!choicePrefix(key) || mode == "" || err != nil || limit < choiceMinBits(p.Addr())-1 || limit >= p.Bits() || tags["suppress_prefixlength"] != strconv.Itoa(limit) {
			current.foreign = true
			continue
		}
		if limit < p.Bits()-1 {
			mode += "/" + strconv.Itoa(limit+1)
		}
		if tags["from"] != "all" || tags["iif"] != "lo" {
			hostMask := "/32"
			if p.Addr().Is6() {
				hostMask = "/128"
			}
			key = choiceKey(key, strings.TrimSuffix(tags["from"], hostMask), tags["iif"])
			if _, _, bridge := choiceParts(key); bridge == "" {
				current.foreign = true
				continue
			}
		}
		if current.entries[key] != "" {
			current.foreign = true
			current.entries[key] = "ambiguous"
			continue
		}
		current.entries[key] = mode
	}
	return current
}

func (l choiceLive) occupied(owned map[string]string) bool {
	if l.foreign {
		return true
	}
	for k, mode := range l.entries {
		if owned[k] != mode {
			return true
		}
	}
	return false
}

func (l choiceLive) excludeReserved(scan *choiceScan) {
	if scan == nil || len(l.reserved) == 0 {
		return
	}
	conflict := routeOverlapCheck(l.reserved)
	scan.grants = nil
	for dst := range scan.paths {
		if p, ok := nativePrefix(dst); ok && conflict(p) {
			delete(scan.paths, dst)
		}
	}
	for i := range scan.rows {
		row := &scan.rows[i]
		if row.Scope != "" {
			if p, ok := nativePrefix(row.Scope); ok && conflict(p) {
				row.Reason = "path_reserved"
				delete(scan.nested, row.Scope)
			}
			continue
		}
		if row.Reason != "" || scan.eligible[row.TS] == "" {
			continue
		}
		if p, ok := nativePrefix(row.TS); ok && conflict(p) {
			row.Reason = "path_reserved"
			delete(scan.eligible, row.TS)
		}
	}
}

func choiceRead(ctx context.Context, run choiceCommand, scan *choiceScan, cfg *choiceState) (choiceLive, error) {
	rules, err := run(ctx, "ip", "-4", "rule", "show")
	if err != nil || strings.TrimSpace(rules) == "" {
		return choiceLive{}, E("path_read", 503)
	}
	live := choiceRules(rules)
	// Cleanup after losing IPv6 routes or stopping must still read the IPv6
	// rules journal. Never infer absence of an owned rule from an empty scan.
	need6 := false
	for key := range cfg.Owned {
		if choiceFamily(key) == "-6" {
			need6 = true
			break
		}
	}
	has6 := false
	if scan != nil {
		for _, row := range scan.rows {
			if row.Reason == "" && choiceFamily(row.TS) == "-6" {
				has6 = true
				break
			}
		}
	}
	if has6 || need6 {
		text, e := run(ctx, "ip", "-6", "rule", "show")
		unavailable := e != nil || strings.TrimSpace(text) == ""
		if unavailable && need6 {
			return choiceLive{}, E("path_read", 503)
		}
		six := choiceRules(text)
		if unavailable || six.occupied(cfg.Owned) && !need6 {
			// A foreign v6 priority never makes a v4-only installation unusable.
			live.reserved = append(live.reserved, netip.MustParsePrefix("::/0"))
			scan.ipv6 = !unavailable
		} else {
			live.foreign = live.foreign || six.foreign
			live.reserved = append(live.reserved, six.reserved...)
			for k, m := range six.entries {
				if choiceFamily(k) != "-6" {
					return choiceLive{}, E("path_read", 503)
				}
				live.entries[k] = m
			}
		}
	}
	live.excludeReserved(scan)
	if scan != nil {
		scan.checkGroupNeighbors6(ctx, run, cfg)
	}
	return live, nil
}

func choiceWrite(ctx context.Context, run choiceCommand, action, key, mode string) error {
	args := choiceSelector(key, mode)
	if len(args) == 0 || action != "add" && action != "del" {
		return E("invalid_request")
	}
	_, err := run(ctx, append([]string{"ip", choiceFamily(key), "rule", action}, args...)...)
	if err != nil {
		return E("path_rule", 409)
	}
	return nil
}

func choiceDevice(ctx context.Context, run choiceCommand, target string) string {
	text, e := run(ctx, "ip", choiceFamily(target), "route", "get", target)
	if e != nil {
		return ""
	}
	return nativeWord(strings.Fields(text), "dev")
}
func choicePing(ctx context.Context, run choiceCommand, target string) bool {
	bin := "ping"
	if choiceFamily(target) == "-6" {
		bin = "ping6"
	}
	_, err := run(ctx, bin, "-n", "-c", "1", "-W", "1", target)
	return err == nil
}
