package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/netip"
	"testing"
)

func TestFleetExtraGrants(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	g := fleetGrant{ID: "node9", Role: "admin"}
	acl := fleetAccess{lanPeerRealm(snap), []fleetGrant{g}}
	if bytes.Contains(jsonBytes(acl), []byte("extras")) {
		t.Fatal("legacy access file changed")
	}
	path := s.fleetPath(acl.Realm)
	if err := writeJSON(path, acl); err != nil {
		t.Fatal(err)
	}
	prior, _ := s.fleetAccess(snap)
	next := M{"id": g.ID, "role": g.Role, "extras": M{"publish": true}}
	p := M{"revision": acl.revision(), "grants": []M{next}}
	if _, _, e := s.fleetChange(p, snap); e == nil {
		t.Fatal("links require file access")
	}
	next["extras"] = M{"services": true, "files": true, "publish": true, "probe": true}
	_, updated, e := s.fleetChange(p, snap)
	if e != nil || prior.revision() == updated.revision() || updated.extras(g.ID) != fleetLocalExtras {
		t.Fatal("explicit grant", e)
	}
	preview := M{}
	if e := s.planFleetAccess(p, snap, preview); e != nil || !bytes.Contains(jsonBytes(preview), []byte("Taildrop")) {
		t.Fatal("missing grant in preview", e)
	}
	if err := writeJSON(path, updated); err != nil {
		t.Fatal(err)
	}
	if _, _, e := s.fleetChange(p, snap); e == nil {
		t.Fatal("stale revision accepted")
	}
	if _, _, e := s.fleetChange(M{"revision": updated.revision(), "grants": acl.Grants}, snap); e != nil {
		t.Fatal("unable to revoke", e)
	}
}

func TestFleetExtraJournalFiltering(t *testing.T) {
	s := NewService(t.TempDir())
	realm := monitorRealm(shareTestCLI(t, s))
	s.event("fleet_link_create", M{"realm": realm, "path": "private-name"})
	s.event("fleet_link_revoke", M{"realm": "other"})
	s.event("fleet_wake", M{"realm": realm, "source": "private-name"})
	s.event("fleet_install", M{"realm": realm, "source": "private-name"})
	s.event("fleet_wake", M{"realm": "other"})
	s.event("other_event", M{"realm": realm})
	rows := s.fleetJournalRows(realm, true)
	if len(rows) != 3 || gs(rows[0], "event") != "fleet_install" || gs(rows[1], "event") != "fleet_wake" || gs(rows[2], "event") != "fleet_link_create" || bytes.Contains(jsonBytes(rows), []byte("private-name")) || len(s.fleetAuditRows(realm)) != 0 {
		t.Fatal("journal scope, redaction or legacy response")
	}
}

