package main

import (
	"bytes"
	"cmp"
	"encoding/hex"
	"slices"
	"time"
)

// The bounded journal shares the visibility sampler and realm. Checkpointing
// the journal is independent of device, visibility and incident archives.
// Only adjacent, active paths can change. An offline event has already passed
// the two-observation check in presenceLog.
const pathJournalLimit = 256

type pathTransition struct {
	at                int64
	id, before, after string
}
type pathJournal struct {
	rows      []pathTransition
	own       []int64
	droppedAt int64
}

func validTransition(before, after string) bool {
	return before == "online" && after == "offline" || before != after && peerPathCode(before) != 0 && peerPathCode(after) != 0
}

func observedPath(at int64, p M) uint8 {
	if peerState(at, p) != "online" {
		return 0
	}
	return peerPathCode(monitorActivePath(p))
}

func (j *pathJournal) add(change pathTransition) {
	if len(j.rows) == pathJournalLimit {
		j.droppedAt = max(j.droppedAt, j.rows[0].at)
		copy(j.rows, j.rows[1:])
		j.rows = j.rows[:pathJournalLimit-1]
	}
	j.rows = append(j.rows, change)
}

func (j *pathJournal) selfOffline(at int64) {
	if len(j.own) == archivedIncidentLimit {
		j.droppedAt = max(j.droppedAt, j.own[0])
		copy(j.own, j.own[1:])
		j.own = j.own[:archivedIncidentLimit-1]
	}
	j.own = append(j.own, at)
}

// Match the existing topology permission. Never send raw IDs, node names,
// IPs, counters or incident details to another panel.
type pathHistoryRow struct {
	Key    string `json:"key"`
	At     int64  `json:"at"`
	Before string `json:"before"`
	After  string `json:"after"`
}
type pathHistoryReport struct {
	At        int64            `json:"at"`
	Partial   bool             `json:"partial"`
	Rows      []pathHistoryRow `json:"rows"`
	Recovered []int64          `json:"recovered,omitempty"`
}

func (s *Service) localPathHistory() (M, error) {
	return s.localPathWindow(1)
}

// The wider window reads already sampled in-memory events. Never extend
// disk retention or the existing 24-hour permission for a remote observer.
func (s *Service) localPathWindow(days int64) (M, error) {
	if days != 1 && days != 7 && days != 30 {
		return nil, E(fleetDenied, 403)
	}
	if !s.profileGate.TryRLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.profileGate.RUnlock()
	snap, err := s.ts.snapshot(false)
	if err != nil {
		return nil, err
	}
	// The map can be opened before the first minute sample after restart.
	m := &s.monitor
	realm := monitorRealm(snap)
	m.historyMu.Lock()
	if m.history.realm == "" && realm != "" {
		s.bindMonitor(realm)
	}
	m.historyMu.Unlock()
	now := time.Now().Unix()
	self := idOf(gm(snap, "self"))
	report := s.pathWindow(snap, self, now, true, days)
	data, err := decodePathWindow(jsonBytes(report), snap, self, now, days)
	if err != nil {
		return nil, err
	}
	// Local metrics and incident evidence are never serialized to a
	// topology reader. Read only the counters from this panel's sampler.
	m.historyMu.Lock()
	defer m.historyMu.Unlock()
	h := &m.history
	if realm != "" && realm == h.realm {
		data["days"] = days
		data["sites"] = h.siteComparison(peersOf(snap), now)
		data["subnets"] = h.presence.subnetView(now-86400, now)
		data["saved"] = h.archive.PathID != ""
		data["restored"] = h.archive.pathCount
		data["fault"] = h.archive.fault
		for _, r := range nativeMaps(data["rows"]) {
			if at, ok := r["at"].(int64); ok && gs(r, "id") == self {
				r["hint"] = h.siteHint(at)
			}
		}
	}
	return data, nil
}

func (s *Service) pathHistory(snap M, reader string, now int64) pathHistoryReport {
	return s.pathHistoryWithRecovery(snap, reader, now, false)
}

