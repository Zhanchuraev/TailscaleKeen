package main

import "time"

// Volatile status belongs to exactly one grant. Revocation, expiry,
// replacement or changing the origin invalidates it along with that grant.
type linkProbeStatus struct {
	when int64
	code string
}

func (a *publicLinkRuntime) lastProbe(l publicLink) linkProbeStatus {
	if h := a.servers[l.Port]; h != nil {
		if g := h.grant(l.Token); g != nil && g.link == l.withoutStats() {
			if status := g.probe.Load(); status != nil {
				return *status
			}
		}
	}
	return linkProbeStatus{}
}
func (a *publicLinkRuntime) dueProbe(cfg linkConfig, now int64) string {
	var id string
	var oldest int64
	for _, l := range cfg.Links {
		if !l.AutoCheck || l.expired() || l.spent(l.Downloads) || !a.active(l) {
			continue
		}
		stamp := a.lastProbe(l).when
		if stamp != 0 && now >= stamp && now-stamp < 3600 {
			continue
		}
		if id == "" || stamp < oldest {
			id, oldest = l.ID, stamp
		}
	}
	return id
}

// Called on the existing maintenance tick under shares.mu. At most one
// probe per tick. The HTTP request runs after the caller releases the lock.
func (s *Service) scheduleLinkProbe(cfg linkConfig) {
	a := &s.shares.public
	id := a.dueProbe(cfg, time.Now().Unix())
	if id == "" || !a.autoRunning.CompareAndSwap(false, true) {
		return
	}
	request := M{"action": "external-check", "revision": cfg.revision(), "id": id}
	go func() {
		defer a.autoRunning.Store(false)
		_, _ = s.checkPublicLink(request)
	}()
}
