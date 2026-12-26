package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func linkFixture(t *testing.T) (usbVolume, linkConfig, publicLink) {
	t.Helper()
	v := usbFixture(t)
	usbTestWrite(t, v.root, "out/demo.txt", "alpha")
	c := linkConfig{Links: []publicLink{}}
	req := M{"action": "create", "confirm": true, "mode": "keendns", "domain": "files.router.example:8443", "bind": "127.0.0.1", "port": 18100, "peer": "", "volume": v.ID, "path": "out/demo.txt", "password": "", "expires": 0, "revision": c.revision()}
	next, l, e := c.change(req, nil, nil, []usbVolume{v})
	if e != nil {
		t.Fatal(e)
	}
	return v, next, *l
}
func TestPublicLinkDomainsAndSources(t *testing.T) {
	if linkDomainHint(" name: myrouter\n domain: example.net\n", "ip http ssl port 8443\n") != "files.myrouter.example.net:8443" {
		t.Fatal("router hint")
	}
	for _, bad := range []string{"127.0.0.1", "files.test:65536", "files.test:0", "<invalid>.example", "https://files.test", "files.test/dir", "admin@host.example", "router.local", "files.test\\other"} {
		if linkDomain(bad) != "" {
			t.Fatal("invalid origin")
		}
	}
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	data := M{"domain": "Files.example.test:443", "port": 18101, "mode": "vps", "peer": "100.65.0.18"}
	o, e := makeOrigin(data, snap, nil)
	if e != nil || o.Domain != "files.example.test" || o.Bind != "100.65.0.17" || o.PeerID != "node9" {
		t.Fatal("VPS validation", e)
	}
	gm(snap, "prefs")["ControlURL"] = "https://another.example"
	if o.ready(snap, nil) {
		t.Fatal("different network")
	}
	data["peer"] = "100.65.0.19"
	if _, e := makeOrigin(data, snap, nil); e == nil {
		t.Fatal("unlisted peer")
	}
	data = M{"domain": "files.router.example", "port": 18101, "mode": "keendns", "bind": "192.168.9.1", "peer": ""}
	if _, e := makeOrigin(data, nil, nil); e == nil {
		t.Fatal("not a local bridge")
	}
	if _, e := makeOrigin(data, nil, []string{"192.168.9.1"}); e != nil {
		t.Fatal(e)
	}
	data["port"] = 8092
	if _, e := makeOrigin(data, nil, []string{"192.168.9.1"}); e == nil {
		t.Fatal("admin port")
	}
}
func TestPublicLinkDomainRepair(t *testing.T) {
	_, cfg, l := linkFixture(t)
	for _, host := range []string{"router.example", "router.example:8443", "files.router.example", "other.router.example:8444"} {
		if validRouterLinkHost(host, l.Domain) {
			t.Fatalf("router address accepted: %s", host)
		}
	}
	for _, host := range []string{l.Domain, "other.router.example:8443", "myrouter.example", "other.example:9000"} {
		if !validRouterLinkHost(host, l.Domain) {
			t.Fatalf("rejected: %s", host)
		}
	}
	sibling := l
	sibling.ID = randHex(16)
	sibling.Token = b64Token()
	sibling.Downloads = 19
	sibling.Expires = time.Now().Unix() + 3600
	other := l
	other.ID = randHex(16)
	other.Token = b64Token()
	other.Port++
	other.Domain = "other.example"
	cfg.Links = append(cfg.Links, sibling, other)
	req := M{"action": "domain", "confirm": true, "revision": cfg.revision(), "id": l.ID, "domain": "media.router.example:8443"}
	out, updated, e := cfg.change(req, nil, nil, nil)
	if e != nil || updated == nil || updated.Domain != req["domain"] || !l.sameSocket(updated.linkOrigin) || l.sameSocket(other.linkOrigin) {
		t.Fatalf("update %v", e)
	}
	for i, old := range []publicLink{l, sibling, other} {
		if old != cfg.Links[i] {
			t.Fatal("mutated original")
		}
		if i < 2 {
			old.Domain = updated.Domain
		}
		if old != out.Links[i] {
			t.Fatalf("unexpected change at %d", i)
		}
	}
	if _, _, e = out.change(req, nil, nil, nil); e == nil {
		t.Fatal("stale revision accepted")
	}
	for _, bad := range []string{l.Domain, other.Domain, "https://router.example:8443/path", "", "host;touch file"} {
		req["domain"] = bad
		if _, _, e = cfg.change(req, nil, nil, nil); e == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}
func TestPublicLinkFilesRevisionAndExpiry(t *testing.T) {
	v, c, l := linkFixture(t)
	disks := []usbVolume{v}
	req := M{"action": "replace", "revision": c.revision(), "confirm": true, "id": l.ID, "volume": v.ID, "path": "out/new.zip"}
	usbTestWrite(t, v.root, "out/new.zip", "second")
	next, n, e := c.change(req, nil, nil, disks)
	if e != nil || n.Token != l.Token || n.Path == l.Path || n.Size != 6 {
		t.Fatal("replacement", e)
	}
	if _, _, e = next.change(req, nil, nil, disks); e == nil {
		t.Fatal("stale edit")
	}
	if _, e = l.open(nil); e == nil {
		t.Fatal("disk missing")
	}
	usbTestWrite(t, v.root, "out/demo.txt", "replaced privately")
	if _, e = l.open(disks); e == nil {
		t.Fatal("content changed")
	}
	if e = os.Symlink(filepath.Join(v.root, "out/new.zip"), filepath.Join(v.root, "link")); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []string{"out", "link", "../out", "out/.private"} {
		req["path"] = bad
		if _, _, e = c.change(req, nil, nil, disks); e == nil {
			t.Fatal(bad)
		}
	}
	rev := next.revision()
	next.Links[0].Downloads++
	if rev != next.revision() {
		t.Fatal("download invalidated pending changes")
	}
	removed, _, e := next.change(M{"action": "revoke", "id": l.ID, "revision": rev, "confirm": true}, nil, nil, nil)
	if e != nil || len(removed.Links) != 0 || removed.Links == nil {
		t.Fatal("offline revoke", e)
	}
}
func TestPublicLinkHTTP(t *testing.T) {
	v, _, l := linkFixture(t)
	s := NewService(t.TempDir())
	a := &s.shares.public
	a.slots = make(chan struct{}, 2)
	a.auth = make(chan struct{}, 1)
	h := &linkServer{origin: l.linkOrigin}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	g := &linkGrant{link: l, count: &atomic.Int64{}, ctx: ctx, cancel: cancel}
	h.grants.Store(&map[string]*linkGrant{l.Token: g})
	uri := "/d/" + l.Token
	request := func(method, url, remote, span, pwd string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, url, nil)
		r.RemoteAddr = remote + ":9000"
		r.Header.Set("X-Forwarded-For", "127.0.0.1")
		if span != "" {
			r.Header.Set("Range", span)
		}
		if pwd != "" {
			r.SetBasicAuth("file", pwd)
		}
		s.handlePublicDownload(h, w, r, s.linkCaller, func() ([]usbVolume, error) { return []usbVolume{v}, nil })
		return w
	}
	const local = "127.0.0.1"
	for _, p := range []string{"/", "/api/session", "/d/unknown", uri + "?download", uri + "/other"} {
		if request("GET", p, local, "", "").Code != 404 {
			t.Fatal("non-file route")
		}
	}
	if request("GET", uri, "192.0.2.1", "", "").Code != 404 || request("POST", uri, local, "", "").Code != 404 {
		t.Fatal("caller")
	}
	if request("HEAD", uri, local, "", "").Code != 200 {
		t.Fatal("HEAD")
	}
	part := request("GET", uri, local, "bytes=0-1", "")
	if part.Code != 206 || part.Body.String() != "al" || g.count.Load() != 0 {
		t.Fatal("partial")
	}
	g.link.Password = passwordHash("local-test-only")
	if !linkHashPattern.MatchString(g.link.Password) || request("GET", uri, local, "", "").Code != 401 {
		t.Fatal("protected")
	}
	ok := request("GET", uri, local, "", "local-test-only")
	if ok.Code != 200 || ok.Body.String() != "alpha" || !strings.HasPrefix(ok.Header().Get("Content-Disposition"), "attachment") || g.count.Load() != 1 {
		t.Fatal("full transfer", ok.Code)
	}
	g.link.Expires = time.Now().Unix()
	if request("GET", uri, local, "", "").Code != 404 {
		t.Fatal("expired")
	}
	g.link.Expires = 0
	cancel()
	if request("GET", uri, local, "", "").Code != 404 {
		t.Fatal("revoked")
	}
}
func TestPublicLinkAtomicRevocation(t *testing.T) {
	_, cfg, one := linkFixture(t)
	s := NewService(t.TempDir())
	two := one
	two.ID, two.Token = randHex(16), b64Token()
	cfg.Links = append(cfg.Links, two)
	if cfg.validate() != nil {
		t.Fatal("shared domain")
	}
	other := two
	other.Domain = "other.example"
	if (linkConfig{[]publicLink{one, other}}).validate() == nil {
		t.Fatal("two domains on one port")
	}
	a := &s.shares.public
	// Only bind ephemeral loopback. No external traffic or actual USB access.
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer ln.Close()
	h := &linkServer{origin: one.linkOrigin, ln: ln, server: &http.Server{Handler: http.NotFoundHandler()}}
	s.syncPublicLinks(cfg, nil, nil, h)
	defer a.closeAll()
	g1, g2 := h.grant(one.Token), h.grant(two.Token)
	if g1 == nil || g2 == nil || !a.reserves(one.Port) {
		t.Fatal("missing grants")
	}
	g2.count.Add(1)
	if e = s.installLinks(linkConfig{[]publicLink{two}}, nil, nil, nil); e != nil {
		t.Fatal(e)
	}
	if g1.ctx.Err() == nil || h.grant(one.Token) != nil || h.grant(two.Token) != g2 || g2.ctx.Err() != nil {
		t.Fatal("revoked link disrupted another link")
	}
	s.flushPublicLinks()
	x, e := s.readLinks()
	if e != nil || len(x.Links) != 1 || x.Links[0].Downloads != 1 || x.Links[0].Token != two.Token {
		t.Fatal("persisted link", e)
	}
	if e = s.installLinks(linkConfig{[]publicLink{}}, nil, nil, nil); e != nil || a.reserves(one.Port) || !h.dead.Load() {
		t.Fatal("release port")
	}
}
func TestPublicLinkPanelGate(t *testing.T) {
	app := testPanel(t)
	pw := b64Token()
	if err := app.acc.setup(M{"username": "test", "password": pw, "password_confirm": pw}); err != nil {
		t.Fatal(err)
	}
	cookie, _ := app.createSession("test")
	for _, m := range []string{"GET", "POST", "CSRF"} {
		req := httptest.NewRequest("POST", "http://127.0.0.1:18092/api/public-links", strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		code := 401
		if m == "GET" {
			req.Method = m
		}
		if m == "CSRF" {
			code = 403
			req.AddCookie(&http.Cookie{Name: "ts_panel", Value: cookie})
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatal(m, w.Code)
		}
	}
}
