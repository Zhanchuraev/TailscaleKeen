package main

import (
	"context"
	"hash/maphash"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
)

// At most two bounded sets of anonymous flow counters during a sample.
// No connection tuple, raw counter, list name or destination goes to disk.
const (
	listFlowLimit   = 4096
	listSeriesLimit = 64 // distinct measured list versions per UTC day
	listDaySlots    = 31 // 720 hourly buckets can span parts of two days
	listHourMax     = 50_000_000_000_000
)

// For local lists use their configured contents, not a transient DNS answer.
// For received lists the stable peer ID, list key and granted routes are known.
func listSeriesID(name, policy, source string, entries []string) string {
	values := slices.Clone(entries)
	slices.Sort(values)
	return policyRevision(M{"name": name, "policy": policy, "source": source, "entries": values})
}

var flowSeed = maphash.MakeSeed()

type listFlow struct {
	series   string
	up, down uint64
}

type listObservation struct {
	flows                         map[uint64]listFlow
	ambiguous, unmetered, skipped int
	unavailable                   bool
}

func (o *listObservation) capture(series, header string, src, dst netip.Addr, tuple string, up, down uint64) {
	// Both nf_conntrack (ipv4 2 tcp ...) and ip_conntrack (tcp ...) are common.
	head, ports := strings.Fields(header), strings.Fields(tuple)
	if len(head) > 2 && head[0] == "ipv4" {
		head = head[2:]
	}
	if series == "" || len(head) == 0 || (head[0] != "tcp" && head[0] != "udp") ||
		len(ports) < 2 || !strings.HasPrefix(ports[0], "sport=") || !strings.HasPrefix(ports[1], "dport=") {
		o.skipped++
		return
	}
	sp, e := strconv.ParseUint(ports[0][6:], 10, 16)
	dp, f := strconv.ParseUint(ports[1][6:], 10, 16)
	if e != nil || f != nil || !src.Is4() || !dst.Is4() {
		o.skipped++
		return
	}
	id := maphash.Comparable(flowSeed, struct {
		Src, Dst     [4]byte
		Sport, Dport uint16
		TCP          bool
	}{src.As4(), dst.As4(), uint16(sp), uint16(dp), head[0] == "tcp"})
	if _, exists := o.flows[id]; exists {
		// A repeated tuple (e.g. distinct zones) cannot be attributed safely.
		o.flows[id] = listFlow{}
		o.skipped++
		return
	}
	if len(o.flows) >= listFlowLimit {
		o.skipped++
		return
	}
	if o.flows == nil {
		o.flows = make(map[uint64]listFlow)
	}
	o.flows[id] = listFlow{series, up, down}
}

// Called by the existing minute sampler before it takes historyMu. Never
// change conntrack accounting or trigger a remote list fetch for monitoring.
func (s *Service) sampleListTraffic(ctx context.Context, snap M) *listObservation {
	if ctx.Err() != nil || !s.catalogOnline(snap) {
		return nil
	}
	bounded, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
	defer cancel()
	lan := s.lanCurrent()
	if gs(lan, "peer_realm") != monitorRealm(snap) {
		lan = nil
	}
	m := s.trafficIndex(snap, lan, true)
	if len(m.rows) == 0 && !m.partial {
		return nil
	}
	o := &listObservation{}
	m.history = o
	result := m.read(bounded)
	if !gb(result, "available") || gb(result, "partial") || bounded.Err() != nil {
		return &listObservation{unavailable: true}
	}
	return o
}

type listHour struct {
	Samples, Missing, Ambiguous, Unmetered, Resets, Skipped, Baselines int
}

type listDeltas [24][2]uint64
type listDay struct {
	Day, At int64
	Hours   [24]listHour
	Lists   map[string]*listDeltas
}
type listTrafficLog struct {
	days               [listDaySlots]*listDay
	prev               map[uint64]listFlow
	last, stamp, saved int64
}

