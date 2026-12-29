package main

import (
	"bytes"
	"os"
	"testing"
	"time"
)

func TestMapCheckpointIndependentConsentAndRecovery(t *testing.T) {
	s := testPanel(t).svc
	snap := shareTestCLI(t, s)
	realm := monitorRealm(snap)
	h := s.bindMonitor(realm)
	at := time.Now().Truncate(time.Second).Add(-time.Minute)
	n := at.Unix()
	h.add(at, monitorPoint{up: true}, monitorCounters{})
	h.presence.paths.add(pathTransition{n - 60, "client-private", "direct", "relay"})
	h.disconnects.rows = []disconnectEvent{{At: n - 90, Signs: []string{"stopped"}}, {At: n - 30, Signs: []string{"login"}}}
	h.disconnects.previous = n
	opt := func(enabled bool, paths any) error {
		req := M{"confirm": true, "epoch": monitorEpoch(snap), "revision": h.archive.uiRevision(), "enabled": enabled}
		if paths != nil {
			req["paths"] = paths
		}
		_, err := s.setMonitorArchive(req)
		return err
	}
	dir := s.monitorArchiveDir(realm)
	path := pathHistoryFile(dir)
	if opt(false, true) == nil || opt(true, "yes") == nil || opt(true, nil) != nil {
		t.Fatal("bad opt-in")
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("unexpected archive", err)
	}
	rev := h.archive.uiRevision()
	if err := opt(true, true); err != nil || h.archive.PathID == "" || h.archive.EventID != "" || h.archive.uiRevision() == rev {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte("client-private")) || bytes.Contains(raw, []byte("login")) || bytes.Contains(raw, []byte("stopped")) {
		t.Fatal("missing or sensitive archive", err)
	}
	stamp, err := os.Lstat(path)
	if err != nil || stamp.Mode().Perm() != 0600 {
		t.Fatal("permissions")
	}
	s.persistMonitor(h, true)
	if st, err := os.Lstat(path); err != nil || !os.SameFile(stamp, st) {
		t.Fatal("repeated checkpoint write")
	}
	next := NewService(s.state)
	next.ts.bin = s.ts.bin
	if report, err := next.localPathHistory(); err != nil || report["saved"] != true || report["restored"] != 2 || len(nativeMaps(report["rows"])) != 1 {
		t.Fatal("immediate history on cold start", report, err)
	}
	restored := next.bindMonitor(realm)
	if restored.archive.skipped != 0 || restored.archive.pathCount != 2 || restored.presence.active != nil {
		t.Fatal(restored.archive)
	}
	// Rebind only at read time. Dropped nodes and the remote reader stay hidden.
	snap["peers"] = []M{{"ID": "client-private"}, {"ID": "reader"}}
	for _, observer := range []string{"reader", "client-private"} {
		report := next.pathHistory(snap, observer, n)
		if !report.Partial || len(report.Rows) != map[string]int{"reader": 2, "client-private": 1}[observer] {
			t.Fatal(report)
		}
	}
	snap["peers"] = []M{{"ID": "reader"}}
	if report := next.pathHistory(snap, "reader", n); len(report.Rows) != 1 {
		t.Fatal(report)
	}
	next.persistMonitor(restored, true)
	if st, err := os.Lstat(path); err != nil || !os.SameFile(stamp, st) {
		t.Fatal("double hashed after restart")
	}
	if err := opt(true, false); err != nil || h.archive.PathID != "" || !h.archive.Enabled {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("retained archive")
	}
	next.persistMonitor(restored, true)
	if !restored.archive.fault {
		t.Fatal("stale writer")
	}
	if err := opt(true, true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if z := NewService(s.state).bindMonitor(realm); z.archive.skipped == 0 || z.archive.pathCount != 0 {
		t.Fatal("old archive generation restored")
	}
	if err := opt(false, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("retained archive after disabling all history")
	}
}

func TestMapArchiveBoundsValidationAndTTL(t *testing.T) {
	dir := t.TempDir()
	const now int64 = 1800000000
	h := monitorHistory{realm: randHex(32), archive: monitorArchive{Enabled: true, Revision: randHex(32), PathID: randHex(32)}}
	for i := range pathJournalLimit {
		h.presence.paths.add(pathTransition{now - int64(pathJournalLimit-i), "abc", "online", "offline"})
	}
	for i := range archivedIncidentLimit {
		h.disconnects.rows = append(h.disconnects.rows, disconnectEvent{At: now - int64(archivedIncidentLimit-i)})
	}
	if !h.persistPathHistory(dir, now) {
		t.Fatal("checkpoint")
	}
	read := func(at int64, realm string) (int, bool) {
		r := monitorHistory{realm: realm, archive: h.archive}
		ok := r.restorePathHistory(dir, at)
		return r.archive.pathCount, ok
	}
	if n, ok := read(now, h.realm); !ok || n != pathJournalLimit+archivedIncidentLimit {
		t.Fatal("full checkpoint", n, ok)
	}
	if n, ok := read(now+86400, h.realm); !ok || n != 0 {
		t.Fatal("expired rows")
	}
	if _, ok := read(now-2, h.realm); ok {
		t.Fatal("future record accepted")
	}
	if _, ok := read(now, randHex(32)); ok {
		t.Fatal("other realm")
	}
	path := pathHistoryFile(dir)
	b, ok := readPathBlock(path)
	if !ok {
		t.Fatal("read")
	}
	b.Rows[0].After = "other"
	b.Digest = b.digest()
	if err := writeJSON(path, b); err != nil {
		t.Fatal(err)
	}
	if _, ok := read(now, h.realm); ok {
		t.Fatal("invalid transition")
	}
	if !h.persistPathHistory(dir, now) {
		t.Fatal("checkpoint repair")
	}
	if _, ok := read(now, h.realm); !ok {
		t.Fatal("unreadable after repair")
	}
	if !removePathHistory(dir) || os.Symlink("unrelated", path) != nil {
		t.Fatal("symlink fixture")
	}
	if removePathHistory(dir) || h.persistPathHistory(dir, now) {
		t.Fatal("symlink accepted")
	}
}

func TestMapSiteComparisonResetsGapsAndHintScope(t *testing.T) {
	const now int64 = 1800000000
	peers := []M{{"ID": "peer", "Online": true}, {"ID": "idle", "Online": true}}
	snap := M{"self": M{"ID": "self"}, "peers": peers, "backend_state": "Running", "online": true}
	var s Service
	h := &s.monitor.history
	h.realm = monitorRealm(snap)
	h.setTarget("peer")
	for i, at := range []int64{now - 7200, now - 300, now - 240, now - 60, now} {
		peers[0]["RxBytes"] = float64(600 * i)
		peers[0]["TxBytes"] = float64(300 * i)
		h.devices.sample(at, h.realm, snap, nil, false)
		p := monitorPoint{up: true}
		p.peerSamples[0] = peerQuality{Tried: true, RTT: []float32{300, 10, -1, 20, 30}[i]}
		h.add(time.Unix(at, 0), p, monitorCounters{})
	}
	rows := h.siteComparison(peers, now)
	if len(rows) != 2 || rows[0]["rx"] != float64(10) || rows[0]["tx"] != float64(5) || rows[0]["seconds"] != uint64(120) ||
		rows[0]["attempts"] != 4 || rows[0]["latency"] != float64(20) || rows[0]["loss"] != float64(25) || rows[1]["rx"] != nil || rows[1]["loss"] != nil {
		t.Fatal(rows)
	}
	h.disconnects.rows = []disconnectEvent{{At: now - 120, Signs: []string{"cpu"}}, {At: now - 60, WANLost: 1, Signs: []string{"uplink"}}}
	if h.siteHint(now-120) != "" || h.siteHint(now-60) != "uplink" || h.siteHint(now) != "" {
		t.Fatal("cause")
	}
	wire := jsonBytes(s.pathHistory(snap, "peer", now))
	for _, forbid := range []string{"sites", "rx", "tx", "uplink", "hint", "attempts", "latency", "CPU"} {
		if bytes.Contains(wire, []byte(forbid)) {
			t.Fatal(forbid)
		}
	}
}
