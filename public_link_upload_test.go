package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func linkRequestFixture(t *testing.T) (*Service, usbVolume, publicLink, func(string, string, string, func(*http.Request)) *httptest.ResponseRecorder) {
	t.Helper()
	a, v, _, _ := usbManagerFixture(t)
	s := a.svc
	usbTestWrite(t, v.root, "out/private-note.txt", "private content")
	c := linkConfig{Links: []publicLink{}}
	req := M{"action": "request", "confirm": true, "mode": "keendns", "domain": "files.router.example:8443", "bind": "127.0.0.1", "port": 18100, "peer": "", "volume": v.ID, "path": "out", "password": "unit-test-fixture", "expires": int(time.Now().Unix()) + 3600, "revision": c.revision(), "uploadMiB": 1}
	for _, bad := range []M{{"password": ""}, {"expires": 0}, {"expires": int(time.Now().Unix()) + 8*86400}, {"uploadMiB": 0}, {"uploadMiB": 2049}, {"uploadMiB": 1.5}, {"confirm": false}, {"limit": 2}} {
		p := M{}
		for k, val := range req {
			p[k] = val
		}
		for k, val := range bad {
			p[k] = val
		}
		if _, _, e := c.change(p, nil, nil, []usbVolume{v}); e == nil {
			t.Fatal("invalid request accepted")
		}
	}
	next, l, e := c.change(req, nil, nil, []usbVolume{v})
	if e != nil {
		t.Fatal(e)
	}
	if !l.Folder || l.Limit != 1 || l.UploadMiB != 1 || !strings.HasPrefix(l.url(), "https://"+l.Domain+"/u/") {
		t.Fatal("wrong capability type")
	}
	for _, p := range []M{
		{"action": "options", "limit": 2, "autoCheck": false},
		{"action": "replace", "path": "out/private-note.txt", "volume": v.ID},
	} {
		p["confirm"] = true
		p["revision"] = next.revision()
		p["id"] = l.ID
		if _, _, e := next.change(p, nil, nil, []usbVolume{v}); e == nil {
			t.Fatal("mutable request")
		}
	}
	if e = writeJSON(s.linkPath(), next); e != nil {
		t.Fatal(e)
	}
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	h := &linkServer{origin: l.linkOrigin, ln: ln, server: &http.Server{Handler: http.NotFoundHandler()}}
	s.syncPublicLinks(next, nil, nil, h)
	t.Cleanup(s.shares.public.closeAll)
	return s, v, *l, func(method, target, body string, edit func(*http.Request)) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:22000"
		r.SetBasicAuth("file", "unit-test-fixture")
		if method == "POST" {
			r.Header.Set("Content-Type", "application/octet-stream")
			r.Header.Set("Origin", "https://"+l.Domain)
			r.Header.Set("X-TSK-Upload", "1")
		}
		if edit != nil {
			edit(r)
		}
		w := httptest.NewRecorder()
		s.handlePublicDownload(h, w, r, s.linkCaller, func() ([]usbVolume, error) { return []usbVolume{v}, nil })
		return w
	}
}

