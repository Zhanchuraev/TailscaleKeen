package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShareDAVSameOrigin(t *testing.T) {
	const origin = "http://100.64.0.10:9211"
	for _, tc := range []struct {
		method, origin, site string
		allowed              bool
	}{
		{"GET", "", "none", true},
		{"GET", origin, "same-origin", true},
		{"GET", "", "same-site", true},
		{"GET", "null", "", false},
		{"GET", origin, "cross-site", false},
		{"GET", "http://100.64.0.10:8092", "same-site", false},
		{"OPTIONS", "https://other.invalid", "", false},
		{"PROPFIND", "", "", true},
		{"PROPFIND", "https://other.invalid", "same-origin", false},
		{"PUT", "", "", true},
		{"PUT", origin, "same-origin", false},
		{"PUT", "", "cross-site", false},
	} {
		q := httptest.NewRequest(tc.method, "/", nil)
		q.Host = "100.64.0.10:9211"
		if tc.origin != "" {
			q.Header.Set("Origin", tc.origin)
		}
		if tc.site != "" {
			q.Header.Set("Sec-Fetch-Site", tc.site)
		}
		if davSameOrigin(q) != tc.allowed {
			t.Errorf("origin check failed for %+v", tc)
		}
	}
	for _, header := range []string{"Origin", "Sec-Fetch-Site"} {
		q := httptest.NewRequest("GET", "/", nil)
		q.Header.Add(header, map[string]string{"Origin": "http://" + q.Host, "Sec-Fetch-Site": "none"}[header])
		q.Header.Add(header, "another")
		if davSameOrigin(q) {
			t.Fatalf("duplicate %s", header)
		}
	}
}

func TestShareDAVDirectory(t *testing.T) {
	v := usbFixture(t)
	s := &Service{state: t.TempDir()}
	usbTestWrite(t, v.root, "Docs/album/a b.html", "<script>hello</script>")
	usbTestWrite(t, v.root, "Docs/<img>.txt", "ok")
	r := shareRule{Kind: "webdav", Path: "Docs", Volume: v.ID, Name: "Фото & книги"}
	get := func(method, url string, writer bool, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, url, nil)
		req.Header.Set("Authorization", "Bearer private-auth")
		req.Header.Set("Proxy-Authorization", "Basic private-proxy")
		req.Header.Set("Cookie", "private-cookie")
		if method == "PROPFIND" {
			req.Header.Set("Depth", "1")
		}
		if method == "GET" && strings.HasSuffix(url, ".html") {
			req.Header.Set("Range", "bytes=1-6")
		}
		w := httptest.NewRecorder()
		s.serveDAVVolume(v, r, writer, w, req, func() bool { return true })
		if w.Code != status {
			t.Fatalf("%s %s: %d want %d", method, url, w.Code, status)
		}
		if req.Header.Get("Authorization")+req.Header.Get("Proxy-Authorization")+req.Header.Get("Cookie") != "" || w.Header().Get("Set-Cookie") != "" || strings.Contains(w.Body.String(), "private-") || strings.Contains(w.Body.String(), v.root) || w.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") {
			t.Fatal("unsanitized DAV reply")
		}
		return w
	}
	for _, writer := range []bool{false, true} {
		h := get("OPTIONS", "/", writer, 204).Header()
		if h.Get("DAV") != "1" || !strings.Contains(h.Get("Allow"), "PROPFIND") || strings.Contains(h.Get("Allow"), "PUT") != writer {
			t.Fatal(h)
		}
	}
	body := get("GET", "/", false, 200).Body.String()
	if !strings.Contains(body, "Фото &amp; книги") || !strings.Contains(body, `href="/album/"`) || !strings.Contains(body, "&lt;img&gt;") || strings.Contains(body, "<img>") || strings.Contains(body, "На уровень выше") {
		t.Fatal(body)
	}
	if get("HEAD", "/", true, 200).Body.Len() != 0 {
		t.Fatal("HEAD with directory body")
	}
	if loc := get("GET", "/album", false, 301).Header().Get("Location"); loc != "/album/" {
		t.Fatal(loc)
	}
	body = get("GET", "/album/", true, 200).Body.String()
	if !strings.Contains(body, `href="/"`) || !strings.Contains(body, `href="/album/a%20b.html"`) || !strings.Contains(body, "добавлять") {
		t.Fatal(body)
	}
	w := get("GET", "/album/a%20b.html", false, 206)
	if w.Body.String() != "script" || w.Header().Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") || w.Header().Get("ETag") == "" {
		t.Fatal(w.Header(), w.Body.String())
	}
	if get("HEAD", "/album/a%20b.html", false, 200).Body.Len() != 0 {
		t.Fatal("HEAD with file body")
	}
	body = get("PROPFIND", "/album", false, 207).Body.String()
	if !strings.Contains(body, "<href>/album/a%20b.html</href>") || strings.Contains(body, "Docs") {
		t.Fatal(body)
	}
	for _, method := range []string{"POST", "DELETE", "MOVE", "COPY", "MKCOL", "LOCK", "UNLOCK", "PROPPATCH"} {
		get(method, "/", true, 405)
	}
}

