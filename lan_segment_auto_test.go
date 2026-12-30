package main

import (
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func segmentFixture() (M, M, []lanAddress, [4]string) {
	const route = "192.168.10.0/24"
	c := M{"mode": "all", "bridges": []string{"br0"}, "segment_sources": []string{"p"}, "subnets": []string{}, "lan_sources_by_bridge": M{"br0": []string{"192.168.1.0/24"}}}
	nets := []string{route, "8.8.8.8/32", "0.0.0.0/0", "::/0", "100.64.0.12/32"}
	peer := M{"ID": "p", "Online": true, "AllowedIPs": nets, "PrimaryRoutes": nets}
	snap := M{"online": true, "backend_state": "Running", "prefs": M{"RouteAll": true, "ControlURL": "https://controller.test"}, "self": M{"ID": "r"}, "peers": []M{peer}}
	c["peer_realm"] = lanPeerRealm(snap)
	addrs := []lanAddress{{"br0", netip.MustParsePrefix("192.168.1.1/24")}}
	return c, snap, addrs, [4]string{"unicast " + route + " dev opkgtun0 table 52\ndefault dev opkgtun0 table 52", "0: from all lookup local", "-P PREROUTING ACCEPT", "-P PREROUTING ACCEPT"}
}

func TestSegmentAutoSafety(t *testing.T) {
	for _, test := range []struct{ name, want string }{
		{"policy-lan", "policy"}, {"policy-bypass", ""}, {"policy-other-bridge", ""},
		{"clean", ""}, {"new-peer", ""}, {"proxy-exception", ""}, {"expired", "expired"}, {"offline", "peer-offline"}, {"unapproved", "not-allowed"}, {"disconnected", "offline"}, {"duplicate", "multiple"}, {"nested", "nested"}, {"local", "local"}, {"advertised", "local"}, {"zt", "zerotier"}, {"zt-address", "zerotier"}, {"foreign", "other"}, {"manual", "manual"}, {"policy", "policy"}, {"missing", "absent"}, {"proxy", "proxy"}, {"forced", "proxy"}, {"standby", "standby"}, {"accept", "accept"},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, s, addresses, raw := segmentFixture()
			const subnet = "192.168.10.0/24"
			p := nativeMaps(s["peers"])[0]
			switch test.name {
			case "policy-lan":
				raw[1] += "\n30: from 192.168.1.0/24 iif br0 lookup main"
			case "policy-bypass":
				raw[1] += "\n5: from all fwmark 0x80000/0xff0000 lookup main"
			case "policy-other-bridge":
				raw[1] += "\n8: from all iif br2 lookup main"
			case "new-peer":
				c["segment_sources"] = []string{"q"}
			case "proxy-exception":
				raw[2] += "\n-A PREROUTING -j xkeen\n-A xkeen -j CONNMARK --restore-mark\n-A xkeen -d 192.168.0.0/16 -m comment --comment \"xkeen_rule\" -j RETURN\n-A xkeen -j REDIRECT"
			case "expired":
				p["Expired"] = true
			case "offline":
				p["Online"] = false
			case "disconnected":
				s["online"] = false
			case "unapproved":
				p["AllowedIPs"] = []string{}
			case "standby":
				p["PrimaryRoutes"] = []string{}
			case "duplicate":
				s["peers"] = []M{p, {"ID": "q", "Online": true, "PrimaryRoutes": []string{subnet}}}
			case "nested":
				raw[0] += "\n192.168.10.23 dev opkgtun0 table 52"
			case "local":
				raw[0] += "\n192.168.10.23 dev br1"
			case "advertised":
				gm(s, "prefs")["AdvertiseRoutes"] = []string{"192.168.0.0/16"}
			case "zt":
				raw[0] += "\n192.168.0.0/16 via 192.168.1.2 dev ztabc table 441"
			case "zt-address":
				addresses = append(addresses, lanAddress{"ztabc", netip.MustParsePrefix("192.168.10.32/28")})
			case "foreign":
				raw[0] += "\n192.168.10.0/24 dev wg0 table 90"
			case "manual":
				c["subnets"] = []string{"192.168.10.4/32"}
			case "policy":
				raw[1] += "\n7: from all to 192.168.10.0/24 lookup main"
			case "missing":
				raw[0] = "default dev opkgtun0 table 52"
			case "proxy":
				raw[3] += "\n-A PREROUTING -j xkeen\n-A xkeen -j REDIRECT\n-A xkeen -d 192.168.0.0/16 -j RETURN"
			case "forced":
				raw[3] += "\n-A PREROUTING -j xkeen_force\n-A xkeen_force -d 192.168.10.0/24 -i br1 -j RETURN"
			case "accept":
				gm(s, "prefs")["RouteAll"] = false
			}
			view := evaluateSegmentRoutes(c, s, addresses, "opkgtun0", raw)
			if len(view.Rows) < 1 || view.Rows[0].Prefix != subnet || view.Rows[0].Reason != test.want {
				t.Fatalf("rows %+v", view.Rows)
			}
			if test.want != "" || test.name == "new-peer" {
				if len(view.Grants) != 0 {
					t.Fatalf("unsolicited grants %v", view.Grants)
				}
			} else if !slices.Equal(strList(view.Grants["p"]), []string{subnet}) {
				t.Fatalf("missing or excess grant %v", view.Grants)
			}
		})
	}
}

