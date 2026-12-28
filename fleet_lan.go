package main

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Only the external routing policy is portable. Local selectors, addresses,
// runtime routes, limits and grants are never imported from the source.
func fleetPortablePolicy(g M) M {
	return M{"name": g["name"], "sources": g["sources"], "lists": g["lists"], "dns": gb(g, "dns")}
}

func fleetPolicyValid(rule M) bool {
	name := gs(rule, "name")
	ids, ok := lanGroupStrings(rule["sources"])
	if len(rule) != 4 || name == "" || name != fleetLabel(name) || utf8.RuneCountInString(name) > 48 || !ok || len(ids) > 64 || !slices.Equal(ids, netUnique(ids)) || !fleetNetBooleans(rule, "dns") {
		return false
	}
	for _, id := range ids {
		if !lanPeerID.MatchString(id) || secretRE.MatchString(id) || catalogPrivateRE.MatchString(id) {
			return false
		}
	}
	lists := gm(rule, "lists")
	if lists == nil || gb(rule, "dns") && len(lists) == 0 {
		return false
	}
	if len(lists) != 0 {
		test := M{"public_sources": M{name: ids}}
		if lanListSelectors(test, M{name: lists}) != nil || !netEqual(gm(test, "public_lists")[name], lists) {
			return false
		}
	}
	return true
}

func fleetLANAccess(lan M) M {
	dns, members := M{}, M{}
	policies := []M{}
	for _, device := range fleetNetDevices(lan) {
		id := gs(device, "id")
		if !gb(device, "grouped") && gs(device, "mode") != "deny" && len(gm(gm(lan, "public_lists"), id)) > 0 {
			dns[id] = slices.Contains(strList(lan["public_dns"]), id)
		}
	}
	size := 0
	for _, group := range nativeMaps(lan["public_groups"]) {
		rule := fleetPortablePolicy(group)
		n := len(jsonBytes(rule))
		if !fleetPolicyValid(rule) || n > 48<<10 || size+n > 80<<10 {
			continue
		}
		size += n
		policies = append(policies, rule)
		name := gs(rule, "name")
		active := []string{}
		for _, id := range strList(lan["devices"]) {
			if gs(gm(lan, "group_matches"), id) == name {
				active = append(active, id)
			}
		}
		// Updating a broad or partly dormant group could grant access to
		// unseen clients. Such groups are only available as a source.
		if gs(group, "scope") == "selected" && len(active) > 0 && len(active) == len(strList(group["members"])) {
			members[name] = active
		}
	}
	return M{"dns": dns, "policies": policies, "members": members}
}

func fleetLANAccessValid(access M, devices []M) bool {
	if len(access) != 3 || gm(access, "dns") == nil || gm(access, "members") == nil {
		return false
	}
	known := map[string]M{}
	for _, device := range devices {
		known[gs(device, "id")] = device
	}
	for id, v := range gm(access, "dns") {
		d := known[id]
		if _, ok := v.(bool); !ok || d == nil || gb(d, "grouped") || !gb(d, "filtered") || gs(d, "mode") == "deny" {
			return false
		}
	}
	rules := nativeMaps(access["policies"])
	if len(rules) > 16 {
		return false
	}
	switch v := access["policies"].(type) {
	case []M:
		if v == nil {
			return false
		}
	case []any:
		if v == nil || len(v) != len(rules) {
			return false
		}
	default:
		return false
	}
	names, seen := map[string]bool{}, map[string]bool{}
	for _, rule := range rules {
		name := strings.ToLower(gs(rule, "name"))
		if !fleetPolicyValid(rule) || names[name] {
			return false
		}
		names[name] = true
	}
	for name, raw := range gm(access, "members") {
		ids, ok := lanGroupStrings(raw)
		if !ok || len(ids) == 0 || !slices.ContainsFunc(rules, func(g M) bool { return gs(g, "name") == name }) {
			return false
		}
		for _, id := range ids {
			if seen[id] || !gb(known[id], "grouped") || gs(known[id], "mode") == "deny" {
				return false
			}
			seen[id] = true
		}
	}
	return true
}

