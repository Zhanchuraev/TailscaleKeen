package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCoexistMarkMasks(t *testing.T) {
	for _, c := range []struct {
		field string
		mark  uint64
		match bool
	}{
		{"0x80000/0xff0000", 0x80000, true},
		{"524288", 0x80000, true},
		{"0x80000", 0x80001, false},
		{"0x5a000000/0xff000000", 0x5a0000bb, true},
		{"0x81000/0xff0000", 0x80000, false},
		{"0xda000000/0xff000000", 0x5a000000, false},
		{"0x100000000", 0, false},
		{"0x0/0x100000000", 0, false},
		{"0x80000/invalid", 0x80000, false},
		{"0x80000/0xff/0xff", 0x80000, false},
	} {
		if got := coexistMarkMatches(c.field, c.mark); got != c.match {
			t.Errorf("%s vs %#x = %t", c.field, c.mark, got)
		}
	}
}

func TestCoexistOwnRulesAndLAN(t *testing.T) {
	owned := keenOwned{Tun: "opkgtun0", Rules: [][]string{
		{"ip", "-4", "rule", "add", "pref", "69", "fwmark", "0x80000/0xff0000", "lookup", "main"},
		{"ip", "-4", "rule", "add", "pref", "70", "to", "100.64.1.1/32", "lookup", "52"},
		{"ip", "-6", "rule", "add", "pref", "70", "to", "fd12::1/128", "lookup", "52"},
	}}
	lan := M{"mode": "selected", "bridge": "br0", "devices": []string{"192.168.10.2 02:11:22:33:44:55"}, "subnets": []string{"10.1.2.3/32"}}
	// iproute2 displays single-host selectors without /32 and /128.
	const v4 = `0: from all lookup local
67: from 192.168.10.2 to 10.1.2.3 iif br0 lookup 52 suppress_prefixlength 0
69: from all fwmark 0x80000/0xff0000 lookup main
69: from 192.168.10.2 to 10.1.2.3 iif br0 unreachable
70: from all to 100.64.1.1 lookup 52
32766: from all lookup main`
	var s coexistScan
	s.rules(v4, "-4", owned, lan, owned.Tun)
	s.rules("70: from all to fd12::1 lookup 52", "-6", owned, lan, owned.Tun)
	if len(s.hits) > 0 {
		t.Fatal("own rules flagged", s.hits)
	}
	var conflict coexistScan
	conflict.rules(strings.Replace(v4, "100.64.1.1 lookup 52", "100.64.1.1 lookup 777", 1), "-4", owned, lan, owned.Tun)
	if conflict.hits["missing"] != 1 || conflict.hits["priority-70"] != 1 || len(conflict.hits) != 2 {
		t.Fatal(conflict.hits)
	}
	var foreign coexistScan
	foreign.rules(v4, "-4", keenOwned{}, lanOff(), owned.Tun)
	if len(foreign.hits) > 0 {
		t.Fatal("unmanaged priority claimed", foreign.hits)
	}
}

func TestCoexistMarkPrecedence(t *testing.T) {
	const text = `1: from all fwmark 0x80000/0xff0000 lookup 345
2: not from all fwmark 0x80000/0xff0000 lookup 345
3: from all fwmark 0x80000/0xff0000 lookup main
4: from all fwmark 0x80000/0xff0000 iif br0 lookup 345
69: from all fwmark 0x80000/0xff0000 lookup main
70: from all fwmark 0x80000/0xff0000 lookup 345
71: from all fwmark 0x5a000000/0xff000000 iif br1 lookup 345
72: from all fwmark 0x5a000000/0xff000000 iif opkgtun0 lookup 345
90: from all fwmark 0x5a000000/0xff000000 iif opkgtun0 lookup 999
91: from all fwmark 0x5a000000/0xff000000 iif opkgtun0 unreachable
92: from all fwmark 0x5a000000/0xff000000 lookup 345`
	var s coexistScan
	s.rules(text, "-4", keenOwned{}, lanOff(), "opkgtun0")
	if s.hits["bypass-mark"] != 1 || s.hits["exit-mark"] != 1 || len(s.hits) != 2 {
		t.Fatal(s.hits)
	}
}

func TestCoexistFilterReachability(t *testing.T) {
	const text = `-P PREROUTING ACCEPT
-A PREROUTING -m comment --comment "never copy this text --dport 53" -j xkeen
-A OUTPUT --goto xkeen
-A xkeen -j hrneo
-A hrneo -g xkeen
-A hrneo -i opkgtun0 -p tcp --dport 443 -j TPROXY
-A xkeen -p udp -m multiport --dports 53,5353 -j REDIRECT
-A xkeen ! -i opkgtun0 -j REDIRECT
-A neofit -i opkgtun0 -p udp --dport 53 -j DNAT
-A POSTROUTING -j neofit`
	var s coexistScan
	s.filter("mangle", text, "opkgtun0")
	if s.hits["proxy"] != 1 || s.hits["dns"] != 1 || s.hits["tunnel"] != 1 || len(s.hits) != 3 {
		t.Fatal(s.hits)
	}
	for _, id := range []string{"xkeen", "hydraroute", "neofit"} {
		if !slices.Equal(s.signs[id], []string{"chain"}) {
			t.Fatal(s.signs)
		}
	}
	var order coexistScan
	order.filter("filter", "-A FORWARD -j TSKL_FWD\n-A FORWARD -j TSK_FORWARD", "opkgtun0")
	if len(order.hits) > 0 {
		t.Fatal(order.hits)
	}
	order.filter("filter", "-A FORWARD -j TSK_FORWARD\n-A FORWARD -j TSP_EXIT_FWD", "opkgtun0")
	order.filter("nat", "-A POSTROUTING -j TSK_SNAT\n-A POSTROUTING -j TSKL_NAT", "opkgtun0")
	if order.hits["order"] != 2 {
		t.Fatal(order.hits)
	}
}

