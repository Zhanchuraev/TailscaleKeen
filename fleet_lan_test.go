package main

import (
	"slices"
	"testing"
	"time"

	"tailscalekeen/internal/peerfeed"
)

func TestFleetLocalTrialScope(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	realm := lanPeerRealm(snap)
	target := M{"realm": realm, "source": "123"}
	view, err := s.fleetControlView(t.Context(), target)
	if err != nil || gm(view, "network")["access"] == nil {
		t.Fatal(err)
	}
	plan := M{"action": "fleet-control", "params": M{"realm": realm, "source": "123", "action": "settings", "revision": view["revision"], "values": M{"accept_dns": true}}}
	if _, err = s.plan(plan); err != nil {
		t.Fatal(err)
	}
	ticket := s.fleet.control.ticket
	if ticket == nil || ticket.source != "123" || ticket.undo == nil || s.fleetTrialActive() {
		t.Fatal("missing dry run")
	}
	cmd := fleetControlCommand{Step: "apply", ID: ticket.id}
	if _, err = s.fleetLocalControl("123", realm, "100.65.0.19", cmd); err == nil {
		t.Fatal("changed IP")
	}
	q := fleetRequest{Protocol: fleetProtocol, Source: "123", Target: "123", Op: "control", Nonce: randHex(16), Control: &cmd}
	if q.valid() {
		t.Fatal("self allowed on peer transport")
	}
	trial := &fleetTrial{ID: ticket.id, Owner: "123", Realm: realm, Action: "settings", Until: time.Now().Unix() + 120, Undo: ticket.undo}
	if err = s.beginFleetTrial(trial); err != nil {
		t.Fatal(err)
	}
	decision := M{"realm": realm, "source": "123", "decision": "confirm", "id": randHex(16)}
	if _, err = s.fleetDecision(t.Context(), decision); err == nil || !s.fleetTrialActive() {
		t.Fatal("foreign ticket")
	}
	decision["id"] = ticket.id
	if _, err = s.fleetDecision(t.Context(), decision); err != nil || s.fleetTrialActive() {
		t.Fatal("confirm", err)
	}
	if _, err = s.fleetDecision(t.Context(), decision); err == nil {
		t.Fatal("replay")
	}
	trial.Until = time.Now().Unix() - 1
	if err = s.beginFleetTrial(trial); err != nil {
		t.Fatal(err)
	}
	if _, err = s.fleetDecision(t.Context(), decision); err == nil {
		t.Fatal("expired confirm")
	}
	s.recoverFleetTrial(time.Now())
	if s.fleetTrialActive() {
		t.Fatal("abandoned trial")
	}
}

func TestFleetBatchIsolation(t *testing.T) {
	lan := modelLAN()
	both := []string{testHostA, testHostB}
	keys := M{"home": []string{peerfeed.Key("Test")}}
	lan["public_sources"] = M{testHostA: []string{"home"}, testHostB: []string{"home"}}
	lan["public_lists"] = M{testHostA: keys, testHostB: keys}
	before := policyRevision(lan)
	for _, bad := range []M{
		{"ids": []string{testHostA, testHostA}, "dns": true},
		{"ids": []string{testHostA, "other"}, "mode": "deny"},
		{"ids": both, "external": true},
		{"ids": both, "dns": true, "mode": "deny"},
		{"ids": both, "mode": "peers"},
		{"ids": both, "dns": "1"},
	} {
		if _, _, err := fleetBatchPatch(lan, bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	p, changes, err := fleetBatchPatch(lan, M{"ids": both, "dns": true})
	if err != nil || len(changes) != 2 || !slices.Equal(strList(p["public_dns"]), netUnique(both)) || !netEqual(p["public_lists"], lan["public_lists"]) {
		t.Fatal("DNS", err, p)
	}
	p, changes, err = fleetBatchPatch(lan, M{"ids": both, "mode": "deny"})
	if err != nil || !lanDenyOnly(p) || len(gm(p, "public_lists")) != 0 || !fleetChangesSafe(changes) || policyRevision(lan) != before {
		t.Fatal("batch", err, p)
	}
}

func TestFleetPortablePolicy(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	lan := modelLAN()
	name := "Office"
	group := modelGroup(name, "selected", modelMACA)
	group["sources"] = []string{"node9"}
	group["lists"] = M{"node9": []string{peerfeed.Key("Test")}}
	group["dns"] = true
	lan["public_groups"] = []M{group}
	if err := lanApplyGroups(lan); err != nil {
		t.Fatal(err)
	}
	share := fleetNetDecoded(t, fleetLANAccess(lan))
	if !fleetLANAccessValid(share, fleetNetDevices(lan)) {
		t.Fatal("projection", share)
	}
	policy := nativeMaps(share["policies"])[0]
	if policy["members"] != nil || policy["scope"] != nil {
		t.Fatal("imported selector")
	}
	dst := modelLAN()
	before := policyRevision(dst)
	params := M{"policy": policy, "ids": []string{testHostB}}
	p, changes, err := fleetPolicyPatch(dst, snap, params)
	if err != nil || !fleetChangesSafe(changes) || policyRevision(dst) != before {
		t.Fatal(err, changes)
	}
	next, err := lanNormalize(p)
	if err != nil || gs(gm(next, "group_matches"), testHostB) != name || gm(next, "group_matches")[testHostA] != nil || !slices.Equal(strList(next["public_dns"]), []string{testHostB}) {
		t.Fatal(err, next)
	}
	params["ids"] = []string{testHostA}
	if _, _, err = fleetPolicyPatch(next, snap, params); err == nil {
		t.Fatal("changed membership")
	}
	policy["members"] = []string{modelMACA}
	if fleetLANAccessValid(share, fleetNetDevices(lan)) {
		t.Fatal("selector in remote policy")
	}
	delete(policy, "members")
	policy["sources"] = []string{"missing"}
	policy["lists"] = M{}
	policy["dns"] = false
	if _, _, err = fleetPolicyPatch(dst, snap, params); err == nil {
		t.Fatal("unknown peer")
	}
}
