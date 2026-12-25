package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
)

func TestMonitorExportAggregates(t *testing.T) {
	sample := M{
		"at": int64(999), "up": true, "online": 3, "total": 5, "routes": 2,
		"rx": 112.5, "tx": float64(0), "latency": 42.5, "loss": float64(40),
		"paths": []M{{"path": "direct", "rx": float64(10), "tx": nil},
			{"path": "direct", "rx": float64(15)}, {"path": "derp", "tx": float64(20)},
			{"path": "relay", "rx": math.NaN()}, {"path": "private-host", "tx": float64(5)}},
		"alerts": map[string]int{"peer": 2, "private-host": 1},
	}
	body := renderMonitorMetrics(sample, 1000)
	for _, metric := range []string{
		"sample_timestamp_seconds 999", "sample_fresh 1", "connected 1",
		"peers_online 3", "peers 5", "routes 2", "receive_bytes_per_second 112.5",
		"transmit_bytes_per_second 0", "probe_round_trip_seconds 0.0425", "probe_loss_ratio 0.4",
		`alerts{kind="peer"} 2`, `alerts{kind="mtu"} 0`,
		`path_bytes_total{path="direct",direction="rx"} 10`, `path_bytes_total{path="derp",direction="tx"} 20`,
	} {
		if !strings.Contains(body, "\ntailscalekeen_"+metric+"\n") {
			t.Errorf("missing metric %s", metric)
		}
	}
	for _, excluded := range []string{"private-host", "NaN", "relay", `direction="rx"} 15`, `path="direct",direction="tx"`} {
		if strings.Contains(body, excluded) {
			t.Errorf("unexpected label or missing series %s", excluded)
		}
	}
	if strings.Count(body, "# TYPE tailscalekeen_path_bytes_total counter\n") != 1 {
		t.Fatal("counter type definition")
	}
	for _, stale := range []M{nil, sample, {"at": int64(2020), "up": true}} {
		got := renderMonitorMetrics(stale, 1200)
		if !strings.HasSuffix(got, "tailscalekeen_sample_fresh 0\n") || strings.Contains(got, "connected") {
			t.Fatal("stale gauges were exported")
		}
	}
}

func TestMonitorExportAccess(t *testing.T) {
	const metrics = "/api/monitor/metrics"
	const tokenAPI = "/api/monitor/token"
	const origin = "http://192.168.10.1:8092"
	const local = "192.168.10.2:40000"
	const public = "203.0.113.1:40000"
	app := testPanel(t)
	writeTestJSON(t, app.acc.path, M{"username": "fixture", "password_hash": "fixture"})
	sid, session := app.createSession("fixture")
	cookie := &http.Cookie{Name: "ts_panel", Value: sid}
	post := func(body M, addr, csrf string, expected int) string {
		t.Helper()
		req := httptest.NewRequest("POST", origin+tokenAPI, bytes.NewReader(jsonBytes(body)))
		req.RemoteAddr = addr
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		req.Header.Set("X-CSRF-Token", csrf)
		req.AddCookie(cookie)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		var data M
		if w.Code != expected || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &data) != nil {
			t.Fatalf("token response %d, want %d", w.Code, expected)
		}
		token := gs(data, "token")
		if (expected == 200 && gs(body, "action") != "revoke") != (token != "") {
			t.Fatal("token disclosure mismatch")
		}
		return token
	}
	get := func(path, addr string, expected int, tokens ...string) {
		t.Helper()
		req := httptest.NewRequest("GET", origin+path, nil)
		req.RemoteAddr = addr
		req.Header.Set("X-Forwarded-For", "192.168.10.3")
		for _, token := range tokens {
			req.Header.Add("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		if w.Code != expected || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), monitorTokenPrefix) {
			t.Fatalf("scrape status %d, expected %d", w.Code, expected)
		}
		if expected == 200 && (!strings.Contains(w.Header().Get("Content-Type"), "version=0.0.4") || !strings.Contains(w.Body.String(), "tailscalekeen_sample_fresh 0")) {
			t.Fatal("missing Prometheus response")
		}
	}
	get(metrics, local, 401)
	if app.svc.monitorTokenEnabled() || panelRequest(app, "GET", metrics, nil, cookie, "").Code != 200 {
		t.Fatal("session-only download")
	}
	if w := panelRequest(app, "HEAD", metrics, nil, cookie, ""); w.Code != 200 || w.Body.Len() > 0 {
		t.Fatal("HEAD")
	}
	if panelRequest(app, "POST", metrics, M{}, cookie, session.csrf).Code != 405 ||
		panelRequest(app, "POST", tokenAPI, M{"action": "create"}, nil, "").Code != 401 {
		t.Fatal("method or session check missing")
	}
	create := M{"action": "create"}
	post(create, public, session.csrf, 403)
	post(create, local, "", 403)
	post(M{"action": "rotate"}, local, session.csrf, 409)
	post(M{"action": "create", "token": "ignored"}, local, session.csrf, 400)
	first := post(create, local, session.csrf, 200)
	post(create, local, session.csrf, 409)
	sum := sha256.Sum256([]byte(first))
	path := app.svc.monitorTokenFile()
	fi, err := os.Stat(path)
	if err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0600 {
		t.Fatal("token file mode")
	}
	digest, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(digest, sum[:]) || !NewService(app.svc.state).monitorTokenEnabled() {
		t.Fatal("digest not saved")
	}
	get(metrics, local, 200, first)
	get(metrics, "100.64.1.1:9090", 200, first)
	get(metrics, public, 401, first)
	get(metrics, local, 401, first, first)
	get(metrics, local, 401, first+"!")
	get(metrics+"?token=fake", local, 400, first)
	get("/api/dashboard", local, 401, first)
	second := post(M{"action": "rotate"}, local, session.csrf, 200)
	get(metrics, local, 401, first)
	get(metrics, local, 200, second)
	post(M{"action": "revoke"}, local, session.csrf, 200)
	get(metrics, local, 401, second)
	if _, err := os.Stat(path); !os.IsNotExist(err) || app.svc.monitorTokenEnabled() {
		t.Fatal("token not revoked")
	}
	log, err := os.ReadFile(app.svc.audit)
	if err != nil || strings.Contains(string(log), monitorTokenPrefix) || bytes.Count(log, []byte("monitor_export")) != 3 {
		t.Fatal("audit log")
	}
}
