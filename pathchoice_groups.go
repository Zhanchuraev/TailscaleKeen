package main

import (
	"maps"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Rules bind to a unique, case-sensitive group name in the current realm.
// An inherited preference NEVER adds an access grant or a subnet.
type choiceGroup struct {
	choicePreference
	Target   string        `json:"target"`
	Failover bool          `json:"failover"`
	Nested   string        `json:"nested,omitempty"`
	Monitor  choiceMonitor `json:"monitor,omitzero"`
}

func validChoiceGroup(name string) bool {
	return name != "" && strings.TrimSpace(name) == name && utf8.ValidString(name) && utf8.RuneCountInString(name) <= 48 && strings.IndexFunc(name, unicode.IsControl) < 0
}
func (cfg *choiceState) groups() map[string]choiceGroup {
	t := cfg.Trial
	if t == nil || t.Group == "" {
		return cfg.Groups
	}
	next := make(map[string]choiceGroup)
	maps.Copy(next, cfg.Groups)
	k := t.Prefix + "|" + t.Group
	if t.Next.Mode == "auto" {
		delete(next, k)
	} else {
		next[k] = choiceGroup{t.Next, t.Target, t.Failover, t.Nested, t.Monitor}
	}
	return next
}
func (cfg *choiceState) validGroups() bool {
	if t := cfg.Trial; t != nil && t.Group != "" && (len(t.Clients) == 0 || !validChoiceGroup(t.Group)) {
		return false
	}
	for _, groups := range []map[string]choiceGroup{cfg.Groups, cfg.groups()} {
		if len(groups) > 16 || len(groups)+len(cfg.Saved)+len(cfg.LAN) > choiceMaxRules {
			return false
		}
		for k, g := range groups {
			dst, name, _ := strings.Cut(k, "|")
			if !g.Monitor.valid(g.Failover) || !validChoiceGroup(name) || g.Nested != "" && !validNestedPair(dst, g.Nested) || !choicePrefix(dst) || !choiceTarget(dst, g.Target) || !choiceValidPref(g.choicePreference) {
				return false
			}
		}
	}
	return true
}
func (v *choiceScan) groupOf(key string) string {
	_, ip, br := choiceParts(key)
	mac := v.clientGrants()[key]
	if mac == "" {
		return ""
	}
	if choiceFamily(key) == "-6" {
		src, ok := v.sources6[ip]
		if !ok || src.bridge != br || src.mac != mac {
			return ""
		}
		// Group membership belongs to the inventory row. An IPv4 group
		// alone never creates an IPv6 source or a destination grant.
		ip = src.inventory
	}
	return gs(gm(v.lan, "group_matches"), ip+" "+mac)
}
func (cfg *choiceState) members(v *choiceScan, dst, name string) map[string]string {
	out := map[string]string{}
	for key, mac := range v.clientGrants() {
		network, _, _ := choiceParts(key)
		if _, explicit := cfg.LAN[key]; !explicit && network == dst && mac != "" && v.groupOf(key) == name {
			out[key] = mac
		}
	}
	return out
}
func (cfg *choiceState) effective(v *choiceScan) map[string]choiceClient {
	clients := cfg.clients()
	groups := cfg.groups()
	if len(groups) == 0 || v.realm == "" || v.realm != cfg.Realm {
		return clients
	}
	all := make(map[string]choiceClient)
	maps.Copy(all, clients)
	grants := v.clientGrants()
	// Prefer continuing existing selectors over adding new ones at the kernel cap.
	keys := netSorted(grants)
	for _, owned := range []bool{true, false} {
		for _, key := range keys {
			if len(all)+len(cfg.Saved) >= choiceMaxRules {
				return all
			}
			if (cfg.Owned[key] != "") != owned || grants[key] == "" {
				continue
			}
			if _, explicit := clients[key]; explicit {
				continue
			}
			dst, _, _ := choiceParts(key)
			group := v.groupOf(key)
			if g, ok := groups[dst+"|"+group]; ok && group != "" {
				all[key] = choiceClient{g.choicePreference, grants[key], g.Target, g.Failover, g.Nested, g.Monitor}
			}
		}
	}
	return all
}
func (cfg *choiceState) stableTrial(v *choiceScan) bool {
	t := cfg.Trial
	return t == nil || t.Group == "" || v != nil && maps.Equal(cfg.members(v, t.Prefix, t.Group), t.Clients)
}
func (cfg *choiceState) groupInfo(v *choiceScan) []M {
	var rows []M
	for _, key := range netSorted(cfg.Groups) {
		g := cfg.Groups[key]
		dst, name, _ := strings.Cut(key, "|")
		members := cfg.members(v, dst, name)
		inactive := len(members) == 0 || g.Nested != v.pair(dst) || g.Device != v.routerDevice(dst) || v.realm != cfg.Realm
		held := false
		if inactive {
			for k := range cfg.Owned {
				network, _, br := choiceParts(k)
				if network == dst && br != "lo" && cfg.LAN[k].MAC == "" && (members[k] != "" || v.groupOf(k) == "") {
					held = true
					break
				}
			}
		}
		rows = append(rows, M{"key": key, "group": name, "prefix": dst, "mode": g.Mode, "target": g.Target, "failover": g.Failover, "monitor": g.Monitor, "members": len(members), "inactive": inactive && !held, "held": held})
	}
	return rows
}
