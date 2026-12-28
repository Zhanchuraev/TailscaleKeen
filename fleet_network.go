package main

import (
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
)

func fleetNetDelta(name string, before, after bool) M {
	label := func(on bool) string {
		if on {
			return "Включено"
		}
		return "Выключено"
	}
	return M{"name": name, "before": label(before), "after": label(after)}
}

// A control request is a choice, never a local action record. Reconstruct
// all commands, targets, revision stamps and rollback material on this router.
func (s *Service) fleetNetworkPlan(snap, p M) (M, M, []M, error) {
	kind := gs(p, "action")
	values := gm(p, "values")
	if len(p) != 2 || len(values) == 0 {
		return nil, nil, nil, E(fleetNetInvalid)
	}
	view := s.fleetNetworkView(snap)
	if !fleetNetworkValid(view) {
		return nil, nil, nil, E(fleetStale, 409)
	}
	record := M{"realm": lanPeerRealm(snap), "prefs_revision": policyRevision(gm(snap, "prefs")), "network_revision": view["revision"]}
	undo := M{"realm": lanPeerRealm(snap), "kind": kind}
	var changes []M
	var err error
	switch kind {
	case "site":
		undo["kind"] = "settings"
		changes, err = s.fleetNetSettingsPlan(snap, view, kind, values, record, undo)
	case "settings", "routes":
		changes, err = s.fleetNetSettingsPlan(snap, view, kind, values, record, undo)
	case "list":
		changes, err = s.fleetNetListPlan(snap, view, values, record, undo)
	case "device", "devices", "policy", "group":
		if kind == "group" {
			values, err = fleetGroupSelection(s.lanCurrent(), values)
			if err != nil {
				return nil, nil, nil, err
			}
			undo["kind"] = "policy"
		}
		changes, err = s.fleetNetDevicePlan(snap, values, record, undo)
	default:
		return nil, nil, nil, E(fleetNetInvalid)
	}
	if err != nil {
		return nil, nil, nil, err
	}
	if len(changes) == 0 {
		return nil, nil, nil, E(fleetNetUnchanged)
	}
	if s.fleetNetworkView(snap)["revision"] != view["revision"] {
		return nil, nil, nil, E(fleetStale, 409)
	}
	return record, undo, changes, nil
}

func (s *Service) fleetNetworkApply(record M) error {
	snap, err := s.ts.snapshot(true)
	if err != nil {
		return err
	}
	if lanPeerRealm(snap) != gs(record, "realm") || s.fleetNetworkView(snap)["revision"] != record["network_revision"] {
		return E(fleetStale, 409)
	}
	switch gs(record, "action") {
	case "settings", "lan_access", "public_routes":
	default:
		return E(fleetNetInvalid)
	}
	if spec := gm(record, "site_spec"); spec != nil {
		patch, err := s.fleetSiteParams(snap, s.fleetNetworkView(snap), spec)
		if err != nil || !netEqual(patch, gm(record, "params")) {
			return E(fleetStale, 409)
		}
	}
	if values := gm(record, "policy_patch"); values != nil {
		patch, _, e := fleetPolicyPatch(s.lanCurrent(), snap, values)
		if e != nil || !netEqual(patch, gm(record, "params")) {
			return E(fleetStale, 409)
		}
	}
	defer s.ts.invalidate()
	if _, err = s.executePlan(record, func(string) {}); err != nil {
		return err
	}
	if gs(record, "action") == "lan_access" {
		actual := s.lanCurrent()
		if policyRevision(fleetNetDeviceInput(actual)) != gs(record, "lan_expected") || policyRevision(M{"primary": actual["public_primary"]}) != gs(record, "primary_revision") {
			return E(fleetStale, 409)
		}
	}
	if gs(record, "action") == "settings" {
		after, e := s.ts.snapshot(true)
		if e != nil {
			return e
		}
		if lanPeerRealm(after) != gs(record, "realm") || !fleetNetObserved(after, gm(record, "desired")) {
			return E(fleetStale, 409)
		}
	}
	return nil
}

// The journal belongs to the target alone and carries no server or device
// credentials. A missing controller connection is precisely when this path
// is needed. It requires the same local identity, not a responsive peer.
func (s *Service) fleetNetworkRestore(undo M) error {
	snap, err := s.ts.snapshot(true)
	if err != nil {
		return err
	}
	if gs(undo, "realm") != lanPeerRealm(snap) || idOf(gm(snap, "self")) == "" {
		return E(fleetStale, 409)
	}
	defer s.ts.invalidate()
	switch gs(undo, "kind") {
	case "settings", "routes":
		return s.fleetNetSettingsRestore(snap, undo)
	case "device", "devices", "policy":
		return s.fleetNetDeviceRestore(snap, undo)
	case "list":
		return s.fleetNetListRestore(snap, undo)
	}
	return E(fleetNetInvalid)
}