func (s *Service) pathHistoryWithRecovery(snap M, reader string, now int64, details bool) pathHistoryReport {
	return s.pathWindow(snap, reader, now, details, 1)
}
func (s *Service) pathWindow(snap M, reader string, now int64, details bool, days int64) pathHistoryReport {
	result := pathHistoryReport{At: now, Partial: true, Rows: []pathHistoryRow{}}
	if days != 1 && (reader != idOf(gm(snap, "self")) || days != 7 && days != 30) {
		return result
	}
	self := idOf(gm(snap, "self"))
	peers, ok := snap["peers"].([]M)
	if !ok || len(peers) > monitorRoutePeerLimit || !lanPeerID.MatchString(reader) || !lanPeerID.MatchString(self) {
		return result
	}
	visible := make(map[string]bool, len(peers))
	for _, p := range peers {
		id := idOf(p)
		if !lanPeerID.MatchString(id) || id == self || visible[id] {
			return result
		}
		visible[id] = true
	}
	if reader != self && !visible[reader] {
		return result
	}
	start := now - days*86400
	realm := monitorRealm(snap)
	if realm == "" {
		return result
	}
	m := &s.monitor
	m.historyMu.Lock()
	h := &m.history
	if h.realm != realm {
		m.historyMu.Unlock()
		return result
	}
	j := &h.presence
	result.Partial = snap["peer_list_complete"] == false || j.base == 0 || j.base > start || j.last > now || now-j.last > 100 || j.paths.droppedAt >= start
	rows := slices.Clone(j.paths.rows)
	var closed map[lossKey]int64
	if details {
		closed = j.recoveries()
		for _, e := range h.disconnects.rows {
			if e.Recovered > e.At && !e.Interrupted {
				closed[lossKey{presenceCode(self), e.At}] = e.Recovered
			}
		}
	}
	for _, at := range h.localOutages(start, now) {
		rows = append(rows, pathTransition{at, self, "online", "offline"})
	}
	m.historyMu.Unlock()
	slices.SortFunc(rows, func(a, b pathTransition) int { return cmp.Compare(a.at, b.at) })
	var restored map[string]string
	for _, v := range rows {
		if len(v.id) > 0 && v.id[0] == '~' {
			if restored == nil {
				restored = make(map[string]string, len(visible))
				for id := range visible {
					restored[savedPathID(realm, id)] = id
				}
			}
			v.id = restored[v.id]
		}
		if v.at < start || v.at > now || v.id != self && (!visible[v.id] || v.id == reader) {
			continue
		}
		result.Rows = append(result.Rows, pathHistoryRow{topologyKey(self, reader, v.id), v.at, v.before, v.after})
		if details {
			var at int64
			if v.after == "offline" {
				at = closed[lossKey{presenceCode(v.id), v.at}]
			}
			result.Recovered = append(result.Recovered, at)
		}
	}
	return result
}

func decodePathHistory(raw []byte, snap M, source string, now int64) (M, error) {
	return decodePathWindow(raw, snap, source, now, 1)
}
func decodePathWindow(raw []byte, snap M, source string, now, days int64) (M, error) {
	var v pathHistoryReport
	fail := E(fleetControlUnknown, 502)
	self := idOf(gm(snap, "self"))
	peers, ok := snap["peers"].([]M)
	if days != 1 && (self != source || days != 7 && days != 30) || !ok || len(peers) > monitorRoutePeerLimit || !lanPeerID.MatchString(source) || !lanPeerID.MatchString(self) ||
		!catalogDecode(bytes.NewReader(raw), 64<<10, &v) || v.Rows == nil || len(v.Rows) > pathJournalLimit+archivedIncidentLimit ||
		v.At < now-60 || v.At > now+60 {
		return nil, fail
	}
	visible := map[string]string{topologyKey(source, self, self): self}
	for _, p := range peers {
		id := idOf(p)
		if !lanPeerID.MatchString(id) {
			return nil, fail
		}
		key := topologyKey(source, self, id)
		if visible[key] != "" {
			return nil, fail
		}
		visible[key] = id
	}
	if visible[topologyKey(source, self, source)] != source {
		return nil, fail
	}
	rows := []M{}
	seen := map[string]int64{}
	if v.Recovered != nil && len(v.Recovered) != len(v.Rows) {
		return nil, fail
	}
	for i, r := range v.Rows {
		if len(r.Key) != 32 || r.At < v.At-days*86400 || r.At > v.At || r.Before == r.After {
			return nil, fail
		}
		if _, err := hex.DecodeString(r.Key); err != nil {
			return nil, fail
		}
		offline := r.Before == "online" && r.After == "offline"
		var end int64
		if v.Recovered != nil {
			end = v.Recovered[i]
			if end != 0 && (!offline || end <= r.At || end > v.At) {
				return nil, fail
			}
		}
		if !validTransition(r.Before, r.After) {
			return nil, fail
		}
		id := visible[r.Key]
		if id == "" || source != self && id == self {
			continue
		}
		if id == source && !offline || seen[id] >= r.At {
			return nil, fail
		}
		seen[id] = r.At
		rows = append(rows, M{"id": id, "at": r.At, "before": r.Before, "after": r.After})
		if end != 0 {
			rows[len(rows)-1]["recovered"] = end
		}
	}
	return M{"from": source, "epoch": monitorEpoch(snap), "at": v.At, "partial": v.Partial || snap["peer_list_complete"] == false, "rows": rows}, nil
}
