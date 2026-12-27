package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublicFilePageSharesGrantQuota(t *testing.T) {
	s, _, l, send := setupLinkBrowser(t, false, 1)
	base := "/d/" + l.Token
	page := base + "/page"
	html := send("GET", page, "")
	if html.Code != 200 || !strings.Contains(html.Header().Get("Content-Security-Policy"), "sandbox allow-downloads") || !strings.Contains(html.Body.String(), "demo.txt") || strings.Contains(html.Body.String(), "out/") || strings.Contains(html.Body.String(), "alpha") || !strings.Contains(html.Body.String(), `href="`+base+`"`) {
		t.Fatal("landing page leaked data or omitted download button")
	}
	if send("HEAD", page, "").Body.Len() != 0 || send("GET", page, "bytes=0-1").Code != 404 || send("GET", page+"/extra", "").Code != 404 {
		t.Fatal("unsupported method/path")
	}
	cfg, e := s.readLinks()
	if e != nil || cfg.Links[0].Downloads != 0 {
		t.Fatal("charged for viewing page", e)
	}
	m, e := s.publicLinkQR(M{"revision": cfg.revision(), "id": l.ID, "page": true})
	expected, _ := linkQRTarget(l.url() + "/page")
	if e != nil || gs(m, "svg") != expected {
		t.Fatal("wrong QR target", e)
	}
	if send("GET", base, "").Body.String() != "alpha" || send("GET", page, "").Code != 404 {
		t.Fatal("page bypassed quota")
	}
}
func TestPublicFilePageEscapesNamesAndRejectsDirectoryQR(t *testing.T) {
	s, _, l, send := setupLinkBrowser(t, true, 0)
	cfg, _ := s.readLinks()
	if _, e := s.publicLinkQR(M{"revision": cfg.revision(), "id": l.ID, "page": true}); e == nil || send("GET", "/d/"+l.Token+"/page", "").Code != 404 {
		t.Fatal("unexpected file page for folder")
	}
	w := httptest.NewRecorder()
	l.Path = "private/<img>.txt"
	l.filePage(w, httptest.NewRequest("GET", "/", nil), 0)
	if strings.Contains(w.Body.String(), "<img>") || !strings.Contains(w.Body.String(), "&lt;img&gt;.txt") {
		t.Fatal("unsafe filename")
	}
}
