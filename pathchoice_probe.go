package main

import (
	"context"
	"errors"
	"maps"
	"sync"
	"time"
)

// One probe pair per policy, independent of how many clients share it.
type choiceProbe struct {
	prefix, device, target, mode string
	monitor                      choiceMonitor
}
type choiceHealth struct {
	Primary, Backup                     bool
	Checked                             int64
	failures, recovered, backupFailures int
	PrimaryMS, BackupMS, streak         int
	stronger                            string
	last, holdUntil                     time.Time
}

func (c choiceClient) probe(dst string) choiceProbe {
	return choiceProbe{dst, c.Device, c.Target, c.Mode, c.Monitor}
}

// A probe proves reachability from the router. Verify each different forwarded
// lookup too, since an earlier policy can win over our preference.
func (s *Service) reconcileBackups(ctx context.Context, cfg *choiceState, v *choiceScan) error {
	old := maps.Clone(cfg.Owned)
	err := s.reconcileChoices(ctx, cfg, v)
	changed := 0
	clients := cfg.effective(v)
	for key, mode := range v.overrides {
		if mode == "" || mode == choiceBase(old[key]) || choiceBase(cfg.Owned[key]) != mode {
			continue
		}
		changed++
		prefix, _, _ := choiceParts(key)
		if err == nil && choiceForwardDevice(ctx, s.pathChoice.runner(), key, clients[key].Target) != v.paths[prefix].device(mode) {
			err = E("path_rule", 409)
		}
	}
	if err != nil && len(v.overrides) > 0 {
		rollback, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		for key := range v.overrides {
			v.overrides[key] = old[key]
		}
		return errors.Join(err, s.reconcileChoices(rollback, cfg, v))
	}
	if changed > 0 {
		s.event("path_choice_lan_switch", M{"clients": changed})
	}
	return err
}
func (p *pathChoiceRuntime) checkBackups(ctx context.Context, run choiceCommand, cfg *choiceState, v *choiceScan) {
	type result struct {
		key choiceProbe
		h   choiceHealth
	}
	jobs := map[choiceProbe][]string{}
	for key, c := range cfg.effective(v) {
		if !c.Failover || v.clientGrants()[key] != c.MAC {
			continue
		}
		dst, _, _ := choiceParts(key)
		paths := v.paths[dst]
		if c.Nested != v.pair(dst) || paths.zt != "" && paths.zt != c.Device {
			continue
		}
		k := c.probe(dst)
		jobs[k] = append(jobs[k], key)
	}
	results := make(chan result, len(jobs))
	var wg sync.WaitGroup
	// At most eight distinct probes are accepted, and only for opted-in rules.
	for k := range jobs {
		wg.Go(func() {
			h := p.health[k]
			paths := v.paths[k.prefix]
			primary := k.monitor.measure(ctx, run, k.target, paths.device(k.mode))
			backup := k.monitor.measure(ctx, run, k.target, paths.device(choiceAlternate(k.mode)))
			if ctx.Err() != nil {
				return
			}
			h.record(k, primary, backup, time.Now())
			results <- result{k, h}
		})
	}
	wg.Wait()
	close(results)
	v.overrides = map[string]string{}
	p.health = map[choiceProbe]choiceHealth{}
	for res := range results {
		k, h := res.key, res.h
		switched := false
		for _, key := range jobs[k] {
			current := choiceBase(cfg.Owned[key])
			next := h.pick(k, current, v.paths[k.prefix])
			v.overrides[key] = next
			if current != "" && current != next {
				switched = true
			}
		}
		if switched && k.monitor.Quality {
			h.holdUntil = h.last.Add(2 * time.Minute)
			h.streak = 0
		}
		p.health[k] = h
	}
}
