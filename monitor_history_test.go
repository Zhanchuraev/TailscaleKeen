package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMonitorHistoryPeriodsAndDiscontinuities(t *testing.T) {
	var s Service
	h := &s.monitor.history
	base := time.Unix(1800000000, 0)
	for n := int64(0); n < 3; n++ {
		v := monitorCounts(M{"rx_bytes": 600 * n, "tx_bytes": 120 * n}, M{"paths": []M{{"path": "direct", "rx": int64(1<<32) + 30*n}}})
		h.add(base.Add(time.Duration(n)*time.Minute), monitorPoint{up: true, total: 3, online: 2, routes: 4, attempted: n != 0, latency: float64(23 - 12*n)}, v)
	}
	latest := base.Add(120 * time.Second)
	day := h.view(latest, "day", 86400, 300)
	rows := nativeMaps(day["points"])
	if len(rows) != 1 || rows[0]["rx"] != 10.0 || rows[0]["tx"] != 2.0 || rows[0]["latency"] != 11.0 || rows[0]["loss"] != 50.0 {
		t.Fatal(rows)
	}
	paths := nativeMaps(day["paths"])
	if paths[0]["rx"] != 60.0 || paths[0]["tx"] != nil || paths[1]["rx"] != nil {
		t.Fatal(paths)
	}
	export := s.monitorExportSnapshot()
	if export["routes"] != 4 || export["loss"] != 100.0 || export["latency"] != nil || export["rx"] != 10.0 || export["up"] != true {
		t.Fatal(export)
	}
	h.setTarget("another")
	if v := s.monitorExportSnapshot(); v["loss"] != nil || v["rx"] != 10.0 {
		t.Fatal(v)
	}
	h.add(latest.Add(time.Minute), monitorPoint{}, monitorCounters{5, 120})
	if v := s.monitorExportSnapshot(); v["rx"] != nil || v["tx"] != nil {
		t.Fatal("counter reset spike", v)
	}
	h.add(latest.Add(4*time.Minute), monitorPoint{}, monitorCounters{6000, 240})
	if v := s.monitorExportSnapshot(); v["rx"] != nil {
		t.Fatal("spanned outage", v)
	}
	h.add(latest.Add(5*time.Minute), monitorPoint{invalid: true}, monitorCounts(nil, nil))
	if v := s.monitorExportSnapshot(); v["up"] != nil || v["online"] != nil || v["total"] != nil || v["routes"] != nil {
		t.Fatal("read failure implies offline", v)
	}
	h.add(base, monitorPoint{}, monitorCounters{2, 2})
	if len(h.points) != 1 || s.monitorExportSnapshot()["rx"] != nil {
		t.Fatal("clock moved backwards")
	}
}

func TestMonitorHistoryWeek(t *testing.T) {
	var h monitorHistory
	base := time.Unix(1800000000, 0)
	for i := 0; i <= monitorCapacity+80; i++ {
		h.add(base.Add(time.Duration(i)*time.Minute), monitorPoint{online: i}, monitorCounters{int64(i) * 60})
	}
	if len(h.points) != monitorCapacity {
		t.Fatal("sample limit")
	}
	for _, p := range []struct {
		name       string
		span, step int64
	}{{"hour", 3600, 60}, {"day", 86400, 300}, {"week", 604800, 1800}} {
		view := h.view(h.last, p.name, p.span, p.step)
		rows := nativeMaps(view["points"])
		if n := int64(len(rows)); n < p.span/p.step || n > p.span/p.step+1 || rows[n-1]["online"] != monitorCapacity+80 {
			t.Fatal(p.name, n)
		}
		for i, row := range rows {
			if row["rx"] != 1.0 || i > 0 && row["at"].(int64)-rows[i-1]["at"].(int64) != p.step {
				t.Fatal(p.name, i, row)
			}
		}
	}
}

func TestMonitorHistoryWindowAndStorage(t *testing.T) {
	var h monitorHistory
	base := time.Unix(1800000000, 0)
	h.add(base, monitorPoint{}, monitorCounters{})
	initial := cap(h.points)
	if initial >= monitorCapacity {
		t.Fatal("reserved a week for one sample")
	}
	for i := 1; i < monitorCapacity+30; i++ {
		h.add(base.Add(time.Duration(i)*time.Minute), monitorPoint{online: i}, monitorCounters{int64(i) * 60})
	}
	if cap(h.points) != monitorCapacity {
		t.Fatal("ring capacity", cap(h.points))
	}
	now := h.last.Add(-5 * time.Minute)
	rows := nativeMaps(h.view(now, "hour", 3600, 60)["points"])
	if len(rows) != 60 || rows[0]["at"] != now.Unix()-3540 || rows[59]["at"] != now.Unix() {
		t.Fatal("unexpected wrapped range", len(rows))
	}
	if len(nativeMaps(h.view(base, "hour", 3600, 60)["points"])) != 0 {
		t.Fatal("included future samples")
	}
	h.add(base, monitorPoint{}, monitorCounters{})
	if cap(h.points) != initial || len(h.points) != 1 {
		t.Fatal("clock reset retained stale samples")
	}
}

