package main

import (
	"strings"
	"testing"
)

func TestChoiceULANested(t *testing.T) {
	for _, bad := range []string{"fd00::/8", "fd7a:115c:a1e0:aaaa::/64", "fd7a:115c:a1e0:b1a::/64", "fe80::/64", "fcff::/64", "2001:4860::/64", "::/0"} {
		if choicePrefix(bad) {
			t.Fatal(bad)
		}
	}
	const narrow = "fd12:3456:7890:1234::/64"
	v := &choiceScan{eligible: map[string]string{}, tun: "opkgtun0"}
	v.collect("fd12:3456:7890::/48 dev opkgtun0", narrow+" dev zt0", true)
	if !choiceTarget(narrow, "fd12:3456:7890:1234::99") || choiceTarget(narrow, "fd12:3456:7890:1234::") || !validNestedPair(narrow, v.pair(narrow)) || v.selectorMode(narrow, "ts") != "ts/48" {
		t.Fatal(v.rows)
	}
	if len(choiceSelector(choiceKey(narrow, "192.168.10.3", "br0"), "ts")) > 0 || len(choiceSelector(narrow, "ts/16")) > 0 {
		t.Fatal("IPv6 LAN or broad rule")
	}
	cmd := strings.Join(choiceSelector(narrow, "ts/48"), " ")
	if !strings.Contains(cmd, "to "+narrow+" iif lo") || !strings.HasSuffix(cmd, "suppress_prefixlength 47") {
		t.Fatal(cmd)
	}
	live := choiceRules("6: from all to " + narrow + " iif lo fwmark 0 lookup 52 suppress_prefixlength 47")
	if live.entries[narrow] != "ts/48" {
		t.Fatal(live)
	}
}

func TestChoiceNestedGroupGrant(t *testing.T) {
	const (
		narrow = "10.44.0.0/24"
		parent = "10.44.0.0/16"
		src    = "192.168.10.3"
		mac    = "02:00:00:00:00:03"
		row    = src + " " + mac
	)
	key := choiceKey(narrow, src, "br0")
	v := &choiceScan{realm: "A", eligible: map[string]string{}, tun: "opkgtun0", lan: M{"mode": "selected", "bridges": []string{"br0"}, "device_bridges": M{row: "br0"}, "devices": []string{row}, "grants": M{row: []string{parent}}, "subnets": []string{parent}, "group_matches": M{row: "Team"}}}
	v.collect(parent+" dev opkgtun0", narrow+" dev zt0", false)
	c := choiceState{Realm: "A", Groups: map[string]choiceGroup{narrow + "|Team": {choicePreference{"zt", "zt0"}, "10.44.0.5", false, v.pair(narrow), choiceMonitor{}}}}
	if !c.validClients() || c.desired(v)[key] != "zt" || len(c.desired(v)) != 1 {
		t.Fatal(c.desired(v), v.clientGrants())
	}
	for _, grant := range [][]string{{narrow}, {parent, narrow}, {parent}} {
		v.lan["grants"] = M{row: grant}
		v.setAccess(v.lan)
		if c.desired(v)[key] != "zt" || len(c.desired(v)) != 1 {
			t.Fatal(grant, c.desired(v))
		}
	}
	c.Owned = c.desired(v)
	rules := strings.Join(c.handoffs(v.lan), "\n")
	if !strings.Contains(rules, "-d "+narrow) || strings.Contains(rules, "-d "+parent) {
		t.Fatal(rules)
	}
	v.nested = map[string]choiceRow{}
	v.eligible[narrow] = "zt0"
	if len(c.desired(v)) != 0 {
		t.Fatal("nested priority survived change to exact pair")
	}
}
