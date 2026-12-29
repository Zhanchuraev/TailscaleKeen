package main

import (
	"context"
	"testing"
)

func TestEightListRankingGuards(t *testing.T) {
	r := probeRule{Key: "site", Primary: "main", Backup: "two", Others: []string{"three", "four"}, Smart: true, Host: "example.org"}
	if !r.eligible([]string{"two", "three", "four"}) || r.eligible(nil) || r.eligible([]string{"two", "three"}) {
		t.Fatal("grants")
	}
	bad := r
	bad.Others = []string{"two"}
	if bad.allowed(nil) {
		t.Fatal("duplicate")
	}
	times := r.measure(context.Background(), func(_ context.Context, id, host string) routeTiming {
		if host != r.Host {
			return routeTiming{}
		}
		return routeTiming{"ok", map[string]int64{"main": 500, "two": 370, "three": 160, "four": 190}[id]}
	})
	h := r.step(sourceHealth{}, times, 500)
	if h.Switched || h.Challenger != "three" {
		t.Fatal(h)
	}
	times["four"] = routeTiming{"ok", 60}
	h = r.step(h, times, 590)
	if h.Switched {
		t.Fatal("alternating winners")
	}
	h = r.step(h, times, 680)
	if !h.Switched || h.Selected != "four" {
		t.Fatal(h)
	}
	if r.step(h, times, 1050).Switched {
		t.Fatal("stale comparison")
	}
	times["main"] = routeTiming{"unknown", 0}
	if r.step(h, times, 770).Switched {
		t.Fatal("unknown primary")
	}
	times["main"] = routeTiming{"failed", 50}
	r.Smart = false
	h = r.step(sourceHealth{}, times, 970)
	if h.Switched {
		t.Fatal("too soon")
	}
	h = r.step(h, times, 1060)
	if h.Selected != "two" {
		t.Fatal("availability must respect order", h)
	}
	times = r.measureGranted(context.Background(), []string{"three"}, func(_ context.Context, id, host string) routeTiming {
		if id == "main" {
			return routeTiming{"failed", 32}
		}
		if id != "three" {
			t.Errorf("called a revoked peer %q", id)
		}
		return routeTiming{"ok", 100}
	})
	h = r.step(h, times, 1150)
	h = r.step(h, times, 1240)
	if h.Selected != "three" || times["two"].State != "unknown" {
		t.Fatal("remaining backup", h)
	}
}
func TestEightGroupChoiceGrantsAndDrift(t *testing.T) {
	const dst = "10.44.0.0/24"
	key := choiceKey(dst, "192.168.10.3", "br0")
	mac := "02:00:00:00:00:03"
	k := dst + "|Team A"
	cfg := choiceState{Realm: "one", LAN: map[string]choiceClient{}, Groups: map[string]choiceGroup{k: {choicePreference{"zt", "zt0"}, "10.44.0.5", false, "", choiceMonitor{}}}}
	group := M{"192.168.10.3 " + mac: "Team A"}
	v := &choiceScan{realm: "one", eligible: map[string]string{dst: "zt0"}, grants: map[string]string{}, lan: M{"group_matches": group}}
	if !cfg.validClients() || len(cfg.desired(v)) != 0 {
		t.Fatal("cannot create LAN access")
	}
	v.grants[key] = mac
	if cfg.desired(v)[key] != "zt" {
		t.Fatal("new member")
	}
	cfg.Owned = map[string]string{key: "ts"}
	delete(v.eligible, dst)
	row := cfg.groupInfo(v)[0]
	if !gb(row, "held") || gb(row, "inactive") {
		t.Fatal("active backup must not be removed", row)
	}
	v.eligible[dst] = "zt0"
	cfg.Owned = nil
	cfg.Trial = &choiceTrial{Group: "Team A", Prefix: dst, Clients: cfg.members(v, dst, "Team A"), Next: choicePreference{"ts", "zt0"}, Target: "10.44.0.5"}
	if !cfg.stableTrial(v) || cfg.desired(v)[key] != "ts" {
		t.Fatal("preview")
	}
	group["192.168.10.3 "+mac] = "Other"
	if cfg.stableTrial(v) {
		t.Fatal("membership changed")
	}
	cfg.Trial = nil
	if len(cfg.desired(v)) > 0 {
		t.Fatal("member left")
	}
	group["192.168.10.3 "+mac] = "Team A"
	cfg.LAN[key] = choiceClient{choicePreference{"ts", "zt0"}, mac, "10.44.0.4", false, "", choiceMonitor{}}
	if cfg.desired(v)[key] != "ts" || len(cfg.members(v, dst, "Team A")) != 0 {
		t.Fatal("explicit client preference")
	}
	v.realm = "other"
	if len(cfg.desired(v)) > 0 {
		t.Fatal("wrong network")
	}
}
func TestEightPairedSitesPreserveForeignRoutes(t *testing.T) {
	const a, b = "192.168.22.0/24", "192.168.33.0/24"
	if fleetSiteNetworks(a, a) || fleetSiteNetworks(a, "192.168.22.128/25") || fleetSiteNetworks(a, "8.8.8.0/24") || fleetSiteNetworks(a, "0.0.0.0/0") {
		t.Fatal("unsafe pair")
	}
	live := []string{"0.0.0.0/0", "::/0", "8.8.8.8/32", "10.3.2.0/24"}
	snap := M{"prefs": M{"AdvertiseRoutes": live}}
	v := routingView{Mode: "site", Local: a, Remote: b}
	patch, err := fleetSiteEdit(snap, M{}, v, "other")
	if err != nil || !gb(patch, "accept_routes") || patch["snat"] != false || !netEqual(patch["routes"], []string{"10.3.2.0/24", a, "8.8.8.8/32"}) {
		t.Fatal(err, patch)
	}
	prior := M{"routes": publicLive(snap), "snat": true, "accept_routes": false}
	next := M{"prefs": M{"AdvertiseRoutes": patch["routes"]}}
	if got, e := fleetSiteInverse(next, M{}, prior); e != nil || !netEqual(got, prior) {
		t.Fatal(e, got)
	}
	if _, e := fleetSiteEdit(snap, M{"routes_locked": true}, v, "other"); e == nil {
		t.Fatal("locked routes")
	}
	if _, e := fleetNetEditedPrefs(snap, M{}, prior); e == nil {
		t.Fatal("raw combined request")
	}
	v.Groups = []routingGroup{{Prefix: b, Sources: []routingSource{{Kind: "peer", ID: "third"}}}}
	if _, e := fleetSiteEdit(snap, M{}, v, "other"); e == nil {
		t.Fatal("other subnet router")
	}
}
