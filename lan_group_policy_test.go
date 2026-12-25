package main

import (
	"slices"
	"strings"
	"testing"
)

func publicGroupRule(scope, source string, members ...string) M {
	return M{"name": "Group", "scope": scope, "members": append([]string{}, members...), "sources": []string{source}, "lists": M{}}
}

func TestLANGroupPolicyEnrollmentAndRecovery(t *testing.T) {
	n := testNet(t)
	const original, group, private = "1.1.1.1/32", "8.8.8.8/32", "10.55.0.0/16"
	snap := peerLANSnapshot("original", original)
	snap["peers"] = append(peersOf(snap), peersOf(peerLANSnapshot("group", group, "10.88.0.0/16", "0.0.0.0/0", "::/0"))...)
	p := externalLANParams("manual", "original")
	p["subnets"] = []string{private}
	p["grants"] = M{testHostA: []string{private}}
	p["limits"] = M{testHostA: M{"protocol": "tcp", "ports": "443"}}
	first, err := n.lanWanted(p, snap, lanOff())
	if err != nil {
		t.Fatal(err)
	}
	rule := publicGroupRule("all", "group")
	p["public_groups"] = []M{rule}
	withGroup, err := n.lanWanted(p, snap, first)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(lanPeerDestinations(withGroup, testHostA), []string{group}) || !netEqual(first["limits"], withGroup["limits"]) || !netEqual(first["grants"], withGroup["grants"]) || len(lanSources(withGroup)) != 1 {
		t.Fatal("group changed other permissions or included neighbours")
	}
	writeTestJSON(t, n.path("lan-access.json"), withGroup)
	loaded := n.lanCurrent()
	editor := lanEditorPolicy(loaded)
	if lanRevision(withGroup) != lanRevision(loaded) || lanRevision(first) == lanRevision(loaded) || !netEqual(editor["public_sources"], first["public_sources"]) || editor["group_base"] != nil || gs(gm(editor, "group_matches"), testHostA) != "Group" {
		t.Fatal("editor lost its original sources or leaked internal fields")
	}
	// Only adding B to the authorized list should enrol it.
	p["bridges"] = []string{"br0", "br1"}
	p["devices"] = []string{testHostA, testHostB}
	gm(p, "device_modes")[testHostB] = "manual"
	gm(p, "grants")[testHostB] = []string{}
	next, err := n.lanWanted(p, snap, loaded)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(lanPeerDestinations(next, testHostB), []string{group}) || lanDevBridge(next, testHostB) != "br1" || len(strList(lanGrants(next)[testHostB])) != 0 || lanPublicGrants(next)[testHostB] != 1 {
		t.Fatal("new client should only receive the group's external subscription")
	}
	body, err := n.lanPayload(next, loaded)
	if err != nil || !strings.Contains(body, "--dport 443") || !strings.Contains(body, "-i br1 -s 192.0.2.66") || strings.Contains(body, "10.88.") || strings.Contains(body, "1.1.1.1") {
		t.Fatalf("bad firewall expansion: %v %s", err, body)
	}
	rule["scope"], rule["members"] = "except", []string{"02:00:00:00:00:02"}
	except, err := n.lanWanted(p, snap, next)
	if err != nil || len(lanPeerDestinations(except, testHostB)) != 0 || len(lanPeerDestinations(except, testHostA)) != 1 {
		t.Fatalf("exclusion: %v", err)
	}
	gm(p, "device_modes")[testHostB] = "deny"
	rule["scope"], rule["members"] = "all", []string{}
	deny, err := n.lanWanted(p, snap, except)
	if err != nil || len(lanPeerDestinations(deny, testHostB)) != 0 || gm(deny, "group_matches")[testHostB] != nil {
		t.Fatalf("deny: %v", err)
	}
	delete(p, "public_groups")
	if _, err = n.lanWanted(p, snap, deny); err == nil {
		t.Fatal("stale editor could erase groups")
	}
	p["public_groups"] = []M{}
	restored, err := n.lanWanted(p, snap, deny)
	if err != nil || !slices.Equal(lanPeerDestinations(restored, testHostA), []string{original}) || restored["group_base"] != nil || restored["public_groups"] != nil {
		t.Fatalf("individual sources not restored: %v", err)
	}
}

func TestLANGroupPolicySourcesAndPreview(t *testing.T) {
	n := testNet(t)
	snap := peerLANSnapshot("source", "8.8.8.8/32")
	p := deviceLANParams("manual")
	rule := publicGroupRule("selected", "source", "02:00:00:00:00:02")
	p["public_groups"] = []M{rule}
	initial, err := n.lanWanted(p, snap, lanOff())
	if err != nil || len(lanActiveSubnets(initial)) > 0 {
		t.Fatal("inactive group", err)
	}
	for _, id := range []string{"unknown", "self"} {
		rule["sources"] = []string{id}
		if _, err = n.lanWanted(p, snap, initial); err == nil {
			t.Fatal("inactive group bypassed source checks")
		}
	}
	rule["name"], rule["sources"] = "Renamed", []string{"source"}
	renamed, err := n.lanWanted(p, snap, initial)
	if err != nil {
		t.Fatal(err)
	}
	visible := 0
	lanGroupPreview(initial, renamed, snap, func(k string, before, after any) {
		if !netEqual(before, after) {
			visible++
		}
	})
	if visible != 1 || lanRevision(initial) == lanRevision(renamed) {
		t.Fatal("inactive group edit missing from preview or revision")
	}
	rule["scope"], rule["members"] = "all", []string{}
	p["public_sources"] = M{testHostA: []string{"unknown"}}
	if _, err = n.lanWanted(p, snap, renamed); err == nil {
		t.Fatal("hidden base bypassed validation")
	}
	delete(p, "public_sources")
	c, err := n.lanWanted(p, snap, renamed)
	if err != nil {
		t.Fatal(err)
	}
	other := peerLANSnapshot("other", "8.8.8.8/32")
	without, err := n.lanWanted(p, other, c)
	if err != nil || len(lanActiveSubnets(without)) != 0 {
		t.Fatal("group followed replacement source", err)
	}
	gm(other, "prefs")["ControlURL"] = "https://other.example"
	if _, err = n.lanWanted(p, other, without); err == nil {
		t.Fatal("cross-realm assignment")
	}
}