func TestPublicLinkRequestWriteOnly(t *testing.T) {
	s, v, l, send := linkRequestFixture(t)
	target := "/u/" + l.Token
	if w := send("GET", target, "", func(r *http.Request) { r.Header.Del("Authorization") }); w.Code != 401 {
		t.Fatal("missing password", w.Code)
	}
	if w := send("GET", target, "", nil); w.Code != 200 || strings.Contains(w.Body.String(), "private-note") || strings.Contains(w.Body.String(), l.Token) || !strings.Contains(w.Header().Get("Content-Security-Policy"), "nonce-") {
		t.Fatal("invalid form", w.Code)
	}
	for _, p := range []string{"/d/" + l.Token, target + "/private-note.txt", target + "?foo=1"} {
		if w := send("GET", p, "", nil); w.Code != 404 {
			t.Fatal("request disclosed data", w.Code)
		}
	}
	for _, edit := range []func(*http.Request){
		func(r *http.Request) { r.ContentLength = 1<<20 + 1 }, func(r *http.Request) { r.ContentLength = -1 },
		func(r *http.Request) { r.Header.Set("Origin", "https://other.invalid") },
		func(r *http.Request) { r.Header.Del("X-TSK-Upload") }, func(r *http.Request) { r.Header.Set("Range", "bytes=0-") },
		func(r *http.Request) { r.Header.Set("Content-Disposition", "attachment") },
		func(r *http.Request) { r.RemoteAddr = "192.0.2.1:2211" },
	} {
		if w := send("POST", target, "data", edit); w.Code != 404 {
			t.Fatal("invalid upload accepted", w.Code)
		}
	}
	if w := send("POST", target, "short", func(r *http.Request) { r.ContentLength = 7 }); w.Code != 409 {
		t.Fatal("short body", w.Code)
	}
	if w := send("POST", target, "completed", nil); w.Code != 201 {
		t.Fatal("upload failed", w.Code, w.Body.String())
	}
	if w := send("POST", target, "another", nil); w.Code != 404 {
		t.Fatal("allowed second upload", w.Code)
	}
	if w := send("GET", target, "", nil); w.Code != 404 {
		t.Fatal("used link still visible", w.Code)
	}
	b, err := os.ReadFile(filepath.Join(v.root, "out", l.uploadName()))
	if err != nil || string(b) != "completed" {
		t.Fatal("bad file", err)
	}
	cfg, err := s.readLinks()
	if err != nil || cfg.Links[0].Downloads != 1 {
		t.Fatal("charge not persisted", err)
	}
	if entries, e := os.ReadDir(filepath.Join(v.root, "out")); e != nil || len(entries) != 2 {
		t.Fatal("partial file", e)
	}
}
func TestPublicLinkRequestNoReplace(t *testing.T) {
	_, v, l, send := linkRequestFixture(t)
	usbTestWrite(t, v.root, "out/"+l.uploadName(), "existing")
	if w := send("POST", "/u/"+l.Token, "replacement", nil); w.Code != 409 {
		t.Fatal(w.Code)
	}
	b, err := os.ReadFile(filepath.Join(v.root, "out", l.uploadName()))
	if err != nil || string(b) != "existing" {
		t.Fatal("replaced existing data", err)
	}
	_, _, old, read := setupLinkBrowser(t, true, 0)
	for _, p := range []string{"/u/", "/d/"} {
		if w := read("POST", p+old.Token, ""); w.Code != 404 {
			t.Fatal("legacy grant gained write access")
		}
	}
	var throttle uploadThrottle
	now := time.Now()
	for i := range 10 {
		if throttle.allow(now) != (i < 8) {
			t.Fatal("rate limit")
		}
	}
	if !throttle.allow(now.Add(time.Minute)) {
		t.Fatal("limit not released")
	}
}

func TestPublicLinkRequestStaysLocal(t *testing.T) {
	links := func(data M) (M, error) {
		if data != nil {
			t.Fatal("remote write")
		}
		return M{"revision": "current", "links": []M{
			{"id": "legacy", "active": true, "available": true, "url": "public", "domain": "public.example", "uploadMiB": 0},
			{"id": "upload", "active": true, "available": true, "url": "private", "domain": "private.example", "uploadMiB": 128},
		}}, nil
	}
	do := func(q M) (M, error) { return fleetFileLinks(t.Context(), q, nil, links) }
	view, e := do(M{"action": "links"})
	if e != nil || strings.Contains(string(jsonBytes(view)), "private") || !strings.Contains(string(jsonBytes(view)), "public.example") {
		t.Fatal("requests leaked to fleet", e)
	}
	if result, e := do(M{"action": "copy", "id": "legacy", "revision": "current"}); e != nil || gs(result, "url") != "public" {
		t.Fatal("legacy copy", e)
	}
	for _, q := range []M{
		{"action": "copy", "id": "upload", "revision": "current"},
		{"action": "revoke", "id": "upload", "revision": "current", "confirm": true},
		{"action": "request", "revision": "current", "confirm": true},
	} {
		if _, e := do(q); e == nil {
			t.Fatal("remote upload action accepted")
		}
	}
}
