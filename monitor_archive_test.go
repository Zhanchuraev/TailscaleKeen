package main

import (
	"encoding/json"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMonitorArchiveHTTP(t *testing.T) {
	const endpoint = "/api/monitor/archive"
	app := testPanel(t)
	s := app.svc
	snap := shareTestCLI(t, s)
	realm := monitorRealm(snap)
	dir := s.monitorArchiveDir(realm)
	writeTestJSON(t, app.acc.path, M{"username": "fixture", "password_hash": "fixture"})
	token, sess := app.createSession("fixture")
	cookie := &http.Cookie{Name: "ts_panel", Value: token}
	state := func() M {
		t.Helper()
		w := panelRequest(app, "GET", "/api/monitor/history?period=hour", nil, cookie, "")
		var v M
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || gs(gm(v, "archive"), "revision") == "" {
			t.Fatal(w.Code, w.Body.String())
		}
		return gm(v, "archive")
	}
	cfg := state()
	if cfg["enabled"] != false {
		t.Fatal(cfg)
	}
	h := s.bindMonitor(realm)
	h.add(time.Now().Add(-time.Minute), monitorPoint{up: true, resources: &performanceSample{RAM: 3501}}, monitorCounters{})
	s.flushMonitorArchive()
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatal("archive wrote without consent", err)
	}
	q := M{"confirm": true, "epoch": monitorEpoch(snap), "revision": cfg["revision"], "enabled": true}
	if panelRequest(app, "POST", endpoint, q, nil, "").Code != 401 || panelRequest(app, "POST", endpoint, q, cookie, "").Code != 403 {
		t.Fatal("access control")
	}
	post := func(code int) {
		t.Helper()
		w := panelRequest(app, "POST", endpoint, q, cookie, sess.csrf)
		if w.Code != code {
			t.Fatal(code, w.Code, w.Body.String())
		}
	}
	for key, value := range (M{"revision": "stale", "confirm": false, "epoch": "other", "enabled": "true"}) {
		prev := q[key]
		q[key] = value
		post(409)
		q[key] = prev
	}
	post(200)
	post(409)
	enabled := state()
	if enabled["enabled"] != true || enabled["error"] != false || enabled["revision"] == cfg["revision"] {
		t.Fatal(enabled)
	}
	q["revision"] = enabled["revision"]
	post(200)
	if h.archive.Revision != q["revision"] {
		t.Fatal("idempotent update changed generation")
	}
	slot := archiveSlot(dir, h.last.Unix()/3600)
	info, err := os.Stat(slot)
	if err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatal(info, err)
	}
	reopened := NewService(s.state).bindMonitor(realm)
	if reopened.archive.restored != 1 || reopened.points[0].resources.RAM != 3501 {
		t.Fatal(reopened.archive)
	}
	extra := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(extra, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	q["enabled"] = false
	post(200)
	if state()["enabled"] != false {
		t.Fatal("archive still on")
	}
	s.persistMonitor(reopened, true)
	if !reopened.archive.fault {
		t.Fatal("stale writer")
	}
	if _, err := os.Lstat(slot); !os.IsNotExist(err) {
		t.Fatal("slot left behind", err)
	}
	if b, err := os.ReadFile(extra); err != nil || string(b) != "untouched" {
		t.Fatal("unrelated file", err)
	}
	if fresh := NewService(s.state).bindMonitor(realm); fresh.archive.Enabled || len(fresh.points) != 0 {
		t.Fatal("disabled archive restored")
	}
}

func monitorArchiveFixture(t *testing.T) (*Service, *monitorHistory, time.Time) {
	t.Helper()
	s := NewService(t.TempDir())
	realm := randHex(32)
	cfg := monitorArchive{Enabled: true, Revision: randHex(32)}
	if err := writeJSON(filepath.Join(s.monitorArchiveDir(realm), "settings.json"), cfg); err != nil {
		t.Fatal(err)
	}
	h := s.bindMonitor(realm)
	if !h.archive.Enabled || h.archive.fault {
		t.Fatal(h.archive)
	}
	h.target = "secret-target"
	h.selection = "secret-selection"
	now := time.Now().Truncate(time.Hour).Add(-time.Hour)
	return s, h, now
}

func TestMonitorArchiveHourBoundaryAndTarget(t *testing.T) {
	s, h, now := monitorArchiveFixture(t)
	p := monitorPoint{up: true, attempted: true, latency: 17, resources: &performanceSample{CPU: 3400}}
	p.peerSamples[0] = peerQuality{Tried: true, RTT: 17, Path: 2}
	for i := -2; i <= 0; i++ {
		h.add(now.Add(time.Duration(i)*time.Minute), p, monitorCounters{int64(i+4) * 60})
		s.persistMonitor(h, false)
		if h.archive.fault || i == -1 && h.archive.saved != now.Unix()-120 {
			t.Fatal(i, h.archive)
		}
	}
	for _, hour := range []int64{now.Unix()/3600 - 1, now.Unix() / 3600} {
		b, err := os.ReadFile(archiveSlot(s.monitorArchiveDir(h.realm), hour))
		if err != nil || strings.Contains(string(b), "secret-") {
			t.Fatal("missing or private data in slot", err)
		}
	}
	read := func(target, selection string) *monitorHistory {
		v := &monitorHistory{realm: h.realm, target: target, selection: selection}
		s.openMonitorArchive(v, now)
		if v.archive.restored != 3 || v.next != 3 || v.last.Unix() != now.Unix() || v.points[1].delta[0] != 60 || v.points[0].resources.CPU != 3400 {
			t.Fatal(v.archive, v.next)
		}
		return v
	}
	same := read(h.target, h.selection)
	if !same.points[0].attempted || same.points[0].peerSamples[0] != p.peerSamples[0] {
		t.Fatal("lost quality")
	}
	same.add(now.Add(time.Minute), p, monitorCounters{999999})
	if same.points[3].delta[0] != -1 {
		t.Fatal("counter spike")
	}
	for _, v := range []*monitorHistory{read("another", h.selection), read(h.target, "new-selection")} {
		if v.points[0].attempted || v.points[0].latency != -1 || v.points[0].peerSamples[0].Tried {
			t.Fatal("inherited target results")
		}
	}
	realm := h.realm
	if other := s.bindMonitor(randHex(32)); other.archive.Enabled || len(other.points) > 0 {
		t.Fatal("crossed profile")
	}
	if old := s.bindMonitor(realm); old.archive.restored != 3 {
		t.Fatal("failed profile restore", old.archive)
	}
}

