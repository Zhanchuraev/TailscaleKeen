//go:build linux

package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAutomationTime(t *testing.T) {
	id := strings.Repeat("a", 64)
	r := autoRule{Kind: "schedule", List: id, Start: "21:30", End: "06:30", Days: 2}
	cfg := autoConfig{Offset: 180, Backup: "21:30", Rules: []autoRule{r}}
	if !cfg.valid() {
		t.Fatal("valid rule rejected")
	}
	start := time.Date(2026, 1, 5, 18, 30, 0, 0, time.UTC) // Monday
	for _, tt := range []struct {
		min    int
		active bool
	}{{-1, false}, {0, true}, {539, true}, {540, false}, {1440, false}, {10080, true}} {
		if r.active(cfg.local(start.Add(time.Duration(tt.min)*time.Minute))) != tt.active {
			t.Fatalf("offset %d", tt.min)
		}
	}
	r.Start = "08:50"
	r.End = "21:30"
	if !r.active(cfg.local(start.Add(-time.Minute))) || r.active(cfg.local(start)) {
		t.Fatal("end must be exclusive")
	}
	if !cfg.due(start, "") || cfg.due(start, "2026-01-05") || cfg.due(start, "2026-01-06") || cfg.due(start.Add(-time.Minute), "") {
		t.Fatal("duplicate/early backup")
	}
	var payload M
	if json.Unmarshal(jsonBytes(cfg), &payload) != nil || !validAutoPayload(payload, cfg) {
		t.Fatal("canonical config")
	}
	delete(payload, "backup")
	if validAutoPayload(payload, cfg) {
		t.Fatal("missing field accepted")
	}
	for _, bad := range []autoConfig{
		{Rules: []autoRule{r, r}},
		{Offset: 901, Rules: []autoRule{}},
		{Backup: "25:30", Rules: []autoRule{}},
		{Rules: []autoRule{{Kind: "switch", List: id, Alt: id, Peer: "p"}}},
		{Rules: []autoRule{{Kind: "watch", Peer: "p"}, {Kind: "switch", Alt: id, Peer: "p"}}},
		{Rules: []autoRule{{Kind: "schedule", List: id, Days: 0, Start: "09:00", End: "10:00"}}},
	} {
		if bad.valid() {
			t.Fatalf("accepted invalid rule %+v", bad)
		}
	}
}
func TestAutomationWatch(t *testing.T) {
	var ar automationRuntime
	a := autoState{Seen: map[string]bool{}, Config: autoConfig{Rules: []autoRule{{Kind: "switch", Peer: "peer", List: "main", Alt: "alt"}}}}
	now := time.Now()
	step := func(status any, n int, missing bool) {
		t.Helper()
		peers := []M{}
		if status != nil {
			peers = append(peers, M{"ID": "peer", "Online": status})
		}
		targets, problem := ar.targets(&a, M{"peers": peers}, now)
		now = now.Add(30 * time.Second)
		if (problem == "missing") != missing || len(targets) != n || n > 0 && (targets["main"] != status || targets["main"] == targets["alt"]) {
			t.Fatalf("bad targets %v %s", targets, problem)
		}
	}
	step(false, 0, false)
	step(nil, 0, true)
	step(false, 0, false)
	step(false, 0, false)
	step(false, 2, false)
	step(true, 0, false)
	step(true, 0, false)
	step(true, 2, false)
	step(true, 2, false)
	if len(a.Events) != 2 || a.Events[0].Kind != "online" || a.Events[1].Kind != "offline" {
		t.Fatalf("events %+v", a.Events)
	}
	for range 64 {
		a.notice(now, "online", 1)
	}
	if len(a.Events) != 32 || a.Unread != 32 {
		t.Fatal("unbounded events")
	}
}
func TestAutomationCatalog(t *testing.T) {
	app := M{"kind": "list", "name": "video", "enabled": false, "policy": "system", "entries": []any{"example.org"}}
	other := M{"kind": "ipv4", "name": "", "enabled": true, "entries": []any{"8.8.8.8/32"}}
	pub := M{"catalog": []any{app, other}, "revision": "r"}
	rows, _ := autoLists(pub)
	if len(rows) != 2 {
		t.Fatal("catalog")
	}
	id := autoListID(app)
	targets := map[string]bool{id: true}
	expected := map[string]bool{id: false}
	args, changed, e := autoCatalog(pub, expected, targets)
	if e != nil || len(changed) != 1 || !gb(gl(args, "catalog")[0].(M), "enabled") || !netEqual(gl(args, "catalog")[1], other) || gb(app, "enabled") || gs(args, "revision") != "r" {
		t.Fatalf("unsafe mutation %v %v", args, e)
	}
	app["enabled"] = true
	if _, _, e = autoCatalog(pub, expected, targets); e == nil {
		t.Fatal("manual toggle ignored")
	}
	app["enabled"] = false
	app["policy"] = "policy:VPN"
	if _, _, e = autoCatalog(pub, expected, targets); e == nil {
		t.Fatal("new egress policy inherited rule")
	}
	app["policy"] = "system"
	app["entries"] = []any{"example.net"}
	if _, _, e = autoCatalog(pub, expected, targets); e == nil {
		t.Fatal("new destinations inherited rule")
	}
}
func TestAutomationSession(t *testing.T) {
	s, dir := exitFixture(t, true)
	v, err := s.automationView()
	if err != nil {
		t.Fatal(err)
	}
	if _, e := os.Stat(s.automationPath()); !os.IsNotExist(e) {
		t.Fatal("read created schedule")
	}
	config := M{"offset": 0, "backup": "", "rules": []any{M{"kind": "watch", "peer": "b", "list": "", "alt": "", "start": "", "end": "", "days": 0}}}
	q := M{"action": "save", "confirm": true, "replace": false, "config": config, "revision": v["revision"]}
	v, err = s.automationSave(q)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.automationSave(q); err == nil {
		t.Fatal("accepted stale form")
	}
	a, e := s.readAutomation()
	if e != nil || len(a.Config.Rules) != 1 {
		t.Fatalf("settings %v", e)
	}
	a.notice(time.Now(), "online", 1)
	if e = s.persistAutomation(a); e != nil {
		t.Fatal(e)
	}
	read := M{"action": "read", "revision": v["revision"], "receipt": v["receipt"]}
	if _, e = s.automationSave(read); e == nil {
		t.Fatal("unseen alert acknowledged")
	}
	v, e = s.automationView()
	if e != nil {
		t.Fatal(e)
	}
	read["receipt"] = v["receipt"]
	if _, e = s.automationSave(read); e != nil || s.automationUnread() != 0 {
		t.Fatal("receipt", e)
	}
	a.Realm = strings.Repeat("a", 64)
	if e = s.persistAutomation(a); e != nil {
		t.Fatal(e)
	}
	s.automationTick(context.Background(), time.Now())
	v, e = s.automationView()
	if e != nil || !gb(v, "foreign") || len(v["config"].(autoConfig).Rules) > 0 || s.automationUnread() != 0 {
		t.Fatalf("foreign view %+v %v", v, e)
	}
	if _, e = os.Stat(filepath.Join(dir, "events")); !os.IsNotExist(e) {
		t.Fatal("unexpected set")
	}
}
func TestAutomationIncompleteSnapshot(t *testing.T) {
	p := M{"AppConnector": M{"Advertise": false}, "WantRunning": true}
	snap := M{"prefs": p}
	if autoRouteReady(snap) {
		t.Fatal("missing route field")
	}
	p["AdvertiseRoutes"] = nil
	if !autoRouteReady(snap) {
		t.Fatal("explicit null")
	}
	for _, bad := range []any{[]any{123}, []string{"::/0"}, []string{"bad"}, []string{"8.8.8.8/32", "8.8.8.8/32"}} {
		p["AdvertiseRoutes"] = bad
		if autoRouteReady(snap) {
			t.Fatalf("invalid advertisements %v", bad)
		}
	}
	p["AdvertiseRoutes"] = nil
	delete(p, "AppConnector")
	if autoRouteReady(snap) {
		t.Fatal("unknown App Connector role")
	}
}

