package main

import "slices"

// Observe the selected private prefixes, not every candidate advertisement.
// An owner change without a gap is never a loss. Keep addresses in RAM only.
const (
	subnetWatchLimit   = 512
	subnetHistoryLimit = 128
)

type subnetObservation struct {
	owner, reason  string
	pending, since int64
}
type subnetGap struct {
	Prefix      string `json:"prefix"`
	At          int64  `json:"at"`
	Reason      string `json:"reason"`
	Recovered   int64  `json:"recovered,omitempty"`
	Interrupted bool   `json:"interrupted,omitempty"`
}
type subnetJournal struct {
	known   map[string]subnetObservation
	rows    []subnetGap
	omitted int
}

func (s *subnetJournal) reset() {
	s.known = nil
	for i := range s.rows {
		if s.rows[i].Recovered == 0 {
			s.rows[i].Interrupted = true
		}
	}
}

func (s *subnetJournal) finish(prefix string, at int64, interrupt bool) {
	for i := len(s.rows) - 1; i >= 0; i-- {
		r := &s.rows[i]
		if r.Prefix == prefix && !r.Interrupted && r.Recovered == 0 {
			r.Interrupted = interrupt
			if !interrupt {
				r.Recovered = at
			}
			return
		}
	}
}

func (s *subnetJournal) sample(at int64, snap M) {
	if !gb(gm(snap, "prefs"), "RouteAll") {
		s.reset()
		return
	}
	peers, _ := snap["peers"].([]M)
	states := make(map[string]string, len(peers))
	now := map[string]string{}
	reader := monitorRouteMap{complete: true}
	budget := monitorRouteLimit
	for _, p := range peers {
		id := idOf(p)
		states[id] = peerState(at, p)
		for _, raw := range monitorRouteList[string](&reader, p["PrimaryRoutes"], budget) {
			budget--
			if _, ok := nativePrefix(raw); !ok {
				s.reset()
				return
			}
			if !fleetNetPrivate(raw) {
				continue
			}
			if states[id] == "unknown" {
				s.reset()
				return
			}
			if states[id] == "online" {
				now[raw] = id
			}
			if len(now) > subnetWatchLimit {
				s.reset()
				return
			}
		}
	}
	if !reader.complete || reader.truncated {
		s.reset()
		return
	}
	if s.known == nil {
		s.known = map[string]subnetObservation{}
	}
	list := make([]string, 0, len(s.known))
	for prefix := range s.known {
		list = append(list, prefix)
	}
	slices.Sort(list)
	for _, prefix := range list {
		r := s.known[prefix]
		owner := now[prefix]
		switch {
		case owner != "" && r.since == 0:
			r = subnetObservation{owner: owner}
		case owner != "" && r.pending == 0:
			r.pending = at
		case owner != "":
			s.finish(prefix, r.pending, false)
			r = subnetObservation{owner: owner}
		case r.since != 0:
			if at-r.since > 7*86400 {
				s.finish(prefix, 0, true)
				delete(s.known, prefix)
				continue
			}
			r.pending = 0
		case states[r.owner] == "unknown":
			delete(s.known, prefix)
			continue
		case r.pending == 0:
			r.pending = at
			switch states[r.owner] {
			case "online":
				r.reason = "withdrawn"
			case "":
				r.reason = "hidden"
			default:
				r.reason = states[r.owner]
			}
		default:
			r.since, r.pending = r.pending, 0
			if len(s.rows) >= subnetHistoryLimit {
				s.rows = slices.Delete(s.rows, 0, 1)
				s.omitted++
			}
			s.rows = append(s.rows, subnetGap{Prefix: prefix, At: r.since, Reason: r.reason})
		}
		s.known[prefix] = r
	}
	for prefix, owner := range now {
		if _, ok := s.known[prefix]; !ok {
			s.known[prefix] = subnetObservation{owner: owner}
		}
	}
	if len(s.known) > subnetWatchLimit*2 {
		s.reset()
	}
}

func presenceCode(id string) string { return policyRevision(M{"id": id})[:12] }

func (h *monitorHistory) observeAvailability(at int64, snap M) {
	j := &h.presence
	if j.condition != "ready" || j.last != at {
		return
	}
	j.subnets.sample(at, snap)
	counts := map[string]int{}
	for i := len(j.rows) - 1; i >= 0; i-- {
		r := j.rows[i]
		if r.At <= at-3600 {
			break
		}
		if r.At <= at && r.Before == "online" && r.After == "offline" {
			counts[r.Node]++
		}
	}
	for k := range h.events.issues {
		if k.kind == "peer_unstable" {
			if _, visible := j.active[k.id]; !visible {
				delete(h.events.issues, k)
			}
		}
	}
	if len(counts) == 0 {
		for k := range h.events.issues {
			if k.kind == "peer_unstable" {
				h.events.update(at, k.kind, k.id, "", false, true)
			}
		}
		return
	}
	for id, p := range j.active {
		h.events.update(at, "peer_unstable", id, p.name, counts[presenceCode(id)] >= 3, true)
	}
}

type lossKey struct {
	node string
	at   int64
}

// Pair only adjacent states with the exact start recorded by the sampler.
// Never pair across an incomplete peer map, restart, or expired key.
func (j *presenceLog) recoveries() map[lossKey]int64 {
	result := make(map[lossKey]int64)
	for _, r := range j.rows {
		if r.Before == "offline" && r.After == "online" && r.Seconds > 0 {
			result[lossKey{r.Node, r.At - r.Seconds}] = r.At
		}
	}
	return result
}

func (j *presenceLog) subnetView(from, now int64) []subnetGap {
	list := []subnetGap{}
	for i := len(j.subnets.rows) - 1; i >= 0; i-- {
		r := j.subnets.rows[i]
		if r.At < from || r.At > now {
			continue
		}
		if r.Recovered == 0 && (now-j.last > 100 || now < j.last) {
			r.Interrupted = true
		}
		list = append(list, r)
	}
	return list
}

func (j *presenceLog) availability(now int64) M {
	closed := j.recoveries()
	open := map[lossKey]bool{}
	if j.condition == "ready" && now >= j.last && now-j.last <= 100 {
		for id, p := range j.active {
			if p.state == "offline" {
				open[lossKey{presenceCode(id), p.since}] = true
			}
		}
	}
	losses := []M{}
	window := int64(7 * 86400)
	if j.extended {
		window = eventDays * 86400
	}
	for i := len(j.rows) - 1; i >= 0; i-- {
		r := j.rows[i]
		if r.At < now-window || r.At > now || r.Before != "online" || r.After != "offline" {
			continue
		}
		k := lossKey{r.Node, r.At}
		losses = append(losses, M{"node": r.Node, "at": r.At, "recovered": closed[k], "open": open[k]})
	}
	return M{"losses": losses, "subnets": j.subnetView(now-7*86400, now), "tracking": j.subnets.known != nil && now >= j.last && now-j.last <= 100, "omitted": j.subnets.omitted}
}
