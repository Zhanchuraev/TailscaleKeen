package cloudportal

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPortalGuards(t *testing.T) {
	p := &portal{config: config{Origin: "https://cloud.example.org:8443"}, client: &http.Client{}, sessions: map[string]session{}}
	h := p.web()
	for _, q := range []struct {
		method, path, origin string
		want                 int
	}{
		{"GET", "/", "", 200}, {"GET", "/static/app.js", "", 200}, {"GET", "/static/app.css", "", 200},
		{"GET", "/web/admin", "", 404}, {"GET", "/api/v2/token", "", 404},
		{"POST", "/drive-api/login", p.Origin, 403}, {"POST", "/drive-api/login", "https://other.example.org", 403},
		{"GET", "/drive-api/session", "https://other.example.org", 403},
		{"GET", "/drive-api/list", "", 401},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(q.method, q.path, nil)
		r.Header.Set("Origin", q.origin)
		h.ServeHTTP(w, r)
		if w.Code != q.want || w.Header().Get("Content-Security-Policy") == "" {
			t.Errorf("%s %s: %d", q.method, q.path, w.Code)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/drive-api/session", nil))
	cs := w.Result().Cookies()
	if len(cs) != 1 || !cs[0].HttpOnly || !cs[0].Secure || cs[0].Name != sessionKey || cs[0].Path != "/" || cs[0].Domain != "" || !strings.Contains(w.Body.String(), `"authenticated":false`) {
		t.Fatal("invalid anonymous session")
	}
	for _, check := range []struct {
		origin, site, token string
		want                int
	}{
		{"", "same-origin", "", 403},
		{"", "", "wrong", 403},
		{"https://foreign.example", "same-site", "known", 403},
		{"", "cross-site", "known", 403},
		{"", "", "known", 200},
	} {
		p.sessions["test"] = session{CSRF: "known", Until: time.Now().Add(time.Minute)}
		r := httptest.NewRequest("POST", "/drive-api/logout", strings.NewReader("{}"))
		r.AddCookie(&http.Cookie{Name: sessionKey, Value: "test"})
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", check.token)
		r.Header.Set("Origin", check.origin)
		r.Header.Set("Sec-Fetch-Site", check.site)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != check.want {
			t.Errorf("proxy check %d want %d", w.Code, check.want)
		}
	}
	if p.dav() != "https://dav.example.org:8443" {
		t.Fatal("port lost")
	}
	for range 24 {
		if !p.davRate(true) {
			t.Fatal("rate")
		}
	}
	if p.davRate(false) {
		t.Fatal("no backoff")
	}
	for i := range p.davFailures {
		p.davFailures[i] = time.Now().Add(-2 * time.Minute)
	}
	if !p.davRate(false) {
		t.Fatal("backoff did not expire")
	}
}
func TestPortalPaths(t *testing.T) {
	for _, s := range []string{"", "..", "a/..", "/a", "a//b", "a/.", "a\\b", "a/\n", ".tsk-HISTORY/a", "b/.tsk-upload-test"} {
		if valid(s) {
			t.Errorf("accepted %q", s)
		}
	}
	if !valid("Личное/Отчёт 2026.pdf") {
		t.Error("valid name")
	}
}