func fleetNetEditedPrefs(snap, view, values M) (M, error) {
	p := maps.Clone(values)
	touchesExit := false
	for k, v := range p {
		switch k {
		case "accept_dns", "accept_routes", "snat", "stateful":
		case "advertise_exit", "allow_lan":
			touchesExit = true
		case "exit_node":
			touchesExit = true
			id, ok := v.(string)
			if !ok || id != "" && (!lanPeerID.MatchString(id) || id == idOf(gm(snap, "self"))) {
				return nil, E(fleetNetInvalid)
			}
			continue
		default:
			return nil, E(fleetNetInvalid)
		}
		if _, ok := v.(bool); !ok {
			return nil, E(fleetNetInvalid)
		}
	}
	if !touchesExit {
		return p, nil
	}
	// Exit selection and copied flags are separate reviews and transactions.
	for k := range p {
		if k != "exit_node" && k != "allow_lan" && k != "advertise_exit" {
			return nil, E(fleetNetInvalid)
		}
	}
	if gb(view, "failover") {
		return nil, E(fleetNetExit)
	}
	if gb(p, "advertise_exit") {
		if gs(p, "exit_node") != "" || gb(p, "allow_lan") {
			return nil, E(fleetNetInvalid)
		}
		p["exit_node"] = ""
	} else if gs(p, "exit_node") != "" {
		if p["allow_lan"] == false {
			return nil, E(lanExitAccessRequired, 409)
		}
		p["allow_lan"] = true
		if gb(snap, "exit_advertised") {
			p["advertise_exit"] = false
		}
	}
	if p["exit_node"] == "" {
		if gb(p, "allow_lan") {
			return nil, E(fleetNetInvalid)
		}
		p["allow_lan"] = false
	} else if p["allow_lan"] == false {
		return nil, E(lanExitAccessRequired, 409)
	}
	return p, nil
}

func fleetNetEditedRoutes(snap, view, values M) (M, error) {
	raw, ok := netStrings(values["routes"])
	if !ok || raw == nil || len(values) != 1 || len(raw) > fleetNetLimit || gb(view, "routes_locked") {
		return nil, E(fleetNetRoutes)
	}
	_, retained := fleetNetRoutesOf(snap)
	prefixes := []netip.Prefix{}
	for _, v := range raw {
		if !fleetNetPrivate(v) {
			return nil, E(fleetNetRoutes)
		}
		prefix, _ := netip.ParsePrefix(v)
		for _, prev := range prefixes {
			if prev.Overlaps(prefix) {
				return nil, E(fleetNetRoutes)
			}
		}
		prefixes = append(prefixes, prefix)
	}
	all := append(retained, raw...)
	slices.Sort(all)
	return M{"routes": publicList(all)}, nil
}

func fleetNetRouteDelta(before, after []string) []M {
	var rows []M
	summarize := func(a, b []string) string {
		delta := []string{}
		set := routeSet(b)
		for _, ip := range a {
			if !set[ip] {
				delta = append(delta, ip)
			}
		}
		if len(delta) > 3 {
			return strings.Join(delta[:2], ", ") + " +" + strconv.Itoa(len(delta)-2)
		}
		return strings.Join(delta, ", ")
	}
	if removed := summarize(before, after); removed != "" {
		rows = append(rows, M{"name": "Снять с публикации", "before": removed, "after": "—"})
	}
	if added := summarize(after, before); added != "" {
		rows = append(rows, M{"name": "Опубликовать", "before": "—", "after": added})
	}
	return rows
}

