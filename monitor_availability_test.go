package main

import (
	"context"
	"net"
	"net/netip"
	"syscall"
	"testing"
)

func TestObservabilityInterruptions(t *testing.T) {
	peer := M{"ID": "p1", "Online": true, "HostName": "Printer", "PrimaryRoutes": []string{"10.12.0.0/24", "8.8.8.8/32"}}
	snap := eventsFixture(peer)
	var h monitorHistory
	at := int64(1800000000)
	sample := func() { at += 60; h.presence.sample(at, snap); h.observeAvailability(at, snap) }
	sample()
	peer["Online"] = false
	sample()
	if len(h.presence.subnets.rows) != 0 {
		t.Fatal("unconfirmed event")
	}
	peer["Online"] = true
	sample()
	for i := 0; i < 3; i++ {
		peer["Online"] = false
		sample()
		sample()
		if h.presence.availability(at)["losses"].([]M)[0]["open"] != true {
			t.Fatal("missing open loss")
		}
		peer["Online"] = true
		sample()
		sample()
	}
	if !h.events.issues[monitorSignal{"peer_unstable", "p1"}].confirmed {
		t.Fatal("unstable peer not reported")
	}
	v := h.presence.availability(at)
	losses := v["losses"].([]M)
	gaps := v["subnets"].([]subnetGap)
	if len(losses) != 3 || len(gaps) != 3 || gaps[0].Recovered-gaps[0].At != 120 || gaps[0].Reason != "offline" || losses[0]["recovered"] != gaps[0].Recovered {
		t.Fatal(v)
	}
	for i := 0; i < 61; i++ {
		sample()
	}
	if h.events.count() != 0 {
		t.Fatal("old warning")
	}
	snap["peers"] = []M{}
	sample()
	sample()
	if h.presence.subnets.rows[3].Reason != "hidden" {
		t.Fatal("hidden peer")
	}
	snap["peer_list_complete"] = false
	sample()
	snap["peer_list_complete"] = true
	snap["peers"] = []M{peer}
	sample()
	sample()
	gap := h.presence.subnets.rows[3]
	if !gap.Interrupted || gap.Recovered != 0 {
		t.Fatal("inferred recovery across gap")
	}
	peer["PrimaryRoutes"] = []string{}
	snap["peers"] = []M{peer, {"ID": "p2", "Online": true, "PrimaryRoutes": []string{"10.12.0.0/24"}}}
	sample()
	sample()
	if len(h.presence.subnets.rows) != 4 {
		t.Fatal("seamless failover counted as loss")
	}
}

func TestObservabilityRecoveryReport(t *testing.T) {
	const now int64 = 1800000000
	source := eventsFixture(M{"ID": "reader"}, M{"ID": "shared"})
	reader := eventsFixture(M{"ID": "mine"}, M{"ID": "shared"})
	reader["self"] = M{"ID": "reader"}
	var svc Service
	h := &svc.monitor.history
	h.realm = monitorRealm(source)
	h.presence.paths.add(pathTransition{now - 300, "shared", "online", "offline"})
	h.presence.rows = []visibilityEvent{{At: now - 120, Node: presenceCode("shared"), Before: "offline", After: "online", Seconds: 180}}
	if svc.pathHistory(source, "reader", now).Recovered != nil {
		t.Fatal("changed legacy format")
	}
	r := svc.pathHistoryWithRecovery(source, "reader", now, true)
	decoded, err := decodePathHistory(jsonBytes(r), reader, "mine", now)
	if err != nil || len(nativeMaps(decoded["rows"])) != 1 || nativeMaps(decoded["rows"])[0]["recovered"] != now-120 {
		t.Fatal(r, err)
	}
	for _, bad := range [][]int64{{now - 350}, {now + 1}, {0, 0}} {
		r.Recovered = bad
		if _, err = decodePathHistory(jsonBytes(r), reader, "mine", now); err == nil {
			t.Fatal("invalid recovery")
		}
	}
}

func TestSubnetHAService(t *testing.T) {
	snap, routing, r, row := haSetup()
	c := subnetHAConfig{Revision: "revision"}
	b := M{"action": "set", "epoch": monitorEpoch(snap), "revision": c.Revision, "primary": r.Primary, "backup": r.Backup, "prefix": r.Prefix, "target": r.Target, "auto": r.Auto, "same_site": true}
	for _, port := range []any{"0", "-1", "1.5", "080", "65536", "", 443, nil} {
		b["port"] = port
		if _, err := haEdit(c, b, snap, routing); err == nil {
			t.Fatal(port)
		}
	}
	b["port"] = "443"
	out, err := haEdit(c, b, snap, routing)
	if err != nil || out.Rules[0].Port != 443 {
		t.Fatal(out, err)
	}
	r = out.Rules[0]
	var a subnetHARuntime
	a.bind("realm")
	var e monitorEvents
	a.observe(&e, 100, r.inspect(snap, routing), snap, "connected")
	row["online"] = false
	a.observe(&e, 160, r.inspect(snap, routing), snap, "")
	row["online"] = true
	row["via"] = "p2"
	a.observe(&e, 220, r.inspect(snap, routing), snap, "refused")
	a.observe(&e, 280, r.inspect(snap, routing), snap, "timeout")
	if !e.issues[monitorSignal{"ha_probe", r.Prefix}].confirmed {
		t.Fatal("missing failure")
	}
	a.observe(&e, 340, r.inspect(snap, routing), snap, "connected")
	w := a.watches[r.Prefix]
	if w.Route.Since != 160 || w.Route.Recovered != 220 || w.From != "p1" || w.To != "p2" || w.Checked != 220 || w.Result != "refused" || w.Service.Recovered-w.Service.Since != 120 {
		t.Fatal(w)
	}
	a.bind("new")
	if len(a.watches) != 0 {
		t.Fatal("profile leak")
	}
	ip := netip.MustParseAddr("fd00:1::1")
	addr := &net.IPAddr{IP: ip.AsSlice()}
	req := []byte{128, 0, 0, 0, 1, 2, 3, 4}
	ans := []byte{129, 0, 1, 2, 1, 2, 3, 4}
	if !haReply6(ans, req, addr, ip) || haReply6(ans, req, addr, ip.Next()) || haReply6(ans[:7], req, addr, ip) {
		t.Fatal("IPv6 reply")
	}
	ans[6]++
	if haReply6(ans, req, addr, ip) {
		t.Fatal("stale packet")
	}
	if haNetworkError(context.Background(), syscall.ECONNREFUSED) != "refused" {
		t.Fatal("refusal")
	}
	if haSource(M{"TailscaleIPs": []string{"fd00::1", "100.64.1.1", "fd7a:115c:a1e0::3"}}, true).String() != "fd7a:115c:a1e0::3" {
		t.Fatal("source")
	}
}
