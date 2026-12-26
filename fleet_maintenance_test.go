package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func maintenanceWire(t *testing.T, data M) M {
	t.Helper()
	var wire M
	if e := json.Unmarshal(jsonBytes(data), &wire); e != nil {
		t.Fatal(e)
	}
	if !fleetMaintenanceValid(wire) {
		t.Fatal("invalid maintenance response", wire)
	}
	return wire
}

func TestFleetMaintenanceMonitoringScopeAndWire(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	realm := lanPeerRealm(snap)
	initial := maintenanceWire(t, s.fleetMaintenanceView(snap))
	if initial["monitor"] != nil {
		t.Fatal("invented measurements")
	}
	snap["health"] = []any{"private health order hskey-not-shared"}
	s.event("fleet_control_apply", M{"realm": realm, "settings": "hskey-not-shared"})
	s.event("fleet_control_failed", M{"realm": "other"})
	s.event("secret_command", M{"realm": realm})
	s.event("account_changed", nil)
	h := s.bindMonitor(realm)
	at := time.Now()
	h.add(at.Add(-time.Minute), monitorPoint{}, monitorCounters{})
	h.add(at, monitorPoint{online: 2, total: 3, attempted: true, latency: 25, resources: &performanceSample{CPU: 375, Temp: 620}}, monitorCounters{600, 180})
	h.events.update(at.Unix(), "route", "192.0.2.0/24", "192.0.2.0/24", true, true)
	h.events.update(at.Unix(), "peer", "node", "hskey-not-shared", true, true)
	h.events.update(at.Unix(), "self", "", "https://hidden.domain/test", true, true)
	view := maintenanceWire(t, s.fleetMaintenanceView(snap))
	if view["revision"] != initial["revision"] || len(gl(view, "logs")) != 1 || len(gl(view, "alerts")) != 3 || len(gl(view, "events")) != 3 || view["health_count"] != float64(1) {
		t.Fatal(view)
	}
	latest := gm(view, "monitor")
	if len(latest) != 7 || latest["resources"] != nil {
		t.Fatal("extended local history in legacy control reply")
	}
	if perf := s.performanceReport(snap, at); perf == nil || perf.Slots[11].Metrics == nil || perf.Slots[11].Metrics.Temp != 620 {
		t.Fatal("resource measurements missing from the negotiated report")
	}
	if latest["rx"] != float64(10) || latest["tx"] != float64(3) || latest["latency"] != float64(25) || latest["loss"] != float64(0) {
		t.Fatal(latest)
	}
	raw := string(jsonBytes(view))
	for _, s := range []string{"hskey-", "account_changed", "private health", "hidden.domain", "fleet_control_failed", "secret_command", "example.test"} {
		if strings.Contains(raw, s) {
			t.Fatal("private details leaked", s)
		}
	}
	for _, bad := range []func(M){
		func(v M) { v["extra"] = true },
		func(v M) { gm(v, "monitor")["resources"] = M{} },
		func(v M) { v["logs"] = nil },
		func(v M) { gl(v, "logs")[0].(M)["details"] = "extra" },
		func(v M) { gl(v, "logs")[0].(M)["event"] = "unknown" },
		func(v M) { gl(v, "alerts")[0].(M)["subject"] = "hskey-test" },
		func(v M) { gl(v, "events")[0].(M)["state"] = "unknown" },
		func(v M) { gm(v, "monitor")["rx"] = -1.0 },
		func(v M) { gm(v, "monitor")["loss"] = 101.0 },
		func(v M) { v["backups"] = []any{M{"id": "../../", "created_at": 1.0}} },
	} {
		v := maintenanceWire(t, view)
		bad(v)
		if fleetMaintenanceValid(v) {
			t.Fatal("invalid response trusted", v)
		}
	}
	gm(snap, "prefs")["ControlURL"] = "https://other.invalid"
	next := maintenanceWire(t, s.fleetMaintenanceView(snap))
	if next["monitor"] != nil || len(gl(next, "logs"))+len(gl(next, "events"))+len(gl(next, "alerts")) != 0 || next["revision"] == view["revision"] {
		t.Fatal("cross-profile response", next)
	}
}

