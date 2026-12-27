package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func fleetNetDecoded(t *testing.T, v M) M {
	t.Helper()
	var m M
	if err := json.Unmarshal(jsonBytes(v), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestFleetNetworkEmpty(t *testing.T) {
	s := NewService(t.TempDir())
	snap := M{"prefs": M{}, "self": M{"ID": "node-a"}}
	view := fleetNetDecoded(t, s.fleetNetworkView(snap))
	if !fleetNetworkValid(view) {
		t.Fatal(view)
	}
	for _, k := range []string{"routes", "lists", "devices", "exits"} {
		if !netEqual(view[k], []any{}) {
			t.Fatal("expected empty array", k)
		}
	}
}

func TestFleetNetworkView(t *testing.T) {
	s, snap, _ := publicFixture(t)
	snap["peers"] = []M{{"ID": "phone", "HostName": "Phone", "ExitNodeOption": true, "Online": true}}
	writeTestJSON(t, filepath.Join(s.state, "lan-access.json"), modelLAN())
	view := s.fleetNetworkView(snap)
	if !fleetNetworkValid(view) || !fleetNetworkValid(fleetNetDecoded(t, view)) || len(nativeMaps(view["devices"])) != 2 || len(nativeMaps(view["exits"])) != 1 {
		t.Fatal(view)
	}
	if strings.Contains(string(jsonBytes(view)), "controller.test") || strings.Contains(string(jsonBytes(view)), "8.8.8.8") {
		t.Fatal("data outside projection")
	}
	peersOf(snap)[0]["Online"] = false
	if s.fleetNetworkView(snap)["revision"] != view["revision"] {
		t.Fatal("online status invalidated editor")
	}
	gm(snap, "prefs")["CorpDNS"] = true
	if s.fleetNetworkView(snap)["revision"] == view["revision"] {
		t.Fatal("missing change")
	}
	for _, bad := range []func(M){
		func(m M) { m["routes"] = []any{"0.0.0.0/0"} },
		func(m M) { m["settings"] = M{"ssh": true} },
		func(m M) { nativeMaps(m["exits"])[0]["name"] = "https://example.net" },
		func(m M) { m["lists"] = []any{5} },
		func(m M) { nativeMaps(m["devices"])[0]["id"] = "127.0.0.1" },
		func(m M) { m["debug"] = M{} },
	} {
		wire := fleetNetDecoded(t, view)
		bad(wire)
		if fleetNetworkValid(wire) {
			t.Fatal("accepted malformed reply", wire)
		}
	}
}
func TestFleetNetworkSettings(t *testing.T) {
	s, snap, _ := publicFixture(t)
	snap["peers"] = []M{{"ID": "phone", "HostName": "Phone", "ExitNodeOption": true, "Online": true, "TailscaleIPs": []string{"100.64.0.17"}}}
	plan := func(values M) (M, M, []M, error) {
		return s.fleetNetworkPlan(snap, M{"action": "settings", "values": values})
	}
	for _, p := range []M{{"ssh": true}, {"accept_routes": true}, {"shields_up": true}, {"accept_dns": "true"}, {"exit_node": "phone", "allow_lan": false}, {"exit_node": "phone", "advertise_exit": true}, {"exit_node": "phone", "accept_dns": true}, {"exit_node": "100.64.0.17"}, {"routes": []string{"192.168.10.0/24"}}} {
		if _, _, _, err := plan(p); err == nil {
			t.Fatal("unsafe or empty action", p)
		}
	}
	rec, undo, changes, e := plan(M{"exit_node": "phone"})
	if e != nil || len(changes) != 3 || gm(rec, "params")["allow_lan"] != true || gm(rec, "params")["advertise_exit"] != false || gm(undo, "before")["advertise_exit"] != true {
		t.Fatal(rec, undo, changes, e)
	}
	rec, undo, changes, e = plan(M{"snat": false, "accept_dns": true})
	if e != nil || len(changes) != 2 || len(gm(undo, "before")) != 2 || !fleetNetObserved(snap, gm(undo, "before")) || !fleetChangesSafe(changes) {
		t.Fatal(rec, undo, e)
	}
	writeTestJSON(t, s.exitPath(), M{"enabled": true})
	if _, _, _, err := plan(M{"exit_node": "phone"}); err == nil {
		t.Fatal("changed the exit with failover enabled")
	}
}
func TestFleetNetworkPrivateRoutes(t *testing.T) {
	s, snap, _ := publicFixture(t)
	plan := func(values any) (M, M, []M, error) {
		return s.fleetNetworkPlan(snap, M{"action": "routes", "values": M{"routes": values}})
	}
	for _, bad := range []any{nil, []any{"0.0.0.0/0"}, []any{"::/0"}, []any{"10.0.0.0/7"}, []any{"192.168.1.1/24"}, []any{"10.0.0.0/8", "10.20.0.0/16"}, []any{"8.8.8.8/32"}, []any{"fd7a:115c:a1e0::/48"}} {
		if _, _, _, err := plan(bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	rec, undo, changes, e := plan([]any{"fd00:123::/64", "10.1.0.0/24"})
	if e != nil || !fleetChangesSafe(changes) || !slices.Equal(strList(gm(rec, "params")["routes"]), []string{"10.1.0.0/24", "8.8.8.8/32", "fd00:123::/64"}) || !fleetNetObserved(snap, gm(undo, "before")) {
		t.Fatal(rec, changes, e)
	}
	rec, _, _, e = plan([]any{})
	if e != nil || !slices.Equal(strList(gm(rec, "params")["routes"]), []string{"8.8.8.8/32"}) {
		t.Fatal(rec, e)
	}
}
func TestFleetNetworkDeviceIsolation(t *testing.T) {
	lan := modelLAN()
	lan["public_groups"] = []M{modelGroup("Home", "selected", modelMACA)}
	if err := lanApplyGroups(lan); err != nil {
		t.Fatal(err)
	}
	initial := policyRevision(lan)
	if _, _, e := fleetNetDevicePatch(lan, M{"id": testHostA, "external": false}); e == nil {
		t.Fatal("group bypass")
	}
	if _, _, e := fleetNetDevicePatch(lan, M{"id": "192.168.9.9 02:00:00:00:09:09", "mode": "all"}); e == nil {
		t.Fatal("not enrolled")
	}
	p, changes, e := fleetNetDevicePatch(lan, M{"id": testHostB, "mode": "deny"})
	if e != nil || !fleetChangesSafe(changes) {
		t.Fatal(e, changes)
	}
	next, e := lanNormalize(p)
	if e != nil || lanDeviceMode(next, testHostB) != "deny" || lanDeviceMode(next, testHostA) != "manual" || gs(gm(next, "group_matches"), testHostA) != "Home" || initial != policyRevision(lan) {
		t.Fatal(next, e)
	}
	p, _, e = fleetNetDevicePatch(lan, M{"id": testHostB, "external": false})
	if e != nil || !netEqual(gm(p, "public_sources")[testHostB], []string{}) || lanDeviceMode(p, testHostB) != "all" {
		t.Fatal(p, e)
	}
}
func TestFleetNetworkListRollbackState(t *testing.T) {
	s, snap, cfg := publicFixture(t)
	row := sampleList("News/Media", "system", "8.8.8.8/32")
	cfg["catalog"] = []any{row}
	cfg["entries"] = row["entries"]
	writeTestJSON(t, s.publicPath(snap), cfg)
	req := M{"action": "list", "values": M{"id": fleetNetListID(row), "enabled": false}}
	rec, undo, changes, e := s.fleetNetworkPlan(snap, req)
	if e != nil || !fleetChangesSafe(changes) || !slices.Equal(strList(rec["route_desired"]), []string{"192.168.10.0/24"}) {
		t.Fatal(rec, changes, e)
	}
	if !slices.ContainsFunc(changes, func(row M) bool {
		return gs(row, "name") == "Снять с публикации" && gs(row, "before") == "8.8.8.8/32"
	}) {
		t.Fatal("remote list preview omitted affected prefixes", changes)
	}
	undo = fleetNetDecoded(t, undo)
	if e = s.fleetNetListRestore(snap, undo); e != nil {
		t.Fatal("already rolled back", e)
	}
	forward := fleetNetDecoded(t, gm(undo, "prior"))
	forward["pending"] = M{"before": undo["routes"], "after": undo["desired"], "owned": undo["owned"]}
	if !fleetNetListReceipt(forward, undo) {
		t.Fatal("interrupted apply")
	}
	for _, state := range []M{gm(rec, "route_after"), gm(undo, "prior")} {
		reverse := fleetNetDecoded(t, state)
		reverse["owned"] = undo["owned"]
		reverse["pending"] = M{"before": undo["desired"], "after": undo["routes"], "owned": cfg["owned"]}
		if !fleetNetListReceipt(fleetNetDecoded(t, reverse), undo) {
			t.Fatal("interrupted rollback")
		}
		reverse["realm"] = "other"
		if fleetNetListReceipt(reverse, undo) {
			t.Fatal("ignored different base")
		}
	}
	cfg["pending"] = M{"before": publicLive(snap), "after": []string{"192.168.0.0/16"}, "owned": []string{}}
	writeTestJSON(t, s.publicPath(snap), cfg)
	if e = s.fleetNetListRestore(snap, undo); e == nil {
		t.Fatal("overwrote a different journal")
	}
}
func TestFleetNetworkRecoveryOffline(t *testing.T) {
	s := NewService(t.TempDir())
	s.ts.bin = filepath.Join(s.state, "client")
	script := "#!/bin/sh\ncd \"$(dirname \"$0\")\" || exit 3\ncase \"$*\" in\n" +
		"'status --json') echo '{\"BackendState\":\"Running\",\"Self\":{\"ID\":\"node-a\",\"Online\":false}}' ;;\n" +
		"'debug prefs') cat client.json ;;\n" +
		"'set --accept-dns=false') echo '{\"ControlURL\":\"https://unit.example\",\"CorpDNS\":false}' > client.json; echo once >> attempts;exit 1;;\n" +
		"*) exit 7;;esac\n"
	if e := os.WriteFile(s.ts.bin, []byte(script), 0700); e != nil {
		t.Fatal(e)
	}
	prefs := M{"ControlURL": "https://unit.example", "CorpDNS": false}
	writeTestJSON(t, filepath.Join(s.state, "client.json"), prefs)
	snap, e := s.ts.snapshot(true)
	if e != nil {
		t.Fatal(e)
	}
	_, undo, _, e := s.fleetNetworkPlan(snap, M{"action": "settings", "values": M{"accept_dns": true}})
	if e != nil {
		t.Fatal(e)
	}
	undo = fleetNetDecoded(t, undo)
	prefs["CorpDNS"] = true
	prefs["ControlURL"] = "https://other.example"
	writeTestJSON(t, filepath.Join(s.state, "client.json"), prefs)
	if s.fleetNetworkRestore(undo) == nil {
		t.Fatal("wrong network")
	}
	prefs["ControlURL"] = "https://unit.example"
	writeTestJSON(t, filepath.Join(s.state, "client.json"), prefs)
	for range 2 {
		if e = s.fleetNetworkRestore(undo); e != nil {
			t.Fatal(e)
		}
	}
	b, e := os.ReadFile(filepath.Join(s.state, "attempts"))
	if e != nil || string(b) != "once\n" {
		t.Fatal("non-idempotent recovery", e)
	}
}
