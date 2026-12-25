package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The mock CLI has no mutating commands. Never invoke the installed client.
func shareTestCLI(t *testing.T, s *Service) M {
	t.Helper()
	s.ts.bin = filepath.Join(s.state, "fake-tailscale")
	script := "#!/bin/sh\ncase \"$*\" in\n" +
		" 'status --json') echo '{\"BackendState\":\"Running\",\"Self\":{\"ID\":\"123\",\"DNSName\":\"router.example.test.\",\"Online\":true,\"TailscaleIPs\":[\"100.65.0.17\"]},\"Peer\":{\"a\":{\"ID\":\"node9\",\"HostName\":\"Phone\",\"Online\":true,\"TailscaleIPs\":[\"100.65.0.18\"]}}}' ;;\n" +
		" 'debug prefs') echo '{\"ControlURL\":\"https://controller.example.test\"}' ;;\n" +
		" 'serve --help') echo '" + serveTestHelp + "' ;;\n" +
		" 'serve status --json') echo 'null' ;;\n" +
		" *) exit 1 ;;\nesac\n"
	if err := os.WriteFile(s.ts.bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	snap, err := s.ts.snapshot(true)
	if err != nil || !lanServiceReady(snap) {
		t.Fatal("mock status", err)
	}
	return snap
}

func shareTestRule() shareRule {
	return shareRule{ID: strings.Repeat("a", 32), Name: "Browser", Kind: "socks5", Port: 11080, Peers: []string{"node9"}, Enabled: true}
}
func shareTestParams(cfg shareConfig) M {
	return M{"operation": "save", "revision": cfg.revision(), "rule": M{
		"id": "", "name": "Browser", "kind": "http-proxy", "volume": "", "path": "", "port": 13128, "peers": []string{"node9"}, "enabled": false,
	}}
}

func TestShareDAVWritersAndIsolation(t *testing.T) {
	cfg := shareConfig{Realm: lanPeerRealm(lanTestSnapshot()), Rules: []shareRule{}}
	p := shareTestParams(cfg)
	raw := gm(p, "rule")
	v := strings.Repeat("b", 64)
	raw["kind"], raw["path"], raw["volume"], raw["enabled"] = "webdav", "Files", v, true
	for _, ids := range [][]string{nil, {"node9", "node9"}, {"missing"}} {
		if ids != nil {
			raw["writers"] = ids
		}
		if _, _, _, e := cfg.change(p, randHex(16)); e == nil {
			t.Fatal("accepted invalid writers", ids)
		}
	}
	raw["writers"] = []string{"node9"}
	saved, _, r, e := cfg.change(p, randHex(16))
	if e != nil || len(r.Writers) != 1 || !r.Enabled {
		t.Fatal(e)
	}
	s := &Service{state: t.TempDir()}
	if e = writeJSON(s.sharePath(cfg.Realm), saved); e != nil {
		t.Fatal(e)
	}
	if !s.dropUSBConflict(v, "files/inbox.txt") || s.dropUSBConflict(v, "FilesPrivate/x") || s.dropUSBConflict(strings.Repeat("d", 64), "Files/x") {
		t.Fatal("path isolation")
	}
	other := r
	other.Writers = nil
	other.Kind = "site"
	other.ID = randHex(16)
	other.Port++
	other.Path = "Files/web"
	saved.Rules = append(saved.Rules, other)
	if saved.validate() == nil {
		t.Fatal("overlapping site and DAV allowed")
	}
	saved.Rules[1].Enabled = false
	if saved.validate() != nil {
		t.Fatal("disabled rule blocked")
	}
	saved.Rules[0].Enabled = false
	if e = writeJSON(s.sharePath(cfg.Realm), saved); e != nil || s.dropUSBConflict(v, "Files/a") {
		t.Fatal(e)
	}
	if e = os.WriteFile(s.sharePath(cfg.Realm), []byte("{"), 0600); e != nil || !s.dropUSBConflict(v, "Files/a") {
		t.Fatal("failed open with corrupt state")
	}
}

func TestShareRulesEditor(t *testing.T) {
	cfg := shareConfig{Realm: lanPeerRealm(lanTestSnapshot()), Rules: []shareRule{}}
	p := shareTestParams(cfg)
	raw := gm(p, "rule")
	raw["peers"] = []string{"nodeZ", "node9"}
	saved, old, r, err := cfg.change(p, randHex(16))
	if err != nil || len(saved.Rules) != 1 || len(cfg.Rules) != 0 || old.ID != "" || r.ID == "" || r.Enabled || r.Peers[0] != "node9" {
		t.Fatal("create", err)
	}
	if _, _, _, err = saved.change(p, randHex(16)); err == nil {
		t.Fatal("stale revision accepted")
	}
	p["revision"] = saved.revision()
	raw["id"] = r.ID
	if _, _, _, err = saved.change(p, ""); err == nil {
		t.Fatal("unchanged rule accepted")
	}
	raw["peers"] = []string{"node9"}
	edited, before, after, err := saved.change(p, "")
	if err != nil || !netEqual(before, r) || len(saved.Rules[0].Peers) != 2 || len(after.Peers) != 1 || edited.revision() == saved.revision() {
		t.Fatal("grant change", err)
	}
	action := func(c shareConfig, op string) M { return M{"operation": op, "id": r.ID, "revision": c.revision()} }
	on, _, _, err := edited.change(action(edited, "enable"), "")
	if err != nil || !on.Rules[0].Enabled || edited.Rules[0].Enabled {
		t.Fatal("enable", err)
	}
	dup := shareTestParams(on)
	gm(dup, "rule")["enabled"] = true
	if _, _, _, err = on.change(dup, randHex(16)); err == nil {
		t.Fatal("port collision accepted")
	}
	if _, _, _, err = on.change(action(on, "enable"), ""); err == nil {
		t.Fatal("redundant enable accepted")
	}
	off, _, _, err := on.change(action(on, "disable"), "")
	if err != nil || off.Rules[0].Enabled {
		t.Fatal("disable", err)
	}
	empty, _, _, err := off.change(action(off, "remove"), "")
	if err != nil || len(empty.Rules) != 0 || len(off.Rules) != 1 {
		t.Fatal("remove", err)
	}
}

func TestShareRulesInvalid(t *testing.T) {
	cfg := shareConfig{Realm: lanPeerRealm(lanTestSnapshot()), Rules: []shareRule{shareTestRule()}}
	for _, bad := range []M{
		{"name": " "}, {"name": "x\ny"}, {"name": strings.Repeat("я", 65)}, {"id": "unknown"},
		{"kind": "public"}, {"kind": "file"}, {"volume": "disk"}, {"path": "/etc/passwd"},
		{"port": 443}, {"port": 42589}, {"port": 8092}, {"port": 65536}, {"port": 11080.5},
		{"enabled": "true"}, {"peers": nil}, {"peers": []string{}}, {"peers": []string{"node9", "node9"}},
		{"peers": []string{"*"}}, {"peers": []any{nil}}, {"extra": true}, {"enabled": nil},
		{"id": cfg.Rules[0].ID, "kind": "file", "volume": strings.Repeat("b", 64), "path": "readme.txt"},
	} {
		p := shareTestParams(cfg)
		maps.Copy(gm(p, "rule"), bad)
		if _, _, _, err := cfg.change(p, randHex(16)); err == nil {
			t.Fatalf("invalid input accepted %v", bad)
		}
	}
	p := shareTestParams(cfg)
	p["realm"] = cfg.Realm
	if _, _, _, err := cfg.change(p, randHex(16)); err == nil {
		t.Fatal("request field injection")
	}
	for i := 1; i <= shareLimit; i++ {
		r := shareTestRule()
		r.ID = fmt.Sprintf("%032x", i)
		r.Enabled = false
		cfg.Rules = append(cfg.Rules, r)
		if (cfg.validate() == nil) != (i < shareLimit) {
			t.Fatal("limit", i)
		}
	}
}

func TestShareStoredProfiles(t *testing.T) {
	s := NewService(t.TempDir())
	snap := lanTestSnapshot()
	cfg, err := s.shareRead(snap)
	if err != nil || cfg.validate() != nil || len(cfg.Rules) != 0 {
		t.Fatal("existing profile without a share file", err)
	}
	r := shareTestRule()
	cfg.Rules = []shareRule{r}
	path := s.sharePath(cfg.Realm)
	if err := writeJSON(path, cfg); err != nil {
		t.Fatal(err)
	}
	if s.sharePortBusy(snap, r.Port) == nil || s.sharePortBusy(snap, r.Port+1) != nil {
		t.Fatal("reservation")
	}
	for _, key := range []string{"self", "prefs"} {
		other := lanTestSnapshot()
		if key == "self" {
			gm(other, key)["ID"] = "456"
		} else {
			gm(other, key)["ControlURL"] = "https://another.test"
		}
		got, e := s.shareRead(other)
		if e != nil || got.Realm == cfg.Realm || len(got.Rules) != 0 || s.sharePortBusy(other, r.Port) != nil {
			t.Fatal("profile leak", key, e)
		}
	}
	for _, raw := range [][]byte{
		append(jsonBytes(cfg), []byte("{}")...),
		jsonBytes(M{"realm": cfg.Realm, "rules": cfg.Rules, "all": true}),
		jsonBytes(M{"realm": cfg.Realm, "rules": nil}),
		jsonBytes(M{"realm": strings.Repeat("f", 64), "rules": cfg.Rules}),
		jsonBytes(M{"realm": cfg.Realm, "rules": []shareRule{r, r}}),
	} {
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if got, e := s.shareRead(snap); e == nil || len(got.Rules) != 0 {
			t.Fatal("corrupt configuration accepted")
		}
	}
}

func TestShareGrantChecks(t *testing.T) {
	snap := lanTestSnapshot()
	r := shareTestRule()
	cfg := shareConfig{Realm: lanPeerRealm(snap), Rules: []shareRule{r}}
	l := shareListener{rule: r, realm: cfg.Realm, ip: "100.65.0.17"}
	ip := netip.MustParseAddrPort("100.65.0.18:49000")
	if !l.allowed(snap, cfg, "node9", ip) {
		t.Fatal("valid grant refused")
	}
	if l.allowed(snap, cfg, "nodeZ", ip) || l.allowed(snap, cfg, "node9", netip.MustParseAddrPort("100.65.0.19:49000")) || l.allowed(snap, cfg, "node9", netip.AddrPortFrom(ip.Addr(), 0)) {
		t.Fatal("peer mismatch")
	}
	for _, edit := range []func(M){
		func(m M) { m["online"] = false },
		func(m M) { gm(m, "prefs")["ShieldsUp"] = true },
		func(m M) { gm(m, "self")["ID"] = "other" },
		func(m M) { gm(m, "self")["TailscaleIPs"] = []string{"100.65.0.28"} },
		func(m M) { nativeMaps(m["peers"])[0]["Expired"] = true },
		func(m M) { nativeMaps(m["peers"])[0]["Online"] = false },
		func(m M) { nativeMaps(m["peers"])[1]["TailscaleIPs"] = []string{"100.65.0.18"} },
	} {
		changed := lanTestSnapshot()
		edit(changed)
		if l.allowed(changed, cfg, "node9", ip) {
			t.Fatal("stale or ambiguous peer accepted")
		}
	}
	cfg.Rules[0].Peers = []string{"nodeZ"}
	if l.allowed(snap, cfg, "node9", ip) {
		t.Fatal("revoked permission accepted")
	}
}

// The mock blocks in Accept until the listener is revoked. No network socket
// is created, and no LocalAPI or WhoIs request is necessary.
type shareTestListener struct {
	ctx   context.Context
	close context.CancelFunc
}

func (l *shareTestListener) Accept() (net.Conn, error) { <-l.ctx.Done(); return nil, net.ErrClosed }
func (l *shareTestListener) Close() error              { l.close(); return nil }
func (*shareTestListener) Addr() net.Addr              { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)} }

