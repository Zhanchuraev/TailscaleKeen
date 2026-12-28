package main

import (
	"bytes"
	"cmp"
	"encoding/hex"
	"slices"
	"time"
)

// This bounded, in-memory journal shares the visibility sampler and realm.
// Only adjacent, active paths can change. An offline event has already passed
// the two-observation check in presenceLog.
const pathJournalLimit = 256

type pathTransition struct {
	at                int64
	id, before, after string
}
type pathJournal struct {
	rows      []pathTransition
	droppedAt int64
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

// Match the existing topology permission. Never send raw IDs, node names,
// IPs, counters or incident details to another panel.
type pathHistoryRow struct {
	Key    string `json:"key"`
	At     int64  `json:"at"`
	Before string `json:"before"`
	After  string `json:"after"`
}
type pathHistoryReport struct {
	At      int64            `json:"at"`
	Partial bool             `json:"partial"`
	Rows    []pathHistoryRow `json:"rows"`
}

func (s *Service) localPathHistory() (M, error) {
	if !s.profileGate.TryRLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.profileGate.RUnlock()
	snap, err := s.ts.snapshot(false)
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	self := idOf(gm(snap, "self"))
	report := s.pathHistory(snap, self, now)
	return decodePathHistory(jsonBytes(report), snap, self, now)
}

func (s *Service) pathHistory(snap M, reader string, now int64) pathHistoryReport {
	result := pathHistoryReport{At: now, Partial: true, Rows: []pathHistoryRow{}}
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
	start := now - 86400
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
	for _, event := range h.disconnects.view(start, now) {
		if !slices.Contains(event.Signs, "stopped") {
			rows = append(rows, pathTransition{event.At, self, "online", "offline"})
		}
	}
	m.historyMu.Unlock()
	slices.SortFunc(rows, func(a, b pathTransition) int { return cmp.Compare(a.at, b.at) })
	for _, v := range rows {
		if v.at < start || v.at > now || v.id != self && (!visible[v.id] || v.id == reader) {
			continue
		}
		result.Rows = append(result.Rows, pathHistoryRow{topologyKey(self, reader, v.id), v.at, v.before, v.after})
	}
	return result
}

func decodePathHistory(raw []byte, snap M, source string, now int64) (M, error) {
	var v pathHistoryReport
	fail := E(fleetControlUnknown, 502)
	self := idOf(gm(snap, "self"))
	peers, ok := snap["peers"].([]M)
	if !ok || len(peers) > monitorRoutePeerLimit || !lanPeerID.MatchString(source) || !lanPeerID.MatchString(self) ||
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
	for _, r := range v.Rows {
		if len(r.Key) != 32 || r.At < v.At-86400 || r.At > v.At || r.Before == r.After {
			return nil, fail
		}
		if _, err := hex.DecodeString(r.Key); err != nil {
			return nil, fail
		}
		offline := r.Before == "online" && r.After == "offline"
		if !offline && (peerPathCode(r.Before) == 0 || peerPathCode(r.After) == 0) {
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
	}
	return M{"from": source, "epoch": monitorEpoch(snap), "at": v.At, "partial": v.Partial || snap["peer_list_complete"] == false, "rows": rows}, nil
}
