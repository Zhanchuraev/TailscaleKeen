package main

import (
	"bytes"
	"os"
	"testing"
	"time"

	"tailscalekeen/internal/peerfeed"
)

func TestFleetChangeArchive(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	realm := lanPeerRealm(snap)
	path := s.fleetChangesPath(realm)
	page := s.fleetChangePage(realm, "node9")
	if !page.valid() || len(page.Items) != 0 || page.Unavailable || fileExists(path) {
		t.Fatal("reading created an archive")
	}
	_, undo, changes, e := s.fleetNetworkPlan(snap, M{"action": "settings", "values": M{"accept_dns": true}})
	if e != nil {
		t.Fatal(e)
	}
	undo["history_changes"] = changes
	trial := &fleetTrial{Realm: realm, Owner: "node9", Action: "settings", Undo: undo}
	now := time.Now()
	for i := 0; i <= fleetChangesLimit; i++ {
		if err := s.rememberFleetChange(trial, now.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("unsafe archive", err)
	}
	reopened := NewService(s.state)
	page = reopened.fleetChangePage(realm, "node9")
	if !page.valid() || len(page.Items) != fleetChangesLimit || page.Items[0].At != now.Unix()+fleetChangesLimit || bytes.Contains(jsonBytes(page), []byte("accept_dns")) {
		t.Fatal("unexpected history page")
	}
	if len(s.fleetChangePage(realm, "123").Items) != 0 {
		t.Fatal("other administrator's history")
	}
	values := M{"id": page.Items[0].ID}
	if _, _, _, err := s.fleetRevertPlan(snap, "node9", values); err == nil {
		t.Fatal("changed settings")
	}
	gm(snap, "prefs")["CorpDNS"] = true
	if _, _, _, err := s.fleetRevertPlan(snap, "123", values); err == nil {
		t.Fatal("foreign owner")
	}
	if _, _, _, err := s.fleetRevertPlan(snap, "node9", M{"id": values["id"], "accept_dns": false}); err == nil {
		t.Fatal("unsolicited fields")
	}
	rec, inverse, preview, err := s.fleetRevertPlan(snap, "node9", values)
	if err != nil || gm(rec, "params")["accept_dns"] != false || gm(inverse, "before")["accept_dns"] != true || len(preview) != 1 || preview[0]["before"] != changes[0]["after"] || s.fleetTrialActive() {
		t.Fatal("invalid inverse", err)
	}
	rows, err := s.readFleetChanges(realm)
	if err != nil {
		t.Fatal(err)
	}
	rows[0].Before["accept_dns"] = true
	if err = writeJSON(path, rows); err != nil {
		t.Fatal(err)
	}
	page = s.fleetChangePage(realm, "node9")
	if !page.valid() || !page.Unavailable || len(page.Items) != 0 {
		t.Fatal("modified archive")
	}
	if _, _, _, err = s.fleetRevertPlan(snap, "node9", values); err == nil {
		t.Fatal("unverified inverse")
	}
}

func TestFleetGroupRetainsFilters(t *testing.T) {
	lan := modelLAN()
	group := modelGroup("Home", "selected", modelMACA)
	group["sources"] = []string{"home", "office"}
	group["lists"] = M{"home": []string{peerfeed.Key("Test")}}
	group["dns"] = true
	lan["public_groups"] = []M{group}
	if err := lanApplyGroups(lan); err != nil {
		t.Fatal(err)
	}
	before := policyRevision(lan)
	choice := M{"name": "Home", "sources": []string{"home"}, "dns": true}
	patch, e := fleetGroupSelection(lan, choice)
	if e != nil || !netEqual(gm(patch, "policy")["lists"], group["lists"]) || !netEqual(patch["ids"], []string{testHostA}) {
		t.Fatal("lost filter or members", e)
	}
	for _, bad := range []M{
		{"name": "Home", "sources": []string{"office"}, "dns": true},
		{"name": "Home", "sources": []string{"unknown"}, "dns": false},
		{"name": "Home", "sources": []string{"home"}, "dns": false, "lists": M{}},
		{"name": "Home", "sources": []string{}, "dns": false, "ids": []string{testHostB}},
	} {
		if _, err := fleetGroupSelection(lan, bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	if policyRevision(lan) != before {
		t.Fatal("preview edited group")
	}
	nativeMaps(lan["public_groups"])[0]["scope"] = "all"
	if _, err := fleetGroupSelection(lan, choice); err == nil {
		t.Fatal("broad group")
	}
}
