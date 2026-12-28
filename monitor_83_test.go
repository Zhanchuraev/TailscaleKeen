package main

import (
	"bytes"
	"slices"
	"testing"
	"time"
)

func TestEightRSSWatchRequiresSustainedGrowthAtComparableLoad(t *testing.T) {
	var g memoryWatch
	var alerts monitorEvents
	base := int64(1700000000)
	p := monitorPoint{up: true, seconds: 60, routes: 3, online: 4, resources: &performanceSample{CPU: 1900, ClientCPU: 250, ClientRSS: 32768}}
	for i := range 240 {
		at := base + int64(i)*60
		panel := int64(16384 + i/60*4096)
		if i%60 == 0 {
			panel += 65536
		}
		g.sample(at, "12-45", panel, p, &alerts)
		if i < 224 && gs(g.report, "state") != "collecting" {
			t.Fatalf("early warning at %d", i)
		}
	}
	if gs(g.report, "state") != "compared" || alerts.count() != 1 || !alerts.issues[monitorSignal{"rss_growth", "panel"}].confirmed || len(alerts.recent) != 1 {
		t.Fatal(g.report, alerts)
	}
	at := base + 239*60
	if gs(g.view(at+101), "state") != "missing" {
		t.Fatal("stale comparison")
	}
	for _, field := range []string{"cpu", "client_cpu", "peers", "routes", "traffic"} {
		varied := slices.Clone(g.rows)
		for i := 180; i < len(varied); i++ {
			r := &varied[i]
			switch field {
			case "cpu":
				r.cpu += 1200
			case "client_cpu":
				r.clientCPU += 600
			case "peers":
				r.peers += 4
			case "routes":
				r.routes += 7
			case "traffic":
				r.kib += 160
			}
		}
		if result := memoryCheck(at, varied); result["state"] != "load" || result["field"] != field {
			t.Fatal(field, result)
		}
	}
	for _, trend := range [][4]int64{{16384, 16384, 16384, 40960}, {16384, 18432, 20480, 22528}, {65536, 68608, 71680, 74752}} {
		varied := slices.Clone(g.rows)
		for i := range varied {
			varied[i].panel = trend[i/60]
		}
		if gb(nativeMaps(memoryCheck(at, varied)["processes"])[0], "suspect") {
			t.Fatal("spike or small growth", trend)
		}
	}
	p.delta[0] = -1
	g.sample(at+60, "12-45", 32000, p, &alerts)
	if gs(g.report, "state") != "missing" || alerts.count() != 0 || len(alerts.recent) != 1 {
		t.Fatal("counter reset counted as recovery")
	}
	p.delta[0] = 0
	g.sample(at+120, "12-99", 32000, p, &alerts)
	if len(g.rows) != 1 {
		t.Fatal("compared across restarts")
	}
	g.sample(at+240, "12-99", 32000, p, &alerts)
	if len(g.rows) != 1 {
		t.Fatal("compared across gap")
	}
}

func TestEightMonitoringObservationsRespectProfileSamples(t *testing.T) {
	var h monitorHistory
	at := time.Unix(1700000000, 0)
	snap := M{"online": true, "backend_state": "Running", "peers": []M{{"ID": "a", "Online": true, "PrimaryRoutes": []any{"10.0.0.0/24"}}}}
	for i := range 241 {
		now := at.Add(time.Duration(i) * time.Minute)
		perf := performanceSample{CPU: 1200, ClientCPU: 100, ClientRSS: int32(16000 + i*60)}
		h.add(now, monitorPoint{up: true, online: 1, routes: -1, resources: &perf}, monitorCounters{int64(i * 1024), 0})
		h.observeDiagnostics(now, snap, performanceTicks{instance: "daemon"}, 16000, perf)
	}
	if !h.events.issues[monitorSignal{"rss_growth", "client"}].confirmed || len(h.memory.rows) != 240 || h.memory.rows[0].routes != 1 {
		t.Fatal(h.memory.report)
	}
	if h.presence.last != at.Unix()+240*60 {
		t.Fatal("presence not connected to sampler")
	}
	h.add(at, monitorPoint{}, monitorCounters{})
	if h.memory.at != 0 || h.presence.last != 0 || h.disconnects.previous != 0 {
		t.Fatal("clock rollback retained diagnostic baseline")
	}
}

func TestEightVisibilityDebounceExpiryAndIncompleteSnapshots(t *testing.T) {
	var j presenceLog
	base := int64(1700000000)
	sample := func(i int, peers ...M) {
		j.sample(base+60*int64(i), M{"online": true, "backend_state": "Running", "peers": peers})
	}
	a := M{"ID": "A", "HostName": "Printer", "Online": true}
	b := M{"ID": "B", "HostName": "Printer", "Online": false}
	sample(0, a)
	sample(1, a, b)
	sample(2, a)
	if len(j.rows) != 0 {
		t.Fatal("brief visibility created an event")
	}
	sample(3, a, b)
	sample(4, a, b)
	b["Online"] = true
	sample(5, a, b)
	sample(6, a, b)
	b["Online"] = false
	sample(7, a, b)
	sample(8, a, b)
	b["KeyExpiry"] = "2020-01-01T00:00:00Z"
	sample(9, a, b)
	sample(10, a, b)
	sample(11, a)
	sample(12, a)
	if len(j.rows) != 5 {
		t.Fatal(j.rows)
	}
	for i, k := range []string{"appeared", "online", "offline", "expired", "hidden"} {
		e := j.rows[i]
		if e.Kind != k || e.At != base+int64(3+i*2)*60 || e.Node != j.rows[0].Node || e.Node == "B" || i > 0 && e.Seconds != 120 {
			t.Fatal(i, e)
		}
	}
	sample(13, a, a)
	sample(14)
	sample(15)
	sample(17, a)
	sample(18, a)
	if len(j.rows) != 5 || j.gaps != 2 || j.view(base + 18*60)["state"] != "ready" {
		t.Fatal(j.gaps, j.rows)
	}
	j.sample(base+19*60, nil)
	sample(20)
	sample(21)
	if len(j.rows) != 5 || j.gaps != 3 {
		t.Fatal("read error inferred withdrawal")
	}
	for i := range presenceLimit + 20 {
		j.append(base+int64(i), "other", visibilityState{}, "online")
	}
	if len(j.rows) != presenceLimit || j.omitted != 25 || len(j.view(base + 8*86400)["rows"].([]visibilityEvent)) != 0 {
		t.Fatal("history limit")
	}
}

