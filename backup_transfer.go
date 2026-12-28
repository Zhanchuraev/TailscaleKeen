package main

import (
	"context"
	"path/filepath"
	"slices"
	"time"
)

const storeMergeRequired = "Для этой копии выберите «Перенести на этот роутер», чтобы сохранить его действующие маршруты."

// Only an authenticated administrator explicitly exporting a remote
// snapshot requests this extension. Older peers keep the same wire format.
type storeSourceKey struct{}

func portableExtras(snap M) M {
	p := gm(snap, "prefs")
	x := M{"shields_up": gb(p, "ShieldsUp"), "ssh": gb(p, "RunSSH"), "webclient": gb(p, "RunWebClient")}
	if nf := netfilterName(p["NetfilterMode"]); nf != "" {
		x["netfilter"] = nf
	}
	if h := gs(p, "Hostname"); h != "" {
		x["hostname"] = h
	}
	return x
}

func validPortableExtras(x M) bool {
	if !fleetNetBooleans(x, "shields_up", "ssh", "webclient") {
		return false
	}
	for k := range x {
		switch k {
		case "shields_up", "ssh", "webclient", "hostname", "netfilter":
		default:
			return false
		}
	}
	return backupSettingsValid(x)
}

func remoteStoreSettings(view M) (M, error) {
	nw := gm(view, "network")
	if pending, _ := view["pending"].(*fleetTrialStatus); pending != nil || !fleetNetworkValid(nw) {
		return nil, E(fleetStale, 409)
	}
	out := fleetRestorable(gm(nw, "settings"))
	if _, present := view["portable"]; present {
		x := gm(view, "portable")
		if !validPortableExtras(x) {
			return nil, E(fleetStale, 409)
		}
		for k, v := range x {
			out[k] = v
		}
	}
	// A locked view can be incomplete. Never treat it as an empty list.
	if !gb(nw, "routes_locked") {
		out["routes"] = publicList(strList(nw["routes"]))
	}
	return out, nil
}

func storeDestination(snap M) string {
	return policyRevision(M{"realm": lanPeerRealm(snap), "prefs": gm(snap, "prefs")})
}

// Migrations can add private subnets, never drop target routes or import
// public, app-connector or exit advertisements from another installation.
func transferRoutes(snap M, source []string) (added []string, retained []any, skipped int, conflict bool) {
	private, _ := fleetNetRoutesOf(snap)
	seen := routeSet(private)
	for _, r := range source {
		if !fleetNetPrivate(r) {
			skipped++
			continue
		}
		if !seen[r] {
			seen[r] = true
			added = append(added, r)
		}
	}
	if len(added) == 0 {
		return
	}
	slices.Sort(added)
	p, err := fleetNetEditedRoutes(snap, M{"routes_locked": gb(gm(gm(snap, "prefs"), "AppConnector"), "Advertise")}, M{"routes": append(private, added...)})
	if err != nil {
		return nil, nil, skipped, true
	}
	return added, p["routes"].([]any), skipped, false
}

func transferPreview(snap, item M) (M, M) {
	src := gm(item, "settings")
	dest := backupPreferences(snap)
	want, before := M{}, M{}
	for k, v := range src {
		if k != "routes" {
			want[k], before[k] = v, dest[k]
		}
	}
	rows := storeCompare(before, want)
	changed := M{}
	for _, r := range rows {
		changed[gs(r, "name")] = r["after"]
	}
	added, merged, skipped, conflict := transferRoutes(snap, strList(src["routes"]))
	if len(added) > 0 {
		rows = append(rows, M{"name": "routes", "before": []string{}, "after": added})
		changed["routes"] = merged
	}
	rev := policyRevision(M{"target": storeDestination(snap), "item": item})
	return M{"verified": true, "revision": rev, "changes": rows, "skipped": skipped, "conflict": conflict, "fields": sortedKeys(src)}, changed
}

func transferSelection(p, preview, changed M) (M, error) {
	keys, ok := netStrings(p["fields"])
	if !ok || len(keys) == 0 || len(keys) > len(changed) || p["confirmed"] != true || gs(p, "revision") == "" || gs(p, "revision") != gs(preview, "revision") {
		return nil, E(fleetStale, 409)
	}
	out := M{}
	for _, k := range keys {
		if _, duplicate := out[k]; duplicate || changed[k] == nil {
			return nil, E(storeInvalid)
		}
		out[k] = changed[k]
	}
	return out, nil
}

// Prepare only local records. The actual change goes through the normal
// restore preview, explicit approval, job lock and profile/revision checks.
func (s *Service) storeTransfer(ctx context.Context, p, item M) (M, error) {
	if !s.profileGate.TryRLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.profileGate.RUnlock()
	if !s.jobs.lock.TryLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.jobs.lock.Unlock()
	snap, err := s.ts.snapshot(true)
	if err != nil {
		return nil, err
	}
	if idOf(gm(snap, "self")) == "" || gs(gm(snap, "prefs"), "ControlURL") == "" || ctx.Err() != nil || s.fleetControlBusy() {
		return nil, E(fleetStale, 409)
	}
	preview, changed := transferPreview(snap, item)
	if gs(p, "op") == "transfer" {
		return preview, nil
	}
	selected, err := transferSelection(p, preview, changed)
	if err != nil {
		return nil, err
	}
	if err = s.checkLANSettings(selected, snap); err != nil {
		return nil, err
	}
	if _, _, err = setArgs(selected, snap); err != nil {
		return nil, err
	}
	if !backupSettingsValid(selected) {
		return nil, E(storeInvalid)
	}
	before, err := s.backupSettings()
	if err != nil {
		return nil, err
	}
	safety, err := s.getBackup(gs(before, "id"))
	if err != nil || !netEqual(gm(safety, "settings"), backupPreferences(snap)) {
		return nil, E(fleetStale, 409)
	}
	now, err := s.ts.snapshot(true)
	if err != nil || ctx.Err() != nil || storeDestination(now) != storeDestination(snap) {
		return nil, E(fleetStale, 409)
	}
	id := randHex(12)
	record := M{"id": id, "schema": 1, "created_at": time.Now().Unix(), "settings": selected, "prepared_for": storeDestination(snap), "note": "Выбранные параметры из внешнего архива"}
	if err = writeJSON(filepath.Join(s.state, "backups", id+".json"), record); err != nil {
		return nil, E(storeUnavailable, 500)
	}
	check, err := s.getBackup(id)
	if err != nil || !netEqual(gm(check, "settings"), selected) {
		return nil, E(storeUnreadable, 500)
	}
	return M{"verified": true, "backup": id, "safety": safety["id"]}, nil
}
