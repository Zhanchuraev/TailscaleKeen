package main

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// All CPU percentages use the capacity of the entire machine. The two
// /proc files use the same tick unit, so there is no HZ assumption.
type performanceTicks struct {
	at                  time.Time
	total, idle, daemon uint64
	instance            string
	cores               int
}

type performanceSample struct {
	CPU, RAM, ClientCPU int32 // hundredths of one percent
	ClientRSS           int32 // KiB
	Temp                int32 // tenths of a degree; -1000 means absent
}

func unknownPerformance() performanceSample {
	return performanceSample{-1, -1, -1, -1, -1000}
}
func (p performanceSample) valid() bool {
	return p.CPU >= -1 && p.CPU <= 10000 && p.RAM >= -1 && p.RAM <= 10000 && p.ClientCPU >= -1 && p.ClientCPU <= 10000 && p.ClientRSS >= -1 && (p.Temp == -1000 || p.Temp >= -400 && p.Temp <= 1600)
}

func performanceSystemTicks(raw string) (uint64, uint64, int) {
	line, _, _ := strings.Cut(raw, "\n")
	f := strings.Fields(line)
	if len(f) < 5 || f[0] != "cpu" {
		return 0, 0, 0
	}
	var total, idle uint64
	for i, v := range f[1:min(9, len(f))] { // guest time is already counted in user and nice
		n, e := strconv.ParseUint(v, 10, 64)
		if e != nil || n > math.MaxUint64-total {
			return 0, 0, 0
		}
		total += n
		if i == 3 || i == 4 {
			idle += n
		}
	}
	return total, idle, strings.Count(raw, "\ncpu")
}

func performanceDaemon(raw, instance string, pageSize int) (uint64, int32, bool) {
	// The command name can contain spaces and closing parentheses.
	a, b := strings.IndexByte(raw, '('), strings.LastIndexByte(raw, ')')
	if a < 1 || b <= a || pageSize < 1024 || pageSize%1024 != 0 {
		return 0, -1, false
	}
	f := strings.Fields(raw[b+1:])
	if len(f) < 22 || strings.TrimSpace(raw[:a])+"-"+f[19] != instance {
		return 0, -1, false
	}
	u, e := strconv.ParseUint(f[11], 10, 64)
	sy, e2 := strconv.ParseUint(f[12], 10, 64)
	rss, e3 := strconv.ParseUint(f[21], 10, 64)
	if e != nil || e2 != nil || e3 != nil || u > math.MaxUint64-sy || rss > uint64(math.MaxInt32/(pageSize/1024)) {
		return 0, -1, false
	}
	return u + sy, int32(rss) * int32(pageSize/1024), true
}

func (p *performanceSample) cpuDeltas(prev, cur performanceTicks) {
	p.CPU, p.ClientCPU = -1, -1
	if prev.at.IsZero() || cur.at.Sub(prev.at) < time.Second || cur.at.Sub(prev.at) > 110*time.Second || prev.total == 0 || cur.total <= prev.total || cur.idle < prev.idle || cur.cores != prev.cores {
		return
	}
	total, idle := cur.total-prev.total, cur.idle-prev.idle
	if idle > total {
		return
	}
	pct := func(n uint64) int32 { return int32(math.Round(10000 * float64(n) / float64(total))) }
	p.CPU = pct(total - idle)
	if cur.instance != "" && cur.instance == prev.instance && cur.daemon >= prev.daemon && cur.daemon-prev.daemon <= total {
		p.ClientCPU = pct(cur.daemon - prev.daemon)
	}
}

func readPerformance(at time.Time, live bool) (performanceSample, performanceTicks) {
	p := unknownPerformance()
	cur := performanceTicks{at: at}
	if raw, e := readInitFile("/proc/stat", 128<<10); e == nil {
		cur.total, cur.idle, cur.cores = performanceSystemTicks(string(raw))
	}
	if raw, e := readInitFile("/proc/meminfo", 32<<10); e == nil {
		var r fleetReport
		r.resources("", string(raw))
		if r.MemoryTotal > 0 && r.MemoryAvailable >= 0 && r.MemoryAvailable <= r.MemoryTotal {
			p.RAM = int32(math.Round(10000 * float64(r.MemoryTotal-r.MemoryAvailable) / float64(r.MemoryTotal)))
		}
	}
	if v := routerThermal("/sys/class/thermal"); v.valid() && *v.MilliC >= -40000 && *v.MilliC <= 160000 {
		p.Temp = int32(math.Round(float64(*v.MilliC) / 100))
	}
	if live {
		if id, ok := recoveryProcess(); ok && id != "" {
			pid, _, _ := strings.Cut(id, "-")
			if raw, e := readInitFile(filepath.Join("/proc", pid, "stat"), 4096); e == nil {
				if ticks, rss, ok := performanceDaemon(string(raw), id, os.Getpagesize()); ok {
					cur.instance, cur.daemon, p.ClientRSS = id, ticks, rss
				}
			}
		}
	}
	return p, cur
}

