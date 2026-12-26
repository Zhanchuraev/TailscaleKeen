package main

import (
	"context"
	"math"
	"slices"
	"sync"
	"time"
)

// A smart rule compares a bounded set of explicit, approved peer IDs.
// Measurements live only in RAM, in one controller/profile/revision.
const (
	smartExitSamples = 5
	smartExitHold    = 10 * time.Minute
	smartExitMaxAge  = 150 * time.Second
)

type smartExitWindow struct {
	ip string
	ms []int // TSMP time in milliseconds. -1 is a reply timeout.
	at time.Time
}
type smartExitRanking struct {
	rev      string
	at       time.Time
	windows  map[string]smartExitWindow
	leader   string
	streak   int
	decision string
}
type smartExitMetric struct {
	median, loss int
	stable       bool
}

func smartExitIDs(c M) []string {
	ids := append([]string{gs(c, "primary")}, exitBackups(c)...)
	if !gb(c, "enabled") || !gb(c, "smart") || gb(c, "auto_return") || len(ids) < 2 || len(ids) > exitBackupLimit+1 {
		return nil
	}
	for i, id := range ids {
		if id == "" || slices.Contains(ids[:i], id) {
			return nil
		}
	}
	return ids
}

func smartExitIP(snap M, id string) string {
	p := exitPeer(snap, id)
	if !gb(p, "Online") || gb(p, "ExitNode") != (exitSelected(snap) == id) {
		return ""
	}
	return exitAddress(p, snap)
}

// A single TSMP probe per eligible peer per tick. No third-party address,
// peer hostname or HTTP service is contacted to compare candidates.
func probeSmartExits(ctx context.Context, c, snap M) map[string]peerQuality {
	ids := smartExitIDs(c)
	if len(ids) == 0 || ctx.Err() != nil {
		return nil
	}
	select {
	case clientToolSlot <- struct{}{}:
		defer func() { <-clientToolSlot }()
	default:
		return nil
	}
	socket, err := awgSocket(idOf(gm(snap, "self")))
	if err != nil || ctx.Err() != nil {
		return nil
	}
	var samples [exitBackupLimit + 1]peerQuality
	var wg sync.WaitGroup
	for i, id := range ids {
		if ip := smartExitIP(snap, id); ip != "" {
			wg.Add(1)
			go func() { defer wg.Done(); samples[i] = probePeerSocket(ctx, socket, ip, 3*time.Second) }()
		}
	}
	wg.Wait()
	out := make(map[string]peerQuality, len(ids))
	for i, id := range ids {
		out[id] = samples[i]
	}
	return out
}

func (w smartExitWindow) metric() smartExitMetric {
	m := smartExitMetric{median: -1}
	var valid []int
	for _, ms := range w.ms {
		if ms >= 0 {
			valid = append(valid, ms)
		} else {
			m.loss++
		}
	}
	if n := len(valid); n > 0 {
		slices.Sort(valid)
		m.median = (valid[(n-1)/2] + valid[n/2]) / 2
	}
	// No recent loss and no severe jitter among the latest replies.
	n := len(w.ms)
	m.stable = n >= 3 && m.loss <= 1 && w.ms[n-1] >= 0 && w.ms[n-2] >= 0 && w.ms[n-3] >= 0 &&
		valid[len(valid)-1]-valid[0] <= max(80, m.median)
	return m
}

func smartExitBlocked(c M, id string, now time.Time) bool {
	if raw := gs(gm(c, "smart_excluded"), id); raw != "" {
		until, e := time.Parse(time.RFC3339, raw)
		return e != nil || now.Before(until)
	}
	return false
}

func smartExitHeld(c M, now time.Time) bool {
	for _, stamp := range exitRecent(c, now) {
		at, err := time.Parse(time.RFC3339, stamp)
		if err != nil || now.Sub(at) < smartExitHold {
			return true
		}
	}
	return false
}