func TestShareRuntimeRevoke(t *testing.T) {
	s := NewService(t.TempDir())
	shareTestCLI(t, s)
	defer s.shares.clear()
	snap := lanTestSnapshot()
	r := shareTestRule()
	cfg := shareConfig{Realm: lanPeerRealm(snap), Rules: []shareRule{r}}
	start := func() *shareListener {
		ctx, cancel := context.WithCancel(t.Context())
		l := &shareListener{ctx: ctx, cancel: cancel, rule: cfg.Rules[0], ip: "100.65.0.17", tun: s.tun, realm: cfg.Realm, ln: &shareTestListener{ctx, cancel}}
		s.syncSharesLocked(snap, cfg, l)
		if !s.shares.active(cfg.Realm, l.rule) || s.shares.current()[r.Port] != l || !s.shares.reserves(r.Port) {
			t.Fatal("mock listener did not start")
		}
		return l
	}
	first := start()
	s.syncSharesLocked(snap, cfg, nil)
	if s.shares.current()[r.Port] != first || first.ctx.Err() != nil {
		t.Fatal("stable permissions unnecessarily interrupted a connection")
	}

	// Exercise a live CONNECT stream. The client and origin are both in memory.
	c, down := net.Pipe()
	up, origin := net.Pipe()
	for _, side := range []net.Conn{c, down, up, origin} {
		defer side.Close()
	}
	p := sharedProxyIO{interfaces: proxyTestNet, dial: func(_ context.Context, _, addr string) (net.Conn, error) { return proxyTestConn{up, addr}, nil }}
	done := make(chan struct{})
	go func() { defer close(done); p.tunnel(first.ctx, down, "1.1.1.1", 443, nil, []byte("ok"), []byte("no")) }()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	_ = origin.SetDeadline(time.Now().Add(5 * time.Second))
	proxyReceive(t, c, []byte("ok"))
	proxySend(t, c, []byte("data"))
	proxyReceive(t, origin, []byte("data"))
	// Switching the sole grant must cancel both ends of the old session.
	cfg.Rules = []shareRule{r}
	cfg.Rules[0].Peers = []string{"nodeZ"}
	current := start()
	if first.ctx.Err() == nil || s.shares.active(cfg.Realm, r) {
		t.Fatal("old grant remained active")
	}
	for _, side := range []net.Conn{c, origin} {
		if _, err := side.Read(make([]byte, 1)); err != io.EOF {
			t.Fatal("old stream not closed", err)
		}
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("tunnel did not exit")
	}

	// Identity and address changes invalidate established sessions even when
	// the saved rule and local listener port did not change.
	peers := nativeMaps(snap["peers"])
	for i, edit := range []func(){
		func() { peers[1]["Online"] = true },
		func() { peers[1]["TailscaleIPs"] = []string{"100.65.0.28"} },
		func() { peers[0]["TailscaleIPs"] = []string{"100.65.0.28"} },
	} {
		edit()
		old := current
		current = start()
		if old.ctx.Err() == nil || old.grants == current.grants {
			t.Fatalf("connection survived identity change %d", i)
		}
	}
	gm(snap, "prefs")["ControlURL"] = "https://another.test"
	s.syncSharesLocked(snap, cfg, nil)
	if current.ctx.Err() == nil || len(s.shares.current()) != 0 || s.shares.reserves(r.Port) {
		t.Fatal("previous profile still active")
	}
}

