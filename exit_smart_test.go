//go:build linux

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// All CLI reads and writes go to priorityExitFixture. The injected measurements
// never open a socket, contact the internet or touch a host route.
func smartExitFixture(t *testing.T) (*Service, string) {
	t.Helper()
	s, dir := priorityExitFixture(t, false)
	p := M{"enabled": true, "primary": "a", "backups": []any{"b", "c"}, "smart": true, "auto_return": false, "revision": policyRevision(readJSON(s.exitPath()))}
	plan, err := s.plan(M{"action": "exit_failover", "params": p})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gs(plan, "message"), "задержки") {
		t.Fatal("missing confirmation")
	}
	r := s.plans[gs(plan, "id")].record
	if err = s.validatePlan(r); err != nil {
		t.Fatal(err)
	}
	if _, err = s.executePlan(r, func(string) {}); err != nil {
		t.Fatal(err)
	}
	return s, dir
}

func smartExitSamplesAt(t *testing.T, s *Service, result string, n int, a, b, c float32) M {
	t.Helper()
	var info M
	for range n {
		s.exit.mu.Lock()
		s.exit.ranking.at = s.exit.ranking.at.Add(-time.Minute)
		for id, w := range s.exit.ranking.windows {
			w.at = w.at.Add(-time.Minute)
			s.exit.ranking.windows[id] = w
		}
		s.exit.mu.Unlock()
		var err error
		info, err = s.sampleExitWith(t.Context(), "", "", true, func(context.Context) string { return result }, func(context.Context, M, M) map[string]peerQuality {
			return map[string]peerQuality{"a": {Tried: true, RTT: a}, "b": {Tried: true, RTT: b}, "c": {Tried: true, RTT: c}}
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return info
}
func TestExitSmartHysteresisAndConfirm(t *testing.T) {
	s, dir := smartExitFixture(t)
	smartExitSamplesAt(t, s, "ok", 5, 130, 80, 32)
	assertPrioritySelection(t, s, "a", "primary")
	smartExitSamplesAt(t, s, "ok", 1, 130, 80, 32)
	assertPrioritySelection(t, s, "c", "testing")
	// Reopening the panel must finish the trial with a new HTTPS confirmation.
	restored := NewService(s.state)
	restored.ts.bin = s.ts.bin
	smartExitSamplesAt(t, restored, "ok", 1, 130, 80, 32)
	assertPrioritySelection(t, restored, "c", "backup")
	smartExitSamplesAt(t, restored, "ok", 6, 1, 1, 210)
	assertPrioritySelection(t, restored, "c", "backup")
	if v, err := os.ReadFile(filepath.Join(dir, "events")); err != nil || string(v) != "set --exit-node=100.64.0.30 --exit-node-allow-lan-access=true\n" {
		t.Fatalf("unexpected commands %s %v", v, err)
	}
	if err := restored.cancelExit(); err != nil {
		t.Fatal(err)
	}
	assertPrioritySelection(t, restored, "c", "off")
}

func TestExitSmartRollbackAndExclude(t *testing.T) {
	s, _ := smartExitFixture(t)
	smartExitSamplesAt(t, s, "failed", 3, 150, 20, 20)
	assertPrioritySelection(t, s, "b", "testing")
	info := smartExitSamplesAt(t, s, "dns", 1, 20, 20, 20)
	assertPrioritySelection(t, s, "a", "primary")
	rows := info["quality"].([]M)
	if len(rows) != 3 || rows[1]["status"] != "excluded" {
		t.Fatalf("quarantine missing %v", info)
	}
	cfg := readJSON(s.exitPath())
	if smartExitBlocked(cfg, "b", time.Now().Add(31*time.Minute)) {
		t.Fatal("quarantine never expires")
	}
	smartExitSamplesAt(t, s, "failed", 3, 150, 1, 120)
	assertPrioritySelection(t, s, "c", "testing")
}

func TestExitSmartUnavailableRollbackTriesRemainingPeer(t *testing.T) {
	s, dir := smartExitFixture(t)
	smartExitSamplesAt(t, s, "failed", 3, 150, 20, 40)
	assertPrioritySelection(t, s, "b", "testing")
	path := filepath.Join(dir, "stateb")
	state := readJSON(path)
	gm(gm(state, "Peer"), "a")["Online"] = false
	writeTestJSON(t, path, state)
	smartExitSamplesAt(t, s, "failed", 3, 150, 20, 40)
	assertPrioritySelection(t, s, "b", "backup")
	smartExitSamplesAt(t, s, "failed", 3, 150, 20, 40)
	assertPrioritySelection(t, s, "c", "testing")
}

func TestExitSmartAvoidFlappingAndStaleResults(t *testing.T) {
	s, _ := smartExitFixture(t)
	smartExitSamplesAt(t, s, "ok", 8, 80, 72, 81)
	assertPrioritySelection(t, s, "a", "primary")
	smartExitSamplesAt(t, s, "ok", 6, 170, -1, 185)
	assertPrioritySelection(t, s, "a", "primary")
	info := smartExitSamplesAt(t, s, "ok", 1, 170, 1, 185)
	if info["quality"].([]M)[1]["status"] != "unstable" {
		t.Fatal("recent timeouts ignored")
	}
	smartExitSamplesAt(t, s, "route", 6, 200, 1, 180)
	assertPrioritySelection(t, s, "a", "primary")
	_, e := s.sampleExitWith(t.Context(), "a", "", false, func(context.Context) string { return "ok" }, func(context.Context, M, M) map[string]peerQuality { t.Fatal("manual check must not rank"); return nil })
	if e != nil {
		t.Fatal(e)
	}
	_, e = s.sampleExitWith(t.Context(), "", "", true, func(context.Context) string { return "ok" }, func(context.Context, M, M) map[string]peerQuality {
		if err := s.cancelExit(); err != nil {
			t.Fatal(err)
		}
		return nil
	})
	if e == nil {
		t.Fatal("accepted late sample")
	}
	assertPrioritySelection(t, s, "a", "off")
}

func TestExitSmartConfigAndAvailability(t *testing.T) {
	s, dir := smartExitFixture(t)
	c := readJSON(s.exitPath())
	snap, _ := s.ts.snapshot(true)
	for _, p := range []M{
		{"smart": true, "auto_return": true}, {"smart": "true", "auto_return": false}, {"smart": true, "auto_return": false, "extra": false},
	} {
		p["revision"], p["primary"], p["backups"], p["enabled"] = policyRevision(c), "a", []any{"b"}, true
		if _, e := s.exitChoice(p, snap); e == nil {
			t.Fatalf("accepted %v", p)
		}
	}
	if err := writeJSON(filepath.Join(dir, "profiles"), []M{{"id": "wrong", "selected": true}}); err != nil {
		t.Fatal(err)
	}
	if _, e := s.sampleExitWith(t.Context(), "", "", true, func(context.Context) string { t.Fatal("obsolete profile"); return "" }, nil); e == nil {
		t.Fatal("expected changed profile")
	}
}

func TestExitSmartMeasuredLossAndBinding(t *testing.T) {
	s, _ := smartExitFixture(t)
	c := readJSON(s.exitPath())
	snap, _ := s.ts.snapshot(true)
	now := time.Now()
	var r smartExitRanking
	var winner string
	// One missed active reply favors the slower but reliable backup.
	for i := range 6 {
		sample := map[string]peerQuality{"a": {Tried: true, RTT: 20}, "b": {Tried: true, RTT: 40}, "c": {Tried: false}}
		if i == 2 {
			sample["a"] = peerQuality{Tried: true, RTT: -1}
		}
		winner = r.measure(c, snap, snap, exitSample{id: "a", rev: policyRevision(c), at: now.Add(time.Duration(i-5) * time.Minute).Unix(), result: "ok"}, sample)
	}
	if winner != "b" || !r.canSwitch(c, snap, "b", now) || r.canSwitch(c, snap, "b", now.Add(time.Minute)) {
		t.Fatal("fresh decision required")
	}
	exitPeer(snap, "b")["TailscaleIPs"] = []string{"100.64.1.1"}
	if r.canSwitch(c, snap, "b", now) {
		t.Fatal("used observations after an address change")
	}
}
