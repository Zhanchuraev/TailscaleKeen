package main

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"
)

func TestMonitorPeersSelection(t *testing.T) {
	app := testPanel(t)
	svc := app.svc
	writeTestJSON(t, app.acc.path, M{"username": "fixture", "password_hash": "fixture"})
	token, sess := app.createSession("fixture")
	cookie := &http.Cookie{Name: "ts_panel", Value: token}
	snap := M{"self": M{"ID": "self"}, "prefs": M{"ControlURL": "https://first.example"}, "peers": []M{
		{"ID": "a", "TailscaleIPs": []string{"100.64.1.1"}},
		{"ID": "b", "TailscaleIPs": []string{"100.64.1.2"}},
		{"ID": "c", "TailscaleIPs": []string{"100.64.1.3"}},
		{"ID": "d", "TailscaleIPs": []string{"100.64.1.4"}},
	}}
	svc.ts.cache = snap
	svc.ts.cached = time.Now()
	epoch, realm := monitorEpoch(snap), monitorRealm(snap)
	// The single-target file from 1.48 is still a valid selection.
	writeTestJSON(t, svc.monitorTargetPath(), M{"realm": realm, "target": "b"})
	h := svc.bindMonitor(realm)
	if !slices.Equal(h.monitoredIDs(), []string{"b"}) {
		t.Fatal("lost 1.48 target")
	}
	rev := h.targetRevision()
	post := func(body M, want int) {
		t.Helper()
		got := panelRequest(app, "POST", "/api/monitor/target", body, cookie, sess.csrf)
		if got.Code != want {
			t.Fatal(got.Code, want, got.Body.String())
		}
	}
	for _, raw := range []any{nil, 5, []any{"a", 1}, []string{"a", "a"}, []string{""}, []string{"a", "b", "c", "d", "e"}} {
		post(M{"epoch": epoch, "targets": raw, "revision": rev}, 400)
	}
	for _, id := range []string{"self", "8.8.8.8", "--help", "absent"} {
		post(M{"epoch": epoch, "targets": []string{"a", id}, "revision": rev}, 409)
	}
	if h.targetRevision() != rev {
		t.Fatal("selection changed on invalid request")
	}
	ids := []string{"a", "b", "c", "d"}
	post(M{"epoch": epoch, "targets": ids, "revision": rev}, 200)
	rev4 := h.targetRevision()
	if rev4 == rev {
		t.Fatal("unchanged revision")
	}
	if c := NewService(svc.state).bindMonitor(realm); !slices.Equal(c.monitoredIDs(), ids) || c.targetRevision() != rev4 {
		t.Fatal("restart changed selection")
	}
	post(M{"epoch": epoch, "targets": []string{}, "revision": rev}, 409)
	post(M{"epoch": epoch, "target": "a"}, 409)
	post(M{"epoch": epoch, "targets": ids, "revision": rev4}, 200)
	post(M{"epoch": epoch, "targets": []string{}, "revision": rev4}, 200)
	if h.target != "" || len(h.monitoredIDs()) != 0 {
		t.Fatal("not stopped")
	}
	post(M{"epoch": epoch, "targets": ids, "revision": h.targetRevision()}, 200)
	if h.targetRevision() == rev4 {
		t.Fatal("removed history could reappear")
	}
	const path = "/api/monitor/peer-path"
	if panelRequest(app, "POST", path, M{"epoch": epoch}, nil, "").Code != 401 ||
		panelRequest(app, "POST", path, M{"epoch": epoch}, cookie, "").Code != 403 ||
		panelRequest(app, "POST", path, M{"epoch": epoch, "target": "a"}, cookie, sess.csrf).Code != 400 ||
		panelRequest(app, "POST", path, M{"epoch": "stale"}, cookie, sess.csrf).Code != 409 {
		t.Fatal("path request checks")
	}
}

