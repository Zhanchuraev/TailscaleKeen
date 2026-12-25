package main

import (
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestStaleExecutableSameVersion(t *testing.T) {
	dir := t.TempDir()
	path, next := filepath.Join(dir, "current"), filepath.Join(dir, "next")
	for _, file := range []string{path, next} {
		if err := os.WriteFile(file, []byte("same version"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if staleExecutable(path, path) || !staleExecutable(path, next) || staleExecutable(next, dir) || staleExecutable(path, path+".missing") {
		t.Fatal("expected only a different, readable binary to trigger a warning")
	}
}

func TestNetworkGuardBeforeAfter(t *testing.T) {
	snap := M{"prefs": M{"RouteAll": true, "ExitNodeID": "example"}, "peers": []M{{
		"TailscaleIPs":  []string{"100.90.10.2", "fd7a:115c:a1e0::2"},
		"PrimaryRoutes": []string{"192.0.2.0/24"},
	}}}
	const v4 = "100.64.0.0/10 dev opkgtun1\n192.0.2.0/24 dev opkgtun1\ndefault dev opkgtun1\n"
	const v6 = "fd7a:115c:a1e0::/48 dev opkgtun1\n"
	tables := map[string]string{"-4": v4, "-6": v6}
	r := routerAt(&Service{tun: "opkgtun1"}, "/")
	r.exec = func(a []string, _ time.Duration, _ bool, _ string) (*RunResult, error) {
		if len(a) != 6 || strings.Join(a[2:], " ") != "route show table 52" {
			t.Fatal(a)
		}
		return &RunResult{Stdout: tables[a[1]]}, nil
	}
	g := clientNetworkGuard{routes: map[string][]netip.Prefix{}}
	for family, table := range tables {
		g.routes[family] = updatePaths(table, r.s.tun, family, updateDestinations(snap))
	}
	if len(g.routes["-4"]) != 3 || len(g.routes["-6"]) != 1 {
		t.Fatal(g)
	}
	if err := g.check(r, snap); err != nil {
		t.Fatal(err)
	}
	for _, broken := range []string{"", "default dev opkgtun1\n", strings.ReplaceAll(v4, "opkgtun1", "eth0"), strings.Replace(v4, "default", "unreachable default", 1), strings.Replace(v4, "192.0.2", "198.51.100", 1)} {
		tables["-4"] = broken
		if g.check(r, snap) == nil {
			t.Fatalf("missed loss with %q", broken)
		}
	}
	delete(peersOf(snap)[0], "PrimaryRoutes")
	if err := g.check(r, snap); err != nil {
		t.Fatal("withdrawn route should be ignored", err)
	}
	tables["-6"] = ""
	if g.check(r, snap) == nil {
		t.Fatal("missed lost IPv6 path")
	}
}
func TestNetworkGuardSkipsUnmanaged(t *testing.T) {
	s := &Service{tun: "opkgtun1"}
	if err := captureClientNetwork(s, nil).verify(s, nil); err != nil {
		t.Fatal(err)
	}
	if len(updateDestinations(M{"peers": []M{{"PrimaryRoutes": []string{"192.0.2.0/24"}}}})) > 0 {
		t.Fatal("routes not accepted")
	}
}

func TestNetworkGuardFirewallCoverage(t *testing.T) {
	const full = netfilterIPv4 | netfilterIPv6Filter | netfilterIPv6NAT
	for _, tt := range []struct {
		name          string
		before, after netfilterTables
		missing       []string
		want          string
	}{
		{"unmanaged", 0, 0, nil, ""},
		{"v4 only", netfilterIPv4, netfilterIPv4, nil, ""},
		{"additional coverage", netfilterIPv4, full, nil, ""},
		{"no data", netfilterIPv4, 0, nil, "проверить"},
		{"lost IPv6", full, netfilterIPv4, nil, "проверить"},
		{"unreadable IPv6 NAT", full, full &^ netfilterIPv6NAT, nil, "проверить"},
		{"missing rule", full, full, []string{"IPv4 ts-input"}, "восстановились"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := &Service{tun: "opkgtun0"}
			calls := 0
			g := clientNetworkGuard{firewall: captureFirewall(nil, s.tun, func(current M, tun string) ([]string, netfilterTables) {
				calls++
				if calls == 1 {
					return nil, tt.before
				}
				if current == nil || tun != s.tun {
					t.Fatal("wrong recheck input")
				}
				return tt.missing, tt.after
			})}
			err := g.check(routerAt(s, "/"), nfSnapshot(2, "iptables"))
			if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
				t.Fatalf("error %v, expected %q", err, tt.want)
			}
			if tt.before == 0 && calls != 1 {
				t.Fatal("unexpected check without baseline")
			}
		})
	}
	if captureFirewall(nil, "opkgtun0", func(M, string) ([]string, netfilterTables) { return []string{"preexisting"}, full }) != nil {
		t.Fatal("pre-existing gaps must not become new update requirements")
	}
}

func TestNetworkGuardRetriesUnknownFirewall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &Service{tun: "opkgtun0"}
		calls := 0
		g := clientNetworkGuard{firewall: captureFirewall(nil, s.tun, func(M, string) ([]string, netfilterTables) {
			calls++
			if calls == 2 {
				return nil, 0
			}
			return nil, netfilterIPv4
		})}
		start := time.Now()
		if err := g.verify(s, nfSnapshot(2, "iptables")); err != nil || calls != 3 || time.Since(start) != time.Second {
			t.Fatalf("unexpected retry result: calls=%d error=%v", calls, err)
		}
	})
}
