package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFleetUpdatePermissions(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	src := netip.MustParseAddrPort("100.65.0.18:44321")
	dst := netip.MustParseAddrPort("100.65.0.17:8092")
	q := fleetRequest{Protocol: fleetProtocol, Source: "node9", Target: "123", Op: "install", Nonce: randHex(16), Install: &fleetCommand{Kind: "panel", Version: Version, Transaction: randHex(12), Issued: time.Now().Unix()}}
	ask := func(q fleetRequest) fleetReply {
		r := s.answerFleet(t.Context(), q, src, dst, func(context.Context, string) string { return "node9" })
		var v fleetReply
		if r.status != 200 || json.Unmarshal(r.body, &v) != nil || !v.valid(q) {
			t.Fatal("invalid reply", r.status, string(r.body))
		}
		return v
	}
	for _, role := range []string{"view", "wake", "update", "manage", "admin"} {
		acl := fleetAccess{lanPeerRealm(snap), []fleetGrant{{ID: "node9", Role: role}}}
		if e := writeJSON(s.fleetPath(acl.Realm), acl); e != nil {
			t.Fatal(e)
		}
		v := ask(q)
		if role == "view" || role == "wake" {
			if v.Status != "locked" {
				t.Fatal("privilege escalation", role)
			}
		} else if v.Status != "current" || v.Report != nil {
			t.Fatal("unnecessary install", v)
		}
		if role == "update" {
			w := q
			w.Op = "wake"
			w.Install = nil
			w.Wake = strings.Repeat("a", 64)
			if ask(w).Status != "locked" || !s.fleet.lastWake.IsZero() {
				t.Fatal("update granted wake")
			}
		}
	}
	if len(s.jobs.list()) != 0 {
		t.Fatal("unexpected install")
	}
	if _, e := os.Stat(s.fleetExecutionPath()); !os.IsNotExist(e) {
		t.Fatal("no-op created a receipt")
	}
	if e := os.Remove(s.fleetPath(lanPeerRealm(snap))); e != nil {
		t.Fatal(e)
	}
	if ask(q).Status != "locked" {
		t.Fatal("revoked grant")
	}
}

func TestFleetUpdateWire(t *testing.T) {
	c := fleetCommand{Kind: "panel", Version: Version, Transaction: randHex(12), Issued: time.Now().Unix()}
	base := fleetRequest{Protocol: fleetProtocol, Source: "node9", Target: "123", Op: "install", Nonce: randHex(16), Install: &c}
	if !base.valid() {
		t.Fatal("valid command")
	}
	for _, op := range []string{"shell", "summary", "wake", "detail", "restart"} {
		q := base
		q.Op = op
		if q.valid() {
			t.Fatal(op)
		}
	}
	q := base
	q.Install = nil
	if q.valid() {
		t.Fatal("missing command")
	}
	q = base
	q.Wake = strings.Repeat("f", 64)
	if q.valid() {
		t.Fatal("mixed request")
	}
	for _, ver := range []string{"v1.37.0", "-", "latest", "https://example.org", "1.36.0/../file"} {
		bad := c
		bad.Version = ver
		if bad.valid() {
			t.Fatal(ver)
		}
	}
	for _, kind := range []string{"update_client", "vpn", "awg", "shell", "upload", ""} {
		bad := c
		bad.Kind = kind
		if bad.valid() {
			t.Fatal(kind)
		}
	}
	var cmd fleetCommand
	if fleetDecode(M{"kind": "client", "url": "http://example.org"}, &cmd) {
		t.Fatal("custom URL")
	}
	v := fleetReply{Protocol: fleetProtocol, ID: "123", Version: Version, Role: "view", Status: "done", Nonce: base.Nonce}
	if v.valid(base) {
		t.Fatal("read role forged success")
	}
	v.Role = "update"
	if !v.valid(base) {
		t.Fatal("receipt")
	}
	v.Status = "ready"
	if v.valid(base) {
		t.Fatal("inventory cannot confirm install")
	}
}

