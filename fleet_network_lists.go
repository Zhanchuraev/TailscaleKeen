package main

import (
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Identity is independent of the displayed label. A slash in a list name
// (common for paired services) is not itself a URL, but reject URLs.
func fleetNetListLabel(row M) string {
	name := gs(row, "name")
	if strings.Contains(name, "://") {
		return ""
	}
	return fleetLabel(strings.ReplaceAll(name, "/", " + "))
}

func (s *Service) fleetNetListPlan(snap, view, values, record, undo M) ([]M, error) {
	id := gs(values, "id")
	enabled, ok := values["enabled"].(bool)
	if len(values) != 2 || !ok || !serviceScopeRE.MatchString(id) {
		return nil, E(fleetNetInvalid)
	}
	var choice M
	for _, row := range nativeMaps(view["lists"]) {
		if row["id"] == id && gb(row, "available") {
			choice = row
			break
		}
	}
	if choice == nil {
		return nil, E(fleetStale, 409)
	}
	if enabled == gb(choice, "enabled") {
		return nil, E(fleetNetUnchanged)
	}
	current, err := s.publicView(snap)
	if err != nil {
		return nil, err
	}
	if gb(current, "pending") || gb(current, "drift") {
		return nil, E(publicStale, 409)
	}
	catalog := slices.Clone(gl(current, "catalog"))
	found := false
	for i, v := range catalog {
		row, ok := v.(M)
		if !ok || fleetNetListID(row) != id {
			continue
		}
		if found || !fleetNetListAllowed(row) || enabled == gb(row, "enabled") {
			return nil, E(fleetStale, 409)
		}
		next := maps.Clone(row)
		next["enabled"] = enabled
		catalog[i] = next
		undo["list_id"], undo["list_before"], undo["list_expected"] = id, !enabled, policyRevision(next)
		found = true
	}
	if !found {
		return nil, E(fleetStale, 409)
	}
	entries, err := catalogProjection(catalog)
	if err != nil {
		return nil, err
	}
	args := M{"catalog": catalog, "entries": entries, "revision": current["revision"], "enabled": len(entries) > 0}
	if err = s.planPublic(args, snap, record, nil); err != nil {
		return nil, err
	}
	record["action"] = "public_routes"
	record["params"] = M{"revision": current["revision"]}
	prior, next := gm(record, "route_before"), gm(record, "route_after")
	before, after := publicLive(snap), strList(record["route_desired"])
	undo["prior"] = prior
	undo["expected"] = policyRevision(next)
	undo["routes"] = before
	undo["desired"] = after
	undo["owned"] = next["owned"]
	changes := []M{fleetNetDelta("Список · "+gs(choice, "name"), !enabled, enabled)}
	changes = append(changes, M{"name": "Опубликовано префиксов", "before": strconv.Itoa(len(before)), "after": strconv.Itoa(len(after))})
	// DNS refresh can replace prefixes without changing their total count.
	changes = append(changes, fleetNetRouteDelta(before, after)...)
	if missed := len(strList(next["missing"])); missed > 0 {
		changes = append(changes, M{"name": "Без ответа DNS", "before": strconv.Itoa(len(strList(prior["missing"]))), "after": strconv.Itoa(missed)})
	}
	return changes, nil
}

// An interrupted apply and an interrupted rollback leave different receipts.
// Accept either only when the full underlying state also matches this trial.
func fleetNetListReceipt(current, undo M) bool {
	prior := gm(undo, "prior")
	pending := gm(current, "pending")
	base := maps.Clone(current)
	delete(base, "pending")
	if netEqual(pending, M{"before": undo["routes"], "after": undo["desired"], "owned": undo["owned"]}) {
		return netEqual(base, prior)
	}
	if !netEqual(pending, M{"before": undo["desired"], "after": undo["routes"], "owned": prior["owned"]}) {
		return false
	}
	if policyRevision(base) == gs(undo, "expected") {
		return true
	}
	// If both writes were interrupted, applyPublic reconciled the first
	// receipt against live prefs before replacing it with the reverse one.
	reconciled := maps.Clone(prior)
	reconciled["owned"] = undo["owned"]
	return netEqual(base, reconciled)
}

// Roll back the exact DNS answers and policy mapping from the target.
// Re-resolving now could publish a different set, or fail during an outage.
func (s *Service) fleetNetListRestore(snap, undo M) error {
	current, err := s.publicConfig(snap)
	if err != nil {
		return err
	}
	prior := gm(undo, "prior")
	before, ok := netStrings(undo["routes"])
	desired, valid := netStrings(undo["desired"])
	if !ok || !valid || gs(prior, "realm") != lanPeerRealm(snap) {
		return E(fleetStale, 409)
	}
	live := publicLive(snap)
	if netEqual(current, prior) && slices.Equal(live, before) {
		return nil
	}
	if gm(current, "pending") != nil {
		if !fleetNetListReceipt(current, undo) || (!slices.Equal(live, desired) && !slices.Equal(live, before)) {
			return E(fleetStale, 409)
		}
	} else if policyRevision(current) != gs(undo, "expected") || !slices.Equal(live, desired) {
		return E(fleetStale, 409)
	}
	reverse := M{"prefs_revision": policyRevision(gm(snap, "prefs")), "route_before": current, "route_after": prior, "route_desired": before}
	_, err = s.applyPublic(reverse)
	return err
}