func TestSegmentAdapterPairs(t *testing.T) {
	_, _, _, raw := segmentFixture()
	const a = "64: from 192.168.1.0/24 to 192.168.10.0/24 iif br0 lookup 52 suppress_prefixlength 23"
	const b = "65: from 192.168.1.0/24 to 192.168.10.0/24 iif br0 unreachable"
	for _, input := range []string{a, b, a + "\n" + strings.ReplaceAll(b, "br0", "br1"), a + "\n" + strings.ReplaceAll(b, "192.168.1.0", "192.168.2.0")} {
		if len(segmentAdapterRoutes(input, raw[0], "opkgtun0")) > 0 {
			t.Fatal("unpaired")
		}
	}
	if !slices.Equal(segmentAdapterRoutes(a+"\n"+b, raw[0], "opkgtun0"), []string{"192.168.10.0/24"}) {
		t.Fatal("pair missing")
	}
}

func TestSegmentAutoBind(t *testing.T) {
	c, s, addrs, raw := segmentFixture()
	in := M{"mode": "all", "bridges": []string{"br0"}, "segment_sources": []string{"p"}, "devices": []string{}, "subnets": []string{"10.2.0.0/24"}}
	wanted, e := lanNormalize(in)
	if e != nil || !lanDynamic(wanted) {
		t.Fatal(e)
	}
	wanted["lan_sources_by_bridge"] = c["lan_sources_by_bridge"]
	n := networkRuntime{Service: &Service{tun: "opkgtun0"}, hookRoot: t.TempDir(), exec: func(args []string, _ time.Duration, _ bool, _ string) (*RunResult, error) {
		i := slices.Index([]string{"ip -4 route show table all", "ip -4 rule show", "iptables -w -t mangle -S", "iptables -w -t nat -S"}, strings.Join(args, " "))
		if i < 0 {
			t.Fatalf("unexpected command %v", args)
		}
		return &RunResult{Stdout: raw[i]}, nil
	}}
	if e = n.bindSegmentSources(wanted, s, lanOff(), addrs); e != nil {
		t.Fatal(e)
	}
	if !slices.Equal(lanManagedSubnets(wanted), []string{"10.2.0.0/24", "192.168.10.0/24"}) {
		t.Fatal(wanted)
	}
	rules := lanDesiredRules(wanted, "67")
	if !rules["from 192.168.1.0/24 to 192.168.10.0/24 iif br0 lookup 52 suppress_prefixlength 23"] || !rules["from all to 10.2.0.0/24 iif br0 lookup 52 suppress_prefixlength 0"] || !lanDesiredRules(wanted, "69")["from 192.168.1.0/24 to 192.168.10.0/24 iif br0 unreachable"] {
		t.Fatal(rules)
	}
	if !strings.Contains(strings.Join(lanTables[2].body(wanted, n.tun), " "), "192.168.10.0/24 -j MASQUERADE") {
		t.Fatal("missing NAT")
	}
	old := lanRevision(wanted)
	s["online"] = false
	withdrawn, e := lanRefreshedPolicy(wanted, n.segmentScan(wanted, s, addrs).Grants)
	if e != nil || lanRevision(withdrawn) != old || !slices.Equal(lanManagedSubnets(withdrawn), []string{"10.2.0.0/24"}) {
		t.Fatal(e, withdrawn)
	}
	s["online"] = true
	if len(n.segmentScan(withdrawn, s, addrs).Grants) != 1 {
		t.Fatal("did not recover")
	}
	c["segment_sources"] = []string{"other"}
	if n.bindSegmentSources(c, s, lanOff(), addrs) == nil {
		t.Fatal("accepted unknown source")
	}
	path := filepath.Join(n.hookRoot, segmentAdapter)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := n.segmentScan(wanted, s, addrs); got.Block != "adapter" || len(got.Grants) > 0 {
		t.Fatal(got)
	}
	if n.bindSegmentSources(wanted, s, lanOff(), addrs) == nil {
		t.Fatal("conflict with adapter")
	}
	in["peer_routes"] = M{"p": []string{"10.0.0.0/8"}}
	if _, err := lanNormalize(in); err == nil {
		t.Fatal("accepted injected routes")
	}
}