func fleetClientIDs(raw any) ([]string, bool) {
	ids, ok := lanGroupStrings(raw)
	return ids, ok && len(ids) > 0 && len(ids) <= 16 && len(netUnique(ids)) == len(ids)
}

// Only an existing selected group can be narrowed here. A missing filter
// means all lists, so never synthesize or omit a retained source's filter.
func fleetGroupSelection(lan, values M) (M, error) {
	name := gs(values, "name")
	keep, ok := lanGroupStrings(values["sources"])
	bad := E(fleetNetInvalid)
	if len(values) != 3 || !ok || !fleetNetBooleans(values, "dns") || !slices.Equal(keep, netUnique(keep)) {
		return nil, bad
	}
	access := fleetLANAccess(lan)
	ids, ok := fleetClientIDs(gm(access, "members")[name])
	if !ok {
		return nil, bad
	}
	for _, g := range nativeMaps(access["policies"]) {
		if gs(g, "name") != name {
			continue
		}
		lists := M{}
		for _, id := range keep {
			if !slices.Contains(strList(g["sources"]), id) {
				return nil, bad
			}
			if keys, exists := gm(g, "lists")[id]; exists {
				lists[id] = keys
			}
		}
		next := M{"name": name, "sources": keep, "lists": lists, "dns": values["dns"]}
		if !fleetPolicyValid(next) {
			return nil, bad
		}
		return M{"policy": next, "ids": ids}, nil
	}
	return nil, bad
}

// All rows pass the same checks as individual edits. Nothing is written
// until the entire combined policy passes the native LAN planner.
func fleetBatchPatch(lan, values M) (M, []M, error) {
	ids, ok := fleetClientIDs(values["ids"])
	bad := E(fleetNetInvalid)
	if !ok || len(values) != 2 {
		return nil, nil, bad
	}
	patch := fleetNetDeviceInput(lan)
	changes := []M{}
	dns := gm(fleetLANAccess(lan), "dns")
	for _, id := range ids {
		if v, exists := values["dns"]; exists {
			on, ok := v.(bool)
			if !ok || dns[id] == nil {
				return nil, nil, bad
			}
			if on == dns[id] {
				continue
			}
			rows := patch["public_dns"].([]string)
			if on {
				rows = append(rows, id)
			} else {
				rows = slices.DeleteFunc(rows, func(v string) bool { return v == id })
			}
			patch["public_dns"] = netUnique(rows)
			changes = append(changes, fleetNetDelta("DNS · 42588 · "+id, !on, on))
			continue
		}
		one := maps.Clone(values)
		delete(one, "ids")
		one["id"] = id
		if mode, exists := values["mode"]; exists {
			if mode != "deny" && mode != "all" {
				return nil, nil, bad
			}
		} else if _, ok := values["external"].(bool); !ok || lanDeviceMode(lan, id) == "deny" {
			return nil, nil, bad
		}
		next, delta, err := fleetNetDevicePatch(patch, one)
		if err != nil {
			if err.Error() == fleetNetUnchanged {
				continue
			}
			return nil, nil, err
		}
		patch = next
		changes = append(changes, delta...)
	}
	if len(changes) == 0 {
		return nil, nil, E(fleetNetUnchanged)
	}
	_, err := lanNormalize(patch)
	return patch, changes, err
}

// The browser supplies a name and a reviewed source revision. Read the
// actual rule at both preview and apply, including the source's admin ACL.
func (s *Service) fleetCopyPolicy(snap, p M) (M, error) {
	values := gm(p, "values")
	from := gs(values, "from")
	ids, ok := fleetClientIDs(values["ids"])
	if len(values) != 4 || !ok || !lanPeerID.MatchString(from) || from == gs(p, "source") || !serviceScopeRE.MatchString(gs(values, "revision")) {
		return nil, E(fleetNetInvalid)
	}
	var v *fleetControlResponse
	if from == idOf(gm(snap, "self")) {
		v = s.fleetControlSnapshot(snap, from, "")
	} else {
		var err error
		v, err = s.fleetRemote(context.Background(), snap, from, fleetControlCommand{Step: "read"})
		if err != nil {
			return nil, err
		}
	}
	if v.Error != "" || v.Pending != nil || v.Revision != gs(values, "revision") {
		return nil, E(fleetStale, 409)
	}
	for _, g := range nativeMaps(gm(v.Network, "access")["policies"]) {
		if gs(g, "name") == gs(values, "name") && fleetPolicyValid(g) {
			return M{"policy": g, "ids": ids}, nil
		}
	}
	return nil, E(fleetStale, 409)
}

