package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Simulate a client closing the socket after the first two bytes.
type twoByteWriter struct{ *httptest.ResponseRecorder }

func (w twoByteWriter) Write(p []byte) (int, error) {
	n, _ := w.ResponseRecorder.Write(p[:min(2, len(p))])
	return n, io.ErrUnexpectedEOF
}

func TestPublicDownloadCheckpointBoundToFileAndOneAttempt(t *testing.T) {
	s, v, l, _ := setupLinkBrowser(t, true, 1)
	c, _ := s.readLinks()
	c.Links[0].Presentation.Resume = true
	if e := s.installLinks(c, &c.Links[0], nil, nil); e != nil {
		t.Fatal(e)
	}
	h := s.shares.public.servers[l.Port]
	usbTestWrite(t, v.root, "out/other.txt", "bravo")
	attempt := func(name, tag, span string, abort bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", linkChildPath(l, name, 0), nil)
		r.RemoteAddr = "127.0.0.1:5792"
		if tag != "" {
			r.Header.Set("If-Range", tag)
		}
		if span != "" {
			r.Header.Set("Range", span)
		}
		w := httptest.NewRecorder()
		var writer http.ResponseWriter = w
		if abort {
			writer = twoByteWriter{w}
		}
		s.handlePublicDownload(h, writer, r, s.linkCaller, func() ([]usbVolume, error) { return []usbVolume{v}, nil })
		return w
	}
	first := attempt("demo.txt", "", "", true)
	etag := first.Header().Get("ETag")
	if first.Code != 200 || first.Body.String() != "al" || etag == "" || first.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatalf("bad initial response %d", first.Code)
	}
	for _, item := range []struct{ name, tag, span string }{
		{"demo.txt", "", ""}, {"demo.txt", etag, "bytes=0-"}, {"demo.txt", "wrong", "bytes=1-"}, {"demo.txt", etag, "bytes=4-"},
		{"other.txt", etag, "bytes=2-"}, {"demo.txt", etag, "bytes=1-2"},
	} {
		if bad := attempt(item.name, item.tag, item.span, false); bad.Code != 404 {
			t.Errorf("unexpected resume response %d", bad.Code)
		}
	}
	again := attempt("demo.txt", etag, "bytes=2-", false)
	if again.Code != 206 || again.Body.String() != "pha" || again.Header().Get("ETag") != etag {
		t.Fatalf("invalid suffix %d", again.Code)
	}
	if attempt("demo.txt", etag, "bytes=2-", false).Code != 404 {
		t.Fatal("checkpoint reused")
	}
	cfg, e := s.readLinks()
	if e != nil || cfg.Links[0].Downloads != 1 {
		t.Fatal("quota changed", e)
	}
	if rows := s.shares.public.journal.rows(l.ID); len(rows) != 2 || !rows[0].Complete || rows[1].Complete {
		t.Fatal("journal completion")
	}
}

func TestPublicDownloadTransferControlAndArchive(t *testing.T) {
	s, _, l, send := setupLinkBrowser(t, false, 0)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	transfers := &s.shares.public.transfers
	item := transfers.begin(l, "one", 1, cancel)
	item.sent.Add(2)
	if transfers.stop("other", item.id) || transfers.stop(l.ID, "wrong") {
		t.Fatal("unscoped cancellation")
	}
	if rows := transfers.rows(l.ID); len(rows) != 1 || rows[0]["bytes"] != int64(3) {
		t.Fatal("progress absent")
	}
	if !transfers.stop(l.ID, item.id) || ctx.Err() == nil || len(transfers.rows(l.ID)) != 0 {
		t.Fatal("cancellation failed")
	}
	transfers.end(item)
	cfg, _ := s.readLinks()
	change := func(enable bool) {
		next, row, e := cfg.change(M{"action": "presentation", "id": l.ID, "confirm": true, "revision": cfg.revision(), "presentation": M{
			"title": "<script>", "logo": "", "archive": enable, "preview": false, "resume": false,
		}}, nil, nil, nil)
		if e != nil {
			t.Fatal(e)
		}
		if e = s.installLinks(next, row, nil, nil); e != nil {
			t.Fatal(e)
		}
		cfg = next
	}
	change(true)
	first := send("GET", "/d/"+l.Token, "")
	if first.Code != 200 {
		t.Fatal(first.Code)
	}
	s.syncLinkJournal(cfg, true)
	data, e := os.ReadFile(s.linkPath() + ".history")
	if e != nil || strings.Contains(string(data), l.Token) || strings.Contains(string(data), "demo.txt") {
		t.Fatal("unsafe or missing archive", e)
	}
	fresh := NewService(s.state)
	fresh.syncLinkJournal(cfg, false)
	if rows := fresh.shares.public.journal.rows(l.ID); len(rows) != 1 || rows[0].Bytes != 5 {
		t.Fatal("did not restore")
	}
	change(false)
	if _, e = os.Stat(s.linkPath() + ".history"); !os.IsNotExist(e) {
		t.Fatal("history retained after opt-out")
	}
}