func (l *listTrafficLog) add(at int64, o *listObservation) {
	if at <= l.stamp || at <= 0 || o == nil {
		l.prev, l.last = nil, 0
		return
	}
	if l.last > 0 && at-l.last < 30 {
		return
	}
	day, hour := at/86400, at/3600%24
	d := l.days[day%listDaySlots]
	if d == nil || d.Day != day {
		d = &listDay{Day: day, Lists: map[string]*listDeltas{}}
		l.days[day%listDaySlots] = d
	}
	l.stamp, d.At = at, at
	h := &d.Hours[hour]
	if o.unavailable {
		h.Missing++
		l.prev, l.last = nil, 0
		return
	}
	h.Samples++
	h.Ambiguous += o.ambiguous
	h.Unmetered += o.unmetered
	h.Skipped += o.skipped
	dt := at - l.last
	for id, next := range o.flows {
		if next.series == "" {
			continue
		}
		old := l.prev[id]
		if dt > 100 || old.series != next.series {
			h.Baselines++
			continue
		}
		up, down := next.up-old.up, next.down-old.down
		if old.up > next.up || old.down > next.down || max(up, down) > uint64(dt)*12_500_000_000 {
			h.Resets++
			continue
		}
		if up == 0 && down == 0 {
			continue
		}
		if d.Lists[next.series] == nil {
			if len(d.Lists) >= listSeriesLimit {
				h.Skipped++
				continue
			}
			d.Lists[next.series] = &listDeltas{}
		}
		total := &d.Lists[next.series][hour]
		if up > listHourMax-total[0] || down > listHourMax-total[1] {
			h.Skipped++
			continue
		}
		total[0] += up
		total[1] += down
	}
	l.prev, l.last = o.flows, at
}

// Charge a delta to the hour of its second sample. The first and current
// hour may be incomplete, and a router without a clock may predate the window.
func (l *listTrafficLog) view(now, hours int64, index *listMeter, archive monitorArchive) M {
	start := max(int64(0), now/3600-hours+1)
	active := map[string]*trafficList{}
	if !index.partial {
		for _, row := range index.rows {
			active[row.series] = row
		}
	}
	var info listHour
	var points []M
	totals := map[string]*trafficList{}
	for slot := start; slot <= now/3600; slot++ {
		day, hour := slot/24, slot%24
		d := l.days[day%listDaySlots]
		if d == nil || d.Day != day || d.At > now {
			continue
		}
		h := d.Hours[hour]
		info.Samples += h.Samples
		info.Unmetered += h.Unmetered
		info.Ambiguous += h.Ambiguous
		info.Resets += h.Resets
		info.Missing += h.Missing
		info.Skipped += h.Skipped
		info.Baselines += h.Baselines
		var up, down uint64
		measured := false
		for id, bins := range d.Lists {
			row := active[id]
			if row == nil {
				continue
			}
			v := bins[hour]
			if v[0] == 0 && v[1] == 0 {
				continue
			}
			if totals[id] == nil {
				totals[id] = &trafficList{Name: row.Name, Via: row.Via, Selector: id}
			}
			totals[id].Up += v[0]
			totals[id].Down += v[1]
			up += v[0]
			down += v[1]
			measured = true
		}
		if measured {
			points = append(points, M{"at": slot * 3600, "up": up, "down": down})
		}
	}
	rows := make([]*trafficList, 0, len(totals))
	for _, row := range totals {
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b *trafficList) int {
		if a.Down+a.Up > b.Down+b.Up {
			return -1
		}
		if a.Down+a.Up < b.Down+b.Up {
			return 1
		}
		if a.Name == b.Name {
			return strings.Compare(a.Via, b.Via)
		}
		return strings.Compare(a.Name, b.Name)
	})
	return M{"start": start * 3600, "end": now, "last": l.stamp, "samples": info.Samples,
		"expected": (now-start*3600)/60 + 1, "unavailable": info.Missing, "unmetered": info.Unmetered,
		"ambiguous": info.Ambiguous, "resets": info.Resets, "skipped": info.Skipped, "baselines": info.Baselines,
		"archive": archive.Enabled && archive.Lists, "archive_error": archive.fault || archive.skipped > 0,
		"partial": index.partial, "rows": rows, "points": points}
}
