package main

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"time"
)

const monitorMaxPeers = 4

func monitorIDs(raw any) ([]string, bool) {
	ids := strList(raw)
	switch vs := raw.(type) {
	case []any:
		if len(vs) != len(ids) {
			return nil, false
		}
	case []string:
	default:
		return nil, false
	}
	if len(ids) == 0 {
		return []string{}, true
	}
	if len(ids) > monitorMaxPeers {
		return nil, false
	}
	for i, id := range ids {
		if id == "" || len(id) > 256 || slices.Contains(ids[:i], id) {
			return nil, false
		}
	}
	return ids, true
}

func (h *monitorHistory) monitoredIDs() []string {
	if h.target == "" {
		return []string{}
	}
	return append([]string{h.target}, h.others...)
}

func (h *monitorHistory) targetRevision() string {
	// A → B → A must not resurrect dropped data from the earlier A archive.
	return policyRevision(M{"realm": h.realm, "ids": h.monitoredIDs(), "selection": h.selection})
}

func (p monitorPoint) quality(i int) peerQuality {
	q := p.peerSamples[i]
	if i == 0 && !q.Tried && p.attempted {
		q.Tried = true
		q.RTT = float32(p.latency)
	}
	return q
}

func (p *monitorPoint) primaryQuality() {
	p.latency, p.attempted = -1, false
	if q := p.peerSamples[0]; q.Tried {
		p.latency, p.attempted = float64(q.RTT), true
	}
}

func (h *monitorHistory) setTargets(ids []string) {
	before := h.monitoredIDs()
	if slices.Equal(ids, before) {
		return
	}
	h.generation++
	for _, id := range before {
		if !slices.Contains(ids, id) {
			delete(h.events.issues, monitorSignal{"probe", id})
		}
	}
	h.target, h.others = "", nil
	if len(ids) > 0 {
		h.target, h.others = ids[0], slices.Clone(ids[1:])
	}
	var from [monitorMaxPeers]int
	for i, id := range ids {
		from[i] = slices.Index(before, id)
	}
	for i := range h.points {
		p := &h.points[i]
		var samples [monitorMaxPeers]peerQuality
		for j := range ids {
			if from[j] >= 0 {
				samples[j] = p.quality(from[j])
			}
		}
		p.peerSamples = samples
		p.primaryQuality()
	}
}

// Indices are local to the selected, ordered stable IDs. Do not retain IPs,
// names, relay locations or other data from a previous snapshot here.
type peerQuality struct {
	RTT   float32
	Tried bool
	Path  uint8 // 0 unknown, then monitorPaths in order
}

type qualityBucket struct {
	at                    int64
	sent, received, pairs int
	latency, jitter       float64
}

func (b *qualityBucket) add(q peerQuality, delta float64) {
	if !q.Tried {
		return
	}
	b.sent++
	if q.RTT < 0 {
		return
	}
	b.received++
	b.latency += float64(q.RTT)
	if delta >= 0 {
		b.pairs++
		b.jitter += delta
	}
}

func (b qualityBucket) view() M {
	v := M{"at": b.at, "latency": nil, "loss": nil, "jitter": nil}
	if b.sent > 0 {
		v["loss"] = float64(b.sent-b.received) * 100 / float64(b.sent)
	}
	if b.received > 0 {
		v["latency"] = b.latency / float64(b.received)
	}
	if b.pairs > 0 {
		v["jitter"] = b.jitter / float64(b.pairs)
	}
	return v
}

type qualityHistory struct {
	bucket, total   qualityBucket
	points          []M
	previous        peerQuality
	last, derpSince int64
}

// Jitter is mean absolute RTT change between adjacent successful probes.
// Never bridge a skipped probe, timeout, reboot gap or large clock jump.
func (s *qualityHistory) include(stamp, at int64, q peerQuality) {
	if s.bucket.at != stamp {
		if s.bucket.at != 0 {
			s.points = append(s.points, s.bucket.view())
		}
		s.bucket = qualityBucket{at: stamp}
	}
	delta := -1.0
	adjacent := s.last > 0 && at > s.last && at-s.last <= 100
	if adjacent && s.previous.Tried && s.previous.RTT >= 0 && q.Tried && q.RTT >= 0 {
		delta = math.Abs(float64(q.RTT) - float64(s.previous.RTT))
	}
	if !adjacent || q.Path != 2 || s.previous.Path == 0 {
		s.derpSince = 0
	} else if s.previous.Path == 1 || s.previous.Path == 3 {
		s.derpSince = at
	}
	s.total.add(q, delta)
	s.bucket.add(q, delta)
	s.last, s.previous = at, q
}

func (s qualityHistory) view(id string, now int64) M {
	v := s.total.view()
	delete(v, "at")
	v["id"], v["attempts"], v["answers"] = id, s.total.sent, s.total.received
	if s.points == nil {
		s.points = []M{}
	}
	if s.bucket.at != 0 {
		s.points = append(s.points, s.bucket.view())
	}
	v["points"] = s.points
	if path := int(s.previous.Path); path > 0 && path <= len(monitorPaths) && now-s.last <= 100 {
		v["path"], v["sampled_at"] = monitorPaths[path-1], s.last
		if s.derpSince > 0 {
			v["derp_since"] = s.derpSince
		}
	}
	return v
}

func (s *Service) monitorPeerPath(body M) (M, error) {
	if len(body) != 1 || gs(body, "epoch") == "" {
		return nil, E("Обновите список устройств")
	}
	if !s.profileGate.TryRLock() {
		return nil, E("Дождитесь смены профиля", 409)
	}
	defer s.profileGate.RUnlock()
	snap, err := s.ts.snapshot(false)
	if err != nil {
		return nil, err
	}
	epoch := monitorEpoch(snap)
	if epoch != gs(body, "epoch") || monitorRealm(snap) == "" || gs(snap, "backend_state") != "Running" || !gb(snap, "online") {
		return nil, E("Проверьте подключение к сети", 409)
	}
	check := s.monitor.peerPath.read(epoch, time.Minute, func() M {
		select {
		case clientToolSlot <- struct{}{}:
			defer func() { <-clientToolSlot }()
		default:
			return M{"busy": true}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		return peerPathCheck(ctx, s.ts.bin, probeExec)
	})
	return M{"epoch": epoch, "check": check}, nil
}

// Only an explicit local netcheck may supply clues. Neither flag is proof
// about the far end of a particular connection. Discard addresses and CLI text.
func peerPathCheck(ctx context.Context, bin string, run probeCommand) M {
	var current struct {
		Regions map[int]struct{ RegionID int }
	}
	if json.Unmarshal(run(ctx, 1500*time.Millisecond, bin, "debug", "derp-map"), &current) != nil || len(current.Regions) == 0 {
		return M{}
	}
	for id, r := range current.Regions {
		if id <= 0 || r.RegionID != id {
			return M{}
		}
	}
	var report struct {
		UDP, MappingVariesByDestIP *bool
		RegionLatency              map[int]time.Duration
	}
	if json.Unmarshal(run(ctx, 6*time.Second, bin, "netcheck", "--format=json"), &report) != nil {
		return M{}
	}
	for id, d := range report.RegionLatency {
		if _, ok := current.Regions[id]; !ok || d <= 0 || d > time.Minute {
			return M{}
		}
	}
	out := M{}
	if report.UDP != nil {
		out["udp"] = *report.UDP
	}
	if report.MappingVariesByDestIP != nil {
		out["mapping_varies"] = *report.MappingVariesByDestIP
	}
	return out
}
