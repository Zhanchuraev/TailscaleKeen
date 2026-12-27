package main

import (
	"slices"
	"tailscalekeen/internal/peerfeed"
)

// The preference is shared by recipients, but eligibility is evaluated
// independently for each row. Neither the preference nor its absence can
// enrol a peer, restore a stale grant, or affect ordinary LAN routes.
func lanPreferences(c M, value any, editing bool) error {
	raw, ok := value.(M)
	if !ok || len(raw) > 2048 {
		return E(listChoiceInvalid)
	}
	if len(raw) == 0 {
		return nil
	}
	pairs := map[string]bool{}
	visit := func(filters M) {
		count := map[string]int{}
		owns := map[string]bool{}
		for id, keys := range filters {
			for _, k := range strList(keys) {
				count[k]++
				if gs(raw, k) == id {
					owns[k] = true
				}
			}
		}
		for k, n := range count {
			if n > 1 && owns[k] {
				pairs[k] = true
			}
		}
	}
	for _, v := range gm(lanGroupBase(c), "public_lists") {
		if f, ok := v.(M); ok {
			visit(f)
		}
	}
	for _, g := range nativeMaps(c["public_groups"]) {
		visit(gm(g, "lists"))
	}
	prefs := M{}
	for k := range raw {
		id := gs(raw, k)
		if !peerfeed.ValidKey(k) || !lanPeerID.MatchString(id) || editing && !pairs[k] {
			return E(listChoiceInvalid)
		}
		if pairs[k] {
			prefs[k] = id
		}
	}
	if len(prefs) > 0 {
		c["public_primary"] = prefs
	}
	return nil
}

// Pick a standby only when the preferred peer has no currently usable
// grant for this exact list. Deterministic order prevents route flapping.
func chosenLists(c M, row string) map[string]string {
	prefs := gm(c, "public_primary")
	if len(prefs) == 0 {
		return nil
	}
	choices := map[string]string{}
	eligible := map[string]bool{}
	for id, keys := range gm(gm(c, "public_lists"), row) {
		for _, k := range strList(keys) {
			primary := gs(prefs, k)
			if primary == "" {
				continue
			}
			if primary == id {
				eligible[k] = true
			}
			if !slices.ContainsFunc(strList(gm(c, "peer_routes")[listRouteKey(id, k)]), namedPublicRoute) {
				continue
			}
			prior := choices[k]
			if prior == "" || id == primary || prior != primary && id < prior {
				choices[k] = id
			}
		}
	}
	for k := range choices {
		if !eligible[k] {
			delete(choices, k)
			continue
		}
		if ids := strList(gm(c, "peer_routes")["!standby:"+k]); len(ids) == 1 {
			alt := ids[0]
			if slices.Contains(strList(gm(gm(c, "public_lists"), row)[alt]), k) && slices.ContainsFunc(strList(gm(c, "peer_routes")[listRouteKey(alt, k)]), namedPublicRoute) {
				choices[k] = alt
			}
		}
	}
	return choices
}
