package main

import (
	"context"
	"encoding/json"
	"math"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestMonitorPerformanceProc(t *testing.T) {
	total, idle, cores := performanceSystemTicks("cpu 30 1 4 100 8 7 9 2 17 2\ncpu0 1\ncpu1 2\nintr 3")
	if total != 161 || idle != 108 || cores != 2 {
		t.Fatal(total, idle, cores)
	}
	for _, bad := range []string{"cpu0 1 2 3 4", "cpu 1 2 3", "cpu 1 -2 3 4", "cpu 18446744073709551615 1 0 0"} {
		if n, _, _ := performanceSystemTicks(bad); n != 0 {
			t.Fatal(bad)
		}
	}
	fields := strings.Fields("S 0 0 0 0 0 0 0 0 0 0 101 19 0 0 0 0 0 0 5678 0 123")
	raw := func() string { return "41 (tailscale) d) " + strings.Join(fields, " ") }
	if n, kb, ok := performanceDaemon(raw(), "41-5678", 16384); !ok || n != 120 || kb != 1968 {
		t.Fatal(n, kb, ok)
	}
	for _, bad := range []struct {
		id   string
		size int
	}{{"41-9876", 4096}, {"42-5678", 4096}, {"41-5678", 1025}} {
		if _, _, ok := performanceDaemon(raw(), bad.id, bad.size); ok {
			t.Fatal(bad)
		}
	}
	fields[21] = "2147483648"
	if _, _, ok := performanceDaemon(raw(), "41-5678", 4096); ok {
		t.Fatal("RSS overflow")
	}
	fields[21], fields[11] = "1", "18446744073709551615"
	if _, _, ok := performanceDaemon(raw(), "41-5678", 4096); ok {
		t.Fatal("tick overflow")
	}
	at := time.Now()
	p, ticks := readPerformance(at, false)
	if !p.valid() || p.ClientRSS != -1 || p.CPU != -1 || ticks.instance != "" || ticks.at != at || ticks.total == 0 {
		t.Fatal(p, ticks)
	}
}

func TestMonitorPerformanceDeltasAndGaps(t *testing.T) {
	prev := performanceTicks{at: time.Unix(1700000000, 0), total: 1000, idle: 400, daemon: 100, instance: "41-1", cores: 2}
	cur := performanceTicks{at: prev.at.Add(time.Minute), total: 1200, idle: 550, daemon: 110, instance: "41-1", cores: 2}
	p := unknownPerformance()
	p.cpuDeltas(prev, cur)
	if p.CPU != 2500 || p.ClientCPU != 500 {
		t.Fatal(p)
	}
	for _, mutate := range []func(*performanceTicks){
		func(v *performanceTicks) { v.instance = "41-2" }, func(v *performanceTicks) { v.daemon = 99 }, func(v *performanceTicks) { v.daemon = 301 },
	} {
		v := cur
		mutate(&v)
		p.cpuDeltas(prev, v)
		if p.CPU != 2500 || p.ClientCPU != -1 {
			t.Fatal(v, p)
		}
	}
	for _, mutate := range []func(*performanceTicks){
		func(v *performanceTicks) { v.at = prev.at.Add(111 * time.Second) }, func(v *performanceTicks) { v.at = prev.at },
		func(v *performanceTicks) { v.cores = 4 }, func(v *performanceTicks) { v.idle = 610 }, func(v *performanceTicks) { v.total = 900 },
	} {
		v := cur
		mutate(&v)
		p.cpuDeltas(prev, v)
		if p.CPU != -1 || p.ClientCPU != -1 {
			t.Fatal(v, p)
		}
	}
	var b performanceBucket
	p = unknownPerformance()
	b.include(nil)
	b.include(&p)
	b.include(&performanceSample{RAM: 10001})
	if b.sample() != nil {
		t.Fatal("missing samples became zero")
	}
	b.include(&performanceSample{100, -1, 50, 100, -13})
	b.include(&performanceSample{201, 0, -1, -1, -1000})
	if got := b.sample(); got == nil || *got != (performanceSample{151, 0, 50, 100, -13}) {
		t.Fatal(got)
	}
}

func TestMonitorPerformanceFleetSlots(t *testing.T) {
	s := NewService(t.TempDir())
	snap := M{"self": M{"ID": "self"}, "prefs": M{"ControlURL": "https://controller.example.test"}}
	now := time.Unix(1700000000, 0)
	h := s.bindMonitor(monitorRealm(snap))
	if s.performanceReport(snap, now) != nil {
		t.Fatal("empty history")
	}
	for _, age := range []int{3600, 3599, 300, 299, 180, 120, 60, -1} {
		p := monitorPoint{up: true, attempted: true, latency: 10, resources: &performanceSample{CPU: 200}}
		switch age {
		case 180:
			p.latency = -1
			p.up = false
		case 120:
			p.latency = 15
			p.resources = nil
		case 60:
			p.invalid = true
			p.resources.CPU = 800
		}
		h.add(now.Add(-time.Duration(age)*time.Second), p, monitorCounters{})
	}
	v := s.performanceReport(snap, now)
	if v == nil || !v.valid() || v.Slots[0].Samples != 1 || v.Slots[10].Samples != 1 || v.Slots[1].Metrics != nil {
		t.Fatal(v)
	}
	last := v.Slots[11]
	if last.Samples != 3 || last.Up != 2 || last.Attempts != 3 || last.Answers != 2 || last.RTT == nil || *last.RTT != 12.5 || last.Metrics == nil || last.Metrics.CPU != 400 {
		t.Fatal(last)
	}
	gm(snap, "self")["ID"] = "other"
	if s.performanceReport(snap, now) != nil {
		t.Fatal("crossed profile")
	}
	for _, mutate := range []func(*fleetPerformance){
		func(x *fleetPerformance) { x.At = 0 }, func(x *fleetPerformance) { x.Slots = x.Slots[1:] },
		func(x *fleetPerformance) { x.Slots[0].Samples = 33 }, func(x *fleetPerformance) { x.Slots[0].Up = 2 },
		func(x *fleetPerformance) { x.Slots[0].Attempts = 2 }, func(x *fleetPerformance) { x.Slots[0].Answers = 2 },
		func(x *fleetPerformance) { x.Slots[0].RTT = nil }, func(x *fleetPerformance) { bad := math.NaN(); x.Slots[0].RTT = &bad },
		func(x *fleetPerformance) { x.Slots[0].Metrics = &performanceSample{Temp: -401} },
	} {
		x := *v
		x.Slots = append([]fleetPerfSlot(nil), v.Slots...)
		mutate(&x)
		if x.valid() || (fleetReport{Performance: &x, Routes: []string{}}).valid(false) {
			t.Fatal(x)
		}
	}
}

func TestMonitorPerformanceFleetNegotiation(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	realm := monitorRealm(snap)
	if err := writeJSON(s.fleetPath(realm), fleetAccess{realm, []fleetGrant{{ID: "node9", Role: "view"}}}); err != nil {
		t.Fatal(err)
	}
	h := s.bindMonitor(realm)
	h.target = "private-target"
	h.add(time.Now(), monitorPoint{up: true, resources: &performanceSample{RAM: 3131}}, monitorCounters{})
	for _, opt := range []bool{false, true} {
		ctx := t.Context()
		if opt {
			ctx = context.WithValue(ctx, fleetPerformanceKey{}, true)
		}
		q := fleetRequest{fleetProtocol, "node9", "123", "summary", randHex(16), "", nil, nil, nil}
		out := s.answerFleet(ctx, q, netip.MustParseAddrPort("100.65.0.18:5599"), netip.MustParseAddrPort("100.65.0.17:8092"), func(context.Context, string) string { return "node9" })
		var r fleetReply
		if out.status != 200 || json.Unmarshal(out.body, &r) != nil || !r.valid(q) || r.Report == nil || (r.Report.Performance != nil) != opt || strings.Contains(string(out.body), "private-target") {
			t.Fatal(opt, out.status, string(out.body))
		}
	}
}
