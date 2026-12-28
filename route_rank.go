package main

import (
	"context"
	"slices"
	"sync"
	"time"
)

// Keep the original JSON for pairs, including the first backup field.
func (r probeRule) sources() []string {
	return append([]string{r.Primary, r.Backup}, r.Others...)
}
func (r probeRule) allowed(ids []string) bool {
	if len(r.Others) > 6 || r.Primary == "" {
		return false
	}
	seen := map[string]bool{r.Primary: true}
	for _, id := range r.sources()[1:] {
		if seen[id] || !lanPeerID.MatchString(id) || ids != nil && !slices.Contains(ids, id) {
			return false
		}
		seen[id] = true
	}
	return true
}
func (r probeRule) eligible(ids []string) bool { return len(ids) > 0 && r.allowed(ids) }

// Keep the configured order after a peer stops sharing its list. Only
// probe the remaining pairs, without promoting a peer to a new slot.
func (r probeRule) measureGranted(ctx context.Context, ids []string, probe func(context.Context, string, string) routeTiming) map[string]routeTiming {
	if !slices.ContainsFunc(r.sources()[1:], func(id string) bool { return slices.Contains(ids, id) }) {
		return nil
	}
	return r.measure(ctx, func(ctx context.Context, id, host string) routeTiming {
		if id != r.Primary && !slices.Contains(ids, id) {
			return routeTiming{State: "unknown"}
		}
		return probe(ctx, id, host)
	})
}

func (r probeRule) measure(ctx context.Context, probe func(context.Context, string, string) routeTiming) map[string]routeTiming {
	bounded, cancel := context.WithTimeout(ctx, 13*time.Second)
	defer cancel()
	ids := r.sources()
	results := make([]routeTiming, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Add(1)
		go func() { defer wg.Done(); results[i] = probe(bounded, id, r.Host) }()
	}
	wg.Wait()
	out := map[string]routeTiming{}
	for i, id := range ids {
		out[id] = results[i]
	}
	return out
}

// Compare successful responses only. A timeout talking to the panel
// must never count as a failed HTTPS request at the source.
func (r probeRule) step(old sourceHealth, timings map[string]routeTiming, now int64) sourceHealth {
	main, backup := timings[r.Primary], timings[r.Backup]
	if len(r.Others) == 0 {
		return timedHealth(old, main, backup, r.Smart, now)
	}
	if old.Last > now || now-old.Last > 300 {
		old = sourceHealth{}
	}
	h := sourceHealth{Main: main.State, Next: backup.State, PrimaryMS: main.MS, BackupMS: backup.MS, Last: now, Times: timings}
	if main.State != "ok" && main.State != "failed" {
		return h
	}
	current := r.Primary
	if old.Switched && timings[old.Selected].State == "ok" {
		current = old.Selected
	}
	currentTime := timings[current]
	fastest := ""
	for _, id := range r.sources() {
		t := timings[id]
		if t.State != "ok" || t.MS <= 0 {
			continue
		}
		if fastest == "" || r.Smart && t.MS < timings[fastest].MS {
			fastest = id
		}
	}
	if fastest == "" {
		return h
	}
	if currentTime.State == "ok" && r.Smart {
		diff := currentTime.MS - timings[fastest].MS
		if diff < 50 || diff*5 < currentTime.MS {
			fastest = current
		}
	}
	if fastest != current {
		h.Challenger = fastest
		h.Lead = 1
		if old.Challenger == fastest && old.Lead > 0 && old.Last < now {
			current = fastest
			h.Lead = 0
			h.Challenger = ""
		}
	}
	if current != r.Primary {
		h.Switched = true
		h.Selected = current
	}
	return h
}
