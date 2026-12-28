package main

import (
	"maps"
	"slices"
	"strings"
)

// Only an already enrolled IP/MAC pair can be edited. A remote action must
// never enroll a neighbour or expand a group by implicitly adding a member.
func fleetNetDevices(lan M) []M {
	rows := []M{}
	if gs(lan, "mode") != "selected" || lan["bridges"] == nil || gm(lan, "device_modes") == nil || gm(lan, "grants") == nil {
		return rows
	}
	groups := nativeMaps(lan["public_groups"])
	for _, id := range strList(lan["devices"]) {
		ip, mac, _ := strings.Cut(id, " ")
		mode := lanDeviceMode(lan, id)
		sources, explicit := gm(lan, "public_sources")[id]
		rows = append(rows, M{"id": id, "name": ip, "mode": mode,
			"external": mode != "deny" && (!explicit || len(strList(sources)) > 0),
			"grouped":  lanMatchedGroup(groups, mac, ip) != nil,
			"filtered": len(strList(sources)) > 0,
			"limited":  gm(lan, "limits")[id] != nil})
	}
	return rows
}

// Exclude resolved addresses and runtime bridge state from the request.
// Keep the original per-device policy under a group, not its expanded grant.
func fleetNetDeviceInput(lan M) M {
	c := lanGroupBase(lan)
	p := M{"bridges": c["bridges"], "devices": c["devices"], "mode": c["mode"], "subnets": c["subnets"]}
	for _, field := range []string{"grants", "peer_grants", "device_modes", "public_sources", "public_lists", "limits", "ipv6_grants"} {
		p[field] = M{}
		maps.Copy(gm(p, field), gm(c, field))
	}
	p["public_groups"] = append([]M{}, nativeMaps(c["public_groups"])...)
	p["public_dns"] = append([]string{}, strList(c["public_dns"])...)
	return p
}

func fleetNetDevicePatch(lan, values M) (M, []M, error) {
	id := gs(values, "id")
	bad := E(fleetNetInvalid)
	var item M
	for _, row := range fleetNetDevices(lan) {
		if row["id"] == id {
			item = row
			break
		}
	}
	if item == nil {
		return nil, nil, bad
	}
	p := fleetNetDeviceInput(lan)
	mode := gs(item, "mode")
	changes := []M{}
	for k, v := range values {
		switch k {
		case "id":
		case "mode":
			if v != "deny" && v != "all" && v != mode {
				return nil, nil, bad
			}
		case "external":
			if _, ok := v.(bool); !ok {
				return nil, nil, bad
			}
		default:
			return nil, nil, bad
		}
	}
	if wanted := gs(values, "mode"); wanted != "" && wanted != mode {
		if wanted == "deny" && gb(item, "limited") {
			return nil, nil, E("Проверьте расписание и ограничения устройства на самом роутере.", 409)
		}
		gm(p, "device_modes")[id] = wanted
		gm(p, "grants")[id] = []string{}
		delete(gm(p, "peer_grants"), id)
		if wanted == "deny" {
			if grants := gm(p, "ipv6_grants"); grants[id] != nil {
				changes = append(changes, M{"name": "IPv6 / 4via6 · " + id, "before": grants[id], "after": []string{}})
				delete(grants, id)
			}
			delete(gm(p, "public_sources"), id)
			delete(gm(p, "public_lists"), id)
			p["public_dns"] = slices.DeleteFunc(p["public_dns"].([]string), func(s string) bool { return s == id })
		}
		changes = append(changes, M{"name": id, "before": lanModeName(lan, id), "after": lanModeName(p, id)})
		if mode == "manual" || mode == "peers" || mode == "mixed" || wanted == "deny" && gb(item, "filtered") {
			changes = append(changes, M{"name": "Индивидуальный выбор сетей и источников", "before": "Задан", "after": "Будет сброшен"})
		}
		if gb(item, "grouped") && wanted != "deny" {
			changes = append(changes, M{"name": "Внешние маршруты", "before": "Закрыты", "after": "По правилам группы"})
		}
		mode = wanted
	}
	if on, ok := values["external"].(bool); ok {
		if mode == "deny" {
			if on {
				return nil, nil, bad
			}
		} else if gb(item, "grouped") || gb(item, "filtered") {
			return nil, nil, E("Внешние маршруты управляются группой или отдельным выбором источников.", 409)
		} else {
			sources := gm(p, "public_sources")
			_, explicit := sources[id]
			if on == explicit {
				if on {
					delete(sources, id)
				} else {
					sources[id] = []string{}
				}
				changes = append(changes, M{"name": "Внешние маршруты · " + gs(item, "name"), "before": lanExternalLabel(lan, id, nil), "after": lanExternalLabel(p, id, nil)})
			}
		}
	}
	if len(changes) == 0 {
		return nil, nil, E(fleetNetUnchanged)
	}
	_, err := lanNormalize(p)
	return p, changes, err
}

