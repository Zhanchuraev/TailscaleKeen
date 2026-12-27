package main

import (
	"context"
	"sync"
)

// Only concurrent, read-only summaries with the same profile and grants
// share work. No LAN inventory, HTTP credentials or cached results.
type fleetReadGroup struct {
	mu     sync.Mutex
	active *sharedRead
}
type sharedRead struct {
	key     string
	done    chan struct{}
	data    M
	err     error
	waiting int
}

func (g *fleetReadGroup) read(ctx context.Context, key string, fn func() (M, error)) (M, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	g.mu.Lock()
	if r := g.active; r != nil {
		if r.key != key || r.waiting >= 16 {
			g.mu.Unlock()
			return nil, E(fleetBusy, 409)
		}
		r.waiting++
		g.mu.Unlock()
		defer func() { g.mu.Lock(); r.waiting--; g.mu.Unlock() }()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-r.done:
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return r.data, r.err
		}
	}
	r := &sharedRead{key: key, done: make(chan struct{}), err: E(fleetBusy, 409)}
	g.active = r
	g.mu.Unlock()
	defer func() { g.mu.Lock(); g.active = nil; close(r.done); g.mu.Unlock() }()
	r.data, r.err = fn()
	return r.data, r.err
}