func TestEightDisconnectEvidenceAtTransitionAndReadGap(t *testing.T) {
	var d disconnectLog
	up := M{"online": true, "backend_state": "Running"}
	down := M{"online": false, "backend_state": "Running", "health": []any{"DNS failure", "DERP unreachable"}}
	ok := unknownPerformance()
	d.sample(60, up, "1", linkMinute{at: 60, known: 3, up: 3}, ok)
	d.sample(120, down, "2", linkMinute{at: 120, known: 1, up: 0}, performanceSample{CPU: 9000, RAM: 9000, Temp: 850})
	d.sample(180, down, "2", linkMinute{}, ok)
	d.sample(240, up, "2", linkMinute{}, ok)
	if len(d.rows) != 1 || !slices.Equal(d.rows[0].Signs, []string{"process", "uplink", "dns", "derp", "cpu", "ram", "temperature"}) || d.rows[0].WANLost != 1 || d.rows[0].Recovered != 240 {
		t.Fatal(d.rows)
	}
	d.sample(300, M{"online_known": false, "backend_state": "Running", "online": false}, "2", linkMinute{}, ok)
	d.sample(360, down, "2", linkMinute{}, ok)
	d.sample(420, up, "2", linkMinute{}, ok)
	d.sample(600, down, "2", linkMinute{}, ok)
	if len(d.rows) != 1 {
		t.Fatal("gap reported as outage")
	}
	d.sample(660, up, "2", linkMinute{}, ok)
	d.sample(720, M{"online": false, "backend_state": "Running"}, "2", linkMinute{}, ok)
	d.sample(780, nil, "", linkMinute{}, ok)
	d.sample(840, up, "2", linkMinute{}, ok)
	rows := d.view(120, 840)
	if len(rows) != 2 || !rows[0].Interrupted || rows[0].Recovered != 0 || !slices.Equal(rows[0].Signs, []string{"unknown"}) || len(d.view(721, 840)) != 0 {
		t.Fatal(rows)
	}
	d.sample(900, M{"backend_state": "NeedsLogin", "self": M{"Expired": true}, "prefs": M{"WantRunning": false}}, "2", linkMinute{}, ok)
	if !slices.Equal(d.rows[2].Signs, []string{"stopped", "expired", "login"}) {
		t.Fatal(d.rows)
	}
}

func TestEightRemoteMapIsOptInAndIntersectsLocalPeers(t *testing.T) {
	grant := fleetExtras{Topology: true}
	if grant.allows("topology", "view") || !grant.allows("topology", "admin") || fleetLocalExtras.covers(grant) || fleetLocalExtras.allows("topology", "admin") || grant.allows("probe", "admin") {
		t.Fatal("wrong permission scope")
	}
	if (fleetExtraCommand{"topology", M{"action": "paths", "id": "target"}}).valid() {
		t.Fatal("requested a target")
	}
	source := M{"self": M{"ID": "remote"}, "online": true, "backend_state": "Running", "peers": []M{
		{"ID": "reader", "Online": true}, {"ID": "common", "HostName": "Sensitive", "Online": true, "Active": true, "CurAddr": "198.51.100.1:42"},
		{"ID": "idle", "Online": true, "Active": false, "Relay": "private"}, {"ID": "unshared", "Online": true, "Active": true, "PeerRelay": "secret"},
		{"ID": "missing", "Active": true, "Relay": "secret"}, {"ID": "offline", "Online": false},
	}}
	local := M{"self": M{"ID": "reader"}, "peers": []M{{"ID": "remote"}, {"ID": "common"}, {"ID": "idle"}, {"ID": "missing"}, {"ID": "offline"}}}
	report := topologySnapshot(source, "reader")
	wire := jsonBytes(report)
	for _, forbidden := range []string{"Sensitive", "unshared", "198.51.100", "private", "secret", "common"} {
		if bytes.Contains(wire, []byte(forbidden)) {
			t.Fatal("raw metadata leaked")
		}
	}
	if len(report.Rows) != 5 || report.Rows[2].State != "relay" || report.Rows[3].State != "unknown" {
		t.Fatal(report)
	}
	data, err := decodeTopology(wire, local, "remote")
	rows := nativeMaps(data["rows"])
	if err != nil || len(rows) != 4 || rows[0]["state"] != "direct" || rows[1]["state"] != "idle" || rows[2]["state"] != "unknown" || rows[3]["state"] != "offline" || data["epoch"] != monitorEpoch(local) {
		t.Fatal(data, err)
	}
	report.Rows[0].State = "invented"
	if _, err := decodeTopology(jsonBytes(report), local, "remote"); err == nil {
		t.Fatal("unrecognized remote data")
	}
	report.Rows[0] = report.Rows[1]
	if _, err := decodeTopology(jsonBytes(report), local, "remote"); err == nil {
		t.Fatal("duplicate observation")
	}
	if _, err := decodeTopology([]byte(`{"rows":[],"ip":"test"}`), local, "remote"); err == nil {
		t.Fatal("arbitrary key forwarded")
	}
}
