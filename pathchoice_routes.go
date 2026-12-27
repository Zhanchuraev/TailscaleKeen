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

// Only unmarked traffic from lo or an explicitly authorized IPv4/bridge pair.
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
	TS      string `json:"ts"`
	ZT      string `json:"zt"`
	Device  string `json:"device"`
	Reason  string `json:"reason,omitempty"`
	Mode    string `json:"mode,omitempty"`
	Applied bool   `json:"applied"`
}
type choiceScan struct {
	rows            []choiceRow
	eligible        map[string]string // exact IPv4 prefix -> ZeroTier device
	truncated, ipv6 bool
	tun, realm      string
	lan             M
	paths           map[string]choicePaths
	overrides       map[string]string
	grants          map[string]string
}

func choicePrefix(key string) bool {
	p, e := netip.ParsePrefix(key)
	return e == nil && p.String() == key && p == p.Masked() && p.Addr().Is4() && p.Addr().IsPrivate() && p.Bits() >= 16
}

func choiceTarget(key, target string) bool {
	ip, err := netip.ParseAddr(target)
	p, ok := nativePrefix(key)
	if err != nil || !ok || !choicePrefix(key) || !p.Contains(ip) || ip.String() != target {
		return false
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
		if ipv6 {
			continue
		}
		for b := p.Bits() - 1; b >= 16; b-- {
			q := netip.PrefixFrom(p.Addr(), b).Masked()
			if ts[q] != "" || zt[q] != "" {
				children[q] = true
			}
		}
	}
	localConflict := routeOverlapCheck(local)
	if !ipv6 {
		v.paths = make(map[string]choicePaths)
		for _, p := range prefixes {
			if choicePrefix(p.String()) && !bad[p] && !children[p] && !localConflict(p) {
				v.paths[p.String()] = choicePaths{ts[p], zt[p]}
			}
		}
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
	if !choicePrefix(dst) || mode != "ts" && mode != "zt" {
		return nil
	}
	p, _ := nativePrefix(dst)
	table := "52"
	if mode == "zt" {
		table = "main"
	}
	args := []string{"pref", choicePref}
	if bridge != "lo" {
		args = append(args, "from", source)
	}
	return append(args, "to", dst, "iif", bridge, "fwmark", "0x0/0xffffffff", "lookup", table, "suppress_prefixlength", strconv.Itoa(p.Bits()-1))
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
			if ok && p.Addr().Is4() && p.Bits() > 0 && e == nil && table > 0 {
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
		if !ok || len(tags) != 6 ||
			!slices.Contains([]string{"0", "0x0", "0/0xffffffff", "0x0/0xffffffff"}, mark) ||
			!choicePrefix(key) || mode == "" || tags["suppress_prefixlength"] != strconv.Itoa(p.Bits()-1) {
			current.foreign = true
			continue
		}
		if tags["from"] != "all" || tags["iif"] != "lo" {
			key = choiceKey(key, strings.TrimSuffix(tags["from"], "/32"), tags["iif"])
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
		if row.Reason != "" || scan.eligible[row.TS] == "" {
			continue
		}
		if p, ok := nativePrefix(row.TS); ok && conflict(p) {
			row.Reason = "path_reserved"
			delete(scan.eligible, row.TS)
		}
	}
}

func choiceRead(ctx context.Context, run choiceCommand, scan *choiceScan) (choiceLive, error) {
	rules, err := run(ctx, "ip", "-4", "rule", "show")
	if err != nil || strings.TrimSpace(rules) == "" {
		return choiceLive{}, E("path_read", 503)
	}
	live := choiceRules(rules)
	live.excludeReserved(scan)
	return live, nil
}

func choiceWrite(ctx context.Context, run choiceCommand, action, key, mode string) error {
	args := choiceSelector(key, mode)
	if len(args) == 0 || action != "add" && action != "del" {
		return E("invalid_request")
	}
	_, err := run(ctx, append([]string{"ip", "-4", "rule", action}, args...)...)
	if err != nil {
		return E("path_rule", 409)
	}
	return nil
}

func choiceDevice(ctx context.Context, run choiceCommand, target string) string {
	text, e := run(ctx, "ip", "-4", "route", "get", target)
	if e != nil {
		return ""
	}
	return nativeWord(strings.Fields(text), "dev")
}
func choicePing(ctx context.Context, run choiceCommand, target string) bool {
	_, err := run(ctx, "ping", "-n", "-c", "1", "-W", "1", target)
	return err == nil
}