func TestMonitorArchiveSkipOnlyUnchanged(t *testing.T) {
	s, h, now := monitorArchiveFixture(t)
	first := now.Add(-time.Minute)
	h.add(first, monitorPoint{up: true}, monitorCounters{})
	s.persistMonitor(h, false)
	slot := archiveSlot(s.monitorArchiveDir(h.realm), first.Unix()/3600)
	original, err := os.Stat(slot)
	if err != nil {
		t.Fatal(err)
	}
	s.persistMonitor(h, true)
	h.add(now, monitorPoint{up: true}, monitorCounters{})
	s.persistMonitor(h, false)
	after, err := os.Stat(slot)
	if err != nil || !os.SameFile(original, after) || h.archive.fault || h.archive.saved != now.Unix() {
		t.Fatal("rewrote unchanged previous hour or failed to start next", err, h.archive)
	}
	slot = archiveSlot(s.monitorArchiveDir(h.realm), now.Unix()/3600)
	h.setTarget("another")
	s.persistMonitor(h, true)
	raw, err := os.ReadFile(slot)
	var block archiveBlock
	if err != nil || json.Unmarshal(raw, &block) != nil || block.Targets != h.targetRevision() {
		t.Fatal("target revision did not reach disk", err)
	}
	if err = os.WriteFile(slot, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	s.persistMonitor(h, true)
	if !sameCheckpoint(slot, block) {
		t.Fatal("failed to restore a damaged checkpoint")
	}
	h.add(now.Add(14*time.Minute), monitorPoint{}, monitorCounters{})
	s.persistMonitor(h, false)
	if h.archive.saved != now.Unix() {
		t.Fatal("premature save")
	}
	h.add(now.Add(15*time.Minute), monitorPoint{}, monitorCounters{})
	s.persistMonitor(h, false)
	if h.archive.saved != h.last.Unix() || h.archive.fault {
		t.Fatal("missed interval", h.archive)
	}
	var fresh monitorHistory
	fresh.realm = h.realm
	s.openMonitorArchive(&fresh, h.last)
	if fresh.archive.restored != 4 || fresh.last.Unix() != h.last.Unix() {
		t.Fatal(fresh.archive)
	}
}

func TestMonitorArchiveCorruptionAndIsolation(t *testing.T) {
	s, h, now := monitorArchiveFixture(t)
	h.add(now, monitorPoint{up: true}, monitorCounters{})
	s.persistMonitor(h, true)
	dir := s.monitorArchiveDir(h.realm)
	slot := archiveSlot(dir, now.Unix()/3600)
	raw, err := os.ReadFile(slot)
	if err != nil {
		t.Fatal(err)
	}
	var orig archiveBlock
	if json.Unmarshal(raw, &orig) != nil {
		t.Fatal("archive JSON")
	}
	check := func(skipped int) {
		t.Helper()
		v := &monitorHistory{realm: h.realm}
		s.openMonitorArchive(v, now)
		if len(v.points) > 0 || v.archive.skipped != skipped {
			t.Fatal(v.archive)
		}
	}
	for _, kind := range []string{"digest", "short", "duplicate", "realm", "hour", "generation"} {
		b := orig
		switch kind {
		case "digest":
			b.Digest = "wrong"
		case "short":
			b.Data = b.Data[:1]
		case "duplicate":
			b.Data = append(b.Data, b.Data...)
		case "realm":
			b.Realm = randHex(32)
		case "hour":
			b.Hour -= archiveHours
		case "generation":
			b.Revision = randHex(32)
		}
		if kind != "digest" {
			b.Digest = b.digest()
		}
		if err := writeJSON(slot, b); err != nil {
			t.Fatal(err)
		}
		switch kind {
		case "realm", "hour", "generation":
			check(0)
		default:
			check(1)
		}
	}
	outside := filepath.Join(s.state, "outside.json")
	if err := os.WriteFile(outside, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(slot); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, slot); err != nil {
		t.Fatal(err)
	}
	check(1)
	if _, err := s.archiveConfig("../outside"); err == nil {
		t.Fatal("unsafe realm")
	}
	badRealm := randHex(32)
	if err := os.Symlink(dir, s.monitorArchiveDir(badRealm)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.archiveConfig(badRealm); err == nil {
		t.Fatal("followed directory symlink")
	}
	point := packPoint(h.points[0])
	point.Peers[1].RTT = float32(math.NaN())
	if point.valid() {
		t.Fatal("accepted invalid RTT")
	}
}