// All CLI calls go to exitFixture. Withdrawing the last public entry
// requires no kernel or DNS lookup. The private subnet must remain.
func TestAutomationReturnFromStandby(t *testing.T) {
	s, dir := exitFixture(t, true)
	p := readJSON(filepath.Join(dir, "prefsa"))
	p["AppConnector"] = M{"Advertise": false}
	p["WantRunning"] = true
	p["AdvertiseRoutes"] = []string{"8.8.8.8/32", "192.168.10.0/24"}
	writeTestJSON(t, filepath.Join(dir, "prefsa"), p)
	p["AdvertiseRoutes"] = []string{"192.168.10.0/24"}
	writeTestJSON(t, filepath.Join(dir, "prefsb"), p)
	writeTestJSON(t, filepath.Join(dir, "stateb"), readJSON(filepath.Join(dir, "statea")))
	snap, e := s.ts.snapshot(true)
	if e != nil {
		t.Fatal(e)
	}
	standby := M{"kind": "ipv4", "enabled": true, "name": "", "entries": []string{"8.8.8.8/32"}}
	id := autoListID(standby)
	writeTestJSON(t, s.publicPath(snap), M{"realm": monitorRealm(snap), "owned": standby["entries"], "catalog": []M{standby}, "entries": standby["entries"], "enabled": true})
	a := autoState{Version: 1, Realm: monitorRealm(snap), Seen: map[string]bool{}, Expected: map[string]bool{id: true}, Config: autoConfig{Backup: "00:00", Rules: []autoRule{{Kind: "switch", Alt: id, Peer: "b"}}}}
	if e = s.persistAutomation(a); e != nil {
		t.Fatal(e)
	}
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for i := range 4 {
		s.automationTick(context.Background(), now.Add(time.Duration(i)*30*time.Second))
	}
	a, e = s.readAutomation()
	if e != nil || a.Expected[id] || a.Problem != "" || len(s.backupIndex()) != 1 {
		t.Fatalf("unexpected schedule %+v, %v", a, e)
	}
	calls, e := os.ReadFile(filepath.Join(dir, "events"))
	if e != nil || strings.Count(string(calls), "set ") != 1 || !strings.Contains(string(calls), "192.168.10.0/24") || strings.Contains(string(calls), "8.8.8.8") {
		t.Fatalf("unexpected commands %q %v", calls, e)
	}
}