func TestShareApplyChecks(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	defer s.shares.clear()
	c, err := s.shareRead(snap)
	if err != nil {
		t.Fatal(err)
	}
	p := shareTestParams(c)
	rec := M{"params": p, "realm": c.Realm}
	gm(p, "rule")["peers"] = []string{"unknown"}
	if err = s.planShare(p, snap, rec, M{}); err == nil {
		t.Fatal("unknown peer")
	}
	gm(p, "rule")["peers"] = []string{"node9"}
	preview := M{}
	if err = s.planShare(p, snap, rec, preview); err != nil || gs(rec, "share_id") == "" || len(nativeMaps(preview["changes"])) != 3 {
		t.Fatal("plan", err)
	}
	rec["realm"] = "wrong"
	if _, err = s.applyShare(rec); err == nil {
		t.Fatal("switched profile accepted")
	}
	rec["realm"] = c.Realm
	if _, err = s.applyShare(rec); err != nil {
		t.Fatal("save disabled", err)
	}
	got, err := s.shareRead(snap)
	if err != nil || len(got.Rules) != 1 || got.Rules[0].ID != gs(rec, "share_id") || s.shares.reserves(got.Rules[0].Port) || s.shares.staged.Load() != nil {
		t.Fatal("readback", err)
	}
	if _, err = s.applyShare(rec); err == nil {
		t.Fatal("stale plan applied twice")
	}

	// Removing an unplugged drive or an unknown peer must still work.
	r := shareTestRule()
	r.Kind, r.Volume, r.Path, r.Peers = "folder", strings.Repeat("c", 64), "Photos", []string{"former"}
	c.Rules = []shareRule{r}
	if err = writeJSON(s.sharePath(c.Realm), c); err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"disable", "remove"} {
		p := M{"operation": op, "id": r.ID, "revision": c.revision()}
		rec := M{"params": p, "realm": c.Realm}
		if err = s.planShare(p, snap, rec, M{}); err != nil {
			t.Fatal(op, err)
		}
		if _, err = s.applyShare(rec); err != nil {
			t.Fatal(op, err)
		}
		c, err = s.shareRead(snap)
		if err != nil || op == "disable" && (len(c.Rules) != 1 || c.Rules[0].Enabled) || op == "remove" && len(c.Rules) != 0 {
			t.Fatal("revocation", op, err)
		}
	}
}

