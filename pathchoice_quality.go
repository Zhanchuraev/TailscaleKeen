package main

import (
	"context"
	"regexp"
	"strconv"
	"time"
)

// Fields default to zero for legacy ICMP failure-only policies.
// TCP measures a handshake to one service without sending application data.
type choiceMonitor struct {
	Quality     bool   `json:"quality,omitempty"`
	TCP         uint16 `json:"tcp,omitempty"`
	GapMS       uint16 `json:"gap_ms,omitempty"`
	GainPercent uint8  `json:"gain_percent,omitempty"`
}

// Zero means the original thresholds. Overrides can make switching more
// conservative but never relax the previous 15 ms AND 20 percent floors.
func (m choiceMonitor) valid(failover bool) bool {
	if !m.Quality {
		return m.GapMS == 0 && m.GainPercent == 0
	}
	return failover && (m.GapMS == 0 || m.GapMS >= 15 && m.GapMS <= 1000) && (m.GainPercent == 0 || m.GainPercent >= 20 && m.GainPercent <= 90)
}

func (m choiceMonitor) faster(slow, fast int) bool {
	return slow-fast >= max(15, int(m.GapMS)) && fast*100 <= slow*(100-max(20, int(m.GainPercent)))
}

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
	for field, val := range raw {
		switch n := netNumber(val); {
		case field == "quality":
		case field == "tcp" && n >= 1 && n <= 65535:
			m.TCP = uint16(n)
		case field == "gap_ms" && n >= 15 && n <= 1000:
			m.GapMS = uint16(n)
		case field == "gain_percent" && n >= 20 && n <= 90:
			m.GainPercent = uint8(n)
		default:
			return choiceMonitor{}, false
		}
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
		if k.monitor.faster(primary, backup) {
			faster = choiceAlternate(k.mode)
		}
		if k.monitor.faster(backup, primary) {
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
		// Probe a second path only for confirmed failover rules. The
		// measurement never counts towards the automatic switching streak.
		other := choiceAlternate(choiceBase(selected))
		if alt := v.paths[dst].device(other); c.Failover && alt != "" && alt != dev && ctx.Err() == nil {
			delay := c.Monitor.measure(ctx, run, c.Target, alt)
			if ctx.Err() == nil {
				result["alternate"] = M{"mode": other, "device": alt, "ms": delay}
			}
		}
	}
	return result, nil
}
