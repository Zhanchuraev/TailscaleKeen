package main

import (
	"context"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRecoveryObservationWindow(t *testing.T) {
	states := map[string]string{"client": "stalled", "routes": "missing", "dns": "dns", "thermal": "hot"}
	a, op := recoveryNext(recoverySummary{}, states, 1000)
	if op != "" || a.alerts() != 0 || a.Routes.Consecutive != 1 {
		t.Fatal(a, op)
	}
	b, op := recoveryNext(a, states, 1060)
	if op != "" || b.alerts() != 4 || b.Client.Consecutive != 2 {
		t.Fatal(b, op)
	}
	c, op := recoveryNext(b, states, 1120)
	if op != "client" || c.Client.Consecutive != 3 || !c.valid() {
		t.Fatal(c, op)
	}
	for _, delta := range []int64{-1, 0, 29, 151} {
		reset, op := recoveryNext(b, states, b.At+delta)
		if reset.Client.Consecutive != 1 || op != "" {
			t.Fatal("nonconsecutive samples triggered recovery", delta, reset, op)
		}
	}
	states["client"] = "offline"
	for _, delta := range []int64{30, 150} {
		next, op := recoveryNext(b, states, b.At+delta)
		if op != "routes" || next.Client.Alert || next.Client.Consecutive != 0 {
			t.Fatal(delta, next, op)
		}
	}
	b.Next = 1121
	limited, op := recoveryNext(b, states, 1120)
	if op != "" || limited.Action != "limited" || limited.Next != 1121 {
		t.Fatal(limited, op)
	}
	states["routes"] = "conflict"
	for i := range 5 {
		c, op = recoveryNext(c, states, c.At+60)
		if op != "" || !c.valid() {
			t.Fatal("error not safe to repair", i, op, c)
		}
	}
	if c.alerts() != 3 || c.Routes.Consecutive != 3 {
		t.Fatal(c)
	}
	good, op := recoveryNext(c, map[string]string{"client": "ok", "routes": "off", "dns": "ok", "thermal": "unavailable"}, c.At+60)
	if op != "" || good.alerts() != 0 || good.Thermal.Consecutive != 0 {
		t.Fatal(good, op)
	}
}

func TestRecoveryTemperatureHysteresis(t *testing.T) {
	for _, tc := range []struct {
		milli  int64
		active bool
		want   string
	}{
		{85000, false, "hot"}, {84999, false, "ok"}, {82000, true, "hot"}, {81999, true, "ok"},
		{-40001, false, "unavailable"}, {160001, true, "unavailable"},
	} {
		got := recoveryTemperature(&thermalSample{Sensor: "SoC", MilliC: &tc.milli}, 85, tc.active)
		if got != tc.want {
			t.Fatalf("%v: %s", tc, got)
		}
	}
	milli := int64(96000)
	for _, sensor := range []*thermalSample{nil, {Sensor: "CPU"}, {Sensor: "WiFi", MilliC: &milli}} {
		if recoveryTemperature(sensor, 85, false) != "unavailable" {
			t.Fatal("unidentified sensor accepted")
		}
	}
}

func TestRecoveryControllerDNS(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct{ url, want string }{
		{"https://192.0.2.1:443", "literal"}, {"http://[2001:db8::1]/", "literal"},
		{"", "unavailable"}, {"https://./", "unavailable"}, {"ssh://controller.test", "unavailable"}, {"https://user@controller.test", "unavailable"},
	} {
		if got := recoveryDNS(ctx, tc.url, nil); got != tc.want {
			t.Fatal(tc, got)
		}
	}
	url := "https://controller.example.test.:443/prefix"
	for _, tc := range []struct {
		ip   string
		err  error
		want string
	}{
		{"2001:db8::1", nil, "ok"}, {"192.0.2.10", nil, "ok"}, {"0.0.0.0", nil, "dns"}, {"::", nil, "dns"},
		{"", nil, "dns"}, {"192.0.2.10", context.DeadlineExceeded, "dns"},
	} {
		got := recoveryDNS(ctx, url, func(c context.Context, network, name string) ([]netip.Addr, error) {
			d, ok := c.Deadline()
			if !ok || time.Until(d) > 4*time.Second || network != "ip" || name != "controller.example.test" {
				t.Fatal("unexpected DNS call", network, name, d)
			}
			if tc.ip == "" {
				return nil, tc.err
			}
			return []netip.Addr{netip.MustParseAddr(tc.ip)}, tc.err
		})
		if got != tc.want {
			t.Fatal(tc, got)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if recoveryDNS(cancelled, url, func(c context.Context, _, _ string) ([]netip.Addr, error) { return nil, c.Err() }) != "unavailable" {
		t.Fatal("shutdown counted as DNS failure")
	}
}

func TestRecoverySharedPersistentBudget(t *testing.T) {
	dir := t.TempDir()
	s := NewService(dir)
	if next, err := s.recoveryBudget(1000, false); err != nil || next != 0 || fileExists(filepath.Join(dir, "recovery-budget.json")) {
		t.Fatal("budget query consumed an attempt", next, err)
	}
	for _, bad := range []int64{0, -1, 253402300800} {
		if _, err := s.reserveRecovery(bad); err == nil {
			t.Fatal("invalid clock", bad)
		}
	}
	// A fresh Service per attempt simulates restarts and profile changes.
	for _, tc := range []struct{ now, next int64 }{
		{1000, 0}, {1899, 1900}, {1900, 0}, {2800, 4600}, {4599, 4600}, {4600, 0}, {5499, 5500}, {5500, 0},
	} {
		got, err := NewService(dir).reserveRecovery(tc.now)
		if err != nil || got != tc.next {
			t.Fatal(tc, got, err)
		}
	}
	if _, err := NewService(dir).reserveRecovery(4599); err == nil {
		t.Fatal("clock rollback reset budget")
	}
	if next, err := NewService(dir).reserveRecovery(5501); err != nil || next != 8200 {
		t.Fatal("rollback changed stored timestamps", next, err)
	}
}

func TestRecoveryRejectsCorruptBudget(t *testing.T) {
	s := NewService(t.TempDir())
	path := filepath.Join(s.state, "recovery-budget.json")
	for _, bad := range []string{"", "null", "[]", "{}", "[0]", "[-1]", "[3,3]", "[3,2]", "[100,999]", "[1,1000,2000]", "[10001]", "[3] []", "[1.2]", "[9223372036854775807]", strings.Repeat(" ", 129) + "[1]"} {
		if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.reserveRecovery(10000); err == nil {
			t.Fatalf("invalid budget accepted: %q", bad)
		}
		got, e := os.ReadFile(path)
		if e != nil || string(got) != bad {
			t.Fatal("invalid budget was overwritten", bad, e)
		}
	}
}

func TestRecoveryViewConfirmedAndScoped(t *testing.T) {
	s, snap, _ := recoveryRouteFixture(t)
	realm := monitorRealm(snap)
	path := s.recoveryPath(realm)
	raw, err := s.recoveryView(nil)
	if err != nil {
		t.Fatal(err)
	}
	view := raw.(M)
	if fileExists(path) || view["config"] != (recoveryPrefs{Threshold: 85}) {
		t.Fatal("not opt-in", view)
	}
	options := M{"client": true, "routes": true, "dns": true, "thermal": true, "threshold": 90}
	p := M{"epoch": view["epoch"], "revision": view["revision"], "confirm": true, "config": options}
	reject := func(q M) {
		t.Helper()
		_, e := s.recoveryView(q)
		if api, ok := asError(e); !ok || api.Status != 409 {
			t.Fatalf("unconfirmed or stale change accepted: %v, %v", q, e)
		}
	}
	for key, v := range (M{"epoch": "other", "revision": "wrong", "confirm": false, "extra": true}) {
		q := maps.Clone(p)
		q[key] = v
		reject(q)
	}
	for key, v := range (M{"threshold": 111, "routes": nil, "dns": "true", "extra": false, "thermal": 1}) {
		c := maps.Clone(options)
		c[key] = v
		q := maps.Clone(p)
		q["config"] = c
		reject(q)
	}
	s.jobs.lock.Lock()
	reject(p)
	s.jobs.lock.Unlock()
	s.profileGate.RLock()
	reject(p)
	s.profileGate.RUnlock()
	if fileExists(path) {
		t.Fatal("blocked request persisted")
	}
	saved, err := s.recoveryView(p)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := NewService(s.state).readRecovery(realm)
	if err != nil || cfg.Config != (recoveryPrefs{true, true, true, true, 90}) || cfg.Revision == view["revision"] || cfg.Revision != saved.(M)["revision"] {
		t.Fatal("save readback", cfg, err)
	}
	reject(p)
	p["revision"] = cfg.Revision
	if _, err = s.recoveryView(p); err != nil {
		t.Fatal("idempotent save", err)
	}
	if rows := s.fleetJournalRows(realm, true); len(rows) != 1 || gs(rows[0], "event") != "recovery_settings" || len(rows[0]) != 2 {
		t.Fatal(rows)
	}
	if len(s.fleetAuditRows(realm)) != 0 {
		t.Fatal("legacy audit received recovery events")
	}
	other := strings.Repeat("a", 64)
	if len(s.fleetJournalRows(other, true)) != 0 {
		t.Fatal("cross-profile event disclosed")
	}
	foreign, e := s.readRecovery(other)
	if e != nil || foreign.Config.enabled() {
		t.Fatal("another profile inherited settings", e)
	}
	foreignSnap := maps.Clone(snap)
	foreignSnap["self"] = M{"ID": "other"}
	if s.recoverySummary(foreignSnap).Enabled || !s.recoverySummary(snap).Enabled {
		t.Fatal("profile isolation failed")
	}
	cfg.Realm = other
	if err = writeJSON(path, cfg); err != nil {
		t.Fatal(err)
	}
	if _, e := s.recoveryView(nil); errMsg(e) != recoveryDamaged {
		t.Fatal("foreign settings accepted", e)
	}
	reject(p)
	if _, e := s.readRecovery("../bad"); errMsg(e) != recoveryStale {
		t.Fatal(e)
	}
}

func TestRecoveryFleetFeatureNegotiation(t *testing.T) {
	status := recoverySummary{Enabled: true, At: 1000, Routes: recoverySignal{State: "missing", Consecutive: 2, Alert: true}}
	v := fleetReport{Routes: []string{}, Recovery: &status}
	if !v.valid(false) {
		t.Fatal("valid status rejected")
	}
	old := v
	old.limitFeatures(context.Background())
	if old.Recovery != nil || strings.Contains(string(jsonBytes(old)), "recovery") {
		t.Fatal("new field sent to older consumer")
	}
	v.limitFeatures(context.WithValue(context.Background(), fleetRecoveryKey{}, true))
	if v.Recovery == nil || v.Recovery.alerts() != 1 {
		t.Fatal("supported summary omitted")
	}
	for _, bad := range []recoverySummary{
		{At: -1}, {Next: 253402300800}, {Action: "arbitrary"}, {DNS: recoverySignal{State: "arbitrary"}}, {Thermal: recoverySignal{Consecutive: 4}},
	} {
		v.Recovery = &bad
		if v.valid(false) {
			t.Fatal("invalid peer payload accepted", bad)
		}
	}
}

// Use a local fake CLI throughout. A changed publication restarts the
// observation window, even if the status still reads "missing".
func TestRecoveryRouteObservationAndCommit(t *testing.T) {
	s, snap, pub := recoveryRouteFixture(t)
	ctx := context.Background()
	realm := monitorRealm(snap)
	s.monitor.history.realm = realm
	cfg := recoverySettings{Realm: realm, Revision: strings.Repeat("b", 64), Config: recoveryPrefs{Routes: true, Threshold: 85}}
	if err := writeJSON(s.recoveryPath(realm), cfg); err != nil {
		t.Fatal(err)
	}
	writeTestJSON(t, s.publicPath(snap), pub)
	advance := func() {
		s.recovery.mu.Lock()
		s.recovery.status.At = time.Now().Unix() - 60
		s.recovery.mu.Unlock()
	}
	check := func(want int, operation string) {
		t.Helper()
		advance()
		read, op := s.measureRecovery(ctx)
		got := s.recoverySummary(snap)
		if read != cfg || op != operation || got.Routes.Consecutive != want || got.Routes.Alert != (want >= 2) {
			t.Fatalf("want %d/%q, got %+v/%q", want, operation, got, op)
		}
	}
	check(1, "")
	check(2, "")
	pub["entries"] = []string{"1.1.1.1/32", "8.8.4.4/32"}
	writeTestJSON(t, s.publicPath(snap), pub)
	check(1, "")
	check(2, "")
	check(3, "routes")
	pub["entries"] = []string{"1.1.1.1/32"}
	writeTestJSON(t, s.publicPath(snap), pub)
	s.attemptRecovery(ctx, cfg, "routes")
	if fileExists(filepath.Join(s.state, "writes")) || fileExists(filepath.Join(s.state, "recovery-budget.json")) {
		t.Fatal("stale repair executed or consumed budget")
	}
	check(1, "")
	check(2, "")
	advance()
	s.sampleRecovery(ctx)
	status := s.recoverySummary(snap)
	if status.Action != "routes" || status.Next <= status.At || s.recoveryChanging() {
		t.Fatal("repair missed or lock leaked", status)
	}
	if report, err := s.fleetReport(snap, false); err != nil || report.Recovery == nil || *report.Recovery != status {
		t.Fatal("missing fleet summary", report.Recovery, err)
	}
	advance()
	s.sampleRecovery(ctx)
	if got := s.recoverySummary(snap); got.Routes.State != "ok" || got.Routes.Alert {
		t.Fatal("repair not observed", got)
	}
	out, err := os.ReadFile(filepath.Join(s.state, "writes"))
	if err != nil || strings.Count(string(out), "set ") != 1 {
		t.Fatal("unexpected writes", err)
	}
}