func TestShareAPIProtection(t *testing.T) {
	app := testPanel(t)
	writeTestJSON(t, app.acc.path, M{"username": "fixture", "password_hash": "fixture"})
	token, session := app.createSession("fixture")
	cookie := &http.Cookie{Name: "ts_panel", Value: token}
	for _, path := range []string{"/api/service-shares", "/api/service-proxies"} {
		if w := panelRequest(app, "GET", path, nil, nil, ""); w.Code != 401 {
			t.Fatal(path, w.Code)
		}
	}
	for _, path := range []string{"/api/share-usb-list", "/api/share-usb-prepare", "/api/actions/plan", "/api/actions/apply"} {
		body := M{"action": "service-share"}
		if w := panelRequest(app, "POST", path, body, nil, ""); w.Code != 401 {
			t.Fatal("guest", path, w.Code)
		}
		if w := panelRequest(app, "POST", path, body, cookie, ""); w.Code != 403 {
			t.Fatal("no CSRF", path, w.Code)
		}
	}
	s := app.svc
	snap := shareTestCLI(t, s)
	r := shareTestRule()
	r.Enabled = false
	usb := shareRule{ID: strings.Repeat("b", 32), Name: "Docs", Volume: strings.Repeat("f", 64), Path: "Docs", Kind: "folder", Peers: r.Peers, Port: 18091}
	cfg := shareConfig{Realm: lanPeerRealm(snap), Rules: []shareRule{r, usb}}
	if e := writeJSON(s.sharePath(cfg.Realm), cfg); e != nil {
		t.Fatal(e)
	}
	for path, rule := range map[string]shareRule{"/api/service-shares": usb, "/api/service-proxies": r} {
		w := panelRequest(app, "GET", path, nil, cookie, session.csrf)
		var got M
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || gs(got, "revision") != cfg.revision() || gb(got, "proxies") != rule.proxy() {
			t.Fatal("view", path, w.Code)
		}
		rows := nativeMaps(got["rules"])
		if len(rows) != 1 || gs(gm(rows[0], "rule"), "id") != rule.ID || gb(rows[0], "active") {
			t.Fatal("wrong view", path)
		}
	}
}
