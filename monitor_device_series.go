package main

// Bounded rolling series, with no labels or raw addresses. Storing only
// completed counter deltas prevents a reboot from becoming a traffic spike.
// Daily totals may be checkpointed separately from this live baseline.
type deviceBin struct {
	RX, TX  uint64
	Slot    uint32
	Seconds uint32
}

type deviceBreak struct {
	Start int64 `json:"start"`
	End   int64 `json:"end,omitempty"`
}

type deviceSeries struct {
	minutes [60]deviceBin
	hours   [24]deviceBin
	days    [30]deviceBin
	last    int64
	rx, tx  uint64
	valid   bool
	knownUp bool
	pending int64
	breaks  []deviceBreak
}

func (s *deviceSeries) observe(at int64, online, valid bool, rx, tx uint64) {
	if at <= 0 {
		return
	}
	if at <= s.last {
		*s = deviceSeries{}
	}
	interval := at - s.last
	continuous := s.last > 0 && interval <= 100
	if !continuous {
		s.pending = 0
	}
	if online {
		s.knownUp = true
		s.pending = 0
		if n := len(s.breaks); n > 0 && s.breaks[n-1].End == 0 {
			s.breaks[n-1].End = at
		}
	} else if s.knownUp {
		if s.pending == 0 {
			s.pending = at
		} else {
			if len(s.breaks) == 16 {
				copy(s.breaks, s.breaks[1:])
				s.breaks = s.breaks[:15]
			}
			s.breaks = append(s.breaks, deviceBreak{Start: s.pending})
			s.knownUp = false
			s.pending = 0
		}
	}

	if continuous && s.valid && valid && rx >= s.rx && tx >= s.tx {
		// Discard implausible jumps (over 100 Gbit/s in either direction)
		// and malformed counters instead of overflowing the bucket.
		down, up := rx-s.rx, tx-s.tx
		if max(down, up) <= uint64(interval)*12_500_000_000 {
			add := func(bins []deviceBin, step int64) {
				slot := (at - 1) / step
				b := &bins[slot%int64(len(bins))]
				if int64(b.Slot) != slot {
					*b = deviceBin{Slot: uint32(slot)}
				}
				b.RX += down
				b.TX += up
				b.Seconds += uint32(interval)
			}
			add(s.minutes[:], 60)
			add(s.hours[:], 3600)
			add(s.days[:], 86400)
		}
	}
	s.last, s.rx, s.tx, s.valid = at, rx, tx, valid
}

type devicePoint struct {
	At int64   `json:"at"`
	RX float64 `json:"rx"`
	TX float64 `json:"tx"`
}

type deviceWindow struct {
	Start   int64         `json:"start"`
	Step    int64         `json:"step"`
	Points  []devicePoint `json:"points"`
	RX      uint64        `json:"rx"`
	TX      uint64        `json:"tx"`
	Seconds uint32        `json:"seconds"`
	Breaks  []deviceBreak `json:"breaks,omitempty"`
}

// UTC-aligned bins include the current partial bin. A gap (unknown) never
// contributes zero-speed seconds to an average. Expose actual coverage.
func (s *deviceSeries) window(now int64, period string) deviceWindow {
	bins, step, count := s.days[:], int64(86400), int64(30)
	switch period {
	case "hour":
		bins, step, count = s.minutes[:], 60, 60
	case "day":
		bins, step, count = s.hours[:], 3600, 24
	case "week":
		count = 7
	}
	last := (now - 1) / step
	first := last - count + 1
	w := deviceWindow{Start: first * step, Step: step, Points: make([]devicePoint, 0, count)}
	for slot := max(0, first); slot <= last; slot++ {
		b := bins[slot%int64(len(bins))]
		if int64(b.Slot) != slot || b.Seconds == 0 {
			continue
		}
		w.RX += b.RX
		w.TX += b.TX
		w.Seconds += b.Seconds
		w.Points = append(w.Points, devicePoint{slot * step, float64(b.RX) / float64(b.Seconds), float64(b.TX) / float64(b.Seconds)})
	}
	for i := len(s.breaks) - 1; i >= 0; i-- {
		entry := s.breaks[i]
		if entry.Start <= now && (entry.End == 0 || entry.End > w.Start) {
			w.Breaks = append(w.Breaks, entry)
		}
	}
	return w
}