func TestMonitorPeersHistory(t *testing.T) {
	var h monitorHistory
	h.setTargets([]string{"a", "b", "c", "d"})
	base := time.Unix(1800000000, 0)
	for n, v := range []float32{10, 15, -1, 50, 59} {
		p := monitorPoint{up: true}
		p.peerSamples[0] = peerQuality{Tried: true, RTT: v, Path: 2}
		if n == 0 {
			p.peerSamples[0].Path = 1
		}
		p.peerSamples[1] = peerQuality{Tried: true, RTT: 42, Path: 3}
		// Skipped third peer. A timeout on the fourth counts as loss.
		p.peerSamples[3] = peerQuality{Tried: true, RTT: -1}
		p.primaryQuality()
		h.add(base.Add(time.Duration(n)*time.Minute), p, monitorCounters{})
	}
	view := func() []M { return nativeMaps(h.view(h.last, "day", 86400, 300)["peer_quality"]) }
	rows := view()
	a := rows[0]
	if len(rows) != 4 || a["latency"] != 33.5 || a["loss"] != 20.0 || a["jitter"] != 7.0 || a["path"] != "derp" || a["derp_since"] != base.Unix()+60 {
		t.Fatal(rows)
	}
	if b := rows[1]; b["jitter"] != 0.0 || b["loss"] != 0.0 || b["path"] != "relay" {
		t.Fatal(b)
	}
	if c := rows[2]; c["loss"] != nil || c["latency"] != nil || c["jitter"] != nil || c["path"] != nil {
		t.Fatal(c)
	}
	if d := rows[3]; d["loss"] != 100.0 || d["latency"] != nil || d["jitter"] != nil {
		t.Fatal(d)
	}
	history := nativeMaps(h.view(h.last, "hour", 3600, 60)["peer_quality"])
	points := nativeMaps(history[0]["points"])
	if len(points) != 5 || points[1]["jitter"] != 5.0 || points[2]["jitter"] != nil || points[3]["jitter"] != nil || points[4]["jitter"] != 9.0 {
		t.Fatal(points)
	}
	h.setTargets([]string{"b", "e", "a"})
	next := view()
	if next[0]["latency"] != 42.0 || next[1]["loss"] != nil || next[2]["jitter"] != 7.0 || h.points[0].latency != 42.0 {
		t.Fatal(next)
	}
	h.setTarget("d")
	if view()[0]["loss"] != nil || h.points[0].attempted {
		t.Fatal("removed samples leaked")
	}
}

func TestMonitorPeersPathGaps(t *testing.T) {
	if monitorActivePath(M{"Online": true, "Relay": "configured"}) != "unknown" {
		t.Fatal("inactive peer is not on DERP")
	}
	var q qualityHistory
	q.include(60, 60, peerQuality{10, true, 1})
	q.include(240, 240, peerQuality{99, true, 2})
	if v := q.view("p", 240); v["derp_since"] != nil || v["jitter"] != nil || v["path"] != "derp" {
		t.Fatal(v)
	}
	if v := q.view("p", 360); v["path"] != nil {
		t.Fatal("stale path", v)
	}
}

func TestMonitorPeersNetcheck(t *testing.T) {
	const valid = `{"Regions":{"5":{"RegionID":5}}}`
	for _, tc := range []struct {
		regions, report string
		calls           int
		udp, nat        any
	}{
		{"{}", "", 1, nil, nil},
		{`{"Regions":{"5":{"RegionID":6}}}`, "", 1, nil, nil},
		{valid, `{"UDP":true,"RegionLatency":{"99":45}}`, 2, nil, nil},
		{valid, `{"UDP":false,"GlobalV4":"private"}`, 2, false, nil},
		{valid, `{"UDP":true,"MappingVariesByDestIP":true,"RegionLatency":{"5":45},"GlobalV4":"private"}`, 2, true, true},
	} {
		calls := 0
		run := func(ctx context.Context, d time.Duration, program string, args ...string) []byte {
			calls++
			if program != "fixture" || d > 6*time.Second {
				t.Fatal(program, d)
			}
			if calls == 1 && slices.Equal(args, []string{"debug", "derp-map"}) {
				return []byte(tc.regions)
			}
			if calls == 2 && slices.Equal(args, []string{"netcheck", "--format=json"}) {
				return []byte(tc.report)
			}
			t.Fatal(args)
			return nil
		}
		v := peerPathCheck(context.Background(), "fixture", run)
		if calls != tc.calls || v["udp"] != tc.udp || v["mapping_varies"] != tc.nat || v["GlobalV4"] != nil {
			t.Fatal(tc, v)
		}
	}
}
