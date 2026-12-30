package main

import (
	"slices"
	"time"
)

const presenceLimit = 512

// A missing entry in two complete peer maps means "not visible here".
// It is different from Online=false, and neither is a controller audit log.
type visibilityState struct {
	name, state, pending string
	since, change        int64
	path                 uint8
}
type visibilityEvent struct {
	At      int64  `json:"at"`
	Node    string `json:"node"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Before  string `json:"before"`
	After   string `json:"after"`
	Seconds int64  `json:"seconds"`
}
type presenceLog struct {
	subnets           subnetJournal
	paths             pathJournal
	extended          bool
	active            map[string]visibilityState
	rows              []visibilityEvent
	last, start, base int64
	gaps, omitted     int
	condition         string
}

func peerState(at int64, p M) string {
	expires, err := time.Parse(time.RFC3339, gs(p, "KeyExpiry"))
	if gb(p, "Expired") || err == nil && !expires.IsZero() && expires.Unix() <= at {
		return "expired"
	}
	if online, ok := p["Online"].(bool); ok {
		if online {
			return "online"
		}
		return "offline"
	}
	return "unknown"
}

func (j *presenceLog) interrupt(reason string) {
	j.subnets.reset()
	if j.active != nil {
		j.gaps++
	}
	j.active = nil
	j.condition = reason
	j.base = 0
}
func (j *presenceLog) append(at int64, id string, p visibilityState, next string) {
	if p.state == "online" && next == "offline" {
		j.paths.add(pathTransition{at, id, "online", "offline"})
	}
	kind := next
	if p.state == "" {
		kind = "appeared"
	}
	if next == "absent" {
		kind = "hidden"
	}
	e := visibilityEvent{At: at, Node: policyRevision(M{"id": id})[:12], Name: p.name, Kind: kind, Before: p.state, After: next}
	if p.since > 0 {
		e.Seconds = max(int64(0), at-p.since)
	}
	limit := presenceLimit
	if j.extended {
		limit = archivedPresenceLimit
	}
	if len(j.rows) == limit {
		copy(j.rows, j.rows[1:])
		j.rows = j.rows[:limit-1]
		j.omitted++
	}
	j.rows = append(j.rows, e)
}
func (j *presenceLog) sample(at int64, snap M) {
	if at <= 0 || at <= j.last {
		return
	}
	if j.last > 0 && at-j.last > 100 {
		j.interrupt("gap")
	}
	if snap == nil || snap["online_known"] == false || gs(snap, "backend_state") == "Unknown" {
		j.interrupt("missing")
		return
	}
	if !gb(snap, "online") || gs(snap, "backend_state") != "Running" || gm(snap, "prefs")["WantRunning"] == false {
		j.interrupt("offline")
		return
	}
	raw, ok := snap["peers"].([]M)
	if !ok || len(raw) > monitorRoutePeerLimit || snap["peer_list_complete"] == false {
		j.interrupt("incomplete")
		return
	}
	now := make(map[string]M, len(raw))
	for _, peer := range raw {
		id := idOf(peer)
		if !lanPeerID.MatchString(id) || now[id] != nil {
			j.interrupt("incomplete")
			return
		}
		now[id] = peer
	}
	j.last = at
	j.condition = "ready"
	if j.active == nil {
		j.active = make(map[string]visibilityState, len(raw))
		j.base = at
		if j.start == 0 {
			j.start = at
		}
		for id, p := range now {
			j.active[id] = visibilityState{name: monitorEventName(p), state: peerState(at, p), since: at, path: observedPath(at, p)}
		}
		return
	}
	ids := make([]string, 0, len(j.active)+len(now))
	for id := range j.active {
		ids = append(ids, id)
	}
	for id := range now {
		if _, ok := j.active[id]; !ok {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		s := j.active[id]
		current := "absent"
		var path uint8
		if p := now[id]; p != nil {
			s.name = monitorEventName(p)
			current = peerState(at, p)
			path = observedPath(at, p)
		}
		// Inactive or unknown minutes break continuity. A configured DERP
		// region alone is never evidence of a change of path.
		if s.path != 0 && path != 0 && path != s.path {
			j.paths.add(pathTransition{at, id, monitorPaths[s.path-1], monitorPaths[path-1]})
		}
		s.path = path
		switch {
		case current == "absent" && s.state == "":
			delete(j.active, id)
			continue
		case current == "unknown" && s.state != "":
			// A missing Online bit interrupts the streak, not a logout.
			s.pending, s.change = "", 0
			s.state, s.since = "unknown", at
		case current == s.state:
			s.pending, s.change = "", 0
		case current != s.pending:
			s.pending, s.change = current, at
		default:
			if s.state != "unknown" || current == "absent" {
				j.append(s.change, id, s, current)
			}
			if current == "absent" {
				delete(j.active, id)
				continue
			}
			s.state, s.since = current, s.change
			s.pending, s.change = "", 0
		}
		j.active[id] = s
	}
}

func (j *presenceLog) view(now int64) M {
	days := int64(7)
	var names map[string]string
	if j.extended {
		days = eventDays
		names = make(map[string]string, len(j.active))
		for id, p := range j.active {
			names[policyRevision(M{"id": id})[:12]] = p.name
		}
	}
	events := make([]visibilityEvent, 0, len(j.rows))
	for i := len(j.rows) - 1; i >= 0; i-- {
		ev := j.rows[i]
		if ev.At <= now && ev.At > now-days*86400 {
			if ev.Name == "" {
				ev.Name = names[ev.Node]
			}
			events = append(events, ev)
		}
	}
	status := j.condition
	if status == "" || status == "ready" && (j.last > now || now-j.last > 100) {
		status = "missing"
	}
	return M{"state": status, "rows": events, "last": j.last, "start": j.start, "baseline": j.base, "gaps": j.gaps, "omitted": j.omitted}
}
