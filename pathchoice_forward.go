package main

import "strings"

func choiceZeroTier(owned map[string]string) map[string]string {
	out := map[string]string{}
	for key, mode := range owned {
		if choiceBase(mode) == "zt" && strings.Contains(key, "|") && choiceFamily(key) == "-4" {
			out[key] = mode
		}
	}
	return out
}

// LAN policy refreshes replace TSKL_FWD, including its scoped ZT handoffs.
// Derive the handoffs again from the current grants, never the old grants.
func (s *Service) choiceForwardRules(c M) []string {
	if gs(c, "mode") != "selected" || !fileExists(s.choiceFile()) {
		return nil
	}
	cfg, err := s.readChoices()
	if err != nil {
		return nil
	}
	return cfg.handoffs(c)
}
func (cfg *choiceState) handoffs(c M) []string {
	zt := choiceZeroTier(cfg.Owned)
	if len(zt) == 0 {
		return nil
	}
	// Reconstruct each active client's original TS grant for the firewall
	// refresh. An inactive preference for a different pair cannot authorize it.
	v := choiceScan{realm: cfg.Realm, lan: c, paths: map[string]choicePaths{}, nested: map[string]choiceRow{}}
	explicit, groups := cfg.clients(), cfg.groups()
	for key := range zt {
		dst, ip, _ := choiceParts(key)
		v.paths[dst] = choicePaths{}
		client, ok := explicit[key]
		pair := client.Nested
		if !ok {
			for _, row := range strList(c["devices"]) {
				if strings.HasPrefix(row, ip+" ") {
					name := gs(gm(c, "group_matches"), row)
					pair = groups[dst+"|"+name].Nested
					break
				}
			}
		}
		if pair != "" {
			ts, network, _ := strings.Cut(pair, "|")
			v.nested[dst] = choiceRow{TS: ts, ZT: network, Scope: dst}
		}
	}
	grants := v.clientGrants()
	clients := cfg.effective(&v)
	var rules []string
	for _, key := range netSorted(zt) {
		dst, ip, br := choiceParts(key)
		client, ok := clients[key]
		if !ok || v.pair(dst) != client.Nested || v.selectorMode(dst, "zt") != zt[key] || grants[key] != client.MAC || !choiceValidPref(client.choicePreference) {
			continue
		}
		source := lanSource{bridge: br, address: ip, mac: client.MAC}
		base := "-A TSKL_FWD -i " + br + " -o " + client.Device + " -s " + ip + " -d " + dst + " -m mark --mark 0"
		for _, extra := range lanTables[1].lanMatches(c, source) {
			line := base + " -m mac --mac-source " + client.MAC
			if extra != "" {
				line += " " + extra
			}
			// RETURN resumes the router's native firewall. Never grant a blanket
			// ACCEPT or install NAT for an independently managed ZeroTier network.
			rules = append(rules, line+" -j RETURN")
		}
		rules = append(rules, base+" -j DROP")
	}
	return rules
}

// Replace only the panel's own FORWARD dispatch chain using the existing
// renderer. The permissions chain and all other programs' chains stay intact.
func (s *Service) syncChoiceFilter(cfg *choiceState) error {
	c := s.lanCurrent()
	if gs(c, "mode") == "off" {
		return nil
	}
	apply := s.pathChoice.applyFilter
	n := networkRuntime{Service: s, exec: run, hookRoot: "/"}
	if apply == nil {
		if s.pathChoice.run != nil {
			return E("path_rule", 409)
		}
		apply = n.restoreLAN
	}
	lines := []string{"*filter", "-F TSKL_FWD"}
	lines = append(lines, cfg.handoffs(c)...)
	for _, line := range lanTables[1].body(c, s.tun) {
		if strings.HasPrefix(line, "-A TSKL_FWD ") {
			lines = append(lines, line)
		}
	}
	body := strings.Join(lines, "\n") + "\nCOMMIT\n"
	if apply(body, true) != nil || apply(body, false) != nil {
		return E("path_rule", 409)
	}
	return nil
}
