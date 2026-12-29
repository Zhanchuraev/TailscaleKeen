package main

import (
	"context"
	"strings"
	"testing"
)

func TestIPv6ChoiceGroupUsesExactInventoryAndScope(t *testing.T) {
	const (
		parent = "fd12:3456:7890::/48"
		dst    = "fd12:3456:7890:1234::/64"
		target = "fd12:3456:7890:1234::3"
		ip     = "fd12:1::7"
		ip2    = "fd12:1::8"
		mac    = "02:00:00:00:00:07"
		mac2   = "02:00:00:00:00:08"
		row    = "192.168.10.7 " + mac
		row2   = "192.168.10.8 " + mac2
	)
	k, k2 := choiceKey(dst, ip, "br0"), choiceKey(dst, ip2, "br0")
	c := M{"mode": "selected", "bridges": []string{"br0"}, "device_bridges": M{row: "br0", row2: "br0"}, "devices": []string{row, row2},
		"grants": M{row: []string{"192.168.5.0/24"}, row2: []string{"192.168.5.0/24"}}, "subnets": []string{"192.168.5.0/24"},
		"group_matches": M{row: "Office", row2: "Office"}}
	v := &choiceScan{eligible: map[string]string{}, realm: "realm", tun: "opkgtun0", ipv6: true, lan: c}
	v.collect(parent+" dev opkgtun0", dst+" dev zt0", true)
	g := choiceGroup{choicePreference{"zt", "zt0"}, target, false, v.pair(dst), choiceMonitor{}}
	cfg := choiceState{Realm: v.realm, Groups: map[string]choiceGroup{dst + "|Office": g}}
	if !cfg.validClients() || len(cfg.desired(v)) != 0 || len(cfg.members(v, dst, "Office")) != 0 {
		t.Fatal("IPv4 alone granted an IPv6 path")
	}
	c["ipv6_grants"] = M{row: []string{ip, parent}}
	v.setAccess(c)
	if len(cfg.members(v, dst, "Office")) != 1 || v.groupOf(k) != "Office" || v.groupOf(k2) != "" {
		t.Fatal("grant scope", cfg.members(v, dst, "Office"))
	}
	data := M{"action": "preview_group", "prefix": dst, "group": "Office", "mode": "zt", "target": target, "failover": false, "revision": "same"}
	var rt pathChoiceRuntime
	observations := ip + " lladdr " + mac + " REACHABLE"
	scans := 0
	run := func(ctx context.Context, args ...string) (string, error) {
		switch strings.Join(args, " ") {
		case "ip -6 neigh show dev br0":
			scans++
			return observations, nil
		case "ip -6 route get " + target + " from " + ip + " iif br0":
			return target + " dev opkgtun0", nil
		case "ping6 -n -c 1 -W 1 -I zt0 " + target:
			return "", nil
		}
		t.Fatalf("unexpected command %v", args)
		return "", nil
	}
	if _, e := rt.previewClients(t.Context(), run, v, &cfg, data, "owner"); e != nil {
		t.Fatal(e)
	}
	cfg.Trial = &rt.plan.trial
	if !cfg.stableTrial(v) || cfg.Trial.Clients[k] != mac || len(cfg.Trial.Clients) != 1 {
		t.Fatal("scope changed")
	}
	gm(c, "ipv6_grants")[row2] = []string{ip2, dst}
	v.setAccess(c)
	if cfg.stableTrial(v) {
		t.Fatal("new member accepted without new preview")
	}
	cfg.Trial = nil
	scans = 0
	v.checkGroupNeighbors6(t.Context(), run, &cfg)
	if scans != 1 || cfg.desired(v)[k] != "zt" || cfg.desired(v)[k2] != "" {
		t.Fatal("unconfirmed neighbor", scans, cfg.desired(v))
	}
	observations += "\n" + ip2 + " lladdr " + mac2 + " STALE"
	v.checkGroupNeighbors6(t.Context(), run, &cfg)
	cfg.Owned = cfg.desired(v)
	if len(cfg.Owned) != 2 || cfg.Owned[k] != "zt" || cfg.Owned[k2] != "zt" {
		t.Fatal(cfg.Owned)
	}
	rules := strings.Join(cfg.handoffs6(c), "\n")
	if strings.Count(rules, "-j RETURN") != 2 || !strings.Contains(rules, "-s "+ip+" -d "+dst) || !strings.Contains(rules, "-m mac --mac-source "+mac2) || strings.Contains(rules, "-d "+parent) || len(cfg.handoffs(c)) != 0 {
		t.Fatal("wrong firewall selectors", rules)
	}
	cfg.LAN = map[string]choiceClient{k2: {choicePreference{"ts", "zt0"}, mac2, target, false, v.pair(dst), choiceMonitor{}}}
	if len(cfg.members(v, dst, "Office")) != 1 || cfg.desired(v)[k2] != "ts/48" {
		t.Fatal("explicit preference lost", cfg.desired(v))
	}
	cfg.Owned = cfg.desired(v)
	if len(cfg.handoffs6(c)) != 2 {
		t.Fatal("wrong group handoff after override")
	}
	gm(c, "group_matches")[row] = "Other"
	v.setAccess(c)
	if cfg.desired(v)[k] != "" || len(cfg.handoffs6(c)) != 0 {
		t.Fatal("former member still inherited")
	}
	gm(c, "group_matches")[row] = "Office"
	c["peer_realm"] = "wrong"
	c["public_groups"] = []M{{"name": "Office"}}
	v.setAccess(c)
	if len(cfg.desired(v)) != 0 || len(cfg.handoffs6(c)) != 0 {
		t.Fatal("cross-profile grant")
	}
}

func TestIPv6ChoiceGroupRejectsForeignPrefixes(t *testing.T) {
	for _, prefix := range []string{"::/0", "fd7a:115c:a1e0::/64", "2001:4860::/64", "fd12::/32"} {
		cfg := choiceState{Groups: map[string]choiceGroup{prefix + "|Team": {choicePreference{"zt", "zt0"}, "fd12::1", false, "", choiceMonitor{}}}}
		if cfg.validClients() {
			t.Fatal(prefix)
		}
	}
}
