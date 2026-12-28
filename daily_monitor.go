package main

import (
	"bytes"
	"os"
	"path/filepath"
	"time"
)

// Per realm, UTC. No device identities or addresses in the long term series.
type dailyResource struct {
	Last                 int64
	N, HotN, CPUN, RAMN  int64
	Heat, CPU, RAM       int64
	Peak, CPUMax, RAMMax int32
}
type dailyWindow [90]dailyResource
type dailyFile struct {
	Realm, Revision string
	Data            dailyWindow
}

func (w *dailyWindow) add(at int64, p *performanceSample) {
	if at <= 0 || p == nil || !p.valid() {
		return
	}
	b := &w[at/86400%90]
	if at <= b.Last {
		return
	}
	if b.Last/86400 != at/86400 {
		*b = dailyResource{Peak: -1000}
	}
	b.Last = at
	b.N++
	if p.Temp != -1000 {
		b.HotN++
		b.Heat += int64(p.Temp)
		b.Peak = max(p.Temp, b.Peak)
	}
	if p.CPU >= 0 {
		b.CPUN++
		b.CPU += int64(p.CPU)
		b.CPUMax = max(p.CPU, b.CPUMax)
	}
	if p.RAM >= 0 {
		b.RAMN++
		b.RAM += int64(p.RAM)
		b.RAMMax = max(p.RAM, b.RAMMax)
	}
}
func (w *dailyWindow) view(now int64) []M {
	rows := []M{}
	for day := now / 86400; day >= 0 && day > now/86400-90; day-- {
		b := w[day%90]
		if b.N <= 0 || b.Last > now || b.Last/86400 != day {
			continue
		}
		m := M{"day": day * 86400, "samples": b.N}
		if b.HotN > 0 {
			m["temp"] = b.Heat / b.HotN
			m["peak"] = b.Peak
		}
		if b.CPUN > 0 {
			m["cpu"] = b.CPU / b.CPUN
			m["busy"] = b.CPUMax
		}
		if b.RAMN > 0 {
			m["ram"] = b.RAM / b.RAMN
			m["memory"] = b.RAMMax
		}
		rows = append(rows, m)
	}
	return rows
}
func dailyPath(dir string) string { return filepath.Join(dir, "resources.json") }
func (h *monitorHistory) restoreDaily(dir string, now time.Time) {
	data, e := readInitFile(dailyPath(dir), 32768)
	if os.IsNotExist(e) {
		return
	}
	var f dailyFile
	if e != nil || !catalogDecode(bytes.NewReader(data), 32768, &f) || f.Realm != h.realm || f.Revision != h.archive.Revision {
		h.archive.skipped++
		return
	}
	for i, b := range f.Data {
		if b.N == 0 || b.Last <= 0 || b.Last > now.Unix() || int(b.Last/86400%90) != i || b.Last/86400 <= now.Unix()/86400-90 {
			continue
		}
		if b.N < 0 || b.N > 86400 || min(b.HotN, b.CPUN, b.RAMN) < 0 || max(b.HotN, b.CPUN, b.RAMN) > b.N ||
			b.CPU < 0 || b.RAM < 0 || b.CPU > 10000*b.CPUN || b.RAM > 10000*b.RAMN || b.Heat < -400*b.HotN || b.Heat > 1600*b.HotN ||
			b.Peak < -1000 || b.Peak > 1600 || min(b.CPUMax, b.RAMMax) < 0 || max(b.CPUMax, b.RAMMax) > 10000 {
			h.archive.skipped++
			continue
		}
		h.daily[i] = b
	}
}
