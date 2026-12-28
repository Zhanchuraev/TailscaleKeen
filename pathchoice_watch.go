package main

import (
	"context"
	"maps"
	"os"
	"time"
)

// A test change is a lease. An interrupted or restarted process cannot confirm
// a previous lease. The monotonic deadline is independent of the router clock.
func (s *Service) pollPathChoices(stopping bool) error {
	p := &s.pathChoice
	p.mu.Lock()
	defer p.mu.Unlock()
	if stopping {
		p.stopping = true
	}
	if !stopping && p.trial == "" && time.Now().Before(p.nextCheck) {
		return nil
	}
	p.nextCheck = time.Now().Add(30 * time.Second)
	if _, err := os.Stat(s.choiceFile()); os.IsNotExist(err) {
		return nil
	}
	cfg, err := s.readChoices()
	if err != nil {
		return err
	}
	if cfg.count() == 0 && len(cfg.Owned) == 0 && cfg.Trial == nil && !cfg.FilterPending && !cfg.Filter6Pending {
		return nil
	}
	return withOpLockWait(s.state, time.Second, func() error {
		return s.syncPathChoices(cfg, stopping)
	})
}
func (s *Service) syncPathChoices(cfg *choiceState, stopping bool) error {
	p := &s.pathChoice
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	run := p.runner()
	if stopping {
		cfg.Trial = nil
		if e := s.reconcileChoices(ctx, cfg, nil); e != nil {
			return e
		}
		if p.trial != "" {
			return s.saveChoices(cfg)
		}
		return nil
	}
	snap, _ := s.choiceSnapshot()
	v, _ := choiceRoutes(ctx, run, s.tun, snap)
	if v != nil {
		v.lan = s.lanCurrent()
	}
	if t := cfg.Trial; t != nil {
		live, e := choiceRead(ctx, run, v, cfg)
		if e != nil || t.ID != p.trial || time.Since(p.started) >= choiceTimeout || v == nil || cfg.Realm != v.realm ||
			!cfg.stableTrial(v) || live.occupied(cfg.Owned) || !maps.Equal(live.entries, cfg.desired(v)) || !choiceVerify(ctx, run, v, t) {
			return s.choiceRestore(cfg, v)
		}
		return nil
	}
	// Only explicit client failover preferences keep probing after confirmation.
	if v == nil {
		p.nextCheck = time.Now().Add(10 * time.Second)
	} else if cfg.Realm == v.realm && v.realm != "" && !v.truncated && len(cfg.LAN)+len(cfg.Groups) > 0 {
		if _, err := choiceRead(ctx, run, v, cfg); err != nil {
			return err
		}
		p.checkBackups(ctx, run, cfg, v)
		return s.reconcileBackups(ctx, cfg, v)
	}
	return s.reconcileChoices(ctx, cfg, v)
}

func (s *Service) watchPathChoices(ctx context.Context) {
	ticker := time.NewTicker(4 * time.Second)
	defer ticker.Stop()
	failed := false
	for {
		if err := s.pollPathChoices(false); err != nil {
			if !failed {
				s.event("path_choice_sync_failed", nil)
			}
			failed = true
		} else if s.pathChoice.mu.TryLock() {
			// Do not repeatedly log the same failure between scheduled checks.
			if time.Until(s.pathChoice.nextCheck) > 28*time.Second {
				failed = false
			}
			s.pathChoice.mu.Unlock()
		}
		select {
		case <-ctx.Done():
			if s.pollPathChoices(true) != nil {
				s.event("path_choice_cleanup_failed", nil)
			}
			return
		case <-ticker.C:
		}
	}
}
