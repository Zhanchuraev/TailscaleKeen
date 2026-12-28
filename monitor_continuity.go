package main

import "slices"

// Per profile, RAM only. No endpoint addresses or transferred data retained.
// Each bit means a known interface state, not an external Internet probe.
type linkMinute struct {
	at        int64
	known, up uint32
}
type linkJournal struct {
	rates   map[string]*providerMeter
	labels  []string
	ids     map[string]int
	ring    []linkMinute
	pos     int
	last    map[string]string
	lastAt  int64
	changes []M
}

func (j *linkJournal) record(at int64, snap, interfaces M) {
	if j.lastAt >= at {
		return
	}
	point := linkMinute{at: at}
	if j.ids == nil {
		j.ids = map[string]int{}
	}
	for _, id := range netSorted(interfaces) {
		row := gm(interfaces, id)
		if !gb(row, "global") && gs(row, "global") != "yes" {
			continue
		}
		up, ok := row["connected"].(bool)
		if !ok {
			switch gs(row, "connected") {
			case "yes":
				up = true
			case "no":
				up = false
			default:
				continue
			}
		}
		index, seen := j.ids[id]
		if !seen {
			if len(j.ids) >= 32 || len(id) > 128 {
				continue
			}
			label := routerClientLabel(gs(row, "description"))
			if label == "" {
				label = routerClientLabel(gs(row, "interface-name"))
			}
			if label == "" {
				label = routerClientLabel(id)
			}
			if label == "" {
				continue
			}
			index = len(j.ids)
			j.ids[id] = index
			j.labels = append(j.labels, label)
		}
		point.known |= 1 << index
		if up {
			point.up |= 1 << index
		}
	}
	if point.known != 0 {
		if len(j.ring) < monitorCapacity {
			j.ring = append(j.ring, point)
		} else {
			j.ring[j.pos] = point
		}
		j.pos = (j.pos + 1) % monitorCapacity
	}
	paths := map[string]string{}
	if gb(snap, "online") && gs(snap, "backend_state") == "Running" {
		for _, p := range peersOf(snap) {
			if len(paths) >= 256 {
				break
			}
			id, path := idOf(p), monitorActivePath(p)
			if id == "" || len(id) > 128 || path == "unknown" {
				continue
			}
			if old := j.last[id]; old != "" && old != path && at-j.lastAt <= 100 {
				name := routerClientLabel(gs(p, "HostName"))
				if name == "" {
					name = id
				}
				j.changes = append(j.changes, M{"at": at, "name": name, "from": old, "to": path})
			}
			paths[id] = path
		}
	}
	if len(j.changes) > 96 {
		j.changes = slices.Clone(j.changes[len(j.changes)-96:])
	}
	j.last = paths
	j.lastAt = at
}

func (j *linkJournal) view(start, now int64) M {
	var known, up, last, breaks [32]int
	var seen, changed [32]int64
	for i := 0; i < len(j.ring); i++ {
		p := j.ring[(j.pos+len(j.ring)-1-i)%len(j.ring)]
		if p.at < start {
			break
		}
		if p.at > now {
			continue
		}
		for k := range j.labels {
			if p.known&(1<<k) == 0 {
				continue
			}
			current := 0
			if p.up&(1<<k) != 0 {
				current = 1
				up[k]++
			}
			if known[k] == 0 {
				last[k] = current
			} else if current != last[k] && seen[k]-p.at <= 100 {
				if current == 1 {
					breaks[k]++
				}
				if changed[k] == 0 {
					changed[k] = seen[k]
				}
			}
			known[k]++
			last[k] = current
			seen[k] = p.at
		}
	}
	links, events := []M{}, []M{}
	for k, name := range j.labels {
		if known[k] > 0 {
			row := M{"name": name, "samples": known[k], "connected": up[k], "drops": breaks[k], "changed": changed[k]}
			for id, meter := range j.rates {
				if j.ids[id] == k {
					row["rate"] = meter.view(start, now)
					break
				}
			}
			links = append(links, row)
		}
	}
	for i := len(j.changes) - 1; i >= 0; i-- {
		ev := j.changes[i]
		at := ev["at"].(int64)
		if at >= start && at <= now {
			events = append(events, ev)
		}
	}
	return M{"providers": links, "changes": events}
}

// Gaps and unreadable status samples cannot establish a tunnel failure.
func (h *monitorHistory) insightGaps(start, now int64) M {
	out := M{}
	var newer int64
	var newerUp bool
	var gaps, missing, down, failures, seen int
	for i := 1; i <= len(h.points); i++ {
		p := &h.points[(h.next+monitorCapacity-i)%monitorCapacity]
		if p.at < start {
			break
		}
		if p.at > now {
			continue
		}
		if newer-p.at > 100 {
			gaps++
		}
		if p.invalid {
			missing++
			newer = 0
			continue
		}
		seen++
		if !p.up {
			down++
		}
		if newer != 0 && newer-p.at <= 100 && p.up && !newerUp {
			failures++
			if failures == 1 {
				out["last"] = newer
			}
		}
		newer = p.at
		newerUp = p.up
	}
	out["samples"] = seen
	out["offline"] = down
	out["drops"] = failures
	out["invalid"] = missing
	out["gaps"] = gaps
	return out
}
