package main

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"
)

// The IPv4 inventory identity carries MAC, schedule and port limits. Only
// a separately validated stable IPv6 grant supplies the IPv6 selector.
type choiceSource6 struct {
	lanSource
	inventory string
}

func choiceLAN6(c M) map[string]choiceSource6 {
	if len(gm(c, "ipv6_grants")) == 0 {
		return nil
	}
	check := maps.Clone(c)
	if parseLAN6(check, c["ipv6_grants"]) != nil {
		return nil
	}
	sources := map[string]choiceSource6{}
	for row, raw := range gm(check, "ipv6_grants") {
		f := strings.Fields(row)
		values := strList(raw)
		bridge := lanDevBridge(c, row)
		if len(f) != 2 || len(values) < 2 || !lanMAC.MatchString(f[1]) || !lanBridgeRE.MatchString(bridge) || !slices.Contains(lanBridges(c), bridge) {
			return nil
		}
		sources[values[0]] = choiceSource6{lanSource{bridge: bridge, address: values[0], mac: f[1], routes: values[1:]}, f[0]}
	}
	return sources
}

func choiceNeighbor6(ctx context.Context, run choiceCommand, key, mac string) bool {
	if choiceFamily(key) != "-6" {
		return true
	}
	_, ip, br := choiceParts(key)
	if br == "" || br == "lo" {
		return false
	}
	out, err := run(ctx, "ip", "-6", "neigh", "show", "dev", br)
	if err != nil {
		return false
	}
	return matchingChoiceNeighbor6(out, ip, mac)
}

func matchingChoiceNeighbor6(out, ip, mac string) bool {
	found := false
	for line := range strings.Lines(out) {
		f := strings.Fields(line)
		if len(f) == 0 || f[0] != ip {
			continue
		}
		if found || slices.Contains(f, "FAILED") || slices.Contains(f, "INCOMPLETE") || !strings.EqualFold(nativeWord(f, "lladdr"), mac) {
			return false
		}
		found = true
	}
	return found
}

// Future members can join after the original preview. Verify their current
// address, interface and MAC before adding or keeping an inherited selector.
// One neighbor dump per bridge is enough for all eligible IPv6 scopes.
func (v *choiceScan) checkGroupNeighbors6(ctx context.Context, run choiceCommand, cfg *choiceState) {
	v.deferred6 = nil
	if !v.ipv6 || v.realm == "" || v.realm != cfg.Realm || len(cfg.groups()) == 0 {
		return
	}
	explicit := cfg.clients()
	dumps := make(map[string]string)
	for key, client := range cfg.effective(v) {
		if choiceFamily(key) != "-6" || explicit[key].MAC != "" {
			continue
		}
		_, ip, br := choiceParts(key)
		if _, ok := dumps[br]; !ok {
			text, err := run(ctx, "ip", "-6", "neigh", "show", "dev", br)
			if err != nil {
				text = ""
			}
			dumps[br] = text
		}
		if !matchingChoiceNeighbor6(dumps[br], ip, client.MAC) {
			if v.deferred6 == nil {
				v.deferred6 = map[string]bool{}
			}
			v.deferred6[key] = true
		}
	}
}

func choiceZT6(owned map[string]string) map[string]string {
	out := map[string]string{}
	for key, mode := range owned {
		if choiceBase(mode) == "zt" && choiceFamily(key) == "-6" && strings.Contains(key, "|") {
			out[key] = mode
		}
	}
	return out
}
func (cfg *choiceState) noteFilter6(old map[string]string) {
	if !maps.Equal(choiceZT6(old), choiceZT6(cfg.Owned)) {
		cfg.Filter6Pending = true
	}
}

