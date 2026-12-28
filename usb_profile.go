package main

import (
	"context"
	"sync"
	"time"
)

// A profile change cancels all USB pulls, including suspended downloads and
// outgoing peer streams. Never pin the network while waiting for a peer or a
// user's decision. Callers hold profileGate only to subscribe or to commit.
type usbProfileScope struct {
	mu     sync.Mutex
	active map[*usbSubscription]struct{}
}

type usbSubscription struct{ cancel context.CancelFunc }

func (s *Service) usbSubscribe(parent context.Context) (context.Context, func(), error) {
	return s.usbSubscribeFor(parent, dropTimeout)
}

func (s *Service) usbSubscribeFor(parent context.Context, timeout time.Duration) (context.Context, func(), error) {
	if !s.profileGate.TryRLock() {
		return nil, nil, E(profileBusy, 409)
	}
	defer s.profileGate.RUnlock()
	ctx, cancel := context.WithTimeout(parent, timeout)
	token := &usbSubscription{cancel}
	scope := &s.usbTransfers
	scope.mu.Lock()
	if scope.active == nil {
		scope.active = make(map[*usbSubscription]struct{})
	}
	scope.active[token] = struct{}{}
	scope.mu.Unlock()
	return ctx, func() {
		cancel()
		scope.mu.Lock()
		delete(scope.active, token)
		scope.mu.Unlock()
	}, nil
}

// Invoked with the profile writer lock in profileChange, before the CLI.
func (scope *usbProfileScope) abort() {
	scope.mu.Lock()
	defer scope.mu.Unlock()
	for t := range scope.active {
		t.cancel()
	}
	clear(scope.active)
}

// Also detect a profile changed outside the panel. Every stream checks its
// context per block. Refresh the actual realm on resume and before commit.
func (s *Service) usbRealm() string {
	snap, err := s.ts.snapshot(true)
	if err != nil {
		return ""
	}
	return monitorRealm(snap)
}

func watchUSBRealm(ctx context.Context, realm string, read func() string, stop context.CancelFunc, interval time.Duration) {
	timer := time.NewTicker(interval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if read() != realm {
				stop()
				return
			}
		}
	}
}

// The caller has completed all remote reads, checked the share scopes and
// verified the current realm. A profile writer either cancels first or waits
// only for the final local commit. The transfer never waits for a writer.
func (s *Service) usbCommitGuard(ctx context.Context) bool {
	if !s.profileGate.TryRLock() {
		return false
	}
	if ctx.Err() != nil {
		s.profileGate.RUnlock()
		return false
	}
	return true
}