func fleetPolicySummary(rule M) string {
	var parts []string
	for _, id := range strList(rule["sources"]) {
		keys := strList(gm(rule, "lists")[id])
		if len(keys) == 0 {
			parts = append(parts, id+" · все")
		} else {
			parts = append(parts, id+" · "+strings.Join(keys, ", "))
		}
	}
	if len(parts) == 0 {
		return "Не принимать"
	}
	summary := strings.Join(parts, " / ")
	if len(summary) <= 1024 {
		return summary
	}
	count := 0
	for _, keys := range gm(rule, "lists") {
		count += len(strList(keys))
	}
	return "Источники · " + strconv.Itoa(len(parts)) + " · Списки · " + strconv.Itoa(count) + " · " + policyRevision(rule)[:16]
}

func fleetPolicyPatch(lan, snap, values M) (M, []M, error) {
	rule := gm(values, "policy")
	ids, ok := fleetClientIDs(values["ids"])
	bad := E(fleetNetInvalid)
	if len(values) != 2 || !ok || !fleetPolicyValid(rule) {
		return nil, nil, bad
	}
	for _, id := range strList(rule["sources"]) {
		if id == idOf(gm(snap, "self")) || !lanServiceTunnelIP(catalogPeer(snap, id)) {
			return nil, nil, E(fleetStale, 409)
		}
	}
	name := gs(rule, "name")
	patch := fleetNetDeviceInput(lan)
	groups := nativeMaps(patch["public_groups"])
	macs := []string{}
	for _, id := range ids {
		if !slices.Contains(strList(lan["devices"]), id) || lanDeviceMode(lan, id) == "deny" {
			return nil, nil, bad
		}
		_, mac, _ := strings.Cut(id, " ")
		macs = append(macs, mac)
	}
	macs = netUnique(macs)
	if len(macs) != len(ids) {
		return nil, nil, bad
	}
	for _, row := range strList(lan["devices"]) {
		_, mac, _ := strings.Cut(row, " ")
		if slices.Contains(macs, mac) && !slices.Contains(ids, row) {
			return nil, nil, bad
		}
	}
	next := maps.Clone(rule)
	next["scope"], next["members"] = "selected", macs
	old := M{}
	index := slices.IndexFunc(groups, func(g M) bool { return strings.EqualFold(gs(g, "name"), name) })
	if index >= 0 {
		g := groups[index]
		if gs(g, "name") != name || gs(g, "scope") != "selected" || !slices.Equal(netUnique(strList(g["members"])), macs) {
			return nil, nil, bad
		}
		old = fleetPortablePolicy(g)
		if !fleetPolicyValid(old) {
			return nil, nil, bad
		}
		if netEqual(old, rule) {
			return nil, nil, E(fleetNetUnchanged)
		}
		groups[index] = next
	} else {
		patch["public_groups"] = append(groups, next)
	}
	effective, err := lanNormalize(patch)
	if err != nil {
		return nil, nil, err
	}
	before := "Новая группа"
	if index >= 0 {
		before = fleetPolicySummary(old)
	}
	changes := []M{{"name": "Группа · " + name, "before": before, "after": fleetPolicySummary(rule)}}
	if gb(old, "dns") != gb(rule, "dns") {
		changes = append(changes, fleetNetDelta("DNS · 42588 · "+name, gb(old, "dns"), gb(rule, "dns")))
	}
	for _, id := range ids {
		if gs(gm(effective, "group_matches"), id) != name {
			return nil, nil, bad
		}
		prior := gs(gm(lan, "group_matches"), id)
		if prior == "" {
			prior = "Индивидуальные настройки"
		}
		changes = append(changes, M{"name": id, "before": prior, "after": name})
	}
	if !fleetChangesSafe(changes) {
		return nil, nil, bad
	}
	return patch, changes, nil
}