func (r *smartExitRanking) measure(c, before, after M, obs exitSample, samples map[string]peerQuality) string {
	now := time.Unix(obs.at, 0)
	if r.rev != obs.rev || now.Before(r.at) || now.Sub(r.at) >= smartExitMaxAge {
		*r = smartExitRanking{rev: obs.rev, windows: make(map[string]smartExitWindow)}
	}
	if now.Sub(r.at) < 45*time.Second {
		return ""
	}
	r.at = now
	r.decision = ""
	winner := ""
	best := math.MaxInt
	emergency := obs.failures >= exitFailures
	for _, id := range smartExitIDs(c) {
		ip := smartExitIP(after, id)
		if ip == "" || ip != smartExitIP(before, id) {
			delete(r.windows, id)
			continue
		}
		w := r.windows[id]
		if ip != w.ip || now.Sub(w.at) >= smartExitMaxAge {
			delete(r.windows, id)
			w = smartExitWindow{ip: ip}
		}
		q := samples[id]
		if !q.Tried || math.IsNaN(float64(q.RTT)) || q.RTT > 3000 || q.RTT < 0 && q.RTT != -1 {
			continue
		}
		if len(w.ms) == smartExitSamples {
			w.ms = w.ms[1:]
		}
		w.ms = append(w.ms, int(math.Round(float64(q.RTT))))
		w.at = now
		r.windows[id] = w
		if id == obs.id || smartExitBlocked(c, id, now) {
			continue
		}
		m := w.metric()
		if !m.stable || !emergency && len(w.ms) < smartExitSamples {
			continue
		}
		// A missed reply costs 100 ms. Earlier items win exact ties.
		if score := m.median + 100*m.loss; score < best {
			best, winner = score, id
		}
	}
	if winner != "" && !emergency {
		w := r.windows[obs.id]
		m := w.metric()
		score := m.median + 100*m.loss
		if obs.result != "ok" || smartExitHeld(c, now) || !w.at.Equal(now) || len(w.ms) < smartExitSamples ||
			m.median < 0 || score-best < 20 || 5*best > 4*score {
			winner = ""
		}
	}
	if winner != r.leader || winner == "" {
		r.leader = winner
		r.streak = 0
	}
	if winner != "" {
		r.streak = min(r.streak+1, 2)
		if emergency || r.streak >= 2 {
			r.decision = winner
		}
	}
	return r.decision
}

func (r *smartExitRanking) canSwitch(c, snap M, id string, now time.Time) bool {
	w := r.windows[id]
	return r.rev == policyRevision(c) && r.decision == id && id != "" && gs(c, "trial_from") == "" &&
		!now.Before(r.at) && now.Sub(r.at) < 45*time.Second && w.at.Equal(r.at) && w.metric().stable &&
		!smartExitBlocked(c, id, now) && slices.Contains(smartExitIDs(c), id) &&
		exitCandidate(snap, id) && w.ip == smartExitIP(snap, id)
}

func (r *smartExitRanking) rows(c, snap M, now time.Time) []M {
	var rows []M
	revision := policyRevision(c)
	for _, id := range smartExitIDs(c) {
		row := M{"id": id, "status": "waiting"}
		w := r.windows[id]
		switch {
		case smartExitIP(snap, id) == "":
			row["status"] = "unavailable"
		case smartExitBlocked(c, id, now):
			row["status"] = "excluded"
			row["until"] = gs(gm(c, "smart_excluded"), id)
		case r.rev == revision && w.ip == smartExitIP(snap, id) && !now.Before(w.at) && now.Sub(w.at) < smartExitMaxAge:
			m := w.metric()
			row["ms"], row["missed"], row["count"], row["at"] = m.median, m.loss, len(w.ms), w.at.Unix()
			switch {
			case len(w.ms) < 3:
				row["status"] = "learning"
			case !m.stable:
				row["status"] = "unstable"
			case r.leader == id:
				row["status"] = "leader"
			default:
				row["status"] = "stable"
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func excludeFailedSmartExit(c M, now time.Time) {
	excluded := M{}
	for _, id := range smartExitIDs(c) {
		if smartExitBlocked(c, id, now) {
			excluded[id] = gs(gm(c, "smart_excluded"), id)
		}
	}
	excluded[exitExpected(c)] = now.Add(exitReturnCooldown).UTC().Format(time.RFC3339)
	c["smart_excluded"] = excluded
	delete(c, "trial_from")
}

func recordSmartExit(c M, target, mode string, now time.Time) {
	if mode == "rollback" {
		excludeFailedSmartExit(c, now)
	} else {
		c["trial_from"] = exitExpected(c)
	}
	c["attempted"] = target != gs(c, "primary")
	if gb(c, "attempted") {
		c["active"] = target
	} else {
		delete(c, "active")
	}
}