func (s *Service) fleetNetDevicePlan(snap, values, record, undo M) ([]M, error) {
	prior := s.lanCurrent()
	if lanDynamic(prior) && gs(prior, "peer_realm") != lanPeerRealm(snap) {
		return nil, E(lanChangedRealm, 409)
	}
	var patch M
	var changes []M
	var e error
	switch gs(undo, "kind") {
	case "devices":
		patch, changes, e = fleetBatchPatch(prior, values)
	case "policy":
		patch, changes, e = fleetPolicyPatch(prior, snap, values)
		record["policy_patch"] = values
	default:
		patch, changes, e = fleetNetDevicePatch(prior, values)
	}
	if e != nil {
		return nil, e
	}
	return s.fleetValidateLAN(snap, prior, patch, record, undo, changes)
}

func (s *Service) fleetValidateLAN(snap, prior, patch, record, undo M, changes []M) ([]M, error) {
	// Match the native LAN planner, including neighbour checks, group limits,
	// selector validation, DNS dependencies and currently available bridges.
	n := networkRuntime{Service: s, exec: run, hookRoot: "/"}
	if !netTun.MatchString(s.tun) || fileExists(n.path("lan-access-pending.json")) {
		return nil, E(fleetStale, 409)
	}
	next, e := n.lanWanted(patch, snap, prior)
	if e != nil {
		return nil, e
	}
	if !netEqual(prior["public_primary"], next["public_primary"]) {
		return nil, E(fleetStale, 409)
	}
	record["action"] = "lan_access"
	record["params"] = patch
	record["revision"] = lanRevision(prior)
	// The unexpanded edit and the old effective state stay on the target.
	// A restoring peer may be offline, so undo cannot depend on a new lookup.
	undo["prior"] = prior
	undo["expected"] = policyRevision(fleetNetDeviceInput(next))
	undo["primary_revision"] = policyRevision(M{"primary": next["public_primary"]})
	record["lan_expected"] = undo["expected"]
	record["primary_revision"] = undo["primary_revision"]
	accepted := gb(gm(snap, "prefs"), "RouteAll")
	restore, ok := prior["restore_accept_routes"].(bool)
	if !ok || lanDenyOnly(prior) {
		restore = accepted
	}
	nextAccept := !lanDenyOnly(next) || restore
	undo["accepted"] = accepted
	undo["next_accept"] = nextAccept
	if accepted != nextAccept {
		changes = append(changes, fleetNetDelta("Принимать маршруты", accepted, nextAccept))
	}
	return changes, nil
}

func (s *Service) fleetNetDeviceRestore(snap, undo M) error {
	before := gm(undo, "prior")
	if gs(before, "mode") != "selected" || !fleetNetBooleans(undo, "accepted", "next_accept") || !netTun.MatchString(s.tun) {
		return E(fleetStale, 409)
	}
	if _, e := lanNormalize(fleetNetDeviceInput(before)); e != nil {
		return e
	}
	n := networkRuntime{Service: s, exec: run, hookRoot: "/"}
	if e := n.pendingLAN(); e != nil {
		return e
	}
	actual := n.lanCurrent()
	if lanRevision(actual) == lanRevision(before) {
		return nil
	}
	if rev := gs(undo, "primary_revision"); rev != "" && rev != policyRevision(M{"primary": actual["public_primary"]}) {
		return E(fleetStale, 409)
	}
	if policyRevision(fleetNetDeviceInput(actual)) != gs(undo, "expected") {
		return E(fleetStale, 409)
	}
	// A previous try may have restored the router preference before a failed
	// firewall transaction. The target's own journal permits an idempotent retry.
	accepted := gb(undo, "accepted")
	change := accepted != gb(undo, "next_accept") && accepted != gb(gm(snap, "prefs"), "RouteAll")
	if change && !accepted {
		if e := n.setLANAccept(false); e != nil {
			return e
		}
	}
	if e := n.syncLAN(before, actual, false); e != nil {
		return e
	}
	if change && accepted {
		if e := n.setLANAccept(true); e != nil {
			return e
		}
	}
	return writeJSON(n.path("lan-access.json"), before)
}
