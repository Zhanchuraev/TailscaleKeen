package main

import (
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func sampleDeviceFixture() M {
	return M{"self": M{"ID": "self"}, "prefs": M{"ControlURL": "https://controller.invalid"}, "backend_state": "Running", "online": true, "peers": []M{
		{"ID": "phone", "HostName": "MyPhone", "Online": true, "TailscaleIPs": []string{"100.64.0.4"}, "RxBytes": float64(50), "TxBytes": float64(70)},
	}}
}
func TestMonitorDeviceScope(t *testing.T) {
	app := testPanel(t)
	svc := app.svc
	snap := sampleDeviceFixture()
	svc.ts.cache = snap
	svc.ts.cached = time.Now()
	realm := monitorRealm(snap)
	h := svc.bindMonitor(realm)
	at := time.Now().Unix()
	h.devices.sample(at-70, realm, snap, nil, true)
	peersOf(snap)[0]["RxBytes"] = float64(150)
	h.devices.sample(at-10, realm, snap, nil, true)
	report, err := svc.monitorDeviceView("", "hour", monitorEpoch(snap))
	if err != nil || report["window"].(deviceWindow).RX != 100 {
		t.Fatal(report, err)
	}
	if _, err := svc.monitorDeviceView("", "invalid", monitorEpoch(snap)); err == nil {
		t.Fatal("bad period accepted")
	}
	if _, err := svc.monitorDeviceView("", "hour", "stale"); err == nil {
		t.Fatal("stale epoch accepted")
	}
	writeTestJSON(t, app.acc.path, M{"username": "fixture", "password_hash": "fixture"})
	path := "/api/monitor/devices?period=hour&epoch=" + monitorEpoch(snap)
	if w := panelRequest(app, "GET", path, nil, nil, ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	token, _ := app.createSession("fixture")
	if w := panelRequest(app, "GET", path, nil, &http.Cookie{Name: "ts_panel", Value: token}, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "MyPhone") {
		t.Fatal(w.Code, w.Body.String())
	}
	if svc.bindMonitor(randHex(32)).devices.data != nil {
		t.Fatal("device history crossed profiles")
	}
}
func TestMonitorDeviceArchive(t *testing.T) {
	s, h, at := monitorArchiveFixture(t)
	snap := sampleDeviceFixture()
	lan := []routerClient{{MAC: "00:33:44:55:66:77", Name: "LivingRoom", Online: true, RXBytes: routerClientNumber("42"), TXBytes: routerClientNumber("5")}}
	h.devices.sample(at.Unix()-60, h.realm, snap, lan, true)
	lan[0].RXBytes = routerClientNumber("48")
	h.devices.sample(at.Unix(), h.realm, snap, lan, true)
	h.add(at, monitorPoint{}, monitorCounters{})
	dir := s.monitorArchiveDir(h.realm)
	path := deviceSlot(dir, (at.Unix()-1)/86400)
	s.persistMonitor(h, true)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("no opt-in")
	}
	h.archive.Devices = true
	if err := writeJSON(dir+"/settings.json", h.archive); err != nil {
		t.Fatal(err)
	}
	s.persistMonitor(h, true)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []string{"LivingRoom", "MyPhone", "100.64.0.4", "00:33:44:55:66:77"} {
		if strings.Contains(string(raw), x) {
			t.Fatal("saved private label")
		}
	}
	restored := NewService(s.state).bindMonitor(h.realm)
	id := h.devices.labels[0].ID
	if restored.devices.data[id] == nil || restored.devices.data[id].window(at.Unix(), "month").RX != 6 || restored.devices.data[id].valid {
		t.Fatal("daily totals lost or baseline reused")
	}
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if fresh := NewService(s.state).bindMonitor(h.realm); fresh.archive.skipped != 1 || len(fresh.devices.data) != 0 {
		t.Fatal("invalid device block accepted")
	}
}
func TestMonitorNetworkLoss(t *testing.T) {
	snap := sampleDeviceFixture()
	var h monitorHistory
	h.setTargets([]string{"phone"})
	var q [monitorMaxPeers]peerQuality
	q[0] = peerQuality{Tried: true, RTT: -1}
	h.events.probeLoss(eventsTime(0), snap, h.monitoredIDs(), q)
	if h.events.count() != 0 {
		t.Fatal("one miss")
	}
	h.events.probeLoss(eventsTime(1), snap, h.monitoredIDs(), q)
	if h.events.count() != 1 {
		t.Fatal("two misses")
	}
	q[0].Tried = false
	h.events.probeLoss(eventsTime(2), snap, h.monitoredIDs(), q)
	if h.events.count() != 1 {
		t.Fatal("gap reported as resolved")
	}
	h.setTargets(nil)
	if h.events.count() != 0 {
		t.Fatal("stale alert")
	}
}
