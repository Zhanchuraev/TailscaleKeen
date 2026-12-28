package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"
)

// A sample is a short transfer of the website's root document. Measure
// useful bytes per second from the HTTPS request, including response time.
// A redirect, small response or interrupted body supplies no speed evidence.
const routeSampleBytes = 128 << 10

type routeSampleGate struct {
	mu    sync.Mutex
	start time.Time
	used  int
}

func (g *routeSampleGate) take(now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.start.IsZero() || now.Sub(g.start) >= time.Minute {
		g.start = now
		g.used = 0
	}
	if g.used >= 8 {
		return false
	}
	g.used++
	return true
}

func bodySample(r io.Reader, start time.Time) int64 {
	n, err := io.Copy(io.Discard, io.LimitReader(r, routeSampleBytes))
	if err != nil || n < 4096 {
		return 0
	}
	return n * 1000 / max(1, time.Since(start).Milliseconds())
}
func sampleWebsite(ctx context.Context, host string) M {
	run, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	v := siteAttempts(run, host, net.DefaultResolver.LookupNetIP, func(c context.Context, h string, a netip.Addr, m M) {
		requestSite(c, h, a, m, true)
	})
	return M{"stage": v["stage"], "status": v["status"], "bps": v["bps"]}
}

type siteMeasure struct {
	routeTiming
	BPS int64 `json:"bps,omitempty"`
}

func (r probeRule) validSites() bool {
	if len(r.Sites) > 2 || r.Speed && r.Smart || !validWebName(r.Host) {
		return false
	}
	seen := map[string]bool{r.Host: true}
	for _, host := range r.Sites {
		if seen[host] || !validWebName(host) {
			return false
		}
		seen[host] = true
	}
	return true
}

type siteProbe func(context.Context, string, string, bool) siteMeasure

func (s *Service) measureProbe(realm string) siteProbe {
	type query struct {
		id, host string
		sample   bool
	}
	var results sync.Map
	return func(ctx context.Context, id, host string, speed bool) siteMeasure {
		k := query{id, host, speed}
		if found, ok := results.Load(k); ok {
			return found.(siteMeasure)
		}
		var m siteMeasure
		if !speed {
			m.routeTiming = s.timedSource(ctx, realm, id, host)
		} else {
			start := time.Now()
			data, e := s.fleetExtraView(ctx, M{"realm": realm, "source": id, "kind": "probe", "params": M{"action": "sample", "host": host}})
			m.routeTiming = routeTiming{"unknown", max(1, time.Since(start).Milliseconds())}
			var reply struct {
				Status int
				Stage  string
				BPS    int64
			}
			if raw, ok := data.(json.RawMessage); ok && e == nil && json.Unmarshal(raw, &reply) == nil {
				switch reply.Stage {
				case "done":
					if reply.Status >= 200 && reply.Status < 400 {
						m.State = "ok"
						if (reply.Status == 200 || reply.Status == 206) && reply.BPS > 0 && reply.BPS <= routeSampleBytes*1000 {
							m.BPS = reply.BPS
						}
					} else if reply.Status != 416 {
						m.State = "failed"
					}
				case "dns", "tcp", "tls", "http":
					m.State = "failed"
				}
			}
		}
		if ctx.Err() != nil {
			m = siteMeasure{routeTiming: routeTiming{State: "unknown"}}
		}
		results.Store(k, m)
		return m
	}
}

// One common deadline per list. Probe sites in order to avoid concurrent
// transfers on a single source. Unknown peers never count as a site failure.
func (r probeRule) measureAll(ctx context.Context, ids []string, probe siteProbe) (map[string]routeTiming, map[string][]siteMeasure) {
	// Preserve the original single HEAD request and timeout for old profiles.
	if !r.Speed && len(r.Sites) == 0 {
		return r.measureGranted(ctx, ids, func(c context.Context, id, host string) routeTiming {
			return probe(c, id, host, false).routeTiming
		}), nil
	}
	var mu sync.Mutex
	details := map[string][]siteMeasure{}
	times := r.measureGranted(ctx, ids, func(c context.Context, id, host string) routeTiming {
		sites := append([]string{host}, r.Sites...)
		rec := make([]siteMeasure, len(sites))
		total := routeTiming{State: "ok"}
		for i, h := range sites {
			bounded, cancel := context.WithTimeout(c, 12*time.Second/time.Duration(len(sites)))
			measurement := probe(bounded, id, h, r.Speed && i == 0)
			cancel()
			rec[i] = measurement
			total.MS += measurement.MS
			if measurement.State == "unknown" || measurement.State == "failed" && total.State == "ok" {
				total.State = measurement.State
			}
		}
		total.MS /= int64(len(sites))
		mu.Lock()
		details[id] = rec
		mu.Unlock()
		return total
	})
	return times, details
}

// Require two successive wins by at least 20%. Unknown speeds are not
// zeros, and are no reason to switch away from a working source.
func (r probeRule) choose(old sourceHealth, times map[string]routeTiming, details map[string][]siteMeasure, now int64) sourceHealth {
	if !r.Speed {
		return r.step(old, times, now)
	}
	main, backup := times[r.Primary], times[r.Backup]
	h := sourceHealth{Main: main.State, Next: backup.State, PrimaryMS: main.MS, BackupMS: backup.MS, Last: now, Times: times}
	if main.State != "ok" && main.State != "failed" {
		return h
	}
	if old.Last > now || now-old.Last > 300 {
		old = sourceHealth{}
	}
	speed := func(id string) int64 {
		if v := details[id]; len(v) > 0 && times[id].State == "ok" {
			return v[0].BPS
		}
		return 0
	}
	current := r.Primary
	if old.Switched && times[old.Selected].State == "ok" {
		current = old.Selected
	}
	best := ""
	for _, id := range r.sources() {
		if times[id].State == "ok" && (best == "" || speed(id) > speed(best)) {
			best = id
		}
	}
	if best == "" {
		return h
	}
	if times[current].State == "ok" && (speed(current) == 0 || speed(best)*5 < speed(current)*6) {
		best = current
	}
	if best != current {
		if old.Challenger == best && old.Lead == 1 && old.Last < now {
			current = best
		} else {
			h.Challenger = best
			h.Lead = 1
		}
	}
	if current != r.Primary {
		h.Selected = current
		h.Switched = true
	}
	return h
}
