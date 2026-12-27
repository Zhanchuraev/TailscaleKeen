package main

import (
	"context"
	"encoding/json"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestRuleTimeline(t *testing.T) {
	var h ruleTimeline
	record := func(n int64, raw string) {
		q := ruleScan{}
		q.capture("mangle-4", raw)
		h.record("first", n, q)
	}
	record(1, "private-value\n")
	record(2, "private-value\n")
	if b, err := json.Marshal(h.view("first")["events"]); err != nil || string(b) != "[]" {
		t.Fatalf("empty event history must be a JSON array, got %s (%v)", b, err)
	}
	record(3, "private-update\n")
	h.record("first", 4, ruleScan{})
	record(5, "private-update\n")
	record(4, "old\n")
	x := h.view("first")
	if changes := x["events"].([]M); len(changes) != 1 || changes[0]["from"] != 1 || changes[0]["to"] != 1 {
		t.Fatal(x)
	}
	if b, _ := json.Marshal(x); strings.Contains(string(b), "private") {
		t.Fatal("raw rule leaked")
	}
	if len(h.view("other")["events"].([]M)) != 0 {
		t.Fatal("cross-realm history")
	}
	for i := range 80 {
		record(int64(10+i), strings.Repeat("x", i+1))
	}
	if len(h.view("first")["events"].([]M)) != 64 || len(x["events"].([]M)) != 1 {
		t.Fatal("bounds or snapshot")
	}
	h.record("second", 101, ruleScan{"rules-6": {count: 5}})
	if h.view("first")["at"] != 0 {
		t.Fatal("retained old realm")
	}
}
func TestNetworkInsightsBuckets(t *testing.T) {
	now := time.Unix(1780000000, 0)
	h := monitorHistory{}
	for i := 4; i >= 0; i-- {
		p := performanceSample{CPU: 9200, RAM: 4300, Temp: int32(850 + i)}
		if i == 1 {
			p.Temp = -1000
		}
		h.add(now.Add(-time.Duration(i)*time.Minute), monitorPoint{resources: &p, up: true, attempted: true, latency: map[bool]float64{true: -1, false: 180}[i == 1]}, monitorCounters{})
	}
	for period, n := range map[string]int{"hour": 60, "day": 48, "week": 56} {
		v := h.insightView(now.Unix(), period)
		if len(v["points"].([]any)) != n || v["peak"] != int32(854) || v["latest"] != int32(850) || strings.Join(v["hints"].([]string), ",") != "heat,cpu,loss,delay" {
			t.Fatalf("bad aggregation %v", v)
		}
	}
	if v := h.insightView(now.Unix()+604900, "week"); v["latest"] != nil || len(v["hints"].([]string)) != 0 {
		t.Fatal("old data")
	}
}
func TestNetworkInsightsOnlyPublicHTTPS(t *testing.T) {
	ip := netip.MustParseAddr
	for _, host := range []string{"https://example.org/a", "user@example.org", "localhost", "office.lan", "1.1.1.1", "1.1.1.1:22", "foo.ts.net", "example.org\nInjected: value"} {
		_, e := (&Service{}).networkInsights(t.Context(), M{"period": "day", "epoch": "a", "site": host})
		if e == nil || e.Error() != "invalid_destination" {
			t.Fatalf("expected rejection for %q: %v", host, e)
		}
	}
	for _, raw := range []string{"127.0.0.1", "100.64.0.1", "::1", "fc00::1", "192.168.1.1", "169.254.169.254", "168.63.129.16", "::ffff:10.0.0.1"} {
		called := 0
		v := siteHandshake(t.Context(), "example.org", func(_ context.Context, network, host string) ([]netip.Addr, error) {
			called++
			if network != "ip" || host != "example.org." {
				t.Fatal("invalid DNS lookup")
			}
			return []netip.Addr{ip("1.1.1.1"), ip(raw)}, nil
		})
		if called != 1 || v["stage"] != "restricted" || v["ip"] != nil {
			t.Fatal("private IP", raw, v)
		}
	}
	if siteAddress([]netip.Addr{ip("2606:4700:4700::1111"), ip("::ffff:1.1.1.1")}) != ip("1.1.1.1") {
		t.Fatal("address preference")
	}
}