func TestFleetPollNoReplay(t *testing.T) {
	calls := 0
	status := fleetPoll(t.Context(), func(poll bool) string {
		if poll != (calls > 0) {
			t.Fatal("repeated install attempt")
		}
		calls++
		return []string{"offline", "offline", "running", "rolled_back"}[calls-1]
	}, time.Millisecond)
	if calls != 4 || status != "rolled_back" {
		t.Fatal(status, calls)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if fleetPoll(ctx, func(bool) string { t.Fatal("cancelled queue"); return "" }, time.Millisecond) != "interrupted" {
		t.Fatal("cancelled result")
	}
}
func TestFleetQueueCooldownReceipt(t *testing.T) {
	s := NewService(t.TempDir())
	snap := peerLANSnapshot("node9")
	gm(snap, "self")["TailscaleIPs"] = []string{"100.65.0.17"}
	now := time.Now().Unix()
	last := fleetExecution{Command: fleetCommand{"panel", "3.4.5", randHex(12), now - 30}, Realm: lanPeerRealm(snap), Owner: "node9", Job: randHex(12), Started: now - 30}
	if e := writeJSON(s.fleetExecutionPath(), last); e != nil {
		t.Fatal(e)
	}
	c := fleetCommand{"panel", "999.99.1", randHex(12), now}
	q := fleetRequest{Protocol: fleetProtocol, Source: "node9", Target: "self", Op: "install", Nonce: randHex(16), Install: &c}
	status, delay := s.fleetReceive(snap, q)
	if status != "waiting" || delay > 95 || delay < 90 || s.fleetLast() != last || len(s.jobs.list()) != 0 {
		t.Fatal("cooldown", status, delay)
	}
	v := fleetReply{Protocol: fleetProtocol, ID: "self", Version: Version, Role: "update", Status: status, Nonce: q.Nonce, RetryAfter: delay}
	if !v.valid(q) {
		t.Fatal("cooldown not understood")
	}
	for _, n := range []int{-1, 0, 126} {
		v.RetryAfter = n
		if v.valid(q) {
			t.Fatal("invalid cooldown", n)
		}
	}
	v.RetryAfter = delay
	v.Status = "done"
	if v.valid(q) {
		t.Fatal("cooldown accepted on completed job")
	}
	v.Status = "waiting"
	q.Op = "install-status"
	if v.valid(q) {
		t.Fatal("poll suggested retry")
	}
	if status, _ := s.fleetReceive(snap, q); status != "denied" {
		t.Fatal("missing receipt on poll", status)
	}
	q.Op = "install"
	c.Transaction = last.Command.Transaction
	if status, _ := s.fleetReceive(snap, q); status != "denied" {
		t.Fatal("reused transaction", status)
	}
}

func TestFleetUpdateReceiptIsolation(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	c := fleetCommand{Kind: "panel", Version: "999.99.1", Transaction: randHex(12), Issued: time.Now().Add(-3 * time.Minute).Unix()}
	if status, _ := s.fleetSubmit(snap, "node9", c, false); status != "denied" {
		t.Fatal("old command")
	}
	c.Issued = time.Now().Unix()
	if status, _ := s.fleetSubmit(snap, "node9", c, true); status != "denied" {
		t.Fatal("status created installation")
	}
	v := fleetExecution{Command: c, Owner: "node9", Realm: lanPeerRealm(snap), Started: c.Issued, Job: randHex(12)}
	if e := writeJSON(s.fleetExecutionPath(), v); e != nil {
		t.Fatal(e)
	}
	rec := M{"id": v.Job, "state": "rolled_back", "version": c.Version}
	if e := writeJSON(filepath.Join(s.state, "panel-update", "transaction.json"), rec); e != nil {
		t.Fatal(e)
	}
	for _, poll := range []bool{true, false} {
		if status, _ := s.fleetSubmit(snap, "node9", c, poll); status != "rolled_back" {
			t.Fatal("receipt mismatch")
		}
		if status, _ := s.fleetSubmit(snap, "other", c, poll); status != "denied" {
			t.Fatal("wrong controller")
		}
	}
	if len(s.jobs.list()) > 0 {
		t.Fatal("a retry executed")
	}
	rec["state"] = "done"
	if e := writeJSON(filepath.Join(s.state, "panel-update", "transaction.json"), rec); e != nil {
		t.Fatal(e)
	}
	if s.fleetProgress(v) == "done" {
		t.Fatal("wrong installed version")
	}
}

func TestFleetScheduleReviewAndRevoke(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	realm := lanPeerRealm(snap)
	view, e := s.fleetUpdatesView()
	if e != nil || gb(view, "busy") || view["schedule"].(fleetSchedule).Enabled {
		t.Fatal("default", e)
	}
	schedule := M{"enabled": true, "kind": "panel", "ids": []string{"123"}, "time": "04:33", "days": []int{1, 7}}
	p := M{"realm": realm, "revision": view["revision"], "schedule": schedule}
	r := M{"action": "fleet-schedule", "realm": realm, "params": p}
	preview := M{}
	if e = s.planFleetUpdates("fleet-schedule", p, snap, r, preview); e != nil || gs(preview, "message") != fleetAutoNotice {
		t.Fatal("preview", e)
	}
	if fileExists(s.fleetJournalPath(realm)) {
		t.Fatal("preview wrote schedule")
	}
	if _, e = s.applyFleetUpdates(r); e != nil {
		t.Fatal("enabled", e)
	}
	if _, e = s.applyFleetUpdates(r); e == nil {
		t.Fatal("obsolete plan")
	}
	view, e = s.fleetUpdatesView()
	if e != nil || !view["schedule"].(fleetSchedule).Enabled {
		t.Fatal("schedule", e)
	}
	p = M{"realm": realm, "revision": view["revision"], "schedule": M{"enabled": false}}
	r = M{"action": "fleet-schedule", "realm": realm, "params": p}
	if e = s.planFleetUpdates("fleet-schedule", p, snap, r, preview); e != nil || gs(preview, "message") != fleetAutoStop {
		t.Fatal("off", e)
	}
	if _, e = s.applyFleetUpdates(r); e != nil {
		t.Fatal(e)
	}
	if v, e := s.fleetUpdatesView(); e != nil || v["schedule"].(fleetSchedule).Enabled {
		t.Fatal("still enabled", e)
	}
}

func TestFleetManualSelection(t *testing.T) {
	ids := []string{"local", "a", "b"}
	if strings.Join(fleetLastSelf(ids, "local"), ",") != "a,b,local" || ids[0] != "local" {
		t.Fatal("order")
	}
	p := M{"realm": strings.Repeat("d", 64), "kind": "client", "version": Version, "ids": ids}
	if _, e := fleetSelected(p); e != nil {
		t.Fatal(e)
	}
	p["url"] = "https://example.org"
	if _, e := fleetSelected(p); e == nil {
		t.Fatal("foreign command")
	}
	delete(p, "url")
	for _, ids := range [][]string{{}, {"a", "a"}, {"192.168.88.1"}} {
		p["ids"] = ids
		if _, e := fleetSelected(p); e == nil {
			t.Fatal(ids)
		}
	}
}

func TestFleetUpdatePanelAPI(t *testing.T) {
	a := testPanel(t)
	writeTestJSON(t, a.acc.path, M{"username": "fixture", "password_hash": "fixture"})
	token, _ := a.createSession("fixture")
	cookie := &http.Cookie{Name: "ts_panel", Value: token}
	if w := panelRequest(a, "GET", "/api/fleet-updates", nil, nil, ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := panelRequest(a, "POST", "/api/fleet-check", M{}, nil, ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := panelRequest(a, "POST", "/api/fleet-check", M{}, cookie, ""); w.Code != 403 {
		t.Fatal(w.Code)
	}
	shareTestCLI(t, a.svc)
	if w := panelRequest(a, "GET", "/api/fleet-updates", nil, cookie, ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"enabled":false`) {
		t.Fatal(w.Code, w.Body.String())
	}
}
