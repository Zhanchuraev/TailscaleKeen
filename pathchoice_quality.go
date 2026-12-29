package main

import (
	"context"
	"regexp"
	"strconv"
	"time"
)

// Both fields default to zero for legacy ICMP failure-only policies.
// TCP measures a handshake to one service without sending application data.
type choiceMonitor struct {
	Quality bool   `json:"quality,omitempty"`
	TCP     uint16 `json:"tcp,omitempty"`
}

func (m choiceMonitor) valid(failover bool) bool { return !m.Quality || failover }

func choiceMonitorRequest(data M, failover bool) (choiceMonitor, bool) {
	if _, set := data["monitor"]; !set {
		return choiceMonitor{}, true
	}
	raw := gm(data, "monitor")
	q, ok := raw["quality"].(bool)
	if !ok {
		return choiceMonitor{}, false
	}
	m := choiceMonitor{Quality: q}
	if val, hasPort := raw["tcp"]; hasPort {
		port := netNumber(val)
		if len(raw) != 2 || port < 1 || port > 65535 {
			return choiceMonitor{}, false
		}
		m.TCP = uint16(port)
	} else if len(raw) != 1 {
		return choiceMonitor{}, false
	}
	return m, m.valid(failover)
}

var choiceTimePattern = regexp.MustCompile(`time[=<] *([0-9]{1,5}(?:[.][0-9]+)?) *ms`)

func choiceLatency(text string, elapsed time.Duration) int {
	if v := choiceTimePattern.FindStringSubmatch(text); len(v) > 1 {
		if ms, e := strconv.ParseFloat(v[1], 64); e == nil {
			return max(1, int(ms+0.5))
		}
	}
	return max(1, int(elapsed.Milliseconds()))
}

func (h *choiceHealth) record(k choiceProbe, primary, backup int, now time.Time) {
	// Don't combine evidence separated by suspended checks or a long pause.
	if now.Sub(h.last) > 90*time.Second {
		*h = choiceHealth{holdUntil: h.holdUntil}
	}
	h.Checked = now.Unix()
	h.last = now
	h.PrimaryMS, h.BackupMS = primary, backup
	h.Primary, h.Backup = primary > 0, backup > 0
	if h.Primary {
		h.failures = 0
		h.recovered++
	} else {
		h.recovered = 0
		h.failures++
	}
	if h.Backup {
		h.backupFailures = 0
	} else {
		h.backupFailures++
	}
	faster := ""
	if k.monitor.Quality && h.Primary && h.Backup {
		// Require both an absolute margin of 15 ms and a 20% improvement.
		if primary-backup >= 15 && backup*5 <= primary*4 {
			faster = choiceAlternate(k.mode)
		}
		if backup-primary >= 15 && primary*5 <= backup*4 {
			faster = k.mode
		}
	}
	if h.stronger != faster || faster == "" {
		h.streak = 0
	}
	h.stronger = faster
	if faster != "" {
		h.streak = min(3, h.streak+1)
	}
}

func (h choiceHealth) pick(k choiceProbe, current string, paths choicePaths) string {
	primary, backup := k.mode, choiceAlternate(k.mode)
	if k.monitor.Quality && current != "" && paths.device(current) != "" {
		if h.Primary && h.Backup && h.streak >= 3 && !h.last.Before(h.holdUntil) {
			return h.stronger
		}
		// A real outage overrides the hold-down. Avoid bouncing on a single miss.
		if current == primary && h.failures >= 2 && h.Backup {
			return backup
		}
		if current == backup && h.backupFailures >= 2 && h.Primary {
			return primary
		}
		return current
	}
	// Preserve existing failure-only behavior. A missing interface requires
	// positive evidence on the other side, even when starting from scratch.
	if h.Primary && (current != backup || h.recovered >= 2 || !h.Backup) {
		return primary
	}
	if h.Backup && (current != primary || h.failures >= 2 || paths.device(primary) == "") {
		return backup
	}
	return current
}

// A manual check never advances the automatic selector. The endpoint and
// interface come exclusively from the confirmed rule and the current scan.
func (v *choiceScan) checkClient(ctx context.Context, run choiceCommand, cfg *choiceState, live choiceLive, key string) (M, error) {
	c, ok := cfg.effective(v)[key]
	dst, ip, bridge := choiceParts(key)
	selected := cfg.Owned[key]
	if !ok || cfg.Trial != nil || cfg.Realm != v.realm || v.realm == "" || v.truncated || selected == "" || selected != live.entries[key] ||
		c.MAC == "" || v.clientGrants()[key] != c.MAC || c.Nested != v.pair(dst) || !choiceTarget(dst, c.Target) || v.clientMode(key, c, cfg) != selected || !choiceNeighbor6(ctx, run, key, c.MAC) {
		return nil, E("path_changed", 409)
	}
	dev := choiceForwardDevice(ctx, run, key, c.Target)
	expected := v.paths[dst].device(choiceBase(selected))
	if dev == "" || expected == "" {
		return nil, E("path_rule", 409)
	}
	result := M{"key": key, "ip": ip, "bridge": bridge, "device": dev, "expected": expected, "target": c.Target, "monitor": c.Monitor, "checked": time.Now().Unix()}
	if dev == expected {
		result["ms"] = c.Monitor.measure(ctx, run, c.Target, dev)
	}
	return result, nil
}
