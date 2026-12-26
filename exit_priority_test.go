//go:build linux

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func priorityExitFixture(t *testing.T, auto bool) (*Service, string) {
	t.Helper()
	s, dir := exitFixture(t, true)
	for _, id := range []string{"a", "b", "c"} {
		state := readJSON(filepath.Join(dir, "statea"))
		peers := gm(state, "Peer")
		peers["c"] = M{"ID": "c", "HostName": "three", "TailscaleIPs": []string{"100.64.0.30"}, "ExitNodeOption": true, "Online": true}
		for _, k := range []string{"a", "b", "c"} {
			gm(peers, k)["ExitNode"] = k == id
		}
		gm(state, "ExitNodeStatus")["ID"] = id
		prefs := readJSON(filepath.Join(dir, "prefsa"))
		prefs["ExitNodeID"] = id
		writeTestJSON(t, filepath.Join(dir, "state"+id), state)
		writeTestJSON(t, filepath.Join(dir, "prefs"+id), prefs)
	}
	script := `#!/bin/sh
set -eu
cd "$(dirname "$0")"
id=a
[ ! -f selected ] || id=$(cat selected)
case "$1" in
 status) cat "state$id";;
 debug) cat "prefs$id";;
 switch) cat profiles;;
 set) echo "$*" >>events
   [ "$3" = --exit-node-allow-lan-access=true ] && [ "$#" = 3 ] || exit 1
   case "$2" in
    --exit-node=100.64.0.10) echo a > selected;;
    --exit-node=100.64.0.20) echo b > selected;;
    --exit-node=100.64.0.30) echo c > selected;;
    *) exit 1;;
   esac;;
 *) exit 1;;
esac
`
	if err := os.WriteFile(s.ts.bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	params := M{"enabled": true, "primary": "a", "backups": []any{"b", "c"}, "auto_return": auto, "revision": policyRevision(readJSON(s.exitPath()))}
	plan, err := s.plan(M{"action": "exit_failover", "params": params})
	if err != nil {
		t.Fatal(err)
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

func prioritySamples(t *testing.T, s *Service, result string, n int) {
	t.Helper()
	for range n {
		// Simulate one-minute ticks, without sleeping or making external requests.
		s.exit.mu.Lock()
		s.exit.last.recoveryAt -= 60
		s.exit.mu.Unlock()
		exitSampleResult(t, s, result, true)
	}
}

func assertPrioritySelection(t *testing.T, s *Service, id, state string) {
	t.Helper()
	snap, err := s.ts.snapshot(true)
	if err != nil {
		t.Fatal(err)
	}
	info := s.exitInfo(snap)
	if gs(info, "selected") != id || gs(info, "state") != state {
		t.Fatalf("want %s %s, got %v", id, state, info)
	}
}

func TestExitPriorityAndRollback(t *testing.T) {
	s, dir := priorityExitFixture(t, true)
	prioritySamples(t, s, "failed", 3)
	assertPrioritySelection(t, s, "b", "backup")
	prioritySamples(t, s, "failed", 3)
	assertPrioritySelection(t, s, "c", "backup")
	prioritySamples(t, s, "failed", 3)
	assertPrioritySelection(t, s, "c", "backup")
	prioritySamples(t, s, "ok", 4)
	assertPrioritySelection(t, s, "c", "backup")
	prioritySamples(t, s, "ok", 1)
	assertPrioritySelection(t, s, "a", "returning")
	prioritySamples(t, s, "failed", 1)
	assertPrioritySelection(t, s, "c", "return_failed")
	prioritySamples(t, s, "ok", 6)
	assertPrioritySelection(t, s, "c", "return_failed")
	data, err := os.ReadFile(filepath.Join(dir, "events"))
	if err != nil || strings.Count(string(data), "set ") != 4 {
		t.Fatalf("unexpected commands %s %v", data, err)
	}
}

func TestExitPriorityManualAndAutomatic(t *testing.T) {
	for _, automatic := range []bool{false, true} {
		s, dir := priorityExitFixture(t, automatic)
		path := filepath.Join(dir, "statea")
		state := readJSON(path)
		gm(gm(state, "Peer"), "b")["Online"] = false
		writeTestJSON(t, path, state)
		prioritySamples(t, s, "failed", 3)
		assertPrioritySelection(t, s, "c", "backup")
		prioritySamples(t, s, "ok", 4)
		prioritySamples(t, s, "dns", 1)
		prioritySamples(t, s, "ok", 4)
		assertPrioritySelection(t, s, "c", "backup")
		prioritySamples(t, s, "ok", 2)
		if automatic {
			assertPrioritySelection(t, s, "a", "primary")
			if gs(readJSON(s.exitPath()), "trial_from") != "" {
				t.Fatal("trial not cleared")
			}
		} else {
			assertPrioritySelection(t, s, "c", "backup")
		}
	}
}

func TestExitPriorityLimitAndInput(t *testing.T) {
	for _, bad := range []any{[]any{}, []any{"b", "b"}, []any{"a"}, []any{"b", false}, []any{"b", "c", "d", "e", "f"}} {
		if _, _, ok := exitRequestList(M{"enabled": true, "primary": "a", "backups": bad, "auto_return": true, "revision": "1"}); ok {
			t.Fatalf("accepted %v", bad)
		}
	}
	s, _ := priorityExitFixture(t, true)
	c := readJSON(s.exitPath())
	now := time.Now()
	var stamps []string
	for range exitHourlyLimit {
		stamps = append(stamps, now.UTC().Format(time.RFC3339))
	}
	c["attempts"] = stamps
	if err := s.saveExit(c); err != nil {
		t.Fatal(err)
	}
	prioritySamples(t, s, "failed", 4)
	assertPrioritySelection(t, s, "a", "limited")
	if len(exitRecent(c, now.Add(time.Hour))) != 0 {
		t.Fatal("expired attempt")
	}
}
