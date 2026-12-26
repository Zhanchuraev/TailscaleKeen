package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"testing"
)

func TestFleetSession(t *testing.T) {
	app := testPanel(t)
	writeTestJSON(t, app.acc.path, M{"username": "fixture", "password_hash": "fixture"})
	token, _ := app.createSession("fixture")
	cookie := &http.Cookie{Name: "ts_panel", Value: token}
	for _, path := range []string{"/api/fleet", "/api/fleet-read"} {
		method := "GET"
		if path == "/api/fleet-read" {
			method = "POST"
			if r := panelRequest(app, method, path, M{}, cookie, ""); r.Code != 403 {
				t.Fatal("csrf", r.Code)
			}
		}
		if r := panelRequest(app, method, path, M{}, nil, ""); r.Code != 401 {
			t.Fatal("guest", r.Code)
		}
	}
	s := app.svc
	snap := shareTestCLI(t, s)
	v, e := s.fleetView(t.Context(), nil)
	if e != nil || len(nativeMaps(v["peers"])) != 0 || gs(v, "realm") != lanPeerRealm(snap) || len(gs(v, "revision")) != 64 || gs(gm(v, "self"), "id") != "123" {
		t.Fatal("overview", e)
	}
	if _, e = s.fleetView(t.Context(), M{"realm": strings.Repeat("1", 64), "source": "123"}); e == nil {
		t.Fatal("stale profile")
	}
	if _, e = s.fleetView(t.Context(), M{"realm": gs(v, "realm"), "source": "127.0.0.1"}); e == nil {
		t.Fatal("unsolicited address")
	}
}

func TestFleetCandidates(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	n := peersOf(snap)[0]
	n["OS"] = "linux"
	n["HostName"] = "office"
	peers, _ := fleetCandidates(snap, fleetAccess{})
	if len(peers) != 0 {
		t.Fatal("plain linux")
	}
	n["PrimaryRoutes"] = []string{"10.1.0.0/16"}
	peers, _ = fleetCandidates(snap, fleetAccess{})
	if len(peers) != 1 || gs(peers[0], "id") != "node9" {
		t.Fatal("subnet router")
	}
	delete(n, "PrimaryRoutes")
	n["HostName"] = "Keenetic-office"
	n["Online"] = false
	peers, _ = fleetCandidates(snap, fleetAccess{})
	if len(peers) != 1 || gs(peers[0], "status") != "offline" {
		t.Fatal("offline")
	}
	snap["peers"] = append(peersOf(snap), M{"ID": "other", "TailscaleIPs": n["TailscaleIPs"]})
	peers, choices := fleetCandidates(snap, fleetAccess{})
	if len(peers)+len(choices) != 0 {
		t.Fatal("ambiguous address")
	}
}

func TestFleetBoundRequest(t *testing.T) {
	app := testPanel(t)
	q := fleetRequest{fleetProtocol, "node9", "123", "summary", randHex(16), "", nil, nil, nil}
	request := func() *http.Request {
		r := httptest.NewRequest("POST", fleetEndpoint, strings.NewReader(string(jsonBytes(q))))
		r.Header.Set("X-TailscaleKeen", fleetProtocol)
		r.Header.Set("Content-Type", "application/json")
		r.RemoteAddr = "100.65.0.18:48100"
		r.Host = "100.65.0.17:8092"
		return r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP("100.65.0.17"), Port: 8092}))
	}
	r := request()
	if _, _, ok := fleetSource(r); !ok {
		t.Fatal("valid address pair")
	}
	for _, addr := range []string{"127.0.0.1:99", "100.65.0.17:88", "192.168.4.18:5000", "[::1]:5000"} {
		r.RemoteAddr = addr
		if _, _, ok := fleetSource(r); ok {
			t.Fatal(addr)
		}
	}
	r = request()
	r.Host = "example.org"
	if _, _, ok := fleetSource(r); ok {
		t.Fatal("wrong host")
	}
	for _, k := range []string{"Origin", "Cookie", "Forwarded", "X-Forwarded-For", "Authorization", "Sec-Fetch-Site"} {
		r = request()
		r.Header.Set(k, "abc")
		if app.serveFleetPeer(r).status != 404 || r.Body == nil {
			t.Fatal(k)
		}
	}
	if app.serveFleetPeer(request()).status != 404 {
		t.Fatal("unconfigured panel")
	}
}