func TestPublicDownloadBrandingAndScopedPreview(t *testing.T) {
	s, v, l, _ := setupLinkBrowser(t, true, 0)
	c, _ := s.readLinks()
	row := &c.Links[0]
	row.Presentation = linkPresentation{Title: "<unsafe>", Logo: "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=", Preview: true}
	row.Password = passwordHash("primary-pass")
	if !row.editRecipient(M{"mode": "add", "name": "read", "password": "scoped-pass", "limit": 0, "subfolder": "docs", "speedKiB": 1024}) {
		t.Fatal("subfolder configuration")
	}
	for _, bad := range []M{
		{"mode": "quota", "name": "read", "limit": 0, "speedKiB": 1048577},
		{"mode": "quota", "name": "read", "limit": 0, "subfolder": "../escape"},
		{"mode": "quota", "name": "file", "limit": 0, "subfolder": "docs"},
	} {
		if row.editRecipient(bad) {
			t.Fatal("invalid setting")
		}
	}
	if e := c.validate(); e != nil {
		t.Fatal(e)
	}
	if e := s.installLinks(c, row, nil, nil); e != nil {
		t.Fatal(e)
	}
	usbTestWrite(t, v.root, "out/docs/example.pdf", "%PDF-1.6\n")
	usbTestWrite(t, v.root, "out/docs/fake.pdf", "<html>no</html>")
	send := func(target string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", target, nil)
		r.SetBasicAuth("read", "scoped-pass")
		r.RemoteAddr = "127.0.0.1:9654"
		w := httptest.NewRecorder()
		s.handlePublicDownload(s.shares.public.servers[l.Port], w, r, s.linkCaller, func() ([]usbVolume, error) { return []usbVolume{v}, nil })
		return w
	}
	base := linkChildPath(l, "", 0)
	index := send(base)
	body := index.Body.String()
	if index.Code != 200 || strings.Contains(body, "demo.txt") || strings.Contains(body, "<unsafe>") || !strings.Contains(body, "&lt;unsafe&gt;") || !strings.Contains(body, "image/png;base64,") || !strings.Contains(body, "example.pdf") {
		t.Fatal("bad scoped listing", index.Code)
	}
	if send(linkChildPath(l, "demo.txt", 0)).Code != 404 {
		t.Fatal("scoped directory escape")
	}
	files := publicArchiveFiles(t, send(linkFolderZip(l, "")))
	if len(files) != 3 || files["docs/example.pdf"] != "%PDF-1.6\n" {
		t.Fatal("scoped ZIP escaped", files)
	}
	preview := func(name string) string { return strings.Replace(linkChildPath(l, name, 0), "/0/", "/preview/0/", 1) }
	if w := send(preview("example.pdf")); w.Code != 200 || w.Header().Get("Content-Type") != "application/pdf" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "inline") {
		t.Fatal("missing preview", w.Code)
	}
	if send(preview("fake.pdf")).Code != 404 {
		t.Fatal("mislabelled content")
	}
	if (linkPresentation{Logo: "YmFk"}).valid() {
		t.Fatal("invalid image accepted")
	}
}

func TestPublicDownloadMultipleUploadSlots(t *testing.T) {
	s, v, l, send := linkRequestFixture(t)
	c, _ := s.readLinks()
	c.Links[0].Limit = 2
	if c.validate() != nil {
		t.Fatal("invalid slots")
	}
	if e := s.installLinks(c, &c.Links[0], nil, nil); e != nil {
		t.Fatal(e)
	}
	base := "/u/" + l.Token
	for i, name := range []string{"first", "second"} {
		if w := send("POST", base, name, nil); w.Code != 201 {
			t.Fatalf("failed slot %d %d", i, w.Code)
		}
		l.Limit = 2
		l.Downloads = int64(i)
		contents, e := os.ReadFile(filepath.Join(v.root, "out", l.uploadName()))
		if e != nil || string(contents) != name {
			t.Fatal("wrong slot")
		}
	}
	if send("POST", base, "extra", nil).Code != 404 {
		t.Fatal("over quota")
	}
	saved, _ := s.readLinks()
	if saved.Links[0].Downloads != 2 {
		t.Fatal("wrong upload count")
	}
	saved.Links[0].Limit = 17
	if saved.validate() == nil {
		t.Fatal("unbounded upload")
	}
}

func TestPublicDownloadSuffixScopeAndExpiry(t *testing.T) {
	var a linkResumes
	const tag = "attempt"
	a.save(tag, "reader", "file", 0, 16)
	req := httptest.NewRequest("GET", "/d/", nil)
	req.Header.Set("If-Range", tag)
	req.Header.Set("Range", "bytes=4-")
	if id, _ := a.resume(req, "other", "file", true); id != "" {
		t.Fatal("cross-account resume")
	}
	a.save(tag, "reader", "file", 0, 3<<20)
	if id, _ := a.resume(req, "reader", "file", true); id != "" {
		t.Fatal("excessive overlap")
	}
	a.save(tag, "reader", "file", 0, 16)
	req.Header.Add("Range", "bytes=5-")
	if id, _ := a.resume(req, "reader", "file", true); id != "" {
		t.Fatal("ambiguous range")
	}
	req.Header.Set("Range", "bytes=4-")
	old := a.tickets[tag]
	old.expires = time.Now().Add(-1 * time.Second)
	a.tickets[tag] = old
	if id, _ := a.resume(req, "reader", "file", true); id != "" {
		t.Fatal("stale resume")
	}
}
