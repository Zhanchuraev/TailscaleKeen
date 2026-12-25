package main

import (
	"bytes"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func testFleetPin(snap M, id string) fleetPin {
	p := fleetPin{Controller: policyRevision(M{"id": id}), Target: Version}
	p.Identity = p.fingerprint("opkgtun0", snap)
	return p
}
func TestFleetUpdateNetworkPin(t *testing.T) {
	snap := lanTestSnapshot()
	pin := testFleetPin(snap, "node9")
	calls := 0
	probe := func(tun string, _ M, id string, ip netip.Addr) bool {
		calls++
		return tun == "opkgtun0" && id == "node9" && ip.String() == "100.65.0.18"
	}
	if !pin.matches("opkgtun0", snap, probe) || calls != 1 {
		t.Fatal("healthy remote controller")
	}
	local := testFleetPin(snap, "123")
	if !local.matches("opkgtun0", snap, probe) || calls != 1 {
		t.Fatal("local controller dialed")
	}
	if pin.matches("opkgtun0", snap, func(string, M, string, netip.Addr) bool { return false }) {
		t.Fatal("controller unreachable")
	}
	if pin.matches("opkgtun1", snap, probe) {
		t.Fatal("different tun")
	}
	for i, change := range []func(M){
		func(s M) { gm(s, "self")["ID"] = "new" },
		func(s M) { gm(s, "self")["TailscaleIPs"] = []string{"100.65.0.13"} },
		func(s M) { gm(s, "prefs")["ControlURL"] = "https://different.test" },
		func(s M) { gm(s, "prefs")["RouteAll"] = true },
		func(s M) { peersOf(s)[0]["Online"] = false },
		func(s M) { s["online"] = false },
		func(s M) { s["backend_state"] = "Stopped" },
		func(s M) { s["peers"] = append(peersOf(s), M{"ID": "other", "TailscaleIPs": []string{"100.65.0.18"}}) },
	} {
		other := lanTestSnapshot()
		change(other)
		if pin.matches("opkgtun0", other, probe) {
			t.Fatalf("changed network %d", i)
		}
	}
	if calls != 1 {
		t.Fatal("tried network after identity mismatch")
	}
}

func TestFleetUpdateClientPin(t *testing.T) {
	p := testFleetPin(lanTestSnapshot(), "node9")
	p.Target = "1.80.2"
	info := M{"current": "1.80.1", "daemon_running": "1.80.1", "daemon_file": "1.80.1", "latest": "1.80.2", "available": true}
	if !p.clientRelease(info) {
		t.Fatal("valid release declined")
	}
	for k, v := range (M{"current": "1.80.3", "daemon_running": "", "daemon_file": "1.79.0", "available": false, "latest": "1.80.4"}) {
		old := info[k]
		info[k] = v
		if p.clientRelease(info) {
			t.Fatal("accepted changed release", k)
		}
		info[k] = old
	}
	s := NewService(t.TempDir())
	if _, e := installClientPairPinned(s, true, false, nil, &p); e == nil {
		t.Fatal("fresh update by remote")
	}
	if _, e := installClientPairPinned(s, false, true, M{"action": "update_awg"}, &p); e == nil {
		t.Fatal("AWG update by remote")
	}
	if _, e := installClientPairPinned(s, false, false, M{"action": "repair_official"}, &p); e == nil {
		t.Fatal("forced repair by remote")
	}
	e := errors.New("fixture")
	if fleetRolledBack(e) || !fleetRolledBack(fleetRollbackError{e}) {
		t.Fatal("incorrect rollback indicator")
	}
}

func TestFleetUpdateBackup(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	p := testFleetPin(snap, "123")
	if e := p.backup(s); e != nil {
		t.Fatal(e)
	}
	items, _ := filepath.Glob(filepath.Join(s.state, "backups", "*.json"))
	if len(items) != 1 || gm(readJSON(items[0]), "settings") == nil {
		t.Fatal("missing settings backup")
	}
	if fi, e := os.Stat(items[0]); e != nil || fi.Mode().Perm()&0077 != 0 {
		t.Fatal("backup permissions", e)
	}
	p.Identity = strings.Repeat("a", 64)
	if e := p.backup(s); e == nil {
		t.Fatal("wrong network")
	}
	items, _ = filepath.Glob(filepath.Join(s.state, "backups", "*.json"))
	if len(items) != 1 {
		t.Fatal("unexpected second backup")
	}
}

func TestFleetUpdateWorkerPin(t *testing.T) {
	dir := t.TempDir()
	if check, e := prepareFleetPanel(dir, "", false, nil); check != nil || e != nil {
		t.Fatal("legacy installer", e)
	}
	rec := M{"version": Version, "from_version": "1.35.0", "id": randHex(12), "fleet_guard": testFleetPin(lanTestSnapshot(), "node9")}
	if e := updateJournal(dir, rec, "prepared", nil); e != nil {
		t.Fatal(e)
	}
	disk := readJSON(filepath.Join(dir, "panel-update", "transaction.json"))
	if p, e := fleetWorkerPin(disk); e != nil || p == nil {
		t.Fatal("missing pin", e)
	}
	raw := jsonBytes(publicReceipt(disk))
	if bytes.Contains(raw, []byte("fleet")) || bytes.Contains(raw, []byte("controller")) {
		t.Fatal("private data in receipt")
	}
	if _, e := prepareFleetPanel(dir, "1.34.0", true, disk); e == nil {
		t.Fatal("current version changed")
	}
	for _, wrong := range []any{nil, "", M{}, M{"identity": strings.Repeat("f", 64)}} {
		disk["fleet_guard"] = wrong
		if _, e := fleetWorkerPin(disk); e == nil {
			t.Fatal("invalid pin accepted")
		}
	}
	if e := updateJournal(dir, rec, "error", errors.New("fixture")); e != nil {
		t.Fatal(e)
	}
	if _, ok := rec["fleet_guard"]; ok {
		t.Fatal("private pin was archived")
	}
}

// A successful loopback HTTP check alone must not commit a disconnected panel.
// Every path and every service operation below belongs to a temporary fixture.
func TestFleetUpdateRollbackOnLostConnection(t *testing.T) {
	root := t.TempDir()
	at := func(path string) string { return filepath.Join(root, strings.TrimPrefix(path, "/")) }
	state, app := at(liveState), at(appPath)
	old := map[string]string{
		at(panelInit):                       "old init\n",
		filepath.Join(app, serverFile):      "old executable\n",
		filepath.Join(app, "VERSION"):       "1.35.0\n",
		filepath.Join(state, "config.json"): `{"version":"1.35.0","port":8092}`,
		filepath.Join(state, "auth.json"):   `{"password_hash":"owner"}`,
	}
	for path, data := range old {
		if e := putFile(path, []byte(data), 0600); e != nil {
			t.Fatal(e)
		}
	}
	candidate := filepath.Join(root, "candidate")
	if e := putFile(candidate, []byte("#!/bin/sh\necho "+Version+"\n"), 0755); e != nil {
		t.Fatal(e)
	}
	controls := []string{}
	ctrl := func(path, op string, _ time.Duration) error {
		if path != at(panelInit) {
			t.Fatal("outside fixture")
		}
		controls = append(controls, op)
		return nil
	}
	networkChecks := 0
	lost := errors.New("lost link to controller")
	guard := func(path, v string, ok bool, rec M) (func() error, error) {
		if path != state || v != "1.35.0" || !ok {
			t.Fatal("wrong guard scope")
		}
		if pin, e := fleetWorkerPin(rec); e != nil || pin == nil {
			t.Fatal("worker pin", e)
		}
		return func() error {
			networkChecks++
			if networkChecks == 1 {
				return lost
			}
			return nil
		}, nil
	}
	rec := M{"version": Version, "from_version": "1.35.0", "id": randHex(12), "fleet_guard": testFleetPin(lanTestSnapshot(), "node9")}
	err := activateGuardedPanelAt(root, candidate, readJSON(filepath.Join(state, "config.json")), rec, ctrl, func(M, string, bool) bool { return true }, func(*Service, M) (any, error) { return nil, nil }, guard)
	if !errors.Is(err, lost) || networkChecks != 2 || !slices.Equal(controls, []string{"stop", "start", "stop", "start"}) {
		t.Fatal("incorrect lifecycle", err, controls, networkChecks)
	}
	if gs(rec, "state") != "rolled_back" {
		t.Fatal("rollback not acknowledged")
	}
	for path, data := range old {
		b, e := os.ReadFile(path)
		if e != nil || string(b) != data {
			t.Fatal("not restored", path, e)
		}
	}
}
