package main

import (
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestTrafficPathInput(t *testing.T) {
	input := func() M {
		return M{"source": "router", "destination": "Web.Example.ORG.", "protocol": "tcp", "port": float64(443)}
	}
	q, err := parseTrafficQuery(input())
	if err != nil || q.destination != "web.example.org" || q.port != 443 {
		t.Fatal(q, err)
	}
	for k, invalid := range map[string][]any{
		"destination": {"", "192.0.2.0/24", "bad;test.org", "127.0.0.1", "::ffff:127.0.0.1", "255.255.255.255", "fe80::1%br0", "*.example.org", "https://example.org", "x\n-y.org", "bad..example.org", "a@b.org", strings.Repeat("X", 64) + ".org", nil},
		"source":      {"", "br0", "127.0.0.1", "fe80::1", "10.0.0.2 iif br0", nil},
		"protocol":    {"", "TCP", "tcp -j", "icmp", nil},
		"port":        {"443", 0, 65536, 443.1, nil},
		"iif":         {"br0"},
	} {
		for _, v := range invalid {
			m := input()
			m[k] = v
			if _, err := parseTrafficQuery(m); err == nil {
				t.Errorf("accepted %s=%v", k, v)
			}
		}
	}
	row := routerClient{IP: "10.1.1.10", MAC: "02:11:22:33:44:55", Bridge: "br3"}
	if _, err := trafficSource([]routerClient{row, row}, row.IP); err == nil {
		t.Error("ambiguous device")
	}
	if _, err := trafficSource([]routerClient{row}, "10.1.1.2"); err == nil {
		t.Error("unlisted source")
	}
	row.Bridge = "eth0"
	if _, err := trafficSource([]routerClient{row}, row.IP); err == nil {
		t.Error("not a bridge")
	}
}

func TestTrafficPathResolution(t *testing.T) {
	v6 := netip.MustParseAddr("2001:db8::1")
	calls := 0
	lookup := func(ctx context.Context, network, name string) ([]netip.Addr, error) {
		calls++
		if _, ok := ctx.Deadline(); !ok || network != "ip" || name != "www.example.org." {
			t.Fatal(network, name)
		}
		a := netip.MustParseAddr("192.0.2.1")
		out := []netip.Addr{netip.MustParseAddr("::1"), netip.MustParseAddr("::ffff:192.0.2.1")}
		for range 10 {
			out = append(out, a)
			a = a.Next()
		}
		return append(out, v6), nil
	}
	r, total, err := trafficAddresses(t.Context(), "www.example.org", lookup)
	if err != nil || len(r) != 8 || total != 11 || !slices.Contains(r, v6) || !r[0].Is4() {
		t.Fatal(r, total, err)
	}
	r, total, err = trafficAddresses(t.Context(), v6.String(), lookup)
	if err != nil || len(r) != 1 || total != 1 || calls != 1 || r[0] != v6 {
		t.Fatal(r, total, err, calls)
	}
	if _, _, err := trafficAddresses(t.Context(), "www.example.org", func(context.Context, string, string) ([]netip.Addr, error) { return nil, context.DeadlineExceeded }); err == nil {
		t.Error("expected DNS failure")
	}
}

func TestTrafficPathPermissions(t *testing.T) {
	owner := routerClient{IP: "192.168.10.3", MAC: "02:11:22:33:44:55", Bridge: "br1"}
	row := owner.IP + " " + owner.MAC
	prefix := "10.0.0.0/24"
	ip := netip.MustParseAddr("10.0.0.2")
	q := trafficQuery{protocol: "tcp", port: 443}
	now := time.Date(2026, 1, 5, 21, 0, 0, 0, time.UTC) // Tuesday at midnight, local UTC+03
	c := M{"mode": "selected", "bridges": []string{"br1"}, "device_bridges": M{row: "br1"}, "devices": []string{row}, "subnets": []string{prefix}, "grants": M{row: []string{prefix}}}
	check := func(want, cause string) {
		t.Helper()
		a, r := (&trafficGrants{c: c, source: owner}).permission(ip, q, now)
		if a != want || r != cause {
			t.Fatalf("got %s %s, expected %s %s", a, r, want, cause)
		}
	}
	check("allowed", "")
	c["limits"] = M{row: M{"protocol": "tcp", "ports": "80,440-443", "schedule": M{"days": "1", "start": "23:30", "end": "00:30", "offset": "+03:00"}}}
	check("allowed", "")
	q.protocol = "udp"
	check("denied", "port")
	q.protocol = "tcp"
	q.port = 444
	check("denied", "port")
	q.port = 80
	now = now.Add(30 * time.Minute)
	check("denied", "schedule")
	c["limits"] = M{row: "invalid"}
	check("unknown", "limited")
	c["device_modes"] = M{row: "deny"}
	check("denied", "blocked")
	owner.MAC = "02:aa:bb:cc:dd:ee"
	check("denied", "no_grant")
	owner.MAC = "02:11:22:33:44:55"
	c = M{"mode": "all", "bridges": []string{"br1"}, "lan_sources_by_bridge": M{"br1": []string{"192.168.10.0/24"}}, "subnets": []string{prefix}}
	check("allowed", "")
	owner.Bridge = "br2"
	check("denied", "no_grant")
	owner.Bridge = "br1"
	c = M{"mode": "selected", "bridge": "br1", "devices": []string{row}, "device_modes": M{row: "all"}, "peer_routes": M{"*": []string{prefix}}}
	check("allowed", "")
	ip = netip.MustParseAddr("2001:db8::2")
	check("unknown", "")
	owner = routerClient{}
	check("router", "")
}

func TestTrafficPathFIB(t *testing.T) {
	ip := netip.MustParseAddr("10.1.1.1")
	row := routerClient{IP: "192.168.1.23", Bridge: "br0"}
	read := func(args ...string) (string, bool) {
		if strings.Join(args, " ") != "-4 route get 10.1.1.1 from 192.168.1.23 iif br0" {
			t.Fatal(args)
		}
		return "10.1.1.1 from 192.168.1.23 via 192.168.1.1 dev eth2 table 1001\n    cache iif br0", true
	}
	got := lookupTraffic(read, row, ip)
	if got.mode != "forward" || got.dev != "eth2" || got.table != "1001" || got.gateway != "192.168.1.1" {
		t.Fatal(got)
	}
	if lookupTraffic(read, row, netip.MustParseAddr("2001:db8::5")).mode != "unavailable" {
		t.Fatal("IPv6 for an IPv4 client")
	}
	for _, raw := range []string{"", "10.0.0.1 dev br0", "10.1.1.1 dev unsafe;dev", "unreachable 10.1.1.1 dev br0", "10.1.1.1 dev br0 linkdown"} {
		if lookupTraffic(func(...string) (string, bool) { return raw, true }, row, ip).mode != "unavailable" {
			t.Fatal(raw)
		}
	}
	table := "default via 203.0.113.1 dev eth2\n10.1.0.0/16 dev br1\n10.1.1.0/24 dev opkgtun0"
	if trafficPolicyRoute(table, ip).device != "opkgtun0" || trafficPolicyRoute(table+"\n10.1.1.0/24 dev br2", ip).device != "" || trafficPolicyRoute(table+"\nunreachable 10.1.1.1", ip).device != "" {
		t.Fatal("policy selection")
	}
}

func TestTrafficPathPeers(t *testing.T) {
	ip := netip.MustParseAddr("10.2.3.4")
	exit := M{"ID": "ex", "Online": true, "HostName": "exit", "ExitNodeOption": true, "ExitNode": true, "AllowedIPs": []string{"0.0.0.0/0"}}
	p1 := M{"ID": "a", "Online": true, "HostName": "A", "AllowedIPs": []string{"10.2.3.0/24", "10.0.0.0/8"}}
	p2 := M{"ID": "b", "Online": false, "HostName": "B", "PrimaryRoutes": []string{"10.2.3.0/24"}}
	snap := M{"prefs": M{"ControlURL": "https://controller.example.org", "RouteAll": true, "ExitNodeID": "ex", "ExitNodeAllowLANAccess": true}, "online": true, "backend_state": "Running", "self": M{"ID": "r"}, "peers": []M{p1, p2, exit}}
	e := trafficEvidence{snapshot: snap, tun: "opkgtun0", source: routerClient{Policy: "p1", IP: "192.168.20.1", Online: true}}
	read := func(args ...string) (string, bool) {
		switch args[len(args)-1] {
		case "main":
			return "10.2.3.0/24 dev ztx1", true
		case "52":
			return "10.0.0.0/8 dev opkgtun0", true
		case "123":
			return "default dev eth1", true
		default:
			t.Fatal(args)
			return "", false
		}
	}
	e.collect(read, M{"p1": M{"description": "Office", "table4": 123}}, []netip.Addr{ip})
	v := e.describe(ip, trafficLookup{dev: "ztx1", mode: "forward"}, "unknown", "")
	if v["peer"] != "B" || v["peer_online"] != false || v["policy"] != "Office" || v["policy_table"] != "123" || v["policy_dev"] != "eth1" || v["kind"] != "other" {
		t.Fatal(v)
	}
	for _, n := range []string{"overlap", "zerotier", "multiple", "other_path", "not_installed", "peer_offline", "policy_differs"} {
		if !slices.Contains(strList(v["notes"]), n) {
			t.Fatal(n, v)
		}
	}
	v = e.describe(netip.MustParseAddr("203.0.113.77"), trafficLookup{dev: e.tun}, "allowed", "")
	if v["peer"] != "exit" || v["kind"] != "exit" {
		t.Fatal(v)
	}
	p1["PrimaryRoutes"] = []string{"10.2.3.0/24"}
	e.source.Policy = ""
	e.collect(read, nil, []netip.Addr{ip})
	v = e.describe(ip, trafficLookup{dev: e.tun}, "unknown", "")
	if v["peer"] != "" || v["peer_online"] != nil || v["kind"] != "tailscale" {
		t.Fatal("picked arbitrary owner", v)
	}
}

func TestTrafficPathProviders(t *testing.T) {
	raw := "1: eth2@eth0 inet 192.0.2.3/24 scope global eth2\n2: ppp1 inet 198.51.100.12 peer 203.0.113.1/32 scope global ppp1"
	rows := M{
		"WAN":  M{"global": true, "connected": "yes", "address": "192.0.2.3", "description": "ISP\n A", "token": "private"},
		"PPP":  M{"global": true, "connected": true, "address": "198.51.100.12", "interface-name": "Backup"},
		"Peer": M{"global": true, "connected": true, "address": "203.0.113.1", "description": "Peer"},
	}
	names := trafficProviders(raw, rows)
	if len(names) != 2 || names["eth2"] != "ISP A" || names["ppp1"] != "Backup" {
		t.Fatal(names)
	}
	if trafficProviders(raw+"\n3: eth3 inet 192.0.2.3/24", rows)["eth2"] != "" {
		t.Fatal("duplicate device address")
	}
	rows["WAN2"] = rows["WAN"]
	gm(rows, "PPP")["connected"] = false
	if got := trafficProviders(raw, rows); got["eth2"] != "" || got["ppp1"] != "" {
		t.Fatal("ambiguous or disconnected WAN", got)
	}
	ip := netip.MustParseAddr("203.0.113.7")
	e := trafficEvidence{snapshot: M{"online": true}, source: routerClient{IP: "192.168.10.8", Policy: "Work", Online: true},
		tun: "opkgtun0", providers: names, policyTable: "111", policyRoutes: "default dev eth2\n203.0.113.0/24 via 203.0.113.1 dev ppp1"}
	v := e.describe(ip, trafficLookup{dev: "eth2", gateway: "192.0.2.1"}, "unknown", "")
	if v["provider"] != "ISP A" || v["policy_provider"] != "Backup" || v["policy_prefix"] != "203.0.113.0/24" || v["policy_gateway"] != "203.0.113.1" || !slices.Contains(strList(v["notes"]), "policy_differs") {
		t.Fatal(v)
	}
	e.policyRoutes += "\n203.0.113.0/24 dev eth2"
	v = e.describe(ip, trafficLookup{dev: "eth2"}, "unknown", "")
	if v["policy_provider"] != "" || v["policy_dev"] != "" || v["policy_prefix"] != "" || !slices.Contains(strList(v["notes"]), "policy_unknown") {
		t.Fatal(v)
	}
}

// All commands in this end-to-end fixture are synthetic. No external
// hostname, router API or operating system route is queried.
func TestTrafficPathService(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	scripts := map[string]string{
		"ndmc": "[ \"$*\" = '-c show ip hotspot' ] || exit 1\nprintf '%s\\n' 'host:' '    mac: 02:11:22:33:44:55' '    ip: 192.168.10.8' '    interface:' '        id: Bridge2' '    active: yes'\n",
		"ip": `case "$*" in
   "-4 route get 10.1.1.1 from 192.168.10.8 iif br2") echo "10.1.1.1 from 192.168.10.8 dev opkgtun0 table 52";;
   "-4 route show table main") echo "192.168.10.0/24 dev br2";;
   "-4 route show table 52") echo "10.1.1.0/24 dev opkgtun0";;
   *) exit 1;;
   esac
`,
	}
	for name, script := range scripts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	snap := M{"online": true, "prefs": M{"RouteAll": true}, "monitor_epoch": "abc", "peers": []M{{"ID": "peer", "Online": true, "HostName": "office", "PrimaryRoutes": []string{"10.1.1.0/24"}}}}
	s := &Service{state: dir, tun: "opkgtun0", ts: &Tailscale{cache: snap, cached: time.Now()}}
	q := M{"source": "192.168.10.8", "destination": "10.1.1.1", "protocol": "tcp", "port": 443}
	v, err := s.checkTrafficPath(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	paths := nativeMaps(v["paths"])
	if len(paths) != 1 || paths[0]["peer"] != "office" || paths[0]["kind"] != "tailscale" || paths[0]["lookup"] != "forward" || v["epoch"] != "abc" || len(strList(paths[0]["notes"])) > 0 {
		t.Fatal(v)
	}
	q["source"] = "192.168.10.9"
	if _, err = s.checkTrafficPath(t.Context(), q); err == nil || err.Error() != "invalid_source" {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = s.checkTrafficPath(ctx, q); err == nil {
		t.Error("canceled")
	}
}
