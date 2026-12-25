package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func fleetQueueFixture(t *testing.T) (*Service, *fleetJournal, time.Time) {
	t.Helper()
	s := NewService(t.TempDir())
	realm := strings.Repeat("c", 64)
	initial, e := s.fleetQueueView(realm)
	if e != nil || initial["busy"] != false || initial["schedule"].(fleetSchedule).Enabled {
		t.Fatal("expected an idle controller", e)
	}
	schedule := fleetSchedule{true, "panel", []int{1, 7}, "00:20", []string{"a", "b", "c"}}
	if e = s.fleetSetSchedule(realm, gs(initial, "revision"), schedule); e != nil {
		t.Fatal(e)
	}
	if e = s.fleetSetSchedule(realm, gs(initial, "revision"), fleetSchedule{}); e == nil {
		t.Fatal("stale edit")
	}
	b, e := s.readFleetJournal(realm)
	if e != nil {
		t.Fatal(e)
	}
	// Sunday in UTC, Saturday in the operator's UTC−2 zone.
	when := time.Date(2040, 1, 2, 0, 20, 4, 0, time.UTC)
	for when.Weekday() != time.Sunday {
		when = when.AddDate(0, 0, 1)
	}
	s.fleet.queue.ctx = t.Context()
	return s, b, when
}
func TestFleetScheduleValidationAndUTC(t *testing.T) {
	s, b, when := fleetQueueFixture(t)
	c := b.Schedule
	if !c.due(when.In(time.FixedZone("UTC-2", -2*3600))) || !c.due(when.AddDate(0, 0, 1)) || c.due(when.AddDate(0, 0, 2)) || c.due(when.Add(time.Minute)) {
		t.Fatal("calendar")
	}
	for _, bad := range []fleetSchedule{
		{true, "panel", []int{1}, "24:00", c.IDs},
		{true, "client", []int{1, 1}, c.Time, c.IDs},
		{true, "panel", []int{0}, c.Time, c.IDs},
		{true, "panel", []int{8}, c.Time, c.IDs},
		{true, "client", nil, c.Time, c.IDs},
		{true, "panel", c.Days, c.Time, []string{"a", "a"}},
		{true, "panel", c.Days, c.Time, []string{"http://test"}},
		{true, "panel", c.Days, c.Time, nil},
		{true, "both", c.Days, c.Time, c.IDs},
		{false, "panel", nil, "", nil},
	} {
		if bad.valid() {
			t.Fatal("accepted", bad)
		}
	}
	if s.fleetStartQueue(b.Realm, "panel", "latest", c.IDs) == nil {
		t.Fatal("mutable manual version")
	}
	other, e := s.fleetQueueView(strings.Repeat("d", 64))
	if e != nil || gs(other, "revision") == b.revision() || other["schedule"].(fleetSchedule).Enabled {
		t.Fatal("cross-profile data", e)
	}
	if e = s.fleetSetSchedule(b.Realm, b.revision(), fleetSchedule{}); e != nil || s.fleetDue(when) {
		t.Fatal("schedule survived disable", e)
	}
}
func TestFleetQueueDurableClaim(t *testing.T) {
	s, b, when := fleetQueueFixture(t)
	if !b.claim("", "", nil, when) {
		t.Fatal("first minute")
	}
	b.finish("offline")
	if e := s.saveFleetJournal(b); e != nil {
		t.Fatal(e)
	}
	next := NewService(s.state)
	recovered, e := next.readFleetJournal(b.Realm)
	if e != nil || !recovered.Schedule.Enabled || recovered.Paused {
		t.Fatal(e)
	}
	for _, tick := range []time.Time{when, when.Add(35 * time.Second), when.Add(-7 * 24 * time.Hour), when.Add(time.Minute)} {
		if next.fleetDue(tick) || recovered.claim("", "", nil, tick) {
			t.Fatal("replayed slot", tick)
		}
	}
	if !next.fleetDue(when.AddDate(0, 0, 1)) || !recovered.claim("", "", nil, when.AddDate(0, 0, 1)) {
		t.Fatal("missing next slot")
	}
}
func TestFleetQueueSequential(t *testing.T) {
	s, b, when := fleetQueueFixture(t)
	if !b.claim("client", "1.2.3", b.Schedule.IDs, when) {
		t.Fatal("manual enqueue")
	}
	if e := s.saveFleetJournal(b); e != nil {
		t.Fatal(e)
	}
	s.fleet.queue.active = b.Realm
	var calls []string
	s.driveFleet(t.Context(), b, nil, func(_ context.Context, realm, id, kind, version string) string {
		if realm != b.Realm || kind != "client" || version != "1.2.3" {
			t.Fatal("manual pin")
		}
		v, e := s.fleetQueueView(realm)
		if e != nil || !gb(v, "busy") {
			t.Fatal("unguarded", e)
		}
		if item := v["history"].([]fleetRun)[0].Items[len(calls)]; item.ID != id || item.Status != "running" {
			t.Fatal("dispatch before journal", item)
		}
		if e := s.fleetSetSchedule(realm, gs(v, "revision"), fleetSchedule{}); errMsg(e) != fleetQueueBusy {
			t.Fatal("schedule disabled while running", e)
		}
		if e := s.startFleetRun(realm, "", "", nil, when); errMsg(e) != fleetQueueBusy {
			t.Fatal("concurrent timer", e)
		}
		if e := s.fleetStartQueue(realm, "panel", "1.2.3", []string{"c"}); errMsg(e) != fleetQueueBusy {
			t.Fatal("parallel manual queue", e)
		}
		calls = append(calls, id)
		if id == "a" {
			return "current"
		}
		return "done"
	})
	f, e := s.readFleetJournal(b.Realm)
	if e != nil || !slices.Equal(calls, b.Schedule.IDs) || f.History[0].Status != "done" || f.History[0].Items[0].Status != "current" || f.claim("", "", nil, when) {
		t.Fatal("manual run", e)
	}
	if e = s.fleetSetSchedule(b.Realm, f.revision(), fleetSchedule{}); e != nil {
		t.Fatal("busy after finish", e)
	}
}
func TestFleetQueueStopOnFailure(t *testing.T) {
	for _, state := range []string{"failed", "interrupted", "rolled_back", "denied", "offline", "untrusted response"} {
		t.Run(state, func(t *testing.T) {
			s, b, when := fleetQueueFixture(t)
			b.claim("", "", nil, when)
			s.fleet.queue.active = b.Realm
			var resolutions int
			resolve := func(realm, kind string) (string, error) { resolutions++; return "3.0.7", nil }
			s.driveFleet(t.Context(), b, resolve, func(_ context.Context, realm, id, kind, version string) string {
				if version != "3.0.7" || kind != "panel" {
					t.Fatal(version, kind)
				}
				switch id {
				case "a":
					return "done"
				case "b":
					return state
				default:
					t.Fatal("advanced after failure")
					return ""
				}
			})
			if resolutions != 1 {
				t.Fatal("unpinned version")
			}
			want := state
			if want == "untrusted response" {
				want = "failed"
			}
			f, e := s.readFleetJournal(b.Realm)
			if e != nil {
				t.Fatal(e)
			}
			run := f.History[0]
			if run.Status != want || run.Items[0].Status != "done" || run.Items[1].Status != want || run.Items[2].Status != "skipped" {
				t.Fatal(run)
			}
			if f.Paused == f.Schedule.Enabled || f.Paused != (want != "denied" && want != "offline") {
				t.Fatal("unexpected pause", f.Paused)
			}
		})
	}
}
func TestFleetQueueRestartAndUpdateWorker(t *testing.T) {
	s, b, when := fleetQueueFixture(t)
	b.claim("", "", nil, when)
	b.History[0].Items[0].Status = "running"
	b.History[0].Version = "4.5.6"
	if e := s.saveFleetJournal(b); e != nil {
		t.Fatal(e)
	}
	tx := filepath.Join(s.state, "panel-update", "transaction.json")
	if e := writeJSON(tx, M{"state": "checking"}); e != nil {
		t.Fatal(e)
	}
	next := NewService(s.state)
	if next.fleetDue(when) {
		t.Fatal("timer ran during upgrade")
	}
	v, e := next.fleetQueueView(b.Realm)
	if e != nil || !gb(v, "busy") {
		t.Fatal("premature recovery", e)
	}
	if e = writeJSON(tx, M{"state": "done"}); e != nil {
		t.Fatal(e)
	}
	if next.fleetDue(when) {
		t.Fatal("replayed after restart")
	}
	f, e := next.readFleetJournal(b.Realm)
	if e != nil || !f.Paused || f.Schedule.Enabled || f.History[0].Status != "interrupted" || f.History[0].Items[1].Status != "skipped" {
		t.Fatal("not recovered", e)
	}
}
func TestFleetQueueJournalBoundedAndPrivate(t *testing.T) {
	s, b, when := fleetQueueFixture(t)
	for i := range fleetHistoryLimit + 7 {
		b.claim("client", "2.0.0", b.Schedule.IDs, when.Add(time.Duration(i)*time.Minute))
		b.finish("offline")
	}
	if e := s.saveFleetJournal(b); e != nil {
		t.Fatal(e)
	}
	f, e := s.readFleetJournal(b.Realm)
	if e != nil || len(f.History) != fleetHistoryLimit || f.History[0].Started <= f.History[1].Started {
		t.Fatal("history order", e)
	}
	path := s.fleetJournalPath(b.Realm)
	if e = os.Chmod(path, 0644); e != nil {
		t.Fatal(e)
	}
	if _, e = s.fleetQueueView(b.Realm); e == nil {
		t.Fatal("world-readable journal")
	}
	if e = os.Chmod(path, 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(path, []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = s.fleetQueueView(b.Realm); e == nil {
		t.Fatal("malformed journal")
	}
	if _, e = s.fleetQueueView("../other"); e == nil {
		t.Fatal("invalid realm")
	}
}

func TestFleetQueueCoordinatorLast(t *testing.T) {
	for _, state := range []string{"done", "rolled_back", "error"} {
		t.Run(state, func(t *testing.T) {
			s, b, when := fleetQueueFixture(t)
			b.claim("panel", Version, []string{"a", "controller"}, when)
			run := &b.History[0]
			run.Items[0].Status = "done"
			run.Items[1].Status = "running"
			if e := s.saveFleetJournal(b); e != nil {
				t.Fatal(e)
			}
			rec := fleetExecution{Realm: b.Realm, Job: randHex(12), Started: run.Started, Owner: "controller", Command: fleetCommand{Kind: "panel", Version: Version, Issued: run.Started, Transaction: randHex(12)}}
			if e := writeJSON(s.fleetExecutionPath(), rec); e != nil {
				t.Fatal(e)
			}
			if e := writeJSON(filepath.Join(s.state, "panel-update", "transaction.json"), M{"id": rec.Job, "version": Version, "state": state}); e != nil {
				t.Fatal(e)
			}
			next := NewService(s.state)
			next.fleetDue(when)
			f, e := next.readFleetJournal(b.Realm)
			if e != nil {
				t.Fatal(e)
			}
			expected := state
			if state == "error" {
				expected = "interrupted"
			}
			if f.History[0].Status != expected || f.History[0].Items[1].Status != expected || f.Paused != (state != "done") || f.claim("", "", nil, when) {
				t.Fatal("recovered local receipt", f)
			}
		})
	}
}
