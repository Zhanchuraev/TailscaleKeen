package main

import (
	"context"
	"time"
)

type routeTiming struct {
	State string `json:"state"`
	MS    int64  `json:"ms"`
}

func (s *Service) timedSource(ctx context.Context, realm, id, host string) routeTiming {
	start := time.Now()
	state := s.probeSource(ctx, realm, id, host)
	return routeTiming{state, max(1, time.Since(start).Milliseconds())}
}
func compareRoutes(ctx context.Context, a, b, host string, probe func(context.Context, string, string) routeTiming) (routeTiming, routeTiming) {
	bounded, cancel := context.WithTimeout(ctx, 13*time.Second)
	defer cancel()
	first := make(chan routeTiming, 1)
	go func() { first <- probe(bounded, a, host) }()
	second := probe(bounded, b, host)
	return <-first, second
}

// Includes the control round trip to each peer. Failed, stale and
// indeterminate checks always follow the original availability policy.
func timedHealth(prev sourceHealth, a, b routeTiming, smart bool, now int64) sourceHealth {
	h := healthStep(prev, a.State, b.State, now)
	h.PrimaryMS, h.BackupMS = a.MS, b.MS
	h.Lead = 0
	if !smart || a.State != "ok" || b.State != "ok" || a.MS <= 0 || b.MS <= 0 {
		return h
	}
	if now < prev.Last || now-prev.Last > 300 {
		prev = sourceHealth{}
	}
	h.Switched = prev.Switched
	diff := a.MS - b.MS
	switch {
	case diff >= 50 && diff*5 >= a.MS:
		h.Lead = min(2, max(0, prev.Lead)+1)
	case -diff >= 50 && -diff*5 >= b.MS:
		h.Lead = max(-2, min(0, prev.Lead)-1)
	}
	if h.Lead == 2 {
		h.Switched = true
	}
	if h.Lead == -2 {
		h.Switched = false
	}
	return h
}