func TestFleetIdentityGrantRevocation(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	acl := fleetAccess{lanPeerRealm(snap), []fleetGrant{{ID: "node9", Role: "view"}}}
	path := s.fleetPath(acl.Realm)
	remote := netip.MustParseAddrPort("100.65.0.18:5599")
	local := netip.MustParseAddrPort("100.65.0.17:8092")
	q := fleetRequest{fleetProtocol, "node9", "123", "summary", randHex(16), "", nil, nil, nil}
	who := func(ctx context.Context, src string) string {
		if src != remote.String() {
			t.Fatal(src)
		}
		return "node9"
	}
	ask := func(w func(context.Context, string) string) fleetReply {
		out := s.answerFleet(t.Context(), q, remote, local, w)
		var v fleetReply
		if out.status != 200 || json.Unmarshal(out.body, &v) != nil || !v.valid(q) {
			t.Fatalf("invalid response %d %s", out.status, out.body)
		}
		return v
	}
	if v := ask(who); v.Report != nil || v.Status != "locked" {
		t.Fatal("unapproved router")
	}
	if e := writeJSON(path, acl); e != nil {
		t.Fatal(e)
	}
	if s.answerFleet(t.Context(), q, remote, local, func(context.Context, string) string { return "other" }).status != 404 {
		t.Fatal("forged id")
	}
	if v := ask(who); v.Report == nil || v.Role != "view" || len(v.Report.Clients) > 0 {
		t.Fatal("authorized overview")
	}
	q.Op, q.Wake = "wake", strings.Repeat("e", 64)
	if v := ask(who); v.Status != "locked" || !s.fleet.lastWake.IsZero() {
		t.Fatal("read-only wake")
	}
	q.Op, q.Wake = "summary", ""
	calls := 0
	revoke := func(ctx context.Context, src string) string {
		calls++
		if calls == 2 {
			if e := os.Remove(path); e != nil {
				t.Fatal(e)
			}
		}
		return who(ctx, src)
	}
	if v := ask(revoke); v.Status != "locked" || v.Report != nil || calls != 2 {
		t.Fatal("stale permission")
	}
}

func TestFleetReplyValidation(t *testing.T) {
	q := fleetRequest{fleetProtocol, "node9", "123", "detail", randHex(16), "", nil, nil, nil}
	v := fleetReply{fleetProtocol, "123", Version, "view", "ready", q.Nonce, &fleetReport{Routes: []string{}, ClientCount: 1, Clients: []fleetClient{{MAC: "02:11:22:33:44:55", Name: "PC", Wake: strings.Repeat("c", 64)}}}, false, 0, nil, nil, nil}
	if v.valid(q) {
		t.Fatal("wake data for viewer")
	}
	v.Role = "wake"
	if !v.valid(q) {
		t.Fatal("valid details")
	}
	q.Op = "summary"
	if v.valid(q) {
		t.Fatal("unsolicited details")
	}
	q.Op = "detail"
	v.Nonce = randHex(16)
	if v.valid(q) {
		t.Fatal("stale answer")
	}
	v.Nonce = q.Nonce
	v.ID = "456"
	if v.valid(q) {
		t.Fatal("wrong peer")
	}
}

func TestFleetWakeBoundToIP(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	p := M{"realm": lanPeerRealm(snap), "source": "node9", "target": strings.Repeat("b", 64)}
	_, rev, e := s.fleetWakePeer(snap, p)
	if e != nil {
		t.Fatal(e)
	}
	peersOf(snap)[0]["TailscaleIPs"] = []string{"100.65.0.88"}
	_, after, e := s.fleetWakePeer(snap, p)
	if e != nil || after == rev {
		t.Fatal("not bound to address", e)
	}
	p["port"] = 9999
	if _, _, e = s.fleetWakePeer(snap, p); e == nil {
		t.Fatal("custom port")
	}
}
