package main

import (
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Stand-in commands are isolated to the test directory; no installed
// Tailscale client, network configuration or public resolver is used.
func recoveryRouteFixture(t *testing.T) (*Service, M, M) {
	t.Helper()
	s := NewService(t.TempDir())
	t.Setenv("ROUTE_TEST_DIR", s.state)
	t.Setenv("PATH", s.state+":"+os.Getenv("PATH"))
	s.ts.bin = filepath.Join(s.state, "fake-tailscale")
	files := map[string]string{
		"ip": `#!/bin/sh
case "$*" in
 '-4 -o addr show') echo '1: br0 inet 192.168.10.1/24 scope global br0' ;;
 '-4 route show table all') echo '192.168.10.0/24 dev br0 scope link' ;;
 *) exit 1 ;;
esac
`,
		"fake-tailscale": `#!/bin/sh
cd "$ROUTE_TEST_DIR" || exit 1
case "$*" in
 'status --json') echo '{"BackendState":"Running","Self":{"ID":"123","Online":true,"TailscaleIPs":["100.65.0.17"]},"Peer":{}}' ;;
 'debug prefs') cat prefs ;;
 set*) echo "$*" >> writes
       [ ! -f fail ] || exit 1
       cp result prefs ;;
 *) exit 1 ;;
esac
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(s.state, name), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	prefs := M{"ControlURL": "https://controller.example.test", "WantRunning": true,
		"AppConnector":    M{"Advertise": false},
		"AdvertiseRoutes": []string{"192.168.10.0/24", "8.8.8.8/32", "fd00:2::/64", "0.0.0.0/0", "::/0"}}
	writeTestJSON(t, filepath.Join(s.state, "prefs"), prefs)
	prefs["AdvertiseRoutes"] = append(prefs["AdvertiseRoutes"].([]string), "1.1.1.1/32")
	writeTestJSON(t, filepath.Join(s.state, "result"), prefs)
	snap, err := s.ts.snapshot(true)
	if err != nil {
		t.Fatal(err)
	}
	cfg := M{"realm": lanPeerRealm(snap), "enabled": true, "entries": []string{"1.1.1.1/32"}, "owned": []string{"1.1.1.1/32"}}
	return s, snap, cfg
}

func TestRecoveryRouteOnlyRestoresOwned(t *testing.T) {
	s, snap, cfg := recoveryRouteFixture(t)
	if got := s.recoveryRouteCheck(snap); got != "off" {
		t.Fatal(got)
	}
	writeTestJSON(t, s.publicPath(snap), cfg)
	if got := s.recoveryRouteCheck(snap); got != "missing" {
		t.Fatal(got)
	}
	s.profileGate.Lock()
	defer s.profileGate.Unlock()
	s.jobs.lock.Lock()
	defer s.jobs.lock.Unlock()
	if err := withOpLock(s.state, func() error { return s.recoveryRouteRepair(snap) }); err != nil {
		t.Fatal(err)
	}
	after, err := s.ts.snapshot(true)
	if err != nil || s.recoveryRouteCheck(after) != "ok" || s.recoveryRouteRepair(after) == nil || !netEqual(readJSON(s.publicPath(snap)), cfg) {
		t.Fatal("repair was not verified or receipt changed", err)
	}
	out, err := os.ReadFile(filepath.Join(s.state, "writes"))
	if err != nil || string(out) != "set --advertise-routes=1.1.1.1/32,192.168.10.0/24,8.8.8.8/32,fd00:2::/64,0.0.0.0/0,::/0\n" {
		t.Fatalf("manual or exit routes changed: %q, %v", out, err)
	}
}

func TestRecoveryRouteIdentity(t *testing.T) {
	s, snap, cfg := recoveryRouteFixture(t)
	writeTestJSON(t, s.publicPath(snap), cfg)
	id := s.recoveryRouteIdentity(snap)
	p := gm(snap, "prefs")
	p["AdvertiseRoutes"] = []string{"::/0", "0.0.0.0/0", "8.8.8.8/32", "fd00:2::/64", "192.168.10.0/24"}
	if id == "" || s.recoveryRouteIdentity(snap) != id {
		t.Fatal("CLI ordering changed recovery identity")
	}
	cfg["entries"] = []string{"1.1.1.1/32", "8.8.4.4/32"}
	writeTestJSON(t, s.publicPath(snap), cfg)
	next := s.recoveryRouteIdentity(snap)
	if next == "" || next == id {
		t.Fatal("publication change did not invalidate earlier samples")
	}
	p["AdvertiseRoutes"] = nil
	snap["exit_advertised"] = false
	if s.recoveryRouteIdentity(snap) == next || s.recoveryRouteCheck(snap) != "missing" {
		t.Fatal("complete loss did not invalidate earlier samples")
	}
	p["AdvertiseRoutes"] = []string{"1.1.1.1/32"}
	if s.recoveryRouteIdentity(snap) != "" {
		t.Fatal("recovered route still tracked as missing")
	}
}

func TestRecoveryRouteUnknownWriteRemainsPending(t *testing.T) {
	s, snap, cfg := recoveryRouteFixture(t)
	writeTestJSON(t, s.publicPath(snap), cfg)
	path := filepath.Join(s.state, "result")
	ambiguous := readJSON(path)
	ambiguous["AdvertiseRoutes"] = []string{"8.8.4.4/32"}
	writeTestJSON(t, path, ambiguous)
	if s.recoveryRouteRepair(snap) == nil || gm(readJSON(s.publicPath(snap)), "pending") == nil {
		t.Fatal("unknown write did not retain the recovery record")
	}
	if s.recoveryRouteCheck(snap) != "conflict" || s.recoveryRouteRepair(snap) == nil {
		t.Fatal("pending publication was retried")
	}
	out, err := os.ReadFile(filepath.Join(s.state, "writes"))
	if err != nil || strings.Count(string(out), "set ") != 1 {
		t.Fatal("expected only one attempt", err)
	}
}

func TestRecoveryRouteIncompletePrefs(t *testing.T) {
	s, snap, cfg := recoveryRouteFixture(t)
	writeTestJSON(t, s.publicPath(snap), cfg)
	path := filepath.Join(s.state, "prefs")
	prefs := readJSON(path)
	prefs["AdvertiseRoutes"] = nil
	writeTestJSON(t, path, prefs)
	empty, err := s.ts.snapshot(true)
	if err != nil {
		t.Fatal(err)
	}
	record, state := s.recoveryRouteRecord(empty)
	if state != "missing" {
		t.Fatalf("explicit null did not identify lost routes: %s", state)
	}
	delete(prefs, "AdvertiseRoutes")
	writeTestJSON(t, path, prefs)
	incomplete, err := s.ts.snapshot(true)
	if err != nil {
		t.Fatal(err)
	}
	if _, present := gm(incomplete, "prefs")["AdvertiseRoutes"]; present ||
		s.recoveryRouteCheck(incomplete) != "unavailable" || s.recoveryRouteRepair(incomplete) == nil {
		t.Fatal("omitted field treated as empty routes")
	}
	if _, err := s.applyPublicMode(record, true); err == nil ||
		fileExists(filepath.Join(s.state, "writes")) || !netEqual(readJSON(s.publicPath(snap)), cfg) {
		t.Fatal("incomplete final prefs allowed a route change")
	}
}

func TestRecoveryRouteRejectsAmbiguousState(t *testing.T) {
	for _, name := range []string{"pending", "disabled", "expired", "foreign-profile", "unknown-owner", "duplicate", "private", "app-connector", "malformed", "manual-overlap", "peer-overlap", "half-exit", "inactive", "changed-prefs", "new-session"} {
		t.Run(name, func(t *testing.T) {
			s, snap, cfg := recoveryRouteFixture(t)
			p := gm(snap, "prefs")
			want := "conflict"
			switch name {
			case "pending":
				cfg["pending"] = M{"owned": []string{"9.9.9.9/32"}}
			case "disabled":
				cfg["enabled"] = false
				want = "off"
			case "expired":
				gm(snap, "self")["Expired"] = true
				want = "unavailable"
			case "foreign-profile":
				cfg["realm"] = "other"
				want = "unavailable"
			case "unknown-owner":
				cfg["entries"] = []string{"9.9.9.9/32"}
				want = "missing"
			case "duplicate":
				cfg["owned"] = []string{"1.1.1.1/32", "1.1.1.1/32"}
			case "private":
				cfg["owned"] = []string{"192.168.2.0/24"}
				want = "unavailable"
			case "app-connector":
				p["AppConnector"] = M{"Advertise": true}
			case "malformed":
				p["AdvertiseRoutes"] = []any{123}
				want = "unavailable"
			case "manual-overlap":
				p["AdvertiseRoutes"] = append(strList(p["AdvertiseRoutes"]), "1.1.1.0/24")
			case "peer-overlap":
				snap["peers"] = []M{{"AllowedIPs": []string{"1.1.1.0/24"}}}
			case "half-exit":
				p["AdvertiseRoutes"] = []string{"0.0.0.0/0"}
			case "inactive":
				p["WantRunning"] = false
				want = "unavailable"
			case "changed-prefs", "new-session":
				path := filepath.Join(s.state, "prefs")
				next := readJSON(path)
				if name == "changed-prefs" {
					next["RouteAll"] = true
				} else {
					next["ControlURL"] = "https://other.example.test"
				}
				writeTestJSON(t, path, next)
				want = "missing"
			}
			writeTestJSON(t, s.publicPath(snap), cfg)
			if got := s.recoveryRouteCheck(snap); got != want {
				t.Fatalf("expected %s, got %s", want, got)
			}
			if s.recoveryRouteRepair(snap) == nil || fileExists(filepath.Join(s.state, "writes")) || !netEqual(readJSON(s.publicPath(snap)), cfg) {
				t.Fatal("unsafe repair")
			}
		})
	}
}

func TestRecoveryRouteProofRechecksDNSAndPolicy(t *testing.T) {
	dns := func(_ context.Context, network, host string) ([]netip.Addr, error) {
		if network != "ip4" || host != "media.example.test." {
			t.Errorf("unexpected lookup %s %s", network, host)
		}
		return []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("9.9.9.9")}, nil
	}
	cfg := M{"owned": []string{"1.1.1.1/32"}, "catalog": []any{
		M{"kind": "list", "enabled": true, "entries": []string{"media.example.test"}, "policy": "policy:Office", "name": "media"},
	}, "policies": M{"policy:Office": []string{"1.1.1.1/32"}}}
	if err := recoveryRouteProof(cfg, nil, dns); err != nil {
		t.Fatal(err)
	}
	cfg["policies"] = M{}
	if recoveryRouteProof(cfg, nil, dns) == nil {
		t.Fatal("lost egress policy accepted")
	}
	cfg = M{"entries": []string{"media.example.test"}, "owned": []string{"8.8.8.8/32"}}
	if recoveryRouteProof(cfg, nil, dns) == nil {
		t.Fatal("obsolete DNS destination accepted")
	}
}

func TestRecoveryRouteFailedWriteKeepsReceipt(t *testing.T) {
	s, snap, cfg := recoveryRouteFixture(t)
	writeTestJSON(t, s.publicPath(snap), cfg)
	writeTestJSON(t, filepath.Join(s.state, "fail"), M{})
	if s.recoveryRouteRepair(snap) == nil || !netEqual(readJSON(s.publicPath(snap)), cfg) {
		t.Fatal("unconfirmed change accepted")
	}
	out, err := os.ReadFile(filepath.Join(s.state, "writes"))
	if err != nil || strings.Count(string(out), "set ") != 1 {
		t.Fatal("expected one attempt", err)
	}
}

func TestRecoveryRoutePolicyReadOnly(t *testing.T) {
	s := NewService(t.TempDir())
	body := []string{"-A " + listChain + " -m comment --comment " + listTag + " -j RETURN"}
	digest := policyRevision(M{"rules": body})
	chain := "-N " + listChain + "\n" + body[0] + "\n"
	current := chain + "-A PREROUTING " + listJump(s.tun) + "\n"
	n := &networkRuntime{Service: s, exec: func(args []string, _ time.Duration, _ bool, input string) (*RunResult, error) {
		if strings.Join(args, " ") != "iptables -w -t mangle -S" || input != "" {
			t.Fatalf("unexpected firewall operation: %v", args)
		}
		return &RunResult{Stdout: current}, nil
	}}
	change := &listChange{n: n, before: body, after: body, old: M{"rules": digest}}
	if !recoveryPolicyReady(nil, "") || recoveryPolicyReady(nil, digest) ||
		!recoveryPolicyReady(change, digest) || recoveryPolicyReady(change, "") {
		t.Fatal("wrong policy or ownership decision")
	}
	for _, current = range []string{chain, "-P PREROUTING ACCEPT\n", current + body[0] + "\n"} {
		if recoveryPolicyReady(change, digest) {
			t.Fatal("firewall drift accepted")
		}
	}
}

func TestRecoveryRouteRefusesNewPolicyReceipt(t *testing.T) {
	s, snap, cfg := recoveryRouteFixture(t)
	writeTestJSON(t, s.publicPath(snap), cfg)
	record, state := s.recoveryRouteRecord(snap)
	if state != "missing" {
		t.Fatal(state)
	}
	// A policy marker appeared between the first check and the write. A
	// regular apply would remove this marker. Recovery must leave it alone.
	marker := filepath.Join(s.state, listOwnerFile)
	prior := M{"realm": lanPeerRealm(snap), "tun": s.tun}
	writeTestJSON(t, marker, prior)
	if err := os.WriteFile(filepath.Join(s.state, "iptables"), []byte("#!/bin/sh\necho '-P PREROUTING ACCEPT'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.applyPublicMode(record, true); err == nil || !netEqual(readJSON(marker), prior) ||
		fileExists(filepath.Join(s.state, "writes")) || !netEqual(readJSON(s.publicPath(snap)), cfg) {
		t.Fatal("repair changed policy or advertisements")
	}
}
