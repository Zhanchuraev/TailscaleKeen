package main

import (
	"context"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

type providerSample struct {
	dev    string
	rx, tx uint64
}
type wanHour struct {
	hour                  int64
	rx, tx, seconds, peak uint64
	drops, cpu, hot, ram  uint16
}
type providerMeter struct {
	before  providerSample
	at      int64
	hours   [169]wanHour
	recent  [5]uint64
	n       int
	trigger uint64
	rx, tx  uint64
	valid   bool
}

func wanCounters(r io.Reader, names map[string]string) map[string]providerSample {
	out := map[string]providerSample{}
	raw, err := io.ReadAll(io.LimitReader(r, 128<<10))
	if err != nil {
		return nil
	}
	for line := range strings.Lines(string(raw)) {
		dev, rest, ok := strings.Cut(strings.TrimSpace(line), ":")
		id := names[dev]
		if !ok || id == "" {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) < 16 {
			continue
		}
		a, e := strconv.ParseUint(fields[0], 10, 64)
		b, f := strconv.ParseUint(fields[8], 10, 64)
		if e == nil && f == nil {
			out[id] = providerSample{dev, a, b}
		}
	}
	return out
}
func sampleWAN(ctx context.Context, interfaces M) map[string]providerSample {
	if len(interfaces) == 0 || ctx.Err() != nil {
		return nil
	}
	bounded, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	raw, ok := trafficIP(bounded, "-4", "-o", "addr", "show")
	if !ok {
		return nil
	}
	f, e := os.Open("/proc/net/dev")
	if e != nil {
		return nil
	}
	defer f.Close()
	return wanCounters(f, matchProviders(raw, interfaces, true))
}
func (j *linkJournal) recordRates(at int64, values map[string]providerSample, p performanceSample, events *monitorEvents) {
	if j.rates == nil {
		j.rates = map[string]*providerMeter{}
	}
	for id := range values {
		if _, ok := j.ids[id]; ok && j.rates[id] == nil {
			j.rates[id] = &providerMeter{}
		}
	}
	for id, m := range j.rates {
		current := values[id]
		bad := m.record(at, current, p)
		if m.valid {
			events.update(at, "wan_pressure", id, j.labels[j.ids[id]], bad, true)
		} else {
			delete(events.issues, monitorSignal{"wan_pressure", id})
		}
	}
}
func (m *providerMeter) record(at int64, current providerSample, p performanceSample) bool {
	if at <= m.at {
		return false
	}
	prev, dt := m.before, at-m.at
	m.before, m.at, m.valid = current, at, false
	if current.dev == "" || prev.dev != current.dev || dt < 30 || dt > 100 || prev.rx > current.rx || prev.tx > current.tx {
		m.n = 0
		m.trigger = 0
		return false
	}
	a, b := current.rx-prev.rx, current.tx-prev.tx
	// Reject counter discontinuities above 100 Gbit/s in either direction.
	if max(a, b) > uint64(dt)*12500000000 {
		m.n = 0
		m.trigger = 0
		return false
	}
	m.rx, m.tx, m.valid = a/uint64(dt), b/uint64(dt), true
	hour := at / 3600
	bucket := &m.hours[hour%169]
	if bucket.hour != hour {
		*bucket = wanHour{hour: hour}
	}
	bucket.rx += a
	bucket.tx += b
	bucket.seconds += uint64(dt)
	bucket.peak = max(bucket.peak, m.rx+m.tx)
	copy(m.recent[:], m.recent[1:])
	m.recent[4] = m.rx + m.tx
	m.n = min(m.n+1, 5)
	// Three loaded intervals followed by two lower ones. A drop in demand
	// alone does not raise an alert. Never infer line capacity from usage.
	baseline := min(m.recent[0], m.recent[1], m.recent[2])
	pressure := p.CPU >= 9000 || p.Temp >= 850 || p.RAM >= 9000
	if m.trigger > 0 && m.rx+m.tx <= m.trigger && pressure {
		return true
	}
	m.trigger = 0
	if m.n < 5 || baseline < 1_000_000 || max(m.recent[3], m.recent[4])*2 > baseline {
		return false
	}
	bucket.drops++
	if p.CPU >= 9000 {
		bucket.cpu++
	}
	if p.Temp >= 850 {
		bucket.hot++
	}
	if p.RAM >= 9000 {
		bucket.ram++
	}
	if pressure {
		m.trigger = baseline / 2
	}
	return pressure
}
func (m *providerMeter) view(start, now int64) M {
	v := M{}
	if m.valid && now >= m.at && now-m.at <= 100 {
		v["rx"], v["tx"], v["at"] = m.rx, m.tx, m.at
	}
	hours := []M{}
	// Only include full calendar buckets within the selected range plus
	// the current partial hour; no pre-window totals are attributed here.
	for hour := max(int64(0), (start+3599)/3600, now/3600-168); hour <= now/3600; hour++ {
		b := m.hours[hour%169]
		if b.hour != hour || b.seconds == 0 {
			continue
		}
		hours = append(hours, M{"at": hour * 3600, "rx": b.rx / b.seconds, "tx": b.tx / b.seconds, "peak": b.peak, "seconds": b.seconds, "drops": b.drops, "cpu": b.cpu, "ram": b.ram, "hot": b.hot})
	}
	v["hours"] = hours
	return v
}
