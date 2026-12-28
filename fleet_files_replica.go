package main

import (
	"context"
	"sync"
	"time"
)

// A replica may take much longer than a fleet HTTP call. Keep the transfer
// on the USB router and let the initiating node collect the one-time result.
// There is only one upload slot on this router. No passwords on disk.
type fleetReplicaRun struct {
	mu     sync.Mutex
	owner  [2]string
	job    string
	cancel context.CancelFunc
	result M
	until  time.Time
}

func (r *fleetReplicaRun) clearLocked() {
	r.job = ""
	r.owner = [2]string{}
	r.result = nil
	r.cancel = nil
	r.until = time.Time{}
}

func (r *fleetReplicaRun) reserve(owner [2]string, cancel context.CancelFunc) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.job != "" && (r.cancel != nil || r.until.After(time.Now())) {
		return ""
	}
	r.clearLocked()
	r.owner, r.job, r.cancel = owner, randHex(16), cancel
	return r.job
}
func (r *fleetReplicaRun) finish(id string, result M) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id == "" || id != r.job {
		return
	}
	r.result = result
	r.cancel = nil
	const retention = 2 * time.Minute
	r.until = time.Now().Add(retention)
	time.AfterFunc(retention, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.job == id {
			r.clearLocked()
		}
	})
}
func (r *fleetReplicaRun) collect(owner [2]string, id string, stop bool) (M, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.owner != owner || id == "" || id != r.job {
		return nil, E(fleetStale, 409)
	}
	if r.cancel != nil {
		if stop {
			r.cancel()
		}
		return M{"status": "sending"}, nil
	}
	if stop {
		return nil, E(fleetStale, 409)
	}
	defer r.clearLocked()
	if r.result == nil || !r.until.After(time.Now()) {
		return nil, E(fleetStale, 409)
	}
	return r.result, nil
}
func (s *Service) fleetReplicaAllowed(owner [2]string) bool {
	snap, e := s.ts.snapshot(true)
	if e != nil || lanPeerRealm(snap) != owner[0] || !s.catalogOnline(snap) || !lanServiceReady(snap) || s.updateActive() {
		return false
	}
	if idOf(gm(snap, "self")) == owner[1] {
		return true
	}
	acl, e := s.fleetAccess(snap)
	return e == nil && acl.extras(owner[1]).allows("replicas", acl.role(owner[1])) && catalogPeer(snap, owner[1]).IsValid()
}
func (s *Service) fleetReplicaAction(ctx context.Context, owner [2]string, p M) (M, error) {
	state := &s.fleet.replica
	op := gs(p, "action")
	switch op {
	case "status", "stop":
		stop := op == "stop"
		if !planIDRE.MatchString(gs(p, "job")) || stop && (len(p) != 3 || p["confirm"] != true) || !stop && len(p) != 2 {
			return nil, E(fleetStale, 409)
		}
		return state.collect(owner, gs(p, "job"), stop)
	case "view", "delete":
		return s.usbReplica(ctx, p)
	case "create":
		if len(p) != 7 || p["confirm"] != true || !linkIDPattern.MatchString(gs(p, "id")) || !serviceScopeRE.MatchString(gs(p, "revision")) || len(gs(p, "password")) < 32 || len(gs(p, "password")) > 128 {
			return nil, E(fleetStale, 409)
		}
		if _, ok := nativeInteger(p["days"], 1, 30); !ok {
			return nil, E(fleetStale, 409)
		}
		if _, e := adminOrigin("headscale", gs(p, "base")); e != nil {
			return nil, E(fleetStale, 409)
		}
	default:
		return nil, E(fleetDenied, 403)
	}
	transfer, cancel := context.WithTimeout(context.Background(), dropTimeout)
	id := state.reserve(owner, cancel)
	if id == "" {
		cancel()
		return nil, E(fleetBusy, 429)
	}
	go func() {
		defer cancel()
		var result M
		defer func() { state.finish(id, result) }()
		if !s.fleetReplicaAllowed(owner) {
			return
		}
		go func() {
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-transfer.Done():
					return
				case <-ticker.C:
					if !s.fleetReplicaAllowed(owner) {
						cancel()
						return
					}
				}
			}
		}()
		data, e := s.usbReplica(transfer, p)
		if e == nil && transfer.Err() == nil && s.fleetReplicaAllowed(owner) {
			result = data
		}
	}()
	return M{"job": id}, nil
}
