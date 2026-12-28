package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Keep only reversible input on the target. No credentials, resolved routes,
// runtime bridge state, primary list assignments or capability tokens are
// returned to callers. Reading history does not create any file.
const fleetChangesLimit = 12
const fleetChangesBytes = 1 << 20

type fleetSavedChange struct {
	ID       string `json:"id"`
	At       int64  `json:"at"`
	Owner    string `json:"owner"`
	Kind     string `json:"kind"`
	Reverted bool   `json:"reverted"`
	Changes  []M    `json:"changes"`
	Before   M      `json:"before"`
	Expected M      `json:"expected"`
}
type fleetChangeSummary struct {
	ID       string `json:"id"`
	At       int64  `json:"at"`
	Kind     string `json:"kind"`
	Reverted bool   `json:"reverted"`
	Count    int    `json:"count"`
	First    M      `json:"first"`
}
type fleetChangePage struct {
	Items       []fleetChangeSummary `json:"items"`
	Unavailable bool                 `json:"unavailable"`
}

func fleetHistoryKind(k string) bool {
	switch k {
	case "settings", "routes", "list", "device", "devices", "policy":
		return true
	}
	return false
}
func (v fleetChangePage) valid() bool {
	if v.Items == nil || len(v.Items) > fleetChangesLimit || v.Unavailable && len(v.Items) > 0 {
		return false
	}
	seen := map[string]bool{}
	for _, r := range v.Items {
		if !serviceScopeRE.MatchString(r.ID) || seen[r.ID] || !fleetHistoryKind(r.Kind) || r.At <= 0 || r.At > 253402300799 || r.Count < 1 || r.Count > 64 || !fleetChangesSafe([]M{r.First}) {
			return false
		}
		seen[r.ID] = true
	}
	return true
}
func (s *Service) fleetChangesPath(realm string) string {
	return filepath.Join(s.state, "fleet-changes-"+realm+".private.json")
}
func (r fleetSavedChange) stamp(realm string) string {
	r.ID = ""
	return policyRevision(M{"realm": realm, "entry": r})
}
func (s *Service) readFleetChanges(realm string) ([]fleetSavedChange, error) {
	bad := E(fleetStale, 409)
	if !serviceScopeRE.MatchString(realm) {
		return nil, bad
	}
	path := s.fleetChangesPath(realm)
	info, e := os.Lstat(path)
	if errors.Is(e, os.ErrNotExist) {
		return []fleetSavedChange{}, nil
	}
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 4*fleetChangesBytes {
		return nil, bad
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, bad
	}
	defer f.Close()
	var rows []fleetSavedChange
	if !catalogDecode(f, 4*fleetChangesBytes, &rows) || rows == nil || len(rows) > fleetChangesLimit || len(jsonBytes(rows)) > fleetChangesBytes {
		return nil, bad
	}
	seen := map[string]bool{}
	for _, row := range rows {
		if !lanPeerID.MatchString(row.Owner) || row.ID != row.stamp(realm) || seen[row.ID] || !fleetHistoryKind(row.Kind) || row.At <= 0 || row.At > 253402300799 || !fleetChangesSafe(row.Changes) || len(row.Before) == 0 || len(row.Expected) == 0 {
			return nil, bad
		}
		seen[row.ID] = true
	}
	return rows, nil
}
func (s *Service) fleetChangePage(realm, owner string) *fleetChangePage {
	rows, e := s.readFleetChanges(realm)
	v := &fleetChangePage{Items: []fleetChangeSummary{}, Unavailable: e != nil}
	for _, r := range rows {
		if r.Owner == owner {
			v.Items = append(v.Items, fleetChangeSummary{r.ID, r.At, r.Kind, r.Reverted, len(r.Changes), r.Changes[0]})
		}
	}
	return v
}
func (s *Service) rememberFleetChange(t *fleetTrial, now time.Time) error {
	u := t.Undo
	changes := nativeMaps(u["history_changes"])
	// A running trial issued by an older release has no archived preview.
	if len(changes) == 0 {
		return nil
	}
	r := fleetSavedChange{Owner: t.Owner, At: now.Unix(), Kind: gs(u, "kind"), Reverted: gb(u, "reverted"), Changes: changes}
	if !fleetChangesSafe(changes) || t.Realm != gs(u, "realm") || !lanPeerID.MatchString(t.Owner) {
		return E(fleetStale, 409)
	}
	switch r.Kind {
	case "settings", "routes":
		r.Before, r.Expected = gm(u, "before"), gm(u, "after")
	case "list":
		r.Before = M{"id": u["list_id"], "enabled": u["list_before"]}
		r.Expected = M{"row": u["list_expected"]}
	case "device", "devices", "policy":
		r.Before = fleetNetDeviceInput(gm(u, "prior"))
		r.Expected = M{"lan": u["expected"], "primary": u["primary_revision"], "accepted": u["accepted"], "next_accept": u["next_accept"]}
	default:
		return E(fleetNetInvalid)
	}
	if len(r.Before) == 0 || len(r.Expected) == 0 {
		return E(fleetStale, 409)
	}
	r.ID = r.stamp(t.Realm)
	rows, e := s.readFleetChanges(t.Realm)
	if e != nil {
		return e
	}
	rows = slices.DeleteFunc(rows, func(old fleetSavedChange) bool { return old.ID == r.ID })
	rows = append([]fleetSavedChange{r}, rows[:min(len(rows), fleetChangesLimit-1)]...)
	for len(rows) > 0 && len(jsonBytes(rows)) > fleetChangesBytes {
		rows = rows[:len(rows)-1]
	}
	if len(rows) == 0 {
		return E(fleetSaveError, 409)
	}
	if e = writeJSON(s.fleetChangesPath(t.Realm), rows); e != nil {
		return e
	}
	if saved, err := s.readFleetChanges(t.Realm); err != nil || !netEqual(saved, rows) {
		return E(fleetSaveError, 409)
	}
	return nil
}

