package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func eventsFixture(peers ...M) M {
	return M{
		"self":          M{"ID": "mine", "HostName": "Router"},
		"backend_state": "Running", "online": true,
		"prefs": M{"RouteAll": true, "WantRunning": true},
		"peers": peers, "health": []any{},
	}
}

func eventsTime(minutes int) time.Time {
	return time.Date(2026, 1, 1, 0, minutes, 0, 0, time.UTC)
}

func expectEventKinds(t *testing.T, e *monitorEvents, kinds ...string) {
	t.Helper()
	got, _ := e.lists(eventsTime(60))
	if len(kinds) != len(got) {
		t.Fatalf("want %v, got %v", kinds, got)
	}
	for i, k := range kinds {
		if got[i]["kind"] != k || got[i]["state"] != "problem" {
			t.Fatalf("want %v, got %v", kinds, got)
		}
	}
}

func TestMonitorEventsPeersAndRecovery(t *testing.T) {
	var e monitorEvents
	peer := M{"ID": "p1", "HostName": "Laptop", "Online": false}
	snap := eventsFixture(peer)
	e.observe(eventsTime(0), snap, nil)
	e.observe(eventsTime(1), snap, nil)
	expectEventKinds(t, &e)
	peer["Online"] = true
	e.observe(eventsTime(2), snap, nil)
	peer["Online"] = false
	e.observe(eventsTime(3), snap, nil)
	e.observe(eventsTime(3), snap, nil)
	expectEventKinds(t, &e)
	peer["Online"] = true
	e.observe(eventsTime(4), snap, nil)
	peer["Online"] = false
	e.observe(eventsTime(5), snap, nil)
	peer["HostName"] = "New name"
	e.observe(eventsTime(6), snap, nil)
	e.observe(eventsTime(7), snap, nil)
	a, h := e.lists(eventsTime(8))
	if len(a) != 1 || a[0]["subject"] != "Laptop" || a[0]["duration"] != int64(180) || len(h) != 1 {
		t.Fatal(a, h)
	}
	a[0]["subject"] = "mutated"
	h[0]["subject"] = "mutated"
	peer["Online"] = true
	e.observe(eventsTime(8), snap, nil)
	e.observe(eventsTime(9), snap, nil)
	a, h = e.lists(eventsTime(9))
	if len(a) != 0 || len(h) != 2 || h[0]["state"] != "recovered" || h[0]["subject"] != "Laptop" || h[1]["subject"] != "Laptop" || h[0]["duration"] != int64(180) || h[1]["at"] != eventsTime(5).Unix() {
		t.Fatal(a, h)
	}
}

func TestMonitorEventsConnectionScope(t *testing.T) {
	var e monitorEvents
	peer := M{"ID": "p1", "Online": true, "PrimaryRoutes": []string{"10.12.0.0/16"}}
	snap := eventsFixture(peer)
	e.observe(eventsTime(0), snap, nil)
	e.observe(eventsTime(1), nil, nil)
	e.observe(eventsTime(2), nil, nil)
	expectEventKinds(t, &e, "snapshot")
	snap["online"], peer["Online"] = false, false
	e.observe(eventsTime(3), snap, nil)
	e.observe(eventsTime(4), snap, nil)
	expectEventKinds(t, &e, "self")
	snap["online"] = true
	e.observe(eventsTime(5), snap, nil)
	e.observe(eventsTime(6), snap, nil)
	expectEventKinds(t, &e, "peer")
	snap["peers"] = []M{}
	e.observe(eventsTime(7), snap, nil)
	expectEventKinds(t, &e)
	snap["backend_state"] = "Stopped"
	gm(snap, "prefs")["WantRunning"] = false
	e.observe(eventsTime(8), snap, nil)
	e.observe(eventsTime(9), snap, nil)
	a, h := e.lists(eventsTime(10))
	// Disappearance from the network and a deliberate stop are not recoveries.
	if len(a) > 0 || len(h) != 5 || h[0]["kind"] != "peer" || h[0]["state"] != "problem" {
		t.Fatal(a, h)
	}
}

