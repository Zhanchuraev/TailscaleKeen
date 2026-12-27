package main

import (
	"maps"
	"net/netip"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const lanInvalidGroups = "Проверьте названия, состав и источники групп внешних маршрутов."

// An empty array is an explicit choice. Null or a partially decoded array
// must never turn a broken exception into a grant for every device.
func lanGroupStrings(raw any) ([]string, bool) {
	switch a := raw.(type) {
	case []string:
		return a, a != nil
	case []any:
		if a != nil {
			return netStrings(a)
		}
	}
	return nil, false
}

func lanGroups(c M, raw any) error {
	groups := nativeMaps(raw)
	switch a := raw.(type) {
	case []M:
		if a == nil {
			return E(lanInvalidGroups)
		}
	case []any:
		if a == nil || len(a) != len(groups) {
			return E(lanInvalidGroups)
		}
	default:
		return E(lanInvalidGroups)
	}
	if len(groups) == 0 {
		delete(c, "public_groups")
		return nil
	}
	if len(groups) > 16 || gs(c, "mode") != "selected" || c["bridges"] == nil || gm(c, "grants") == nil || gm(c, "device_modes") == nil {
		return E(lanInvalidGroups)
	}
	saved := make([]M, 0, len(groups))
	sources, filters := M{}, M{}
	for _, g := range groups {
		rawName, scope := gs(g, "name"), gs(g, "scope")
		name := strings.TrimSpace(rawName)
		if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 48 || strings.IndexFunc(rawName, unicode.IsControl) >= 0 {
			return E(lanInvalidGroups)
		}
		for _, other := range saved {
			if strings.EqualFold(name, gs(other, "name")) {
				return E(lanInvalidGroups)
			}
		}
		members, ok := lanGroupStrings(g["members"])
		if !ok || len(members) > 64 {
			return E(lanInvalidGroups)
		}
		switch scope {
		case "subnet":
			if len(members) != 1 || !lanPrivateRoute(members[0]) {
				return E(lanInvalidGroups)
			}
			p, _ := netip.ParsePrefix(members[0])
			if p.Bits() < 16 || p.String() != members[0] {
				return E(lanInvalidGroups)
			}
		case "all":
			if len(members) != 0 {
				return E(lanInvalidGroups)
			}
		case "selected", "except":
			if len(members) == 0 {
				return E(lanInvalidGroups)
			}
		default:
			return E(lanInvalidGroups)
		}
		selectors := make([]string, len(members))
		for i, member := range members {
			if scope == "subnet" {
				selectors[i] = member
				continue
			}
			mac := strings.ReplaceAll(strings.ToLower(member), "-", ":")
			if !lanMAC.MatchString(mac) {
				return E(lanInvalidGroups)
			}
			selectors[i] = mac
		}
		ids, ok := lanGroupStrings(g["sources"])
		if !ok || len(ids) > 64 {
			return E(lanInvalidExternal)
		}
		for _, id := range ids {
			if !lanPeerID.MatchString(id) {
				return E(lanInvalidExternal)
			}
		}
		sources[name] = netUnique(ids)
		lists := gm(g, "lists")
		if lists == nil {
			return E(listChoiceInvalid)
		}
		if len(lists) > 0 {
			filters[name] = lists
		}
		item := M{"name": name, "scope": scope, "members": netUnique(selectors), "sources": sources[name], "lists": M{}}
		dns, hasDNS := g["dns"]
		if hasDNS {
			enabled, ok := dns.(bool)
			if !ok || len(g) != 6 || (enabled && len(lists) == 0) {
				return E(lanInvalidGroups)
			}
			if enabled {
				item["dns"] = true
			}
		} else if len(g) != 5 {
			return E(lanInvalidGroups)
		}
		saved = append(saved, item)
	}
	// Validate the full saved set, including groups with no current match.
	// Group names serve as unique row keys for the existing list validator.
	checked := M{"public_sources": sources}
	if err := lanListSelectors(checked, filters); err != nil {
		return err
	}
	for _, g := range saved {
		if lists := gm(gm(checked, "public_lists"), gs(g, "name")); lists != nil {
			g["lists"] = lists
		}
	}
	c["public_groups"] = saved
	return nil
}

var lanGroupFields = [...]string{"devices", "device_modes", "grants", "public_sources", "public_lists", "public_dns"}

// Only these six operator-controlled fields can be restored. Runtime state
// (e.g. peer routes and current bridge bindings) stays with the policy.
func lanGroupBase(c M) M {
	base := gm(c, "group_base")
	if base == nil {
		return c
	}
	out := maps.Clone(c)
	for _, key := range lanGroupFields {
		if v, ok := base[key]; ok {
			out[key] = v
		} else {
			delete(out, key)
		}
	}
	delete(out, "group_base")
	delete(out, "group_matches")
	return out
}

func lanMatchedGroup(groups []M, mac, ip string) M {
	for _, g := range groups {
		scope := gs(g, "scope")
		if scope == "subnet" {
			selector := strList(g["members"])
			if len(selector) == 1 {
				p, e := netip.ParsePrefix(selector[0])
				a, err := netip.ParseAddr(ip)
				if e == nil && err == nil && p.Contains(a) {
					return g
				}
			}
			continue
		}
		member := slices.Contains(strList(g["members"]), mac)
		if scope == "all" || (scope == "selected" && member) || (scope == "except" && !member) {
			return g
		}
	}
	return nil
}

// Expand only over the policy's existing IPv4/MAC rows. A returning member
// can acquire a different address, but membership alone never adds a device.
func lanApplyGroups(c M) error {
	raw, present := c["public_groups"]
	if !present && c["group_base"] == nil {
		return nil
	}
	base := lanGroupBase(c)
	next := maps.Clone(base)
	if present {
		if err := lanGroups(next, raw); err != nil {
			return err
		}
	}
	groups := nativeMaps(next["public_groups"])
	if len(groups) == 0 {
		clear(c)
		maps.Copy(c, next)
		return nil
	}
	rows, ok := netStrings(base["devices"])
	if !ok || len(rows) == 0 || len(rows) > 16 || len(gm(base, "grants")) != len(rows) {
		return E(lanInvalidGroups)
	}
	if _, err := validBridges(base["bridges"]); err != nil {
		return err
	}
	if err := lanModes(next, base["device_modes"]); err != nil {
		return err
	}
	original, matches := M{}, M{}
	for _, key := range lanGroupFields {
		if v, ok := base[key]; ok {
			original[key] = v
		}
	}
	grants, sources, lists := M{}, M{}, M{}
	maps.Copy(sources, gm(base, "public_sources"))
	maps.Copy(lists, gm(base, "public_lists"))
	dns := []string{}
	for _, row := range rows {
		ip, mac, _ := strings.Cut(row, " ")
		addr, err := netip.ParseAddr(ip)
		fixed, ok := netStrings(gm(base, "grants")[row])
		if err != nil || !addr.Is4() || !lanMAC.MatchString(mac) || !ok {
			return E(lanInvalidGroups)
		}
		grants[row] = slices.Clone(fixed)
		g := lanMatchedGroup(groups, mac, ip)
		if g == nil || lanDeviceMode(next, row) == "deny" {
			if slices.Contains(strList(base["public_dns"]), row) {
				dns = append(dns, row)
			}
			continue
		}
		matches[row] = gs(g, "name")
		sources[row] = g["sources"]
		delete(lists, row)
		if len(gm(g, "lists")) != 0 {
			lists[row] = g["lists"]
		}
		if gb(g, "dns") {
			dns = append(dns, row)
		}
	}
	next["group_base"], next["group_matches"] = original, matches
	next["devices"], next["grants"] = slices.Clone(rows), grants
	delete(next, "public_sources")
	delete(next, "public_lists")
	delete(next, "public_dns")
	// Recheck aggregate budgets after expansion. Commit only after all
	// validators succeed, so an overflow cannot leave a partial policy.
	if err := lanExternalSources(next, sources); err != nil {
		return err
	}
	if err := lanListSelectors(next, lists); err != nil {
		return err
	}
	if err := lanDNSRows(next, dns); err != nil {
		return err
	}
	clear(c)
	maps.Copy(c, next)
	return nil
}
