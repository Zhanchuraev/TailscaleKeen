package main

import (
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// All fixtures point at a temporary filesystem and a loopback-only socket.
func setupLinkBrowser(t *testing.T, folder bool, limit int64) (*Service, usbVolume, publicLink, func(string, string, string) *httptest.ResponseRecorder) {
	t.Helper()
	v, c, l := linkFixture(t)
	if folder {
		l.Folder = true
		if e := l.selectFile(v.ID, "out", []usbVolume{v}); e != nil {
			t.Fatal(e)
		}
	}
	l.Limit = limit
	c.Links[0] = l
	s := NewService(t.TempDir())
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	h := &linkServer{origin: l.linkOrigin, ln: ln, server: &http.Server{Handler: http.NotFoundHandler()}}
	if e = c.validate(); e != nil {
		t.Fatal(e)
	}
	if e = writeJSON(s.linkPath(), c); e != nil {
		t.Fatal(e)
	}
	s.syncPublicLinks(c, nil, nil, h)
	t.Cleanup(s.shares.public.closeAll)
	return s, v, l, func(method, p, part string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, p, nil)
		req.RemoteAddr = "127.0.0.1:18111"
		if part != "" {
			req.Header.Set("Range", part)
		}
		w := httptest.NewRecorder()
		s.handlePublicDownload(h, w, req, s.linkCaller, func() ([]usbVolume, error) { return []usbVolume{v}, nil })
		return w
	}
}
func TestPublicLinkFolderBoundaries(t *testing.T) {
	_, v, l, send := setupLinkBrowser(t, true, 0)
	usbTestWrite(t, v.root, "out/a/б & <test>.txt", "child")
	usbTestWrite(t, v.root, "secret.txt", "other")
	usbTestWrite(t, v.root, "out/.private", "dot")
	if err := os.Symlink("../secret.txt", filepath.Join(v.root, "out", "alias")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(v.root, "secret.txt"), filepath.Join(v.root, "out", "link")); err != nil {
		t.Fatal(err)
	}
	index := send("GET", linkChildPath(l, "", 0), "")
	if index.Code != 200 || strings.Contains(index.Body.String(), "alias") || strings.Contains(index.Body.String(), ".private") || strings.Contains(index.Body.String(), ">link<") || !strings.Contains(index.Body.String(), linkChildPath(l, "a", 0)) {
		t.Fatal("listing")
	}
	if r := send("GET", linkChildPath(l, "a", 0), ""); r.Code != 200 || !strings.Contains(r.Body.String(), "&lt;test&gt;") {
		t.Fatal("escaping")
	}
	if r := send("GET", linkChildPath(l, "a/б & <test>.txt", 0), ""); r.Body.String() != "child" || !strings.HasPrefix(r.Header().Get("Content-Disposition"), "attachment") {
		t.Fatal("file")
	}
	for _, bad := range []string{"../secret.txt", "a/../../secret.txt", "/etc/passwd", ".private", "alias", "link", "a//file", "foo.key"} {
		if send("GET", linkChildPath(l, bad, 0), "").Code != 404 {
			t.Fatal("unsafe name", bad)
		}
	}
	if err := os.Rename(filepath.Join(v.root, "out"), filepath.Join(v.root, "old")); err != nil {
		t.Fatal(err)
	}
	usbTestWrite(t, v.root, "out/demo.txt", "changed")
	if send("GET", linkChildPath(l, "demo.txt", 0), "").Code != 404 {
		t.Fatal("substituted folder")
	}
}
func TestPublicLinkQuotaParallel(t *testing.T) {
	s, _, l, send := setupLinkBrowser(t, true, 1)
	p := linkChildPath(l, "demo.txt", 0)
	if send("HEAD", p, "").Code != 200 || send("GET", linkChildPath(l, "", 0), "").Code != 200 {
		t.Fatal("unexpected charge")
	}
	replies := make(chan *httptest.ResponseRecorder, 6)
	for i := 0; i < 6; i++ {
		go func() { replies <- send("GET", p, "bytes=0-1") }()
	}
	completed := 0
	for i := 0; i < 6; i++ {
		w := <-replies
		if w.Code == 200 && w.Body.String() == "alpha" && w.Header().Get("Accept-Ranges") == "none" {
			completed++
		} else if w.Code != 404 || strings.Contains(w.Body.String(), "alpha") {
			t.Fatal("unexpected transfer", w.Code)
		}
	}
	c, e := s.readLinks()
	if e != nil || completed != 1 || c.Links[0].Downloads != 1 || send("GET", p, "").Code != 404 {
		t.Fatal("quota", e, completed)
	}
	s.shares.public.merge(&c)
	if c.Links[0].Bytes != 5 {
		t.Fatal("traffic")
	}
}
func TestPublicLinkOptionsAndCheck(t *testing.T) {
	s, _, l, send := setupLinkBrowser(t, false, 0)
	cfg, _ := s.readLinks()
	orig := cfg.revision()
	r := send("GET", linkChildPath(l, "", 0), "bytes=1-2")
	if r.Code != 206 || r.Body.String() != "lp" {
		t.Fatal("range")
	}
	s.shares.public.merge(&cfg)
	if cfg.Links[0].Bytes != 2 || cfg.Links[0].Downloads != 0 || orig != cfg.revision() {
		t.Fatal("partial metrics")
	}
	s.flushPublicLinks()
	if len(s.shares.public.savedTraffic) != 1 {
		t.Fatal("traffic flush")
	}
	p := M{"action": "options", "confirm": true, "id": l.ID, "revision": orig, "limit": 1000001, "autoCheck": true}
	if _, _, e := cfg.change(p, nil, nil, nil); e == nil {
		t.Fatal("oversized limit")
	}
	p["limit"] = 2
	next, selected, e := cfg.change(p, nil, nil, nil)
	if e != nil || selected.Token != l.Token || selected.Path != l.Path || selected.Limit != 2 || !selected.AutoCheck {
		t.Fatal("options", e)
	}
	if e = s.installLinks(next, selected, nil, nil); e != nil {
		t.Fatal(e)
	}
	now := time.Now().Unix()
	a := &s.shares.public
	if a.dueProbe(next, now) != l.ID {
		t.Fatal("not scheduled")
	}
	g := a.servers[l.Port].grant(l.Token)
	g.probe.Store(&linkProbeStatus{now, "ok"})
	if a.dueProbe(next, now+3599) != "" || a.dueProbe(next, now+3600) != l.ID {
		t.Fatal("wrong schedule")
	}
	if _, e = s.publicLinkQR(M{"id": l.ID, "revision": orig}); e == nil {
		t.Fatal("stale QR")
	}
	out, e := s.publicLinkQR(M{"id": l.ID, "revision": next.revision()})
	if e != nil || !strings.HasPrefix(gs(out, "svg"), "<svg ") || strings.Contains(gs(out, "svg"), l.Token) {
		t.Fatal("QR", e)
	}
}
func TestPublicLinkMixedCreate(t *testing.T) {
	v, _, l := linkFixture(t)
	cfg := linkConfig{Links: []publicLink{}}
	p := M{"action": "create", "confirm": true, "domain": l.Domain, "port": l.Port, "bind": l.Bind, "peer": "", "mode": "keendns", "folder": true, "path": "out", "volume": v.ID, "password": "", "expires": 0, "limit": 3, "autoCheck": true, "revision": cfg.revision()}
	c, entry, e := cfg.change(p, nil, nil, []usbVolume{v})
	if e != nil || !entry.Folder || entry.Limit != 3 || !entry.AutoCheck {
		t.Fatal(e)
	}
	c.Links = append(c.Links, l)
	if c.validate() == nil {
		t.Fatal("overlap")
	}
	for _, s := range []string{"1/", "-1/-", "0/" + base64.RawURLEncoding.EncodeToString([]byte("../")), "8193/-", "1/~"} {
		if _, _, ok := parseLinkChild(s); ok {
			t.Fatal("child", s)
		}
	}
}
