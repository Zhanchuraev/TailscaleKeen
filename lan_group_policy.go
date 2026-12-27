package main

import (
	"fmt"
	"slices"
)

const lanGroupsStale = "Группы приёма изменились. Обновите страницу и проверьте настройки."

// The journal, firewall, DNS and route counters always use the expanded policy.
// Editors round-trip individual choices, even while a group overrides them.
func lanEditorPolicy(c M) M {
	if c["group_base"] == nil {
		return c
	}
	base := lanGroupBase(c)
	base["group_matches"] = c["group_matches"]
	return base
}

// Validate both layers. An empty or shadowed group may get its first match
// on a later edit. Existing subscriptions can be removed or retained even
// while their source is missing, but cannot be copied to another rule.
func lanBindPublicSources(c, prior, snap M, known map[string]bool) error {
	self := idOf(gm(snap, "self"))
	check := func(ids, saved []string) error {
		for _, id := range ids {
			if self == "" || gs(gm(snap, "prefs"), "ControlURL") == "" || id == self || (!known[id] && !slices.Contains(saved, id)) {
				return E(lanInvalidExternal, 409)
			}
		}
		return nil
	}
	base, old := lanGroupBase(c), lanGroupBase(prior)
	for row, raw := range gm(base, "public_sources") {
		if err := check(strList(raw), strList(gm(old, "public_sources")[row])); err != nil {
			return err
		}
	}
	groups := nativeMaps(c["public_groups"])
	if len(groups) == 0 {
		return nil
	}
	if self == "" || gs(gm(snap, "prefs"), "ControlURL") == "" {
		return E(lanChangedRealm, 409)
	}
	saved := map[string][]string{}
	for _, g := range nativeMaps(prior["public_groups"]) {
		saved[gs(g, "name")] = strList(g["sources"])
	}
	for _, g := range groups {
		if err := check(strList(g["sources"]), saved[gs(g, "name")]); err != nil {
			return err
		}
	}
	return nil
}

func lanGroupPreview(prior, wanted, snap M, add func(string, any, any)) {
	if prior["public_groups"] == nil && wanted["public_groups"] == nil {
		return
	}
	// Include priority and future membership even if no current device
	// matches. Each element is a string for CLI and HTML renderers alike.
	describe := func(c M) []string {
		lines := []string{}
		for i, g := range nativeMaps(c["public_groups"]) {
			scope := map[string]string{"all": "Все устройства", "except": "Все, кроме выбранных", "selected": "Выбранные устройства", "subnet": "Подсеть LAN"}[gs(g, "scope")]
			rule := M{"peer_realm": c["peer_realm"], "public_sources": M{"*": g["sources"]}}
			labels := lanExternalLabel(rule, "*", snap)
			dns := "–"
			if gb(g, "dns") {
				dns = "+"
			}
			lines = append(lines, fmt.Sprintf("%s · %d. %s → %s · DNS %s", scope, i+1, gs(g, "name"), labels, dns))
			for _, mac := range strList(g["members"]) {
				lines = append(lines, fmt.Sprintf("%d · %s", i+1, mac))
			}
			for _, id := range netSorted(gm(g, "lists")) {
				for _, key := range strList(gm(g, "lists")[id]) {
					lines = append(lines, fmt.Sprintf("%d · #%s · %s", i+1, id, key))
				}
			}
		}
		return lines
	}
	add("Группы внешних маршрутов", describe(prior), describe(wanted))
	a, b := lanGroupBase(prior), lanGroupBase(wanted)
	for _, row := range netUnique(append(netSorted(gm(prior, "group_matches")), netSorted(gm(wanted, "group_matches"))...)) {
		add("Группа приёма · "+row, gs(gm(prior, "group_matches"), row), gs(gm(wanted, "group_matches"), row))
		// Reveal edits to a dormant override before saving. Removing the
		// winning group later restores these exact choices.
		add("Личные источники · "+row, lanExternalLabel(a, row, snap), lanExternalLabel(b, row, snap))
		add("Личные списки · "+row, listFilterLabels(a, row), listFilterLabels(b, row))
		add("Личный DNS · "+row, slices.Contains(strList(a["public_dns"]), row), slices.Contains(strList(b["public_dns"]), row))
	}
}
