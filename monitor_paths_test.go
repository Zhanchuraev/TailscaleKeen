package main

import (
	"bytes"
	"testing"
)

func TestPathTimelineDoesNotInferIdleRoutesOrSingleMiss(t *testing.T) {
	var p presenceLog
	node := M{"ID": "client", "Online": true, "Active": true, "CurAddr": "test"}
	snap := M{"online": true, "backend_state": "Running", "peers": []M{node}}
	p.sample(100, snap)
	delete(node, "CurAddr")
	node["Relay"] = "region"
	p.sample(160, snap)
	node["PeerRelay"] = "peer"
	p.sample(220, snap)
	node["Active"] = false
	p.sample(280, snap)
	node["Active"] = true
	node["CurAddr"] = "test"
	p.sample(340, snap)
	delete(node, "CurAddr")
	p.sample(500, snap)
	node["Online"] = false
	p.sample(560, snap)
	node["Online"] = true
	p.sample(620, snap)
	node["Online"] = false
	p.sample(680, snap)
	p.sample(740, snap)
	got := p.paths.rows
	if len(got) != 3 || got[0] != (pathTransition{160, "client", "direct", "derp"}) ||
		got[1] != (pathTransition{220, "client", "derp", "relay"}) || got[2] != (pathTransition{680, "client", "online", "offline"}) {
		t.Fatal(got)
	}
	for i := range pathJournalLimit {
		p.paths.add(pathTransition{int64(i) + 800, "device", "direct", "derp"})
	}
	if len(p.paths.rows) != pathJournalLimit || p.paths.droppedAt != 680 {
		t.Fatal("unbounded timeline")
	}
}

func TestPathTimelineRestrictsObserversAndValidatesClockAndPath(t *testing.T) {
	const now int64 = 1800000000
	source := M{"self": M{"ID": "source"}, "peers": []M{{"ID": "reader"}, {"ID": "shared", "HostName": "secret"}, {"ID": "unshared"}}}
	local := M{"self": M{"ID": "reader"}, "peers": []M{{"ID": "source"}, {"ID": "shared"}}}
	var svc Service
	h := &svc.monitor.history
	h.realm = monitorRealm(source)
	h.presence.last = now
	h.presence.base = now - 86450
	for _, id := range []string{"shared", "reader", "unshared", "gone"} {
		h.presence.paths.add(pathTransition{now - 100, id, "direct", "derp"})
	}
	h.presence.paths.add(pathTransition{now - 86401, "shared", "relay", "direct"})
	h.disconnects.rows = []disconnectEvent{{At: now - 600, Signs: []string{"wan"}}, {At: now - 500, Signs: []string{"stopped"}}, {At: now - 240}}
	h.disconnects.previous = now
	report := svc.pathHistory(source, "reader", now)
	wire := jsonBytes(report)
	for _, key := range []string{"source", "shared", "reader", "secret", "gone", "wan", "stopped"} {
		if bytes.Contains(wire, []byte(key)) {
			t.Fatal(key)
		}
	}
	if len(report.Rows) != 4 || report.Partial {
		t.Fatal(report)
	}
	data, err := decodePathHistory(wire, local, "source", now)
	rows := nativeMaps(data["rows"])
	if err != nil || len(rows) != 3 || rows[0]["id"] != "source" || rows[2]["id"] != "shared" {
		t.Fatal(data, err)
	}
	if _, err := decodePathHistory(wire, local, "source", now+61); err == nil {
		t.Fatal("old result accepted")
	}
	report.Rows[0].After = "unrecognized"
	if _, err := decodePathHistory(jsonBytes(report), local, "source", now); err == nil {
		t.Fatal("unknown state accepted")
	}
	cmd := fleetExtraCommand{"topology", M{"action": "history"}}
	if !cmd.valid() || cmd.measuresPath() {
		t.Fatal("passive history")
	}
	if r := svc.runFleetExtra(t.Context(), source, "reader", cmd, fleetExtras{}); r.Error != "denied" {
		t.Fatal("missing permission")
	}
	cmd.Params["target"] = "unshared"
	if cmd.valid() {
		t.Fatal("selector accepted")
	}
	h.realm = "other"
	if r := svc.pathHistory(source, "reader", now); len(r.Rows) > 0 || !r.Partial {
		t.Fatal("stale profile")
	}
}