func TestFleetExtraIdentity(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	acl := fleetAccess{lanPeerRealm(snap), []fleetGrant{{ID: "node9", Role: "admin"}}}
	save := func() {
		if err := writeJSON(s.fleetPath(acl.Realm), acl); err != nil {
			t.Fatal(err)
		}
	}
	save()
	remote, local := netip.MustParseAddrPort("100.65.0.18:5599"), netip.MustParseAddrPort("100.65.0.17:8092")
	q := fleetRequest{Protocol: fleetProtocol, Source: "node9", Target: "123", Op: "summary", Nonce: randHex(16)}
	ctx := context.WithValue(t.Context(), fleetExtrasKey{}, true)
	ask := func(ctx context.Context, revoke bool) fleetReply {
		seen := 0
		out := s.answerFleet(ctx, q, remote, local, func(context.Context, string) string {
			seen++
			if seen == 2 && revoke {
				acl.Grants[0].Extras = fleetExtras{}
				save()
			}
			return q.Source
		})
		var v fleetReply
		if out.status != 200 || json.Unmarshal(out.body, &v) != nil || !v.valid(q) {
			t.Fatalf("invalid response %d", out.status)
		}
		return v
	}
	if v := ask(t.Context(), false); v.Extras != nil {
		t.Fatal("unnegotiated schema")
	}
	if v := ask(ctx, false); v.Extras == nil || *v.Extras != (fleetExtras{}) {
		t.Fatal("implicit file or service grant")
	}
	modern := context.WithValue(ctx, fleetTopologyKey{}, true)
	acl.Grants[0].Extras.Topology = true
	save()
	if v := ask(ctx, false); v.Extras == nil || bytes.Contains(jsonBytes(v.Extras), []byte("topology")) {
		t.Fatal("legacy reader received a new field")
	}
	if v := ask(modern, false); v.Extras == nil || !v.Extras.Topology {
		t.Fatal("missing explicit map permission")
	}
	acl.Grants[0].Extras = fleetExtras{Files: true, Publish: true, Services: true, Requests: true, LinkOptions: true, Replicas: true, Funnel: true, Topology: true}
	save()
	if v := ask(modern, false); v.Extras == nil || v.Extras.hasPublicationRights() || !v.Extras.Publish {
		t.Fatal("old client received publication schema")
	}
	current := context.WithValue(modern, fleetPublicationKey{}, true)
	if v := ask(current, false); v.Extras == nil || *v.Extras != acl.Grants[0].Extras {
		t.Fatal("negotiated publication grants lost")
	}
	q.Op = "extra"
	q.Extra = &fleetExtraCommand{"replicas", M{"action": "view"}}
	if v := ask(current, true); v.Status != "locked" || v.Result != nil {
		t.Fatal("revocation not honored")
	}
	acl.Grants[0].Extras = fleetExtras{Topology: true}
	save()
	q.Op = "extra"
	q.Extra = &fleetExtraCommand{"topology", M{"action": "paths"}}
	if v := ask(modern, false); v.Result == nil || !bytes.Contains(v.Result.Data, []byte(`"rows"`)) {
		t.Fatal("authorized observation unavailable")
	}
	if v := ask(modern, true); v.Status != "locked" || v.Result != nil {
		t.Fatal("topology sent after revocation")
	}
	if v := ask(modern, false); v.Status != "locked" {
		t.Fatal("implicit map grant")
	}
	for _, kind := range []string{"files", "services"} {
		q.Extra = &fleetExtraCommand{kind, M{"action": "list"}}
		if v := ask(ctx, false); v.Status != "locked" || v.Result != nil {
			t.Fatal("existing admin has new rights")
		}
	}
	acl.Grants[0].Extras.Files = true
	save()
	if v := ask(ctx, false); v.Status != "locked" {
		t.Fatal("file grant opened services")
	}
	q.Extra.Kind = "files"
	if v := ask(ctx, true); v.Status != "locked" {
		t.Fatal("permission changed in flight")
	}
	q.Extra = &fleetExtraCommand{"journal", M{"action": "recent"}}
	if v := ask(ctx, false); v.Result == nil || !bytes.Contains(v.Result.Data, []byte(`"events"`)) {
		t.Fatal("missing journal")
	}
	acl.Grants[0].Role = "view"
	save()
	if v := ask(ctx, false); v.Status != "locked" {
		t.Fatal("view-only exposed log")
	}
	q.Extra.Params["path"] = "unexpected"
	if q.valid() {
		t.Fatal("unexpected argument accepted")
	}
	delete(q.Extra.Params, "path")
	q.Wake = randHex(32)
	if q.valid() {
		t.Fatal("mixed operations")
	}
	q.Wake = ""
	q.Target = q.Source
	if q.valid() {
		t.Fatal("retargeted")
	}
	if _, e := s.fleetExtraView(t.Context(), M{"source": "123", "realm": "old", "kind": "journal", "params": M{"action": "recent"}}); e == nil {
		t.Fatal("wrong realm")
	}
}