type performanceBucket struct {
	sum   [5]int64
	count [5]int
}

func (b *performanceBucket) include(v *performanceSample) {
	if v == nil || !v.valid() {
		return
	}
	for i, x := range [...]int32{v.CPU, v.RAM, v.ClientCPU, v.ClientRSS, v.Temp} {
		if i < 4 && x < 0 || i == 4 && x == -1000 {
			continue
		}
		b.sum[i] += int64(x)
		b.count[i]++
	}
}
func (b *performanceBucket) sample() *performanceSample {
	p := unknownPerformance()
	anyValue := false
	for i, k := range [...]*int32{&p.CPU, &p.RAM, &p.ClientCPU, &p.ClientRSS, &p.Temp} {
		if n := b.count[i]; n > 0 {
			*k = int32(math.Round(float64(b.sum[i]) / float64(n)))
			anyValue = true
		}
	}
	if !anyValue {
		return nil
	}
	return &p
}

// The peer report is deliberately aggregate-only. No target identifiers,
// addresses, labels, or event text leave the router.
type fleetPerfSlot struct {
	Samples  int                `json:"samples"`
	Up       int                `json:"up"`
	Attempts int                `json:"attempts"`
	Answers  int                `json:"answers"`
	RTT      *float64           `json:"rtt,omitempty"`
	Metrics  *performanceSample `json:"metrics,omitempty"`
}
type fleetPerformance struct {
	At    int64           `json:"at"`
	Slots []fleetPerfSlot `json:"slots"`
}

const fleetPerfSlots = 12

func (v *fleetPerformance) valid() bool {
	if v.At < 1 || v.At > 253402300799 || len(v.Slots) != fleetPerfSlots {
		return false
	}
	for _, r := range v.Slots {
		if r.Samples < 0 || r.Samples > 32 || r.Up < 0 || r.Up > r.Samples || r.Attempts < 0 || r.Attempts > r.Samples || r.Answers < 0 || r.Answers > r.Attempts ||
			(r.RTT != nil) != (r.Answers > 0) || r.RTT != nil && (*r.RTT < 0 || *r.RTT > 60000 || math.IsNaN(*r.RTT)) || r.Metrics != nil && !r.Metrics.valid() {
			return false
		}
	}
	return true
}
func (s *Service) performanceReport(snap M, now time.Time) *fleetPerformance {
	m := &s.monitor
	m.historyMu.Lock()
	defer m.historyMu.Unlock()
	h := &m.history
	if h.realm == "" || h.realm != monitorRealm(snap) || len(h.points) == 0 {
		return nil
	}
	v := &fleetPerformance{At: now.Unix(), Slots: make([]fleetPerfSlot, fleetPerfSlots)}
	var metrics [fleetPerfSlots]performanceBucket
	var latency [fleetPerfSlots]float64
	for i := 1; i <= len(h.points); i++ {
		p := &h.points[(h.next+monitorCapacity-i)%monitorCapacity]
		age := v.At - p.at
		if age >= 3600 {
			break
		}
		if age < 0 {
			continue
		}
		j := fleetPerfSlots - 1 - int(age/300)
		r := &v.Slots[j]
		metrics[j].include(p.resources)
		if p.invalid {
			continue
		}
		r.Samples++
		if p.up {
			r.Up++
		}
		if p.attempted {
			r.Attempts++
			if p.latency >= 0 {
				r.Answers++
				latency[j] += p.latency
			}
		}
	}
	for j := range v.Slots {
		r := &v.Slots[j]
		r.Metrics = metrics[j].sample()
		if r.Answers > 0 {
			avg := math.Round(latency[j]*10/float64(r.Answers)) / 10
			r.RTT = &avg
		}
	}
	if !v.valid() {
		return nil
	}
	return v
}
