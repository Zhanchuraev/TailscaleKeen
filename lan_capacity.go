package main

import (
	"maps"
	"strings"
	"time"
)

const (
	lanSelectionRequired = "Нужно выбрать хотя бы одну подсеть. Допустимо до 16 устройств"
	lanCapacityMessage   = "Слишком большой набор правил LAN. Уменьшите число сетей, источников или устройств"
	lanRuleBytes         = 1 << 20
	lanFirewallBytes     = 4 << 20
)

// Budget the complete expanded policy, not the number of input prefixes.
// Cost is monotonic under withdrawal: reserve individual permits even when
// the renderer can currently collapse them into one all-destinations rule.
// This also leaves room for rebuilding a subset after a peer disappears.
func lanCheckCapacity(c M) error {
	if gb(gm(c, "peer_routes"), "!overflow") {
		return E(lanCapacityMessage, 409)
	}
	bridges := len(lanBridges(c))
	managed := lanManagedSubnets(c)
	// Per-destination jumps, scoped drop, fixed chains and return permits.
	fw := 8192 + len(managed)*(2*bridges+1)*80
	rules := 0
	for _, source := range lanSources(c) {
		// Both lookup and unreachable guard, including batch syntax.
		base := len("rule add pref 67 from  to  iif "+lanSubnetLookup+"\n") +
			len("rule add pref 69 from  to  iif  unreachable\n") +
			2*(len(source.address)+len(source.bridge))
		for _, dst := range source.routes {
			rules += base + 2*len(dst)
		}
		// NAT, mangle permit and all alternatives for the filter guard.
		perRoute := 96 + 128
		for _, match := range lanTables[1].lanMatches(c, source) {
			perRoute += 144 + len(match)
		}
		row := source.address + " " + source.mac
		if source.mac != "" && (lanDeviceMode(c, row) == "all" || len(strList(gm(c, "public_sources")[row])) > 0) {
			perRoute += 2 * 112
		}
		fw += perRoute * len(source.routes)
	}
	if rules > lanRuleBytes || fw > lanFirewallBytes {
		return E(lanCapacityMessage, 409)
	}
	return nil
}

// On automatic overflow, do not grant a partial new policy or keep routes
// withdrawn by an owner. Retain only previously granted, still verified
// destinations for each subscription. If the feed itself exceeded its
// storage budget none of its grants can be verified. Manual rules survive.
func lanRefreshedPolicy(old, routes M) (M, error) {
	c := maps.Clone(old)
	delete(c, "capacity_warning")
	c["peer_routes"] = routes
	err := lanCheckCapacity(c)
	if err == nil {
		return c, nil
	}
	c["capacity_warning"] = true
	keep := M{}
	for id, previous := range gm(old, "peer_routes") {
		current := routeSet(strList(routes[id]))
		verified := []string{}
		for _, dst := range strList(previous) {
			if current[dst] {
				verified = append(verified, dst)
			}
		}
		keep[id] = verified
	}
	c["peer_routes"] = keep
	if lanCheckCapacity(c) != nil {
		c["peer_routes"] = M{}
		if e := lanCheckCapacity(c); e != nil {
			return nil, e
		}
	}
	return c, err
}

// Send only internally generated, validated selectors on stdin. Do not
// retry a failed batch: it may have applied a prefix of the operations.
// The LAN journal recovers from the rules actually present in the kernel.
type ipRuleBatch struct {
	lines []string
}

func (b *ipRuleBatch) queue(action, priority, rule string) {
	b.lines = append(b.lines, "rule "+action+" pref "+priority+" "+rule)
}

func (b *ipRuleBatch) apply(exec func([]string, time.Duration, bool, string) (*RunResult, error), family string) error {
	if len(b.lines) < 32 {
		for _, line := range b.lines {
			if _, err := exec(append([]string{"ip", family}, strings.Fields(line)...), 15*time.Second, true, ""); err != nil {
				return err
			}
		}
		return nil
	}
	for _, line := range b.lines {
		if strings.ContainsAny(line, "\r\n\x00#\\") {
			return E("Повреждён список собственных правил")
		}
	}
	_, err := exec([]string{"ip", family, "-batch", "-"}, 45*time.Second, true, strings.Join(b.lines, "\n")+"\n")
	return err
}