func TestFleetProbeScope(t *testing.T) {
	old := fleetExtras{Files: true, Publish: true, Services: true}
	x := fleetExtras{Probe: true}
	if old.covers(x) || old.allows("probe", "admin") || !x.allows("probe", "admin") || x.allows("probe", "view") || x.allows("probe", "manage") || x.allows("services", "admin") {
		t.Fatal("probe permission boundary")
	}
	c := fleetExtraCommand{"probe", M{"action": "head", "host": "www.example.org"}}
	if !c.valid() {
		t.Fatal("valid probe rejected")
	}
	if v := NewService(t.TempDir()).runFleetExtra(t.Context(), M{}, "node9", c, old); v.Error != "denied" {
		t.Fatal("missing explicit grant")
	}
	for _, bad := range []string{"localhost", "192.168.1.1", "https://example.org", "example.org:443", "example.org/a", "box.local", "EXAMPLE.ORG", "user@example.org"} {
		c.Params["host"] = bad
		if c.valid() {
			t.Fatal(bad)
		}
	}
	c.Params["host"] = "example.org"
	c.Params["url"] = "/"
	if c.valid() {
		t.Fatal("extra command fields allowed")
	}
}

func TestFleetPublicationGrants(t *testing.T) {
	old := fleetExtras{Files: true, Publish: true, Services: true}
	types := []string{"file-requests", "link-options", "funnel", "replicas"}
	for i, key := range types {
		x := old
		flags := []*bool{&x.Requests, &x.LinkOptions, &x.Funnel, &x.Replicas}
		*flags[i] = true
		if old.covers(x) || !x.covers(old) || !x.addsOwnerRights(old) || old.allows(key, "admin") || !fleetExtraOwnerOnly(key) {
			t.Fatal(key, "implicit permission")
		}
		for j, other := range types {
			if x.allows(other, "admin") != (i == j) || x.allows(other, "manage") {
				t.Fatal(key, other, "capability leaked")
			}
		}
		a := fleetAccess{Realm: randHex(32), Grants: []fleetGrant{{ID: "remote", Role: "view", Extras: x}}}
		if a.valid("self") {
			t.Fatal("admin role needed")
		}
		a.Grants[0].Role = "admin"
		if !a.valid("self") {
			t.Fatal("admin grant refused")
		}
		x.Publish, x.Services = false, false
		if x.valid() {
			t.Fatal("required parent grant missing", key)
		}
	}
}

func TestFleetLegacyPublicationsClosed(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	realm := lanPeerRealm(snap)
	raw := []byte(`{"realm":"` + realm + `","grants":[{"id":"node9","role":"admin","extras":{"packages":true,"topology":true,"probe":true,"files":true,"publish":true,"services":true}}]}`)
	var cfg fleetAccess
	if e := json.Unmarshal(raw, &cfg); e != nil || !cfg.valid("self") || !bytes.Equal(jsonBytes(cfg), raw) {
		t.Fatal("legacy grants must retain their encoding", e, string(jsonBytes(cfg)))
	}
	old := cfg.extras("node9")
	for _, k := range []string{"file-requests", "link-options", "replicas", "funnel"} {
		cmd := fleetExtraCommand{Kind: k, Params: M{"action": "view"}}
		if old.allows(k, "admin") || s.runFleetExtra(t.Context(), snap, "node9", cmd, old).Error != "denied" {
			t.Fatal(k, "legacy administrator gained permission")
		}
	}
}

func TestFleetFunnelReviewScope(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	owner := [2]string{lanPeerRealm(snap), "node9"}
	for _, input := range []M{
		{"action": "plan", "rule": M{"operation": "publish", "port": 443, "target_port": 18100, "public": true}},
		{"action": "apply", "ticket": randHex(16), "confirm": false},
		{"action": "apply", "ticket": randHex(16), "confirm": true},
		{"action": "list", "ignored": true},
	} {
		if _, e := s.fleetFunnel(t.Context(), owner, snap, input); e == nil {
			t.Fatal("unreviewed or reserved target accepted")
		}
	}
	if _, e := s.fleetFunnel(t.Context(), [2]string{randHex(32), owner[1]}, snap, M{"action": "list"}); e == nil {
		t.Fatal("stale profile")
	}
}