func TestFleetMaintenanceCreateAndRestoreScopedBackup(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	request := M{"action": "backup", "values": M{}}
	plan, undo, changes, e := s.fleetMaintenancePlan(snap, request)
	if e != nil || undo != nil || !fleetChangesSafe(changes) || len(s.backupIndex()) != 0 {
		t.Fatal("backup plan", changes, e)
	}
	plan["realm"] = lanPeerRealm(snap)
	plan["source"] = "node9"
	if e = s.fleetMaintenanceApply(plan); e != nil {
		t.Fatal(e)
	}
	if _, _, _, e = s.fleetMaintenancePlan(snap, request); e == nil {
		t.Fatal("missing creation cooldown")
	}
	v := maintenanceWire(t, s.fleetMaintenanceView(snap))
	if len(gl(v, "backups")) != 1 {
		t.Fatal("expected one backup", v)
	}
	id := gs(gl(v, "backups")[0].(M), "id")
	backup, e := s.getBackup(id)
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(s.state, "backups", id+".json")
	flags := gm(backup, "settings")
	flags["accept_dns"] = true
	flags["ssh"] = true
	flags["shields_up"] = true
	flags["hostname"] = "hidden-router"
	flags["routes"] = []string{"192.0.2.0/24"}
	if e = writeJSON(path, backup); e != nil {
		t.Fatal(e)
	}
	v2 := maintenanceWire(t, s.fleetMaintenanceView(snap))
	raw := string(jsonBytes(v2))
	if v2["revision"] == v["revision"] || strings.Contains(raw, "hidden-router") || strings.Contains(raw, "192.0.2") || strings.Contains(raw, "example.test") {
		t.Fatal(v2)
	}
	req := M{"action": "restore", "values": M{"backup": id}}
	restore, undo, changes, e := s.fleetMaintenancePlan(snap, req)
	if e != nil || undo == nil || !fleetChangesSafe(changes) {
		t.Fatal(e, changes)
	}
	if gm(undo, "before")["accept_dns"] != false || gm(undo, "after")["accept_dns"] != true {
		t.Fatal("restore lacks rollback", undo)
	}
	params := gm(gm(restore, "network"), "params")
	if params["accept_dns"] != true || len(fleetRestorable(params)) != len(params) {
		t.Fatal("extra preferences", params)
	}
	backup["server"] = "https://another.invalid"
	if e = writeJSON(path, backup); e != nil {
		t.Fatal(e)
	}
	if _, _, _, e = s.fleetMaintenancePlan(snap, req); e == nil {
		t.Fatal("foreign backup")
	}
	restore["realm"], restore["source"] = lanPeerRealm(snap), "node9"
	if e = s.fleetMaintenanceApply(restore); e == nil || errMsg(e) != fleetStale {
		t.Fatal("accepted changed backup", e)
	}
	for _, p := range []M{
		{"action": "restart", "values": M{}},
		{"action": "backup", "values": M{"file": "bad"}},
		{"action": "restore", "values": M{"backup": "../bad"}},
		{"action": "restore", "values": M{"backup": id, "ssh": true}},
		{"action": "restart-panel", "values": M{"args": "ignore"}},
		{"action": "restart-client", "values": M{}},
	} {
		if _, _, _, e = s.fleetMaintenancePlan(snap, p); e == nil {
			t.Fatal("unsafe request", p)
		}
	}
}

func TestFleetRestartExclusions(t *testing.T) {
	s := NewService(t.TempDir())
	s.reboot = &routerReboot{ports: &Ports{}, available: func() bool { return true }}
	s.reboot.ports.pending = M{"new_port": 9090}
	if _, e := s.reserveFleetRestart(); e == nil {
		t.Fatal("pending port")
	}
	s.reboot.ports.pending = nil
	s.fleet.queue.active = "update"
	if _, e := s.reserveFleetRestart(); e == nil {
		t.Fatal("update active")
	}
	s.fleet.queue.active = ""
	release, e := s.reserveFleetRestart()
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.reserveFleetRestart(); e == nil {
		t.Fatal("double reservation")
	}
	if e = s.checkReboot("router_reboot", true); e == nil {
		t.Fatal("router reboot during restart")
	}
	release()
	if e = s.checkReboot("router_reboot", false); e != nil {
		t.Fatal(e)
	}
	if e = s.fleetRestart("restart-panel", "unbound", "unknown", "bad"); e == nil {
		t.Fatal("restart outside production")
	}
	if _, e = os.Stat(s.fleetRestartStamp()); !os.IsNotExist(e) {
		t.Fatal("stale dispatch", e)
	}
}
