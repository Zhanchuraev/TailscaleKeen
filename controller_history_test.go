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
