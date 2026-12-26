package main

import (
	"bytes"
	"context"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"
)

func TestFleetTrialPortReservation(t *testing.T) {
	s := NewService(t.TempDir())
	ports := &Ports{pending: M{"id": "test"}}
	s.reboot = &routerReboot{ports: ports}
	if err := s.beginFleetTrial(&fleetTrial{}); err == nil || err.Error() != fleetBusy || s.fleetTrialActive() {
		t.Fatal("pending port must exclude a network trial", err)
	}
	ports.pending = nil
	ports.rebootUntil = time.Now().Add(time.Minute)
	if err := s.beginFleetTrial(&fleetTrial{}); err == nil || err.Error() != fleetBusy || s.fleetTrialActive() {
		t.Fatal("reserved reboot must exclude a network trial", err)
	}
}

func TestFleetControlSession(t *testing.T) {
	app := testPanel(t)
	writeTestJSON(t, app.acc.path, M{"username": "fixture", "password_hash": "fixture"})
	token, _ := app.createSession("fixture")
	cookie := &http.Cookie{Name: "ts_panel", Value: token}
	for _, path := range []string{"/api/fleet-control", "/api/fleet-decision"} {
		if r := panelRequest(app, "POST", path, M{}, nil, ""); r.Code != 401 {
			t.Fatal("guest", r.Code)
		}
		if r := panelRequest(app, "POST", path, M{}, cookie, ""); r.Code != 403 {
			t.Fatal("csrf", r.Code)
		}
	}
	s := app.svc
	snap := shareTestCLI(t, s)
	for _, p := range []M{{"source": "127.0.0.1", "realm": lanPeerRealm(snap)}, {"realm": "stale", "source": "123"}, {"realm": lanPeerRealm(snap), "source": "123", "host": "other"}} {
		if _, e := s.fleetControlView(t.Context(), p); e == nil {
			t.Fatal("unbound source")
		}
	}
	if _, e := s.fleetDecision(t.Context(), M{"decision": "confirm", "id": "bad"}); e == nil {
		t.Fatal("bad decision")
	}
	if _, e := s.plan(M{"action": "fleet-control", "params": M{"realm": lanPeerRealm(snap), "source": "123", "action": "restart-panel", "revision": lanPeerRealm(snap), "values": M{}}}); e == nil {
		t.Fatal("self target")
	}
}

