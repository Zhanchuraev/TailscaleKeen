package main

import (
	"bytes"
	"os"
	"testing"
	"time"
)

func TestMonitorEventArchiveConsentAndRestart(t *testing.T) {
	s := testPanel(t).svc
	snap := shareTestCLI(t, s)
	realm := monitorRealm(snap)
	h := s.bindMonitor(realm)
	now := time.Now().Truncate(time.Second).Add(-time.Minute)
	at := now.Unix()
	h.add(now, monitorPoint{up: true}, monitorCounters{})
	h.presence.append(at-9*86400, "device-not-to-save", visibilityState{name: "not-to-save.local", state: "online", since: at - 9*86400 - 600}, "offline")
	h.disconnects.rows = []disconnectEvent{{At: at - 8*86400, Recovered: at - 8*86400 + 60, Signs: []string{"dns"}}, {At: at, Signs: []string{"cpu"}, CPU: 9500}}
	set := func(enabled bool, flags M) error {
		q := M{"confirm": true, "epoch": monitorEpoch(snap), "revision": h.archive.uiRevision(), "enabled": enabled}
		for k, v := range flags {
			q[k] = v
		}
		_, err := s.setMonitorArchive(q)
		return err
	}
	dir := s.monitorArchiveDir(realm)
	path := eventHistoryFile(dir)
	if set(false, M{"events": true}) == nil || set(true, M{"events": "yes"}) == nil {
		t.Fatal("invalid opt-in")
	}
	if err := set(true, nil); err != nil {
		t.Fatal(err)
	}
	if _, e := os.Lstat(path); !os.IsNotExist(e) {
		t.Fatal("recorded events without consent", e)
	}
	before := h.archive.uiRevision()
	if err := set(true, M{"events": true}); err != nil {
		t.Fatal(err)
	}
	if before == h.archive.uiRevision() || h.archive.fault || h.archive.EventID == "" {
		t.Fatal("event generation")
	}
	initial := h.archive.EventID
	if err := set(true, M{"lists": true}); err != nil || h.archive.EventID != initial {
		t.Fatal("unrelated change reset consent", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte("not-to-save")) {
		t.Fatal("observation missing or name/id retained", err)
	}
	if st, err := os.Lstat(path); err != nil || st.Mode().Perm() != 0600 {
		t.Fatal("private permissions", err)
	}
	reopened := NewService(s.state).bindMonitor(realm)
	if reopened.archive.eventCount != 3 || reopened.archive.skipped != 0 || len(reopened.disconnects.rows) != 2 || !reopened.disconnects.rows[1].Interrupted || reopened.disconnects.rows[0].Recovered == 0 {
		t.Fatal("restore", reopened.archive)
	}
	peer := M{"ID": "device-not-to-save", "HostName": "Current name", "Online": true}
	reopened.presence.sample(at+60, M{"online": true, "backend_state": "Running", "peers": []M{peer}})
	events := reopened.presence.view(at + 60)["rows"].([]visibilityEvent)
	if len(events) != 1 || events[0].Name != "Current name" || reopened.presence.rows[0].Name != "" || events[0].Seconds != 600 {
		t.Fatal("visibility restore", events)
	}
	reopened.disconnects.sample(at+60, M{"online": true, "backend_state": "Running"}, "", linkMinute{}, unknownPerformance())
	if len(reopened.disconnects.rows) != 2 || reopened.disconnects.rows[1].Recovered != 0 {
		t.Fatal("fictional recovery")
	}
	if err := set(true, M{"events": false}); err != nil || !h.archive.Lists || !h.archive.Enabled {
		t.Fatal("toggle changed independent options", err)
	}
	if len(h.presence.rows) > 0 || len(h.disconnects.rows) != 1 {
		t.Fatal("expired rows retained after disabling")
	}
	if _, e := os.Lstat(path); !os.IsNotExist(e) {
		t.Fatal("archive left behind", e)
	}
	if err := set(true, M{"events": true}); err != nil || h.archive.EventID == initial {
		t.Fatal("old generation reused", err)
	}
	s.persistMonitor(reopened, true)
	if !reopened.archive.fault {
		t.Fatal("stale writer")
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if x := NewService(s.state).bindMonitor(realm); x.archive.skipped == 0 || len(x.disconnects.rows) > 0 {
		t.Fatal("old event block accepted")
	}
	if err := set(false, nil); err != nil {
		t.Fatal(err)
	}
	if _, e := os.Lstat(path); !os.IsNotExist(e) {
		t.Fatal("full disable did not clear event archive", e)
	}
}
func TestMonitorEventBoundsAndTampering(t *testing.T) {
	dir := t.TempDir()
	h := monitorHistory{realm: randHex(32), archive: monitorArchive{Enabled: true, Revision: randHex(32), EventID: randHex(32)}}
	h.configureEventHistory(true)
	now := int64(1700000000)
	for i := range archivedPresenceLimit + 1 {
		h.presence.append(now-int64(archivedPresenceLimit-i), "node", visibilityState{name: "sensitive", state: "online"}, "offline")
	}
	if len(h.presence.rows) != archivedPresenceLimit || h.presence.omitted != 1 {
		t.Fatal("visibility cap")
	}
	for i := range archivedIncidentLimit + 4 {
		at := now - int64(archivedIncidentLimit+4-i)*120
		h.disconnects.sample(at, M{"online": true, "backend_state": "Running"}, "", linkMinute{}, unknownPerformance())
		h.disconnects.sample(at+60, M{"online": false, "backend_state": "Running"}, "", linkMinute{}, unknownPerformance())
	}
	if len(h.disconnects.rows) != archivedIncidentLimit || !h.persistEventHistory(dir, now) {
		t.Fatal("incident cap")
	}
	read := func(realm string, at int64) (*monitorHistory, bool) {
		p := &monitorHistory{realm: realm, archive: h.archive}
		p.configureEventHistory(true)
		ok := p.restoreEventHistory(dir, at)
		return p, ok
	}
	if _, ok := read(randHex(32), now); ok {
		t.Fatal("mixed networks")
	}
	if _, ok := read(h.realm, now-1); ok {
		t.Fatal("future records")
	}
	if x, ok := read(h.realm, now); !ok || x.archive.eventCount != archivedIncidentLimit+archivedPresenceLimit {
		t.Fatal("valid archive lost")
	}
	if x, ok := read(h.realm, now+eventDays*86400); !ok || x.archive.eventCount != 0 {
		t.Fatal("expired rows retained")
	}
	path := eventHistoryFile(dir)
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, ok := read(h.realm, now); ok {
		t.Fatal("corrupt archive")
	}
	if !h.persistEventHistory(dir, now) {
		t.Fatal("failed to repair corrupt archive")
	}
	if _, ok := read(h.realm, now); !ok {
		t.Fatal("corrupt archive not repaired")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("unrelated", path); err != nil {
		t.Fatal(err)
	}
	if h.persistEventHistory(dir, now) || removeEventHistory(dir) {
		t.Fatal("unrelated link overwritten")
	}
	if dest, err := os.Readlink(path); err != nil || dest != "unrelated" {
		t.Fatal("symlink altered", err)
	}
}
func TestMonitorIncidentWindowPausesOnGap(t *testing.T) {
	var h monitorHistory
	for i := range 7 {
		at := time.Unix(int64(60*(i+1)), 0)
		p := monitorPoint{up: i != 6, invalid: i == 2, resources: &performanceSample{CPU: 9900, Temp: 890, RAM: 9050}}
		p.peerSamples[0] = peerQuality{Tried: true, RTT: -1}
		p.peerSamples[1] = peerQuality{Tried: true, RTT: 5}
		h.add(at, p, monitorCounters{})
		h.observeDiagnostics(at, M{"online": p.up, "backend_state": "Running"}, performanceTicks{}, -1, *p.resources)
	}
	if len(h.disconnects.rows) != 1 {
		t.Fatal(h.disconnects.rows)
	}
	w := h.disconnects.rows[0].Before
	if w == nil || !w.valid() || w.Samples != 3 || w.Probes != 6 || w.Missed != 3 || w.Loaded != 3 || w.Hot != 3 || w.LowRAM != 3 {
		t.Fatal("unexpected preceding window", w)
	}
}
