//go:build linux

package main

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAAAAOptInAndOwnership(t *testing.T) {
	list := M{"kind": "list", "name": "Dual", "entries": []string{"video.example.com"}, "enabled": true, "policy": "system"}
	raw := []any{list}
	v6 := "2606:4700::1111"
	var families []string
	lookup := func(_ context.Context, family, name string) ([]netip.Addr, error) {
		families = append(families, family)
		if family == "ip6" {
			return []netip.Addr{netip.MustParseAddr(v6)}, nil
		}
		return []netip.Addr{netip.MustParseAddr("1.1.1.1")}, nil
	}
	r, e := resolveLists(t.Context(), raw, lookup, false)
	if e != nil || len(r.routes) != 1 || !slices.Equal(families, []string{"ip4"}) {
		t.Fatal(r, e, families)
	}
	list["aaaa"] = true
	r, e = resolveLists(t.Context(), raw, lookup, false)
	if e != nil || len(r.routes) != 2 || !slices.Equal(r.aaaa["video.example.com"], []string{v6}) {
		t.Fatal(r, e)
	}
	host := netip.MustParsePrefix(v6 + "/128")
	if !slices.Contains(r.routes, host) || allowedListOrigin(host, nil, false) || !allowedListOrigin(host, nil, true) || allowedListOrigin(netip.MustParsePrefix("2606:4700::/32"), nil, true) {
		t.Fatal(r)
	}
	v6 = "fd12::1"
	if _, e = resolveLists(t.Context(), raw, lookup, true); e == nil {
		t.Fatal("private AAAA")
	}
	list["policy"] = "policy:Policy0"
	if _, e = catalogProjection(raw); e == nil {
		t.Fatal("IPv4 mark applied to AAAA")
	}
}

func TestNestedPairRemainsNarrow(t *testing.T) {
	narrow := "10.3.2.0/24"
	v := &choiceScan{eligible: map[string]string{}, tun: "opkgtun0"}
	v.collect("10.3.0.0/16 dev opkgtun0", narrow+" dev zt0", false)
	if !validNestedPair(narrow, v.pair(narrow)) || validNestedPair("10.3.0.0/16", v.pair(narrow)) {
		t.Fatal(v.rows)
	}
	a := strings.Join(choiceSelector(narrow, v.selectorMode(narrow, "ts")), " ")
	if !strings.Contains(a, "to "+narrow+" iif lo") || !strings.HasSuffix(a, "lookup 52 suppress_prefixlength 15") {
		t.Fatal(a)
	}
	if v.selectorMode(narrow, "zt") != "zt" || len(choiceSelector(narrow, "ts/8")) > 0 {
		t.Fatal(v.rows)
	}
}

func TestLAN6DeviceGrant(t *testing.T) {
	const row = "192.0.2.2 02:00:00:00:00:01"
	const via = "fd7a:115c:a1e0:b1a:0:1:a00:0/120"
	p := M{"mode": "selected", "bridges": []string{"br0"}, "subnets": []string{}, "devices": []string{row}, "grants": M{row: []string{}}, "device_modes": M{row: "manual"}, "limits": M{row: M{"protocol": "tcp", "ports": "443"}}}
	for _, prefix := range []string{"::/0", "fd7a:115c:a1e0::/48", "fd7a:115c:a1e0:b1a:0:2:808:800/120", "ff00::/8", "fdab:12::1/64", "2001:db8::/32"} {
		p["ipv6_grants"] = M{row: []string{"fd12::1", prefix}}
		if _, e := lanNormalize(p); e == nil {
			t.Fatal(prefix)
		}
	}
	p["ipv6_grants"] = M{row: []string{"fd12::1", via, "2606:4700::1111/128"}}
	c, e := lanNormalize(p)
	if e != nil {
		t.Fatal(e)
	}
	c["device_bridges"] = M{row: "br0"}
	n := testNet(t)
	n.tun = "opkgtun0"
	v, e := renderLAN6(c, n.tun)
	if e != nil || len(v.rules) != 2 || len(v.nat) != 2 {
		t.Fatal(v, e)
	}
	if !strings.Contains(strings.Join(v.filter, "\n"), "-i br0 -s fd12::1 -d "+via+" -o opkgtun0 -m mac --mac-source 02:00:00:00:00:01 -p tcp --dport 443 -j ACCEPT") {
		t.Fatal(v.filter)
	}
	active := ""
	mac := "02:00:00:00:00:01"
	rules := ""
	tested := false
	n.exec = func(a []string, _ time.Duration, _ bool, body string) (*RunResult, error) {
		switch cmd := strings.Join(a, " "); cmd {
		case "ip -6 -o addr show":
			return &RunResult{Stdout: "1: br0 inet6 fd12::aa/64 scope global"}, nil
		case "ip -6 neigh show dev br0":
			return &RunResult{Stdout: "fd12::1 lladdr " + mac + " STALE"}, nil
		case "ip -6 rule show":
			return &RunResult{Stdout: rules}, nil
		case "ip6tables -w -t filter -S", "ip6tables -w -t nat -S":
			return &RunResult{}, nil
		case "ip6tables-restore --noflush --test":
			tested = strings.Contains(body, "-I FORWARD 1") && strings.Contains(body, "-j MASQUERADE")
			return &RunResult{}, nil
		case "ip6tables-restore --noflush":
			active += body
		default:
			if !strings.HasPrefix(cmd, "ip -6 rule add pref 67 from fd12::1 to ") {
				return nil, fmt.Errorf("unexpected %s", cmd)
			}
		}
		return &RunResult{}, nil
	}
	snap := M{"peers": []any{M{"Online": true, "PrimaryRoutes": []string{via, "2606:4700::1111/128"}}}}
	if e = n.validateLAN6(c, nil, snap); e != nil {
		t.Fatal(e)
	}
	mac = "02:00:00:00:00:09"
	if n.validateLAN6(c, c, snap) == nil {
		t.Fatal("mac changed")
	}
	if e = n.syncLAN6(c, lanOff(), true); e != nil || !tested || active != "" {
		t.Fatal(e, tested, active)
	}
	rules = "67: from all lookup main"
	if n.syncLAN6(c, lanOff(), true) == nil {
		t.Fatal("priority collision")
	}
	rules = ""
	if e = n.syncLAN6(c, lanOff(), false); e != nil || active == "" {
		t.Fatal(e)
	}
}