func TestCoexistEvidence(t *testing.T) {
	root := t.TempDir()
	r := routerAt(&Service{}, root)
	for _, file := range []string{"/opt/bin/xray", "/opt/sbin/xray", "/opt/etc/ndm/netfilter.d/100-xkeen.sh"} {
		p := r.path(file)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("private-marker"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var s coexistScan
	s.evidence(r, M{"integrations": r.monitorIntegrations(true, true), "routes": []M{
		{"source": "local", "issues": []string{"local-overlap"}},
		{"source": "peer", "prefix": "10.1.0.0/16", "issues": []string{"overlay-overlap", "duplicate", "nested", "private-marker"}},
	}})
	if !slices.Equal(s.unread, []string{"routes"}) || !slices.Equal(s.signs["xray"], []string{"binary"}) ||
		!slices.Equal(s.signs["xkeen"], []string{"hook"}) || !slices.Contains(s.signs["zerotier"], "route") ||
		s.hits["overlay-overlap"] != 1 || s.hits["duplicate"] != 1 || len(s.hits) != 2 ||
		!slices.Equal(s.overlay, []string{"10.1.0.0/16"}) || !slices.Equal(s.effects["zerotier"], []string{"subnet"}) {
		t.Fatal(s)
	}
}

func TestCoexistCanceledRead(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if data, ok := coexistCommand(ctx, "does-not-exist"); ok || data != "" {
		t.Error("canceled read")
	}
}

func TestCoexistInheritedSelectors(t *testing.T) {
	const text = `-A PREROUTING -i br0 -p udp --dport 443 -j SHARED
-A PREROUTING -i opkgtun0 -p udp --dport 53 -j START
-A START -g SHARED
-A SHARED -j START
-A SHARED -j REDIRECT
-A PREROUTING ! -i opkgtun0 -j OTHER
-A OTHER -j DNAT`
	var s coexistScan
	s.filter("nat", text, "opkgtun0")
	if s.hits["tunnel"] != 1 || s.hits["dns"] != 1 {
		t.Fatalf("inherited selectors: %v", s.hits)
	}
}

func TestCoexistLocalAndExitMarks(t *testing.T) {
	const text = `1: from all iif lo fwmark 0x80000/0xff0000 lookup 345
2: from all iif lo fwmark 0x5a000000/0xff000000 lookup 345
69: from all fwmark 0x80000/0xff0000 lookup main
90: from all fwmark 0x5a000000/0xff000000 iif opkgtun0 to 192.0.2.0/24 lookup 123
90: from all iif opkgtun0 fwmark 0x5a000000/0xff000000 lookup 999`
	var s coexistScan
	s.rules(text, "-4", keenOwned{}, lanOff(), "opkgtun0")
	if s.hits["bypass-mark"] != 1 || s.hits["exit-mark"] != 1 {
		t.Fatal(s.hits)
	}
}

func TestCoexistServiceEffects(t *testing.T) {
	const text = `-A PREROUTING -i br0 -j xkeen_force
-A xkeen_force -j shared
-A PREROUTING -i opkgtun0 -j HRNEO_TUN
-A HRNEO_TUN -j shared
-A shared -j TPROXY
-A shared -j MARK --set-xmark 0x123/0xff
-A OUTPUT -p udp --dport 53 -j neofit-dns
-A neofit-dns -j REDIRECT
-A neofit-dns ! -i opkgtun0 -j HELPER
-A HELPER -i opkgtun0 -j TPROXY
-A zerotier -j REDIRECT
-A PREROUTING -j notxkeen
-A notxkeen -j DNAT`
	var scan coexistScan
	scan.filter("mangle", text, "opkgtun0")
	if !slices.Equal(scan.effects["xkeen"], []string{"proxy", "mark"}) ||
		!slices.Equal(scan.effects["hydraroute"], []string{"tunnel", "proxy", "mark"}) ||
		!slices.Equal(scan.effects["neofit"], []string{"dns"}) || len(scan.effects) != 3 {
		t.Fatal(scan.effects)
	}
	scan.filter("filter", "-A FORWARD -i opkgtun0 -j neofit\n-A neofit -j REJECT", "opkgtun0")
	if !slices.Contains(scan.effects["neofit"], "block") {
		t.Fatal(scan.effects)
	}
}
