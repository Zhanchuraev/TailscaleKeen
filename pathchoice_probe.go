package main

import (
	"context"
	"errors"
	"maps"
	"sync"
	"time"
)

// One probe pair per policy, independent of how many clients share it.
type choiceProbe struct{ prefix, device, target, mode string }
type choiceHealth struct {
	Primary, Backup     bool
	Checked             int64
	failures, recovered int
}

func (c choiceClient) probe(dst string) choiceProbe {
	return choiceProbe{dst, c.Device, c.Target, c.Mode}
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
			h.Primary = choicePingVia(ctx, run, k.target, paths.device(k.mode))
			h.Backup = choicePingVia(ctx, run, k.target, paths.device(choiceAlternate(k.mode)))
			if ctx.Err() != nil {
				return
			}
			h.Checked = time.Now().Unix()
			if h.Primary {
				h.failures = 0
				h.recovered++
			} else {
				h.recovered = 0
				h.failures++
			}
			results <- result{k, h}
		})
	}
	wg.Wait()
	close(results)
	v.overrides = map[string]string{}
	p.health = map[choiceProbe]choiceHealth{}
	for res := range results {
		k, h := res.key, res.h
		p.health[k] = h
		for _, key := range jobs[k] {
			primary, backup := k.mode, choiceAlternate(k.mode)
			current := choiceBase(cfg.Owned[key])
			switch {
			case h.Primary && (current != backup || h.recovered >= 2 || !h.Backup):
				v.overrides[key] = primary
			case h.Backup && (current != primary || h.failures >= 2 || v.paths[k.prefix].device(primary) == ""):
				v.overrides[key] = backup
			default:
				// Do not switch to a path without a positive probe. Keep the existing
				// selector if still safe to prevent flapping on a single lost reply.
				v.overrides[key] = current
			}
		}
	}
}