func (s *Service) fleetNetSettingsPlan(snap, view M, kind string, values, record, undo M) ([]M, error) {
	var p M
	var err error
	if kind == "site" {
		p, err = s.fleetSiteParams(snap, view, values)
		record["site_spec"] = maps.Clone(values)
	} else if kind == "site_inverse" {
		p, err = fleetSiteInverse(snap, view, values)
	} else if kind == "routes" {
		p, err = fleetNetEditedRoutes(snap, view, values)
	} else {
		p, err = fleetNetEditedPrefs(snap, view, values)
	}
	if err != nil {
		return nil, err
	}
	if err = s.checkLANSettings(p, snap); err != nil {
		return nil, err
	}
	args, _, err := setArgs(p, snap)
	if err != nil {
		return nil, err
	}
	if len(args) == 0 {
		return nil, E(fleetNetUnchanged)
	}
	actual := fleetNetSettings(snap)
	actual["routes"] = publicLive(snap)
	before, after := M{}, M{}
	changes := []M{}
	labels := map[string]string{"accept_dns": "Принимать DNS", "accept_routes": "Принимать маршруты", "allow_lan": "Доступ к локальной сети", "advertise_exit": "Предлагать этот роутер как Exit Node", "snat": "SNAT", "stateful": "Фильтрация с учётом состояния"}
	for _, k := range sortedKeys(p) {
		if netEqual(p[k], actual[k]) {
			continue
		}
		before[k], after[k] = actual[k], p[k]
		switch k {
		case "routes":
			changes = append(changes, fleetNetRouteDelta(strList(actual[k]), strList(p[k]))...)
		case "exit_node":
			label := func(id string) string {
				if id == "" {
					return "Напрямую"
				}
				for _, row := range nativeMaps(view["exits"]) {
					if row["id"] == id && gs(row, "name") != "" {
						return gs(row, "name")
					}
				}
				return id
			}
			changes = append(changes, M{"name": "Exit Node", "before": label(gs(actual, k)), "after": label(gs(p, k))})
		default:
			changes = append(changes, fleetNetDelta(labels[k], gb(actual, k), gb(p, k)))
		}
	}
	record["action"] = "settings"
	record["params"] = p
	record["desired"] = after
	undo["before"], undo["after"] = before, after
	return changes, nil
}

func fleetNetObserved(snap, want M) bool {
	actual := fleetNetSettings(snap)
	actual["routes"] = publicLive(snap)
	for k, v := range want {
		if actual[k] == nil || !netEqual(actual[k], v) {
			return false
		}
	}
	return len(want) > 0
}

func (s *Service) fleetNetSettingsRestore(snap, undo M) error {
	before, after := gm(undo, "before"), gm(undo, "after")
	if fleetNetObserved(snap, before) {
		// A previous attempt could have restored preferences but stopped
		// before restoring the router's policy table.
		if _, exit := before["exit_node"]; exit {
			_, err := routerOp(s, "policy-sync", M{"has_exit": gs(before, "exit_node") != ""})
			return err
		}
		return nil
	}
	if !fleetNetObserved(snap, after) || !slices.Equal(sortedKeys(before), sortedKeys(after)) {
		return E(fleetStale, 409)
	}
	p := maps.Clone(before)
	for k := range p {
		switch k {
		case "accept_dns", "accept_routes", "snat", "stateful", "exit_node", "allow_lan", "advertise_exit":
		case "routes":
			p[k] = publicList(strList(before[k]))
		default:
			return E(fleetNetInvalid)
		}
	}
	// The old exit can disappear during the trial. The local API accepts
	// the saved stable ID without resolving it to a new (possibly reused) IP.
	if _, exit := p["exit_node"]; exit {
		if gb(readJSON(s.exitPath()), "enabled") {
			return E(fleetNetExit, 409)
		}
		policies, e := routerOp(s, "policy-list", M{})
		if e != nil {
			return e
		}
		patch := M{"ExitNodeID": p["exit_node"], "ExitNodeIP": ""}
		if v, ok := p["allow_lan"]; ok {
			patch["ExitNodeAllowLANAccess"] = v
			delete(p, "allow_lan")
		}
		if v, ok := p["advertise_exit"]; ok {
			routes := publicLive(snap)
			if v == true {
				routes = append(routes, "0.0.0.0/0", "::/0")
			}
			patch["AdvertiseRoutes"] = routes
			delete(p, "advertise_exit")
		}
		if e = localPatch(patch); e != nil {
			return e
		}
		delete(p, "exit_node")
		if _, e = routerOp(s, "policy-sync", M{"policies": policies, "has_exit": gs(before, "exit_node") != ""}); e != nil {
			return e
		}
	}
	if len(p) > 0 {
		// No routing-policy synchronization is needed for flags and advertised
		// prefixes. Restore these even if the native UI/NDMC is unavailable.
		args, _, e := setArgs(p, snap)
		if e != nil {
			return e
		}
		if len(args) > 0 {
			// A timeout may already have committed. Verify the actual preferences.
			_, _ = s.ts.run(25*time.Second, true, append([]string{"set"}, args...)...)
		}
	}
	fresh, e := s.ts.snapshot(true)
	if e != nil {
		return e
	}
	if lanPeerRealm(fresh) != gs(undo, "realm") || !fleetNetObserved(fresh, before) {
		return E(fleetStale, 409)
	}
	return nil
}
