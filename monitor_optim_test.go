package main

import (
	"testing"
	"time"
)

// Keep the fixture independent of internal storage so the same benchmark can
// run on a release build as well as a proposed optimization.
func BenchmarkHistory(b *testing.B) {
	base := time.Unix(1800000000, 0)
	p := monitorPoint{up: true, online: 4, total: 6, attempted: true, latency: 12, resources: &performanceSample{CPU: 3400, RAM: 5200, Temp: 423, ClientCPU: 250, ClientRSS: 12288}}
	for i := range p.peerSamples {
		p.peerSamples[i] = peerQuality{Tried: true, RTT: float32(12 + i), Path: 1}
	}
	b.Run("FirstSample", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var h monitorHistory
			h.add(base, p, monitorCounters{})
		}
	})
	var h monitorHistory
	h.setTargets([]string{"router", "phone", "office", "pc"})
	for i := int64(0); i < monitorCapacity+80; i++ {
		h.add(base.Add(time.Duration(i)*time.Minute), p, monitorCounters{i * 600, i * 60, i * 150, i * 15, i * 100, i * 10, i * 350, i * 35})
	}
	for _, q := range []struct {
		name       string
		span, step int64
	}{{"hour", 3600, 60}, {"day", 86400, 300}, {"week", 604800, 1800}} {
		b.Run(q.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				h.view(h.last, q.name, q.span, q.step)
			}
		})
	}
	b.Run("RestoreHour", func(b *testing.B) {
		var dst [60]monitorPoint
		var src [60]archivePoint
		for i := range src {
			src[i] = packPoint(h.points[i])
		}
		b.ReportAllocs()
		for b.Loop() {
			for i := range dst {
				dst[i] = src[i].unpack(true)
			}
		}
	})
}