func TestMonitorEventsRoutes(t *testing.T) {
	var e monitorEvents
	const prefix = "192.168.10.0/24"
	peer := M{"ID": "p1", "Online": true, "PrimaryRoutes": []string{prefix, "0.0.0.0/0", "::/0"}}
	standby := M{"ID": "p2", "Online": true}
	snap := eventsFixture(peer, standby)
	e.observe(eventsTime(0), snap, nil)
	standby["PrimaryRoutes"], peer["PrimaryRoutes"] = peer["PrimaryRoutes"], nil
	e.observe(eventsTime(1), snap, nil)
	e.observe(eventsTime(2), snap, nil)
	expectEventKinds(t, &e)
	standby["PrimaryRoutes"] = nil
	e.observe(eventsTime(3), snap, nil)
	e.observe(eventsTime(4), snap, nil)
	expectEventKinds(t, &e, "route")
	peer["PrimaryRoutes"] = []any{prefix}
	e.observe(eventsTime(5), snap, nil)
	expectEventKinds(t, &e)
	_, h := e.lists(eventsTime(5))
	if len(h) != 2 || h[0]["subject"] != prefix || h[0]["duration"] != int64(120) {
		t.Fatal(h)
	}
	row := M{"source": "peer", "prefix": prefix, "installed": false, "primary": true}
	table := M{"routes": []M{row}}
	e.observe(eventsTime(6), snap, table)
	e.observe(eventsTime(7), snap, table)
	expectEventKinds(t, &e, "route")
	row["installed"] = nil
	e.observe(eventsTime(8), snap, table)
	expectEventKinds(t, &e, "route")
	row["installed"] = true
	e.observe(eventsTime(9), snap, table)
	expectEventKinds(t, &e)
	row["installed"] = false
	table["truncated"] = true
	e.observe(eventsTime(10), snap, table)
	e.observe(eventsTime(11), snap, table)
	expectEventKinds(t, &e)
	gm(snap, "prefs")["RouteAll"] = false
	peer["PrimaryRoutes"] = nil
	e.observe(eventsTime(12), snap, nil)
	gm(snap, "prefs")["RouteAll"] = true
	e.observe(eventsTime(13), snap, nil)
	e.observe(eventsTime(14), snap, nil)
	expectEventKinds(t, &e)
}

func TestMonitorEventsChecksAndClientHealth(t *testing.T) {
	var e monitorEvents
	snap := eventsFixture()
	snap["health"] = []any{"DNS is not responding, secret.invalid", "no connection to DERP 12"}
	e.observe(eventsTime(0), snap, nil)
	expectEventKinds(t, &e)
	e.observe(eventsTime(1), snap, nil)
	expectEventKinds(t, &e, "derp", "dns")
	e.checks(eventsTime(2), M{"mtu_state": "warn", "magic": "warn", "dns": "warn", "derp": "ok"})
	expectEventKinds(t, &e, "magic", "mtu", "derp", "dns")
	e.checks(eventsTime(3), M{"mtu_state": "ok"})
	snap["health"] = []any{}
	e.observe(eventsTime(4), snap, nil)
	e.checks(eventsTime(5), M{"magic": "unknown"})
	expectEventKinds(t, &e, "magic", "dns")
	e.checks(eventsTime(6), M{"dns": "ok", "magic": "off"})
	expectEventKinds(t, &e)
	_, h := e.lists(eventsTime(7))
	if strings.Contains(string(jsonBytes(h)), "secret.invalid") || len(h) != 7 {
		t.Fatal(h)
	}
}