func (cfg *choiceState) handoffs6(c M) []string {
	zt := choiceZT6(cfg.Owned)
	if len(zt) == 0 || gs(c, "mode") != "selected" || lanDynamic(c) && gs(c, "peer_realm") != cfg.Realm {
		return nil
	}
	sources := choiceLAN6(c)
	clients, groups := cfg.clients(), cfg.groups()
	var rules []string
	for _, key := range netSorted(zt) {
		dst, ip, br := choiceParts(key)
		src, ok := sources[ip]
		client, explicit := clients[key]
		if !explicit && ok {
			name := gs(gm(c, "group_matches"), src.inventory+" "+src.mac)
			group, inherited := groups[dst+"|"+name]
			if !inherited || name == "" || group.Mode != "zt" && !group.Failover {
				continue
			}
			client = choiceClient{group.choicePreference, src.mac, group.Target, group.Failover, group.Nested, group.Monitor}
		}
		if !ok || src.bridge != br || src.mac != client.MAC || !choiceValidPref(client.choicePreference) {
			continue
		}
		ts := dst
		if client.Nested != "" {
			if !validNestedPair(dst, client.Nested) {
				continue
			}
			var z string
			ts, z, _ = strings.Cut(client.Nested, "|")
			v := choiceScan{nested: map[string]choiceRow{dst: {TS: ts, ZT: z}}}
			if v.selectorMode(dst, "zt") != zt[key] {
				continue
			}
		} else if zt[key] != "zt" {
			continue
		}
		if !slices.Contains(src.routes, ts) && !slices.Contains(src.routes, dst) {
			continue
		}
		base := "-A TSKL6_FWD -i " + br + " -o " + client.Device + " -s " + ip + " -d " + dst + " -m mark --mark 0"
		for _, extra := range lanTables[1].lanMatches(c, lanSource{address: src.inventory, mac: src.mac, bridge: br}) {
			line := base + " -m mac --mac-source " + src.mac
			if extra != "" {
				line += " " + strings.Replace(extra, "-p icmp", "-p ipv6-icmp", 1)
			}
			rules = append(rules, line+" -j RETURN")
		}
		rules = append(rules, base+" -j DROP")
	}
	return rules
}

func (s *Service) choiceForward6(c M) []string {
	if s == nil || !fileExists(s.choiceFile()) {
		return nil
	}
	cfg, err := s.readChoices()
	if err != nil {
		return nil
	}
	return cfg.handoffs6(c)
}

// Restore only our IPv6 forwarding chain. Do not touch IPv4, NAT, grants,
// priority 67 or rules in other chains during a preference trial.
func (s *Service) syncChoiceFilter6(cfg *choiceState) error {
	c := s.lanCurrent()
	if len(gm(c, "ipv6_grants")) == 0 {
		return nil
	}
	plan, err := renderLAN6(c, s.tun)
	if err != nil || len(plan.filter) == 0 {
		return E("path_rule", 409)
	}
	apply := s.pathChoice.applyFilter6
	if apply == nil {
		if s.pathChoice.run != nil {
			return E("path_rule", 409)
		}
		n := networkRuntime{Service: s, exec: run, hookRoot: "/"}
		listing, e := n.output(true, "ip6tables", "-t", "filter", "-S")
		if e != nil {
			return E("path_rule", 409)
		}
		jumps, created := 0, false
		for line := range strings.SplitSeq(listing, "\n") {
			f := netWords(line)
			if slices.Equal(f, []string{"-N", "TSKL6_FWD"}) {
				created = true
			}
			if slices.Equal(f, []string{"-A", "FORWARD", "-j", "TSKL6_FWD"}) {
				jumps++
			} else if netChainTarget(f) == "TSKL6_FWD" {
				return E("path_busy", 409)
			}
		}
		if !created || jumps != 1 {
			return E("path_rule", 409)
		}
		apply = func(body string, check bool) error {
			args := []string{"ip6tables-restore", "--noflush"}
			if check {
				args = append(args, "--test")
			}
			_, e := n.exec(args, 5*time.Second, true, body)
			return e
		}
	}
	lines := []string{"*filter", "-F TSKL6_FWD"}
	lines = append(lines, cfg.handoffs6(c)...)
	lines = append(lines, plan.filter...)
	body := strings.Join(lines, "\n") + "\nCOMMIT\n"
	if apply(body, true) != nil || apply(body, false) != nil {
		return E("path_rule", 409)
	}
	return nil
}
