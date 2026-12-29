package main

import (
	"context"
	"strings"
	"testing"
)

func TestClientIPv6SelectorsStayScoped(t *testing.T) {
	const dst = "fd12:2::/64"
	const ip = "fd12:1::7"
	const mac = "02:00:00:00:00:07"
	key := choiceKey(dst, ip, "br0")
	for _, bad := range []string{"::", "fe80::1", "fd7a:115c:a1e0::3", "2001:dead::123%eth0", "::ffff:192.168.10.3", "fd12:1::/64", "192.168.1.3"} {
		if len(choiceSelector(choiceKey(dst, bad, "br0"), "zt")) != 0 {
			t.Fatal(bad)
		}
	}
	rule := "6: from " + ip + "/128 to " + dst + " iif br0 fwmark 0 lookup main suppress_prefixlength 63"
	if v := choiceRules(rule); v.foreign || v.entries[key] != "zt" {
		t.Fatal(v)
	}
	if v := choiceRules(strings.Replace(rule, "/128", "/64", 1)); !v.foreign || len(v.entries) > 0 {
		t.Fatal(v)
	}
	for _, bad := range []string{"", ip + " lladdr " + mac + " FAILED", ip + " lladdr " + mac + " INCOMPLETE", ip + " lladdr " + mac + " REACHABLE\n" + ip + " lladdr " + mac + " STALE"} {
		if choiceNeighbor6(t.Context(), func(context.Context, ...string) (string, error) { return bad, nil }, key, mac) {
			t.Fatal(bad)
		}
	}
	row := "192.168.1.7 " + mac
	c := M{"mode": "selected", "bridges": []string{"br0"}, "device_bridges": M{row: "br0"}, "devices": []string{row}, "grants": M{row: []string{"192.168.5.0/24"}}}
	cfg := choiceState{Owned: map[string]string{key: "zt"}, LAN: map[string]choiceClient{key: {choicePreference{"zt", "zt0"}, mac, "fd12:2::8", false, "", choiceMonitor{}}}}
	if len(cfg.handoffs6(c)) != 0 || len(choiceZeroTier(cfg.Owned)) != 0 {
		t.Fatal("IPv4 grant leaked into IPv6")
	}
	c["ipv6_grants"] = M{row: []string{ip, dst}}
	lines := cfg.handoffs6(c)
	if len(lines) != 2 || !strings.Contains(lines[0], "-m mark --mark 0 -m mac --mac-source "+mac+" -j RETURN") || !strings.HasSuffix(lines[1], "-j DROP") {
		t.Fatal(lines)
	}
	c["device_bridges"] = M{row: "br1"}
	if len(cfg.handoffs6(c)) != 0 {
		t.Fatal("moved device retained its IPv6 handoff")
	}
}
