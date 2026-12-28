package main

import (
	"context"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestEightTiming(t *testing.T) {
	a, b := routeTiming{"ok", 310}, routeTiming{"ok", 240}
	step := func(h sourceHealth, a, b routeTiming) sourceHealth { return timedHealth(h, a, b, true, h.Last+90) }
	h := step(sourceHealth{}, a, b)
	if h.Switched || h.Lead != 1 {
		t.Fatal(h)
	}
	h = step(h, a, b)
	if !h.Switched || h.Lead != 2 || h.PrimaryMS != 310 || h.BackupMS != 240 {
		t.Fatal(h)
	}
	h = step(h, a, a)
	if !h.Switched || h.Lead != 0 {
		t.Fatal(h)
	}
	h = step(h, b, a)
	if !h.Switched || step(h, b, a).Switched {
		t.Fatal(h)
	}
	if step(h, routeTiming{"unknown", 0}, b).Switched || step(h, a, routeTiming{"failed", 12}).Switched {
		t.Fatal("unusable switch")
	}
	if timedHealth(h, a, b, true, h.Last+310).Switched || timedHealth(h, a, b, true, h.Last-10).Switched {
		t.Fatal("stale")
	}
	if timedHealth(h, a, b, false, h.Last+90).Switched {
		t.Fatal("legacy behavior")
	}
	for _, pair := range [][2]int64{{240, 191}, {500, 425}, {100, 100}} {
		h = sourceHealth{}
		for range 4 {
			h = step(h, routeTiming{"ok", pair[0]}, routeTiming{"ok", pair[1]})
		}
		if h.Switched {
			t.Fatal(pair)
		}
	}
	h = step(sourceHealth{}, routeTiming{"failed", 1}, b)
	if h.Switched || !step(h, routeTiming{"failed", 1}, b).Switched {
		t.Fatal("failure")
	}
}
func TestEightCompare(t *testing.T) {
	var n atomic.Int32
	both := make(chan struct{})
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	a, b := compareRoutes(ctx, "one", "two", "example.org", func(ctx context.Context, id, host string) routeTiming {
		if n.Add(1) == 2 {
			close(both)
		}
		select {
		case <-both:
			return routeTiming{id, 1}
		case <-ctx.Done():
			return routeTiming{}
		}
	})
	if a.State != "one" || b.State != "two" {
		t.Fatal(a, b)
	}
}
func TestEightMeter(t *testing.T) {
	m := listMeter{}
	a := m.add("video", "", []string{"8.8.8.0/24", "8.8.8.8/32"})
	b := m.add("other", "", []string{"8.8.8.9/32"})
	m.sources = trafficSources{netip.MustParseAddr("192.168.1.5"): {a: true, b: true}}
	line := "ipv4 2 tcp 6 300 ESTABLISHED src=192.168.1.5 dst=8.8.8.8 sport=123 dport=443 packets=4 bytes=300 src=8.8.8.8 dst=192.168.1.5 sport=443 dport=123 packets=5 bytes=600 [ASSURED]\n"
	raw := line + strings.Replace(line, "dst=8.8.8.8", "dst=8.8.8.9", 1) + strings.Replace(line, "src=192.168.1.5", "src=192.168.1.6", 1) + strings.Replace(line, "bytes=300", "bytes=oops", 1)
	result := m.scan(t.Context(), strings.NewReader(raw))
	if result["ambiguous"] != 1 || a.Flows != 2 || b.Flows != 0 || a.Metered != 1 || a.Down != 600 || a.Up != 300 {
		t.Fatal(result, a, b)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !gb(m.scan(ctx, strings.NewReader(raw)), "partial") {
		t.Fatal("missing cancellation")
	}
}
func TestEightRates(t *testing.T) {
	interfaces := M{"WAN1": M{"description": "WAN", "address": "192.168.0.2", "connected": "yes", "global": "yes"}}
	ids := matchProviders("1: eth0 inet 192.168.0.2/24 brd 192.168.0.255", interfaces, true)
	data := wanCounters(strings.NewReader(" eth0: 12 0 0 0 0 0 0 0 5 0 0 0 0 0 0 0\n"), ids)
	if data["WAN1"] != (providerSample{"eth0", 12, 5}) {
		t.Fatal(data)
	}
	var j linkJournal
	var e monitorEvents
	sample := providerSample{dev: "eth0"}
	for i, n := range []uint64{0, 120, 125, 124, 10, 15, 12, 120} {
		now := int64(7200 + i*60)
		sample.rx += n * 1000000
		j.record(now, nil, interfaces)
		j.recordRates(now, map[string]providerSample{"WAN1": sample}, performanceSample{CPU: 9900, Temp: 860}, &e)
		if (e.count() > 0) != (i == 5 || i == 6) {
			t.Fatal(i, e)
		}
	}
	m := j.rates["WAN1"]
	points := m.view(7200, 7800)["hours"].([]M)
	if len(points) != 1 || points[0]["drops"] != uint16(1) || points[0]["hot"] != uint16(1) {
		t.Fatal(points)
	}
	if m.record(7800, providerSample{"eth0", 1, 2}, performanceSample{}) || m.valid {
		t.Fatal("gap/reset")
	}
	if m.record(7860, providerSample{"eth1", 100, 2}, performanceSample{}) || m.valid {
		t.Fatal("changed interface")
	}
	if len(m.view(7200+604801, 7200+605000)["hours"].([]M)) != 0 {
		t.Fatal("expired")
	}
}