func TestShareDAVIsolation(t *testing.T) {
	v := usbFixture(t)
	s := &Service{state: t.TempDir()}
	usbTestWrite(t, v.root, "Other/secret.txt", "private")
	usbTestWrite(t, v.root, "Docs/album/photo.txt", "ok")
	usbTestWrite(t, v.root, "Docs/.hidden", "private")
	usbTestWrite(t, v.root, "Docs/token.key", "private")
	if err := os.Symlink("../Other", filepath.Join(v.root, "Docs", "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(v.root, "Other", "secret.txt"), filepath.Join(v.root, "Docs", "hard")); err != nil {
		t.Fatal(err)
	}
	r := shareRule{Kind: "webdav", Path: "Docs", Volume: v.ID}
	do := func(method, url string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, url, nil)
		req.Header.Set("Depth", "1")
		w := httptest.NewRecorder()
		s.serveDAVVolume(v, r, true, w, req, func() bool { return true })
		return w
	}
	for _, method := range []string{"GET", "PROPFIND"} {
		w := do(method, "/")
		if !strings.Contains(w.Body.String(), "album") {
			t.Fatal(w.Body.String())
		}
		for _, bad := range []string{".hidden", "token.key", "link", "hard", "secret.txt", "Other", v.root} {
			if strings.Contains(w.Body.String(), bad) {
				t.Fatalf("%s leaked %q", method, bad)
			}
		}
	}
	for _, method := range []string{"GET", "HEAD", "PROPFIND", "PUT"} {
		for _, url := range []string{"/../Other/secret.txt", "/%2e%2e/Other/x", "/album%2Fphoto.txt", "/album//photo.txt", "/album/photo.txt/", "/album%5cphoto.txt", "/.hidden", "/token.key", "/link/secret.txt", "/link/new.txt", "/hard", "http://dav.invalid/album/photo.txt"} {
			w := do(method, url)
			if w.Code < 400 || strings.Contains(w.Body.String(), "private") || strings.Contains(w.Body.String(), v.root) {
				t.Fatalf("%s %s returned %d", method, url, w.Code)
			}
		}
	}
	for _, p := range []string{"", "..", "/Docs", "Docs/album/photo.txt", "Docs/link"} {
		r.Path = p
		if do("GET", "/").Code != 404 || do("PUT", "/new.txt").Code < 400 {
			t.Fatalf("invalid grant %q", p)
		}
	}
	r.Path = "Docs"
	v.mountID = "stale"
	if do("PROPFIND", "/").Code != 404 || do("PUT", "/new.txt").Code < 400 {
		t.Fatal("accepted stale volume")
	}
}

func TestShareDAVNewFilesOnly(t *testing.T) {
	v := usbFixture(t)
	s := &Service{state: t.TempDir()}
	usbTestWrite(t, v.root, "Docs/album/existing.txt", "ok")
	r := shareRule{Kind: "webdav", Path: "Docs", Volume: v.ID}
	allowed := func() bool { return true }
	put := func(req *http.Request, writer bool, permit func() bool, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		s.serveDAVVolume(v, r, writer, w, req, permit)
		if w.Code != status || w.Body.Len() != 0 {
			t.Fatalf("PUT %s: %d want %d (%s)", req.URL, w.Code, status, w.Body.String())
		}
		return w
	}
	newFile := func() *http.Request {
		return httptest.NewRequest("PUT", "/album/new%20file.txt", strings.NewReader("test"))
	}
	put(newFile(), false, allowed, 403)
	put(newFile(), true, nil, 403)
	revoked := false
	put(newFile(), true, func() bool {
		if revoked {
			return false
		}
		revoked = true
		return true
	}, 403)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	put(newFile().WithContext(ctx), true, allowed, 503)
	q := newFile()
	q.ContentLength = -1
	put(q, true, allowed, 411)
	q = newFile()
	q.ContentLength = dropMax + 1
	put(q, true, allowed, 413)
	q = newFile()
	q.Header.Set("Content-Range", "bytes 0-3/7")
	put(q, true, allowed, 400)
	q = newFile()
	q.Header.Set("Origin", "https://dav.invalid")
	put(q, true, allowed, 403)
	put(httptest.NewRequest("PUT", "/", nil), true, allowed, 409)
	put(httptest.NewRequest("PUT", "/album/existing.txt", strings.NewReader("changed")), true, allowed, 409)
	if data, err := os.ReadFile(filepath.Join(v.root, "Docs", "album", "existing.txt")); err != nil || string(data) != "ok" {
		t.Fatal("overwritten existing file")
	}
	if files, err := os.ReadDir(filepath.Join(v.root, "Docs", "album")); err != nil || len(files) != 1 {
		t.Fatal("failed upload left a file", files, err)
	}
	q = newFile()
	q.Header.Set("If-None-Match", "*")
	if loc := put(q, true, allowed, 201).Header().Get("Location"); loc != "/album/new%20file.txt" {
		t.Fatal(loc)
	}
	put(newFile(), true, allowed, 409)
	q = newFile()
	q.Header.Set("If-None-Match", "*")
	put(q, true, allowed, 412)
	if data, err := os.ReadFile(filepath.Join(v.root, "Docs", "album", "new file.txt")); err != nil || string(data) != "test" {
		t.Fatal("new file unavailable", err)
	}
	put(httptest.NewRequest("PUT", "/empty", nil), true, allowed, 201)
}
