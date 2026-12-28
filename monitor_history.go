package main

import (
	"sort"
	"time"
)

// Each profile has one in-memory timeline. A minute sample has no pointers to
// network snapshots, route maps or device names. Keep at most one week.
const monitorCapacity = 7*24*60 + 1

var monitorPaths = [...]string{"direct", "derp", "relay"}

type monitorCounters [8]int64 // interface, direct, DERP, peer relay (rx, tx)
type monitorPoint struct {
	resources             *performanceSample
	peerSamples           [monitorMaxPeers]peerQuality
	at                    int64
	seconds               float64
	delta                 monitorCounters // -1 for an unknown interval, 0 for measured idle
	latency               float64         // -1 for unknown or no response
	attempted             bool
	invalid               bool
	up                    bool
	online, total, routes int
}
type monitorHistory struct {
	memory        memoryWatch
	presence      presenceLog
	disconnects   disconnectLog
	lists         listTrafficLog
	links         linkJournal
	devices       deviceLedger
	selection     string
	baseline      performanceTicks
	archive       monitorArchive
	others        []string
	realm, target string
	generation    uint64
	events        monitorEvents
	daily         dailyWindow
	points        []monitorPoint
	next          int
	prev          monitorCounters
	last          time.Time
}

func monitorRealm(snap M) string {
	if idOf(gm(snap, "self")) == "" {
		return ""
	}
	return lanPeerRealm(snap)
}

func monitorCounts(iface, metrics M) monitorCounters {
	var values monitorCounters
	for i := range values {
		values[i] = -1
	}
	for i, key := range []string{"rx_bytes", "tx_bytes"} {
		if v, ok := iface[key].(int64); ok && v >= 0 {
			values[i] = v
		}
	}
	paths, _ := metrics["paths"].([]M)
	for _, row := range paths {
		for i, name := range monitorPaths {
			if gs(row, "path") != name {
				continue
			}
			for j, key := range []string{"rx", "tx"} {
				if v, ok := row[key].(int64); ok && v >= 0 {
					values[2+2*i+j] = v
				}
			}
		}
	}
	return values
}

func (h *monitorHistory) add(at time.Time, p monitorPoint, counts monitorCounters) {
	p.at = at.Unix()
	p.seconds = at.Sub(h.last).Seconds()
	// Counter resets, gaps and wall-clock jumps must not become throughput spikes.
	wall := p.at - h.last.Unix()
	if !h.last.IsZero() && (wall <= 0 || wall > 7*86400) {
		h.next = 0
		h.points = nil
		if wall <= 0 {
			h.daily = dailyWindow{}
			h.lists = listTrafficLog{}
		}
		h.events = monitorEvents{}
		h.links = linkJournal{}
		h.memory = memoryWatch{}
		if wall <= 0 || h.archive.EventID == "" || wall > eventDays*86400 {
			h.presence = presenceLog{extended: h.archive.EventID != ""}
			h.disconnects = disconnectLog{extended: h.archive.EventID != ""}
		}
	}
	for i, n := range counts {
		p.delta[i] = -1
		if wall > 0 && wall <= 100 && p.seconds > 0 && p.seconds <= 100 && h.prev[i] >= 0 && n >= h.prev[i] {
			p.delta[i] = n - h.prev[i]
		}
	}
	h.appendPoint(p)
	h.prev, h.last = counts, at
}

// Start with an hour of storage. Grow on demand, bounding the final backing
// array at exactly one week even when append would reserve spare capacity.
func (h *monitorHistory) appendPoint(p monitorPoint) {
	h.daily.add(p.at, p.resources)
	if len(h.points) < monitorCapacity {
		if len(h.points) == cap(h.points) {
			grown := make([]monitorPoint, len(h.points), min(monitorCapacity, max(64, 2*len(h.points))))
			copy(grown, h.points)
			h.points = grown
		}
		h.points = append(h.points, p)
	} else {
		h.points[h.next] = p
	}
	h.next = (h.next + 1) % monitorCapacity
}

func (h *monitorHistory) setTarget(target string) {
	if target == "" {
		h.setTargets(nil)
	} else {
		h.setTargets([]string{target})
	}
}

type monitorBucket struct {
	resources           performanceBucket
	stamp               int64
	invalid             bool
	online, total       int
	bytes, seconds      [2]float64
	attempted, answered int
	latency             float64
}

func (b *monitorBucket) include(p monitorPoint) {
	b.includeSample(&p)
}

