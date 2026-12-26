package main

import (
	"encoding/json"
	"net/http"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"
)

// Exercise the actual middleware, authorization, history aggregation and JSON
// encoding. No listener, external commands, controller or live router required.
func TestAuditLoadPanelHTTP(t *testing.T) {
	const (
		workers  = 4
		requests = 64 // per worker, after warm-up
		history  = "/api/monitor/history?period="
	)
	app := testPanel(t)
	// Keep the synthetic status cached, even under a slow race-enabled build.
	ts := app.svc.ts
	ts.cache, ts.cached = lanTestSnapshot(), time.Now().Add(time.Hour)
	h := app.svc.bindMonitor(monitorRealm(ts.cache))
	now := time.Now().Truncate(time.Minute)
	for i := range monitorCapacity + 60 {
		n := int64(i)
		h.add(now.Add(time.Duration(i-monitorCapacity-59)*time.Minute),
			monitorPoint{up: true, attempted: true, latency: float64(10 + i%20), online: 3, total: 4, routes: 2},
			monitorCounters{n * 1024, n * 512, n * 800, n * 400, n * 120, n * 60, n * 104, n * 52})
	}
	// Reuse the synthetic legacy account from the login migration test.
	writeTestJSON(t, app.acc.path, M{"username": "fixture", "password_hash": "pbkdf2:sha256:100000$fixture$a08e70c6fdbce17ce889ac637e1a35a959b588ab7d0f922c0318f2c37f64ee53"})
	guest := panelRequest(app, "GET", "/api/session", nil, nil, "")
	var auth M
	if guest.Code != 200 || json.Unmarshal(guest.Body.Bytes(), &auth) != nil || len(guest.Result().Cookies()) != 1 {
		t.Fatal("missing guest session")
	}
	login := panelRequest(app, "POST", "/api/login", M{"username": "fixture", "password": "пароль-legacy"}, guest.Result().Cookies()[0], gs(auth, "csrf"))
	auth = nil
	if login.Code != 200 || json.Unmarshal(login.Body.Bytes(), &auth) != nil || !gb(auth, "authenticated") || len(login.Result().Cookies()) != 1 {
		t.Fatal("fixture login failed", login.Code)
	}
	cookie := login.Result().Cookies()[0]
	csrf := gs(auth, "csrf")

	type sample struct {
		took  time.Duration
		bytes int
	}
	run := func(perWorker int) ([]sample, time.Duration) {
		samples := make([]sample, workers*perWorker)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for worker := range workers {
			wg.Go(func() {
				<-start
				for j := range perWorker {
					i := worker*perWorker + j
					method, path, want := "GET", "/api/session", http.StatusOK
					c := cookie
					var data M
					period := ""
					switch slot := (worker + j) % 8; slot {
					case 0, 1, 2, 3:
						period = [...]string{"hour", "day", "hour", "week"}[slot]
						path = history + period
					case 6:
						path, c, want = history+"week", nil, http.StatusUnauthorized
					case 7:
						method, path, data, want = "POST", "/api/logout", M{}, http.StatusForbidden // no CSRF
					}
					begin := time.Now()
					w := panelRequest(app, method, path, data, c, "")
					samples[i] = sample{time.Since(begin), w.Body.Len()}
					if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
						t.Errorf("%s %s status=%d want=%d or invalid cache policy", method, path, w.Code, want)
						return
					}
					if want != 200 {
						continue
					}
					var reply struct {
						Period        string
						Points        []json.RawMessage
						Authenticated bool
						CSRF          string
					}
					if json.Unmarshal(w.Body.Bytes(), &reply) != nil ||
						(period != "" && (reply.Period != period || len(reply.Points) < 50 || len(reply.Points) > 337)) ||
						(period == "" && (!reply.Authenticated || reply.CSRF != csrf)) {
						t.Errorf("unexpected response from %s", path)
						return
					}
				}
			})
		}
		begin := time.Now()
		close(start)
		wg.Wait()
		if t.Failed() {
			t.FailNow()
		}
		return samples, time.Since(begin)
	}
	settle := func() (runtime.MemStats, int) {
		// Two cycles let sync.Pool discard its previous generation. Retain the
		// app and ring through both measurements so their size cannot mask growth.
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m, runtime.NumGoroutine()
	}
	run(8)
	before, g0 := settle()
	samples, elapsed := run(requests)
	after, g1 := settle()
	var total int
	latency := make([]time.Duration, len(samples))
	for i, s := range samples {
		total += s.bytes
		latency[i] = s.took
	}
	slices.Sort(latency)
	delta := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	t.Logf("workers=%d requests=%d success=%d expected_rejections=%d elapsed=%s req/s=%.1f handler_p95=%s response_bytes=%d heap_delta_after_gc=%d goroutines=%d->%d",
		workers, len(samples), len(samples)*6/8, len(samples)*2/8, elapsed, float64(len(samples))/elapsed.Seconds(), latency[(len(latency)*95+99)/100-1], total, delta, g0, g1)
	// Report latency without timing assertions. Only flag coarse retained growth,
	// allowing for unrelated test/runtime workers and allocator variance.
	if g1 > g0+2 || delta > 4<<20 {
		t.Error("unexpected resource retention after workers stopped")
	}
	if len(h.points) != monitorCapacity || len(app.sessions) != 1 {
		t.Fatal("unexpected ring or session count")
	}
	if w := panelRequest(app, "POST", "/api/logout", M{}, cookie, csrf); w.Code != 200 || len(app.sessions) != 0 {
		t.Fatal("logout did not clear the session")
	}
	if w := panelRequest(app, "GET", history+"hour", nil, cookie, ""); w.Code != 401 {
		t.Fatal("expired session accepted")
	}
	runtime.KeepAlive(app)
}