func TestMonitorEventsKeyExpiry(t *testing.T) {
	var e monitorEvents
	peer := M{"ID": "p1", "Online": true, "HostName": "<p1>\u202e\thskey-secret"}
	snap := eventsFixture(peer)
	self := gm(snap, "self")
	self["KeyExpiry"] = eventsTime(1).Add(14 * 24 * time.Hour).Format(time.RFC3339)
	e.observe(eventsTime(0), snap, nil)
	expectEventKinds(t, &e)
	e.observe(eventsTime(1), snap, nil)
	expectEventKinds(t, &e, "key_soon")
	self["KeyExpiry"] = eventsTime(2).Format(time.RFC3339)
	e.observe(eventsTime(2), snap, nil)
	expectEventKinds(t, &e, "key_expired")
	self["KeyExpiry"] = time.Time{}.Format(time.RFC3339)
	peer["Online"], peer["Expired"] = false, true
	e.observe(eventsTime(3), snap, nil)
	e.observe(eventsTime(4), snap, nil)
	expectEventKinds(t, &e, "key_expired")
	a, h := e.lists(eventsTime(5))
	if strings.ContainsAny(gs(a[0], "subject"), "<>\u202e\t") || strings.Contains(string(jsonBytes(h)), "secret") || len(h) != 4 {
		t.Fatal(a, h)
	}
}

func TestMonitorEventsBounds(t *testing.T) {
	var e monitorEvents
	for i := range 4 * monitorEventLimit {
		snap := eventsFixture(M{"ID": fmt.Sprintf("p%d", i), "Expired": true, "HostName": strings.Repeat("x", 1000)})
		e.observe(eventsTime(i), snap, nil)
	}
	a, h := e.lists(eventsTime(5 * monitorEventLimit))
	if len(a) != 1 || len(e.issues) != 1 || len(e.seen) != 1 || len(h) != monitorEventLimit || len(gs(a[0], "subject")) != 96 ||
		h[len(h)-1]["at"] != eventsTime(3*monitorEventLimit).Unix() {
		t.Fatalf("unexpected bounds %d %d %d %d", len(a), len(e.issues), len(e.seen), len(h))
	}
}

func TestMonitorEventsPeerExpiryAndCount(t *testing.T) {
	var e monitorEvents
	peer := M{"ID": "phone", "HostName": "Phone", "Online": true, "KeyExpiry": eventsTime(1).Format(time.RFC3339)}
	snap := eventsFixture(peer)
	e.observe(eventsTime(0), snap, nil)
	expectEventKinds(t, &e, "key_soon")
	peer["Online"] = false
	e.observe(eventsTime(1), snap, nil)
	expectEventKinds(t, &e, "key_expired")
	peer["KeyExpiry"] = "invalid"
	e.observe(eventsTime(2), snap, nil)
	expectEventKinds(t, &e, "key_expired")
	peer["KeyExpiry"] = eventsTime(3).Add(15 * 24 * time.Hour).Format(time.RFC3339)
	e.observe(eventsTime(3), snap, nil)
	expectEventKinds(t, &e)
	if e.count() != 0 {
		t.Fatal("cleared alerts still counted")
	}
	var peers []M
	for i := range 2*monitorEventLimit + 1 {
		peers = append(peers, M{"ID": fmt.Sprintf("peer-%04d", i), "Online": true, "KeyExpiry": eventsTime(120).Format(time.RFC3339)})
	}
	snap["peers"] = peers
	e.observe(eventsTime(4), snap, nil)
	a, _ := e.lists(eventsTime(4))
	if len(a) != monitorEventLimit || a[0]["subject"] != "peer-0000" || e.count() != len(peers) {
		t.Fatalf("rows %d count %d", len(a), e.count())
	}
	snap["peers"] = []M{}
	e.observe(eventsTime(5), snap, nil)
	if e.count() != 0 {
		t.Fatal("stale peer expiry warnings")
	}
}

func TestMonitorEventsInterruptedStreak(t *testing.T) {
	var e monitorEvents
	peer := M{"ID": "desktop", "Online": true}
	snap := eventsFixture(peer)
	e.observe(eventsTime(0), snap, nil)
	peer["Online"] = false
	e.observe(eventsTime(1), snap, nil)
	e.observe(eventsTime(2), nil, nil)
	e.observe(eventsTime(3), snap, nil)
	expectEventKinds(t, &e)
	e.observe(eventsTime(4), snap, nil)
	expectEventKinds(t, &e, "peer")
}