func (b *monitorBucket) includeSample(p *monitorPoint) {
	b.resources.include(p.resources)
	b.online, b.total = p.online, p.total
	b.invalid = p.invalid
	for i := range b.bytes {
		if p.delta[i] >= 0 && p.seconds > 0 {
			b.bytes[i] += float64(p.delta[i])
			b.seconds[i] += p.seconds
		}
	}
	if p.attempted {
		b.attempted++
		if p.latency >= 0 {
			b.answered++
			b.latency += p.latency
		}
	}
}
func (b *monitorBucket) point() M {
	v := M{"at": b.stamp, "online": b.online, "total": b.total, "rx": nil, "tx": nil, "latency": nil, "loss": nil}
	if r := b.resources.sample(); r != nil {
		v["resources"] = r
	}
	if b.invalid {
		v["online"], v["total"] = nil, nil
	}
	for i, key := range []string{"rx", "tx"} {
		if b.seconds[i] > 0 {
			v[key] = b.bytes[i] / b.seconds[i]
		}
	}
	if b.attempted > 0 {
		v["loss"] = 100 * float64(b.attempted-b.answered) / float64(b.attempted)
	}
	if b.answered > 0 {
		v["latency"] = b.latency / float64(b.answered)
	}
	return v
}

func pathRows(bytes [6]float64, seen [6]bool) []M {
	rows := make([]M, len(monitorPaths))
	for i, name := range monitorPaths {
		row := M{"path": name, "rx": nil, "tx": nil}
		for j, key := range []string{"rx", "tx"} {
			if index := i*2 + j; seen[index] {
				row[key] = bytes[index]
			}
		}
		rows[i] = row
	}
	return rows
}

func (h *monitorHistory) view(now time.Time, period string, span, step int64) M {
	var totals [6]float64
	var seen [6]bool
	var bucket monitorBucket
	ids := h.monitoredIDs()
	var quality [monitorMaxPeers]qualityHistory
	start := 0
	if len(h.points) == monitorCapacity {
		start = h.next
	}
	// The ring is chronological from start, even after wrapping. add resets
	// on clock reversal and restored blocks have strictly ordered timestamps.
	end := now.Unix()
	first := sort.Search(len(h.points), func(i int) bool {
		return h.points[(start+i)%monitorCapacity].at > end-span
	})
	size := min(len(h.points)-first, int(span/step)+1)
	points := make([]M, 0, size)
	for i := range ids {
		quality[i].points = make([]M, 0, size)
	}
	for i := first; i < len(h.points); i++ {
		p := &h.points[(start+i)%monitorCapacity]
		if p.at > end {
			break
		}
		stamp := p.at - p.at%step
		if stamp != bucket.stamp {
			if bucket.stamp != 0 {
				points = append(points, bucket.point())
			}
			bucket = monitorBucket{stamp: stamp}
		}
		bucket.includeSample(p)
		for k := range ids {
			quality[k].include(stamp, p.at, p.quality(k))
		}
		for j, x := range p.delta[2:] {
			if x >= 0 {
				totals[j] += float64(x)
				seen[j] = true
			}
		}
	}
	if bucket.stamp != 0 {
		points = append(points, bucket.point())
	}
	alerts, events := h.events.lists(now)
	series := make([]M, len(ids))
	for i, id := range ids {
		series[i] = quality[i].view(id, now.Unix())
	}
	return M{"period": period, "server_time": now.Unix(), "step": step, "points": points,
		"targets": ids, "target_revision": h.targetRevision(), "peer_quality": series,
		"paths": pathRows(totals, seen), "target": h.target, "alerts": alerts, "events": events}
}

func (s *Service) monitorExportSnapshot() M {
	m := &s.monitor
	m.historyMu.Lock()
	defer m.historyMu.Unlock()
	h := &m.history
	if len(h.points) == 0 {
		return nil
	}
	latest := &h.points[(h.next+monitorCapacity-1)%monitorCapacity]
	b := monitorBucket{stamp: latest.at}
	b.includeSample(latest)
	v := b.point()
	if !latest.invalid {
		v["up"] = latest.up
		if latest.routes >= 0 {
			v["routes"] = latest.routes
		}
	}
	var counts [6]float64
	var seen [6]bool
	for i, n := range h.prev[2:] {
		counts[i], seen[i] = float64(n), n >= 0
	}
	v["paths"] = pathRows(counts, seen)
	// Aggregate all confirmed issues before the UI's 256-row limit. The
	// exporter receives neither device names nor subnet prefixes.
	kinds := make(map[string]int)
	for key, issue := range h.events.issues {
		if issue.confirmed {
			kinds[key.kind]++
		}
	}
	v["alerts"] = kinds
	return v
}