func TestFleetControlPeer(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	realm := lanPeerRealm(snap)
	grant := func(role string) {
		t.Helper()
		if err := writeJSON(s.fleetPath(realm), fleetAccess{realm, []fleetGrant{{ID: "node9", Role: role}}}); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(c fleetControlCommand) fleetReply {
		t.Helper()
		q := fleetRequest{Protocol: fleetProtocol, Source: "node9", Target: "123", Op: "control", Nonce: randHex(16), Control: &c}
		var in fleetRequest
		if !catalogDecode(bytes.NewReader(jsonBytes(q)), fleetControlMax, &in) || !in.valid() {
			t.Fatal("bad request", c.Step)
		}
		r := s.answerFleet(t.Context(), in, netip.MustParseAddrPort("100.65.0.18:43001"), netip.MustParseAddrPort("100.65.0.17:8092"), func(context.Context, string) string { return "node9" })
		var v fleetReply
		if r.status != 200 || !catalogDecode(bytes.NewReader(r.body), fleetMaxReply, &v) || !v.valid(in) {
			t.Fatalf("invalid response for %s status=%d body=%s", c.Step, r.status, r.body)
		}
		if bytes.Contains(r.body, []byte("controller.example.test")) || bytes.Contains(r.body, []byte("password_hash")) {
			t.Fatal("private data")
		}
		return v
	}
	read := fleetControlCommand{Step: "read"}
	for _, role := range []string{"view", "wake", "update", "manage"} {
		grant(role)
		if ask(read).Status != "locked" || ask(fleetControlCommand{Step: "apply", ID: randHex(16)}).Status != "locked" {
			t.Fatal("inherited role", role)
		}
	}
	grant("admin")
	view := ask(read).Control
	if view == nil || view.Error != "" {
		t.Fatal("no view", view)
	}
	if _, _, e := s.fleetChange(M{"revision": fleetAccess{realm, []fleetGrant{{ID: "node9", Role: "admin"}}}.revision(), "grants": []fleetGrant{{ID: "node9", Role: "manage"}}}, snap); e != nil {
		t.Fatal("downgrade denied", e)
	}
	invalid := fleetControlCommand{Step: "plan", Action: "settings", Values: M{"auth_key": "scope"}, Revision: view.Revision}
	if ask(invalid).Control.Error == "" {
		t.Fatal("extra writable field")
	}
	plan := fleetControlCommand{Step: "plan", Action: "backup", Values: M{}, Revision: view.Revision}
	v := ask(plan).Control
	if v.Error != "" || v.Ticket == "" || v.Trial {
		t.Fatal("plan", v)
	}
	apply := fleetControlCommand{Step: "apply", ID: v.Ticket}
	grant("manage")
	if ask(apply).Status != "locked" || len(s.backups()) != 0 {
		t.Fatal("revocation")
	}
	grant("admin")
	v = ask(plan).Control
	if v.Error != "" {
		t.Fatal("preview", v)
	}
	if ask(apply).Control.Error == "" {
		t.Fatal("old preview")
	}
	apply.ID = v.Ticket
	if got := ask(apply).Control; got.Error != "" || got.Pending != nil || len(s.backups()) != 1 {
		t.Fatal("create", got)
	}
	if ask(apply).Control.Error == "" || len(s.backups()) != 1 {
		t.Fatal("replay")
	}
	if ask(plan).Control.Error != fleetStale {
		t.Fatal("accepted obsolete revision")
	}
	view = ask(read).Control
	if len(gl(view.Maintenance, "backups")) != 1 {
		t.Fatal("missing local backup")
	}
	v = ask(fleetControlCommand{Step: "plan", Action: "settings", Values: M{"accept_dns": true}, Revision: view.Revision}).Control
	if v.Error != "" || v.Ticket == "" || !v.Trial {
		t.Fatal("missing guard", v)
	}
}

func TestFleetControlReplyBounds(t *testing.T) {
	q := fleetRequest{Protocol: fleetProtocol, Source: "node9", Target: "123", Op: "control", Nonce: randHex(16), Control: &fleetControlCommand{Step: "read"}}
	for _, c := range []fleetControlCommand{
		{Step: "apply", ID: randHex(16), Action: "backup"},
		{Step: "read", ID: randHex(16)}, {Step: "confirm", ID: "1"}, {Step: "undo", Values: M{}},
		{Step: "plan", Action: "router_reboot", Revision: strings.Repeat("a", 64)},
		{Step: "plan", Action: "settings", Revision: strings.Repeat("b", 64), Values: M{"x": strings.Repeat("a", fleetControlMax)}},
	} {
		if c.valid() {
			t.Fatal(c.Step)
		}
	}
	r := fleetReply{Protocol: q.Protocol, ID: q.Target, Role: "manage", Status: "ready", Version: Version, Nonce: q.Nonce, Control: &fleetControlResponse{Error: fleetBusy}}
	if r.valid(q) {
		t.Fatal("unauthorized peer")
	}
	r.Role = "admin"
	if !r.valid(q) {
		t.Fatal("bounded failure")
	}
	r.Control.Error = "private arbitrary error"
	if r.valid(q) {
		t.Fatal("reflected text")
	}
	r.Control = &fleetControlResponse{Error: fleetBusy, Network: M{"key": "hidden"}}
	if r.valid(q) {
		t.Fatal("data hidden in error")
	}
	q.Op = "summary"
	if q.valid() {
		t.Fatal("command on a read")
	}
}

func TestFleetTrialRecovery(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	realm := lanPeerRealm(snap)
	_, undo, _, e := s.fleetNetworkPlan(snap, M{"action": "settings", "values": M{"accept_dns": true}})
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now()
	trial := &fleetTrial{ID: randHex(16), Realm: realm, Owner: "node9", Action: "settings", Until: now.Unix() + 120, Undo: undo}
	if e = s.saveFleetTrial(trial); e != nil {
		t.Fatal(e)
	}
	if status, e := s.fleetPending("other"); e != nil || status.Owner || status.ID != "" {
		t.Fatal("foreign ticket leak")
	}
	if e = s.finishFleetTrial(snap, "other", trial.ID, true); e == nil {
		t.Fatal("foreign confirmation")
	}
	if _, e := s.plan(M{"action": "restart"}); e == nil {
		t.Fatal("conflicting write")
	}
	s.recoverFleetTrial(now.Add(time.Second))
	if !s.fleetTrialActive() {
		t.Fatal("premature restore")
	}
	if e = s.finishFleetTrial(snap, "node9", trial.ID, true); e != nil || s.fleetTrialActive() {
		t.Fatal("confirm", e)
	}
	if e = s.finishFleetTrial(snap, "node9", trial.ID, true); e == nil {
		t.Fatal("double confirm")
	}
	if e = s.saveFleetTrial(trial); e != nil {
		t.Fatal(e)
	}
	// Restore after process replacement. The mock already has the old flags.
	restarted := NewService(s.state)
	restarted.ts.bin = s.ts.bin
	restarted.recoverFleetTrial(now.Add(121 * time.Second))
	if restarted.fleetTrialActive() {
		t.Fatal("lost rollback across restart")
	}
	trial.Until = 0
	if e = s.saveFleetTrial(trial); e != nil {
		t.Fatal(e)
	}
	if e = s.finishFleetTrial(snap, "node9", trial.ID, true); e == nil {
		t.Fatal("late ack")
	}
	s.recoverFleetTrial(now)
	if s.fleetTrialActive() {
		t.Fatal("incomplete write not recovered")
	}
	if e = os.WriteFile(s.fleetTrialPath(), []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = s.readFleetTrial(); e == nil || !s.fleetTrialActive() {
		t.Fatal("ignored corrupt state")
	}
}
