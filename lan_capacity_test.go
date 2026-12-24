package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func capacityRoutes(n int) []string {
	routes := make([]string, n)
	for i := range routes {
		routes[i] = fmt.Sprintf("10.78.%d.%d/32", i/256, i%256)
	}
	return routes
}

func TestLANCapacityManualAndBatch(t *testing.T) {
	n := testNet(t)
	p := nativeLANFixture()
	routes := capacityRoutes(1024)
	p["subnets"] = routes
	p["grants"] = M{testHostA: routes, testHostB: []string{routes[500]}}
	c, err := n.lanWanted(p, peerLANSnapshot("phone"), lanOff())
	if err != nil {
		t.Fatal(err)
	}
	if len(lanActiveSubnets(c)) != len(routes) {
		t.Fatal("lost destinations")
	}
	orig := n.exec
	var batch string
	n.exec = func(args []string, d time.Duration, strict bool, stdin string) (*RunResult, error) {
		switch strings.Join(args, " ") {
		case "iptables-restore --noflush --test", "iptables-restore --noflush":
			if len(stdin) > lanFirewallBytes || !strings.Contains(stdin, routes[1023]) {
				t.Fatal("incorrect firewall payload")
			}
			return &RunResult{}, nil
		case "ip -4 -batch -":
			if batch != "" || !strict {
				t.Fatal("multiple or unchecked batches")
			}
			batch = stdin
			return &RunResult{}, nil
		}
		return orig(args, d, strict, stdin)
	}
	if err = n.syncLAN(c, lanOff(), true); err != nil || batch != "" {
		t.Fatal("preview performed a write", err)
	}
	if err = n.syncLAN(c, lanOff(), false); err != nil {
		t.Fatal(err)
	}
	if strings.Count(batch, "rule add pref 67 ") != 1025 || strings.Count(batch, "rule add pref 69 ") != 1025 ||
		!strings.Contains(batch, "from 192.0.2.66 to "+routes[500]+" iif br1 unreachable\n") ||
		strings.Contains(batch, "from 192.0.2.66 to "+routes[501]+" ") {
		t.Fatal("missing guard or access broadened")
	}
}

func TestLANCapacityRejectBeforeWrite(t *testing.T) {
	n := testNet(t)
	fakeReadClient(t, n.Service)
	old := lanOff()
	writeTestJSON(t, n.path("lan-access.json"), old)
	p := nativeLANFixture()
	routes := capacityRoutes(12000)
	p["subnets"] = routes
	p["grants"] = M{testHostA: routes, testHostB: []string{}}
	for _, op := range []func(M) (M, error){n.lanPreview, n.changeLAN} {
		if _, err := op(p); err == nil || !strings.Contains(err.Error(), lanCapacityMessage) {
			t.Fatal("large request did not fail before execution", err)
		}
		if !netEqual(n.lanCurrent(), old) {
			t.Fatal("policy changed")
		}
		if _, err := os.Stat(n.path("lan-access-pending.json")); !os.IsNotExist(err) {
			t.Fatal("pending journal was created")
		}
	}
}

func TestLANCapacityWithdrawalAndRecovery(t *testing.T) {
	n := testNet(t)
	p := peerLANParams("phone")
	p["subnets"] = []string{"10.99.0.0/24"}
	p["grants"] = M{testHostA: p["subnets"]}
	routes := capacityRoutes(12000)
	old, err := n.lanWanted(p, peerLANSnapshot("phone", routes[:100]...), lanOff())
	if err != nil {
		t.Fatal(err)
	}
	reduced, err := lanRefreshedPolicy(old, M{"phone": routes[1:]})
	if err == nil || !gb(reduced, "capacity_warning") || lanRevision(old) != lanRevision(reduced) ||
		!slices.Equal(lanPeerDestinations(reduced, testHostA), routes[1:100]) {
		t.Fatal("revoked or new grants survived overflow", err)
	}
	safe, err := lanRefreshedPolicy(reduced, M{"!overflow": true})
	if err == nil || !gb(safe, "capacity_warning") || !slices.Equal(lanActiveSubnets(safe), []string{"10.99.0.0/24"}) {
		t.Fatal("unverifiable dynamic routes survived or manual access lost")
	}
	next, err := lanRefreshedPolicy(safe, M{"phone": routes[1:301]})
	if err != nil || gb(next, "capacity_warning") || len(lanActiveSubnets(next)) != 301 || lanRevision(next) != lanRevision(old) {
		t.Fatal("failed to restore verified subscription")
	}
}

func TestLANCapacityIntegration(t *testing.T) {
	r := newNativeFixture(t).r
	routes := capacityRoutes(1100)
	var table strings.Builder
	for _, p := range routes {
		fmt.Fprintf(&table, "%s dev opkgtun0\n", p)
	}
	r.exec = func(a []string, _ time.Duration, _ bool, _ string) (*RunResult, error) {
		if a[len(a)-1] == "main" {
			return &RunResult{}, nil
		}
		if a[len(a)-1] != "52" {
			t.Fatal(a)
		}
		return &RunResult{Stdout: table.String()}, nil
	}
	snap := peerLANSnapshot("source", routes...)
	if p, err := r.prefixes(snap, "-4"); err != nil || len(p) != len(routes) {
		t.Fatal(len(p), err)
	}
	writeTestJSON(t, filepath.Join(r.s.state, "lan-access.json"), M{"mode": "selected"})
	if p, err := r.prefixes(snap, "-4"); err != nil || len(p) != 0 {
		t.Fatal("selective LAN became global", err)
	}
}

func TestLANCapacityBatchError(t *testing.T) {
	var batch ipRuleBatch
	for _, r := range capacityRoutes(75) {
		batch.queue("add", "67", "from all to "+r+" iif br0"+lanSubnetLookup)
	}
	fail := errors.New("incomplete batch")
	calls := 0
	exec := func(a []string, _ time.Duration, strict bool, stdin string) (*RunResult, error) {
		calls++
		if !strict || !slices.Equal(a, []string{"ip", "-4", "-batch", "-"}) || strings.Count(stdin, "\n") != 75 {
			t.Fatal("unexpected command")
		}
		return nil, fail
	}
	if !errors.Is(batch.apply(exec, "-4"), fail) || calls != 1 {
		t.Fatal("partial batch retried or error hidden")
	}
	batch.queue("del", "67", "from all\nrule show")
	if batch.apply(exec, "-4") == nil || calls != 1 {
		t.Fatal("accepted a multiline selector")
	}
}
