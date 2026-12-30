package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestControllerHistoryIdentity(t *testing.T) {
	c := controllerReader{Control: "https://control.example.org", Source: "14", Peer: "1", Address: "100.64.0.1", Secret: strings.Repeat("a", 64)}
	snap := M{"online": true, "backend_state": "Running", "monitor_epoch": "ok", "self": M{"ID": "14", "TailscaleIPs": []string{"100.64.0.14"}}, "prefs": M{"ControlURL": c.Control}, "peers": []M{{"ID": "1", "Online": true, "TailscaleIPs": []string{c.Address}}}}
	if c.target(snap, "ok") != "100.64.0.1:18139" || c.target(snap, "changed") != "" {
		t.Fatal("target")
	}
	path := filepath.Join(t.TempDir(), "pair")
	if err := os.WriteFile(path, jsonBytes(c), 0600); err != nil {
		t.Fatal(err)
	}
	if v, ok := controlHistoryPair(path); !ok || v != c {
		t.Fatal("pair")
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, ok := controlHistoryPair(path); ok {
		t.Fatal("permissions")
	}
	c.Control = "https://another.example.org"
	if c.target(snap, "ok") != "" {
		t.Fatal("changed control")
	}
	for _, role := range []string{"owner", "admin", "viewer"} {
		s := &Session{role: role}
		for _, method := range []string{"GET", "POST"} {
			if s.allowed(httptest.NewRequest(method, "/api/monitor/controller-history", nil)) != (role == "owner" && method == "POST") {
				t.Fatal("role", role, method)
			}
		}
	}
}
func TestControllerEventFiltering(t *testing.T) {
	snap := M{"self": M{"ID": "14"}, "peers": []M{{"ID": "3"}}}
	line := `{"at":100000,"events":[{"at":99800,"id":"3","state":"disconnected"},{"at":99840,"id":"4","state":"connected"}]}`
	out, err := decodeControllerLog(strings.NewReader(line), 100001, snap)
	if err != nil || len(out.Events) != 1 || out.Events[0].ID != "3" {
		t.Fatal("expected only visible ID", err)
	}
	for _, bad := range []string{line + line, strings.Replace(line, "99800", "1", 1), strings.Replace(line, "100000", "101000", 1), strings.Replace(line, "disconnected", "deleted", 1), strings.Replace(line, "99800", "99800,\"key\":1", 1), strings.Repeat(" ", 128<<10) + line} {
		if _, err := decodeControllerLog(strings.NewReader(bad), 100000, snap); err == nil {
			t.Fatal("bad log accepted")
		}
	}
}

func TestControllerPeriodVisibility(t *testing.T) {
	snap := M{"self": M{"ID": "14"}, "peers": []M{{"ID": "3"}}}
	line := `{"at":3100000,"events":[{"at":1000000,"id":"3","state":"disconnected"},{"at":998400,"id":"4","state":"connected"}]}`
	for _, period := range []string{"day", "week", "month", "", "30d", "/v1/sessions"} {
		out, e := decodeControllerWindow(strings.NewReader(line), 3100001, snap, period)
		if period == "month" {
			if e != nil || len(out.Events) != 1 || out.Events[0].ID != "3" {
				t.Fatal(e, out)
			}
		} else if e == nil {
			t.Fatal(period)
		}
	}
	if _, e := decodeControllerWindow(strings.NewReader(strings.Repeat(" ", 512*1024)+line), 3100001, snap, "month"); e == nil {
		t.Fatal("oversize")
	}
}

func TestControllerLocalPathWindowsNotShared(t *testing.T) {
	const now int64 = 1800000000
	snap := M{"self": M{"ID": "self"}, "peers": []M{{"ID": "peer"}, {"ID": "reader"}}}
	var svc Service
	h := &svc.monitor.history
	h.realm = monitorRealm(snap)
	h.presence.last = now
	h.presence.base = now - 31*86400
	for _, d := range []int64{31, 21, 4, 0} {
		h.presence.paths.add(pathTransition{now - d*86400 - 60, "peer", "direct", "derp"})
	}
	for days, n := range map[int64]int{1: 1, 7: 2, 30: 3} {
		wire := svc.pathWindow(snap, "self", now, true, days)
		m, e := decodePathWindow(jsonBytes(wire), snap, "self", now, days)
		if e != nil || len(nativeMaps(m["rows"])) != n {
			t.Fatal(days, m, e)
		}
		if days > 1 {
			if len(svc.pathWindow(snap, "reader", now, true, days).Rows) != 0 {
				t.Fatal("remote window")
			}
			if _, e = decodePathWindow(jsonBytes(wire), snap, "peer", now, days); e == nil {
				t.Fatal("remote window accepted")
			}
			if _, e = decodePathHistory(jsonBytes(wire), snap, "self", now); e == nil {
				t.Fatal("wide window in daily mode")
			}
		}
	}
}