// An archive ID selects an existing inverse. No historical configuration
// is accepted from a browser or peer. Every inverse gets a new preview,
// one-use ticket, live revision check, watchdog and a fresh inverse.
func (s *Service) fleetRevertPlan(snap M, owner string, values M) (M, M, []M, error) {
	id := gs(values, "id")
	stale := E(fleetStale, 409)
	if len(values) != 1 || !serviceScopeRE.MatchString(id) {
		return nil, nil, nil, stale
	}
	realm := lanPeerRealm(snap)
	rows, e := s.readFleetChanges(realm)
	if e != nil {
		return nil, nil, nil, e
	}
	for _, r := range rows {
		if r.ID != id || r.Owner != owner {
			continue
		}
		want := r.Before
		switch r.Kind {
		case "settings", "routes":
			if !fleetNetObserved(snap, r.Expected) {
				return nil, nil, nil, stale
			}
			if _, combined := want["routes"]; r.Kind == "settings" && combined {
				view := s.fleetNetworkView(snap)
				if !fleetNetworkValid(view) {
					return nil, nil, nil, stale
				}
				rec := M{"realm": realm, "prefs_revision": policyRevision(gm(snap, "prefs")), "network_revision": view["revision"]}
				undo := M{"kind": "settings", "realm": realm}
				changes, err := s.fleetNetSettingsPlan(snap, view, "site_inverse", want, rec, undo)
				if err != nil || !netEqual(undo["after"], r.Before) || !netEqual(undo["before"], r.Expected) || s.fleetNetworkView(snap)["revision"] != view["revision"] {
					return nil, nil, nil, stale
				}
				return rec, undo, changes, nil
			}
			if r.Kind == "routes" {
				private := []string{}
				for _, prefix := range strList(want["routes"]) {
					if fleetNetPrivate(prefix) {
						private = append(private, prefix)
					}
				}
				want = M{"routes": private}
			}
		case "list":
			pub, err := s.publicConfig(snap)
			if err != nil || !slices.ContainsFunc(nativeMaps(pub["catalog"]), func(row M) bool {
				return fleetNetListID(row) == gs(want, "id") && policyRevision(row) == gs(r.Expected, "row")
			}) {
				return nil, nil, nil, stale
			}
		case "device", "devices", "policy":
			view := s.fleetNetworkView(snap)
			prior := s.lanCurrent()
			x := r.Expected
			if !fleetNetworkValid(view) || lanDynamic(prior) && gs(prior, "peer_realm") != realm ||
				policyRevision(fleetNetDeviceInput(prior)) != gs(x, "lan") || policyRevision(M{"primary": prior["public_primary"]}) != gs(x, "primary") ||
				!fleetNetBooleans(x, "accepted", "next_accept") || gb(gm(snap, "prefs"), "RouteAll") != gb(x, "next_accept") {
				return nil, nil, nil, stale
			}
			for _, k := range []string{"mode", "devices", "bridges", "subnets", "limits"} {
				if !netEqual(fleetNetDeviceInput(prior)[k], want[k]) {
					return nil, nil, nil, stale
				}
			}
			changes := []M{}
			for _, d := range r.Changes {
				if gs(d, "name") != "Принимать маршруты" {
					changes = append(changes, M{"name": d["name"], "before": d["after"], "after": d["before"]})
				}
			}
			rec := M{"realm": realm, "prefs_revision": policyRevision(gm(snap, "prefs")), "network_revision": view["revision"]}
			undo := M{"realm": realm, "kind": r.Kind}
			changes, err := s.fleetValidateLAN(snap, prior, want, rec, undo, changes)
			if err != nil {
				return nil, nil, nil, err
			}
			if undo["next_accept"] != x["accepted"] || s.fleetNetworkView(snap)["revision"] != view["revision"] {
				return nil, nil, nil, stale
			}
			return rec, undo, changes, nil
		default:
			return nil, nil, nil, stale
		}
		rec, undo, changes, err := s.fleetNetworkPlan(snap, M{"action": r.Kind, "values": want})
		if err == nil && (r.Kind == "settings" || r.Kind == "routes") && !netEqual(undo["after"], r.Before) {
			return nil, nil, nil, stale
		}
		return rec, undo, changes, err
	}
	return nil, nil, nil, stale
}
