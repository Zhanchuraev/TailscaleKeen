package main

import (
	"strings"
	"testing"
	"time"
)

func TestHeatTrend(t *testing.T) {
	now := time.Unix(1780000000, 0)
	build := func(temps ...int32) *monitorHistory {
		h := &monitorHistory{}
		for i, t := range temps {
			h.add(now.Add(time.Duration(i+1-len(temps))*time.Minute), monitorPoint{resources: &performanceSample{Temp: t}}, monitorCounters{})
		}
		return h
	}
	h := build(720, 730, 740, 750, 760, 770, 780, 790, 800)
	if v := h.heatTrend(now.Unix()); v["state"] != "rising" || v["minutes"] != 5 {
		t.Fatal(v)
	}
	for _, x := range []*monitorHistory{build(700), build(760, 760, 760, 760, 760, 760, 760, 760, 760), build(740, 765, 740, 740, 750, 740, 740, 740, 810), build(720, 730, 740, 750, -1000, 770, 780, 790, 800), build(770, 780, 790, 800, 810, 820, 830, 830, 820)} {
		if x.heatTrend(now.Unix())["state"] == "rising" {
			t.Fatal("unreliable forecast")
		}
	}
	if h.heatTrend(now.Unix() + 91)["state"] != "short" || build(851).heatTrend(now.Unix())["state"] != "hot" {
		t.Fatal("stale or current")
	}
}
func TestActivePathAccess(t *testing.T) {
	c := fleetExtraCommand{"topology", M{"action": "ping", "target": "peer2"}}
	x := fleetExtras{Topology: true, Probe: true}
	y := x
	y.ActivePath = true
	if !c.valid() || x.covers(y) || !y.covers(x) || !y.valid() || (fleetExtras{ActivePath: true}).valid() || y.allows("topology", "view") {
		t.Fatal("grant")
	}
	for _, p := range []M{{"action": "ping", "target": "../../bad"}, {"action": "ping", "target": "peer2", "addr": "127.0.0.1"}, {"action": "ping"}} {
		if (fleetExtraCommand{"topology", p}).valid() {
			t.Fatal(p)
		}
	}
	q := topologyMeasure(peerQuality{Tried: true, RTT: 1.75, Path: peerPathCode("direct")})
	if q.Path != "direct" || q.State != "ok" || q.MS == nil || *q.MS != 1.75 {
		t.Fatal(q)
	}
	for _, p := range []topologyPing{q, topologyMeasure(peerQuality{}), topologyMeasure(peerQuality{Tried: true, RTT: -1})} {
		v, e := topologyMeasurement(jsonBytes(p), M{}, "a", "b")
		if e != nil || v["to"] != "b" {
			t.Fatal(e)
		}
	}
	for _, raw := range []string{`{"state":"ok","ms":-1}`, `{"state":"timeout","ms":1}`, `{"state":"ok","path":"server","ms":1}`, `{"state":"ok","ms":1,"addr":"secret"}`, strings.Repeat(" ", 300)} {
		if _, e := topologyMeasurement([]byte(raw), M{}, "a", "b"); e == nil {
			t.Fatal(raw)
		}
	}
}
