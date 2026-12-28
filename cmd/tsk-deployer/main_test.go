package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http/httptest"
	"os"
	"strings"
	"tailscalekeen/internal/deployment"
	"testing"
)

func TestApprovedProjectOnly(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := deployment.Plan{Name: "office", Domain: "office.example.org", Port: listener.Addr().(*net.TCPAddr).Port, Slot: 257, Version: "beta"}
	listener.Close()
	b, _ := json.Marshal([]deployment.Plan{p, p})
	if _, e := allow(b); e == nil {
		t.Fatal("duplicate plan")
	}
	for _, bad := range []string{"office.local", "a..example.org", "-test.org", "x.example.org\n", "a.org#x", "a.org:8080", "xx.ts.net"} {
		q := p
		q.Domain = bad
		if q.Valid() || q.Compose() != "" {
			t.Fatal("domain", bad)
		}
	}
	if !strings.Contains(p.Compose(), "100.65.1.0/24") || !strings.Contains(p.Compose(), "fd7a:115c:a1e0:101::/64") || !strings.Contains(p.Compose(), "@sha256:") {
		t.Fatal("template")
	}
	var calls []string
	s := worker{dir: t.TempDir(), key: strings.Repeat("A", 40), plans: []deployment.Plan{p}, exec: func(_ context.Context, dir string, args ...string) (string, error) {
		calls = append(calls, strings.Join(args, " "))
		return "", nil
	}}
	send := func(plan deployment.Plan, action, key string, status int) string {
		body, _ := json.Marshal(map[string]any{"plan": plan, "action": action, "digest": plan.Digest()})
		r := httptest.NewRequest("POST", "/tsk-deploy", strings.NewReader(string(body)))
		r.Header.Set("Content-Type", "application/json")
		r.SetBasicAuth("deploy", key)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%d != %d", w.Code, status)
		}
		return w.Body.String()
	}
	send(p, "launch", "", 403)
	other := p
	other.Domain = "wrong.test.org"
	send(other, "launch", s.key, 403)
	send(p, "start-shell", s.key, 400)
	if len(calls) != 0 || !strings.Contains(send(p, "check", s.key, 200), "ready") || len(calls) != 3 {
		t.Fatal("preflight", calls)
	}
	if !strings.Contains(send(p, "launch", s.key, 200), "healthy") || !strings.Contains(calls[len(calls)-1], "--wait-timeout 90") {
		t.Fatal("launch", calls)
	}
	if !strings.Contains(send(p, "launch", s.key, 200), "occupied") {
		t.Fatal("replaced existing project")
	}
	data, err := os.ReadFile(s.dir + "/" + p.Project() + "/compose.yaml")
	if err != nil || string(data) != p.Compose() {
		t.Fatal("compose")
	}
}