func TestMonitorHistoryScopeAndTarget(t *testing.T) {
	app := testPanel(t)
	const history = "/api/monitor/history"
	const set = "/api/monitor/target"
	if panelRequest(app, "GET", history, nil, nil, "").Code != 401 || panelRequest(app, "POST", set, M{}, nil, "").Code != 401 {
		t.Fatal("guest access")
	}
	writeTestJSON(t, app.acc.path, M{"username": "fixture", "password_hash": "fixture"})
	token, sess := app.createSession("fixture")
	cookie := &http.Cookie{Name: "ts_panel", Value: token}
	snap := M{"self": M{"ID": "self"}, "prefs": M{"ControlURL": "https://first.example"}, "peers": []M{{"ID": "peer", "TailscaleIPs": []string{"100.64.1.2"}, "Online": false}}}
	svc := app.svc
	svc.ts.cache = snap
	svc.ts.cached = time.Now()
	epoch := monitorEpoch(snap)
	post := func(peer string, code int) {
		t.Helper()
		if got := panelRequest(app, "POST", set, M{"target": peer, "epoch": epoch}, cookie, sess.csrf); got.Code != code {
			t.Fatal(peer, got.Code, got.Body.String())
		}
	}
	if w := panelRequest(app, "POST", set, M{"target": "peer", "epoch": epoch}, cookie, ""); w.Code != 403 {
		t.Fatal("csrf", w.Code)
	}
	if w := panelRequest(app, "GET", history+"?period=all", nil, cookie, ""); w.Code != 400 {
		t.Fatal("unexpected period")
	}
	for _, v := range []string{"self", "8.8.8.8", "--help", "http://test.invalid", "unknown"} {
		post(v, 409)
	}
	post("peer", 200)
	if _, ok := monitorTSMP(snap, "peer"); ok {
		t.Fatal("attempt to ping offline peer")
	}
	if c := NewService(svc.state).bindMonitor(monitorRealm(snap)); c.target != "peer" {
		t.Fatal("lost selection")
	}
	svc.monitor.history.add(time.Now(), monitorPoint{}, monitorCounters{})
	for _, period := range []string{"hour", "day", "week"} {
		w := panelRequest(app, "GET", history+"?period="+period, nil, cookie, "")
		var v M
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || v["period"] != period || v["target"] != "peer" || len(nativeMaps(v["points"])) != 1 || strings.Contains(w.Body.String(), "first.example") {
			t.Fatal(period, w.Code)
		}
	}
	gm(snap, "prefs")["ControlURL"] = "https://second.example"
	post("peer", 409)
	v, e := svc.monitorHistoryView("hour")
	if e != nil || v["target"] != "" || len(nativeMaps(v["points"])) != 0 || svc.monitorExportSnapshot() != nil {
		t.Fatal("history crossed profile")
	}
	gm(snap, "prefs")["ControlURL"] = "https://first.example"
	post("", 200)
	if c := NewService(svc.state).bindMonitor(monitorRealm(snap)); c.target != "" {
		t.Fatal("did not clear target")
	}
}

func TestMonitorTSMPSocket(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != "POST" || r.URL.Path != "/localapi/v0/ping" || q.Get("type") != "TSMP" || q.Get("size") != "0" {
			w.WriteHeader(400)
			return
		}
		switch ip := q.Get("ip"); ip {
		case "100.64.1.2":
			delay := .025
			json.NewEncoder(w).Encode(clientPong{IP: ip, LatencySeconds: &delay})
		case "100.64.1.3":
			<-r.Context().Done()
		default:
			w.WriteHeader(500)
		}
	})}
	go srv.Serve(ln)
	defer srv.Close()
	if ms, ok := probeMonitorSocket(path, "100.64.1.2", time.Second); !ok || ms != 25 {
		t.Fatal("latency", ok, ms)
	}
	if ms, ok := probeMonitorSocket(path, "100.64.1.3", 150*time.Millisecond); !ok || ms != -1 {
		t.Fatal("timeout", ok, ms)
	}
	for _, p := range []string{path, path + "-missing"} {
		if _, ok := probeMonitorSocket(p, "100.64.1.4", time.Second); ok {
			t.Fatal("local error counted")
		}
	}
}

func TestMonitorStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s := &Service{}
	s.watchMonitor(ctx)
	if s.monitorExportSnapshot() != nil {
		t.Fatal("fictitious initial state")
	}
}
