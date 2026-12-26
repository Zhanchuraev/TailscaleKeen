package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func adminSessionFixture(t *testing.T) (*App, *http.Cookie, *Session) {
	t.Helper()
	app := testPanel(t)
	writeTestJSON(t, app.acc.path, M{"username": "fixture", "password_hash": "synthetic-revision"})
	id, s := app.createSession("fixture")
	return app, &http.Cookie{Name: "ts_panel", Value: id}, s
}

func TestAdminSessionPreflight(t *testing.T) {
	app, cookie, s := adminSessionFixture(t)
	for _, tc := range []struct {
		path, failure string
		want          int
	}{
		{"/api/admin", "anonymous", 401},
		{"/api/login", "no-csrf", 403},
		{"/api/admin", "duplicate-csrf", 403},
		{"/api/admin", "duplicate-origin", 403},
		{"/api/logout", "invalid-origin", 403},
		{"/api/logout", "tls-downgrade", 403},
		{"/api/login", "large-login", 413},
		{"/api/admin", "large-admin", 413},
	} {
		t.Run(tc.failure, func(t *testing.T) {
			body := strings.NewReader("{}")
			r := httptest.NewRequest("POST", "https://router.test"+tc.path, body)
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-CSRF-Token", s.csrf)
			r.Header.Set("Origin", "https://router.test")
			if tc.failure != "anonymous" {
				r.AddCookie(cookie)
			}
			switch tc.failure {
			case "no-csrf":
				r.Header.Del("X-CSRF-Token")
			case "duplicate-csrf":
				r.Header.Add("X-CSRF-Token", s.csrf)
			case "duplicate-origin":
				r.Header.Add("Origin", "https://router.test")
			case "invalid-origin":
				r.Header.Set("Origin", "https://router.test/path")
			case "tls-downgrade":
				r.Header.Set("Origin", "http://router.test")
			case "large-login":
				r.ContentLength = 16<<10 + 1
			case "large-admin":
				r.ContentLength = 512<<10 + 1
			}
			w := httptest.NewRecorder()
			app.ServeHTTP(w, r)
			if w.Code != tc.want || body.Len() != 2 {
				t.Fatalf("status %d, unread %d", w.Code, body.Len())
			}
		})
	}
	for _, scheme := range []string{"http", "https"} {
		w := panelRequest(app, "GET", scheme+"://router.test/api/session", nil, nil, "")
		cs := w.Result().Cookies()
		if w.Code != 200 || len(cs) != 1 || !cs[0].HttpOnly || cs[0].Secure != (scheme == "https") {
			t.Errorf("wrong %s cookie flags", scheme)
		}
	}
}

type adminReadHook struct {
	io.Reader
	onRead func()
}

func (b *adminReadHook) Read(p []byte) (int, error) {
	if b.onRead != nil {
		b.onRead()
		b.onRead = nil
	}
	return b.Reader.Read(p)
}

func TestAdminSessionRecheckAfterRead(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       int
	}{
		{"truncated", "{}", 400},
		{"bad-utf8", "{\"key\":\"\xff\"}", 400},
		{"logout", "{}", 401},
		{"same-host-tls-frontend", "{}", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, cookie, s := adminSessionFixture(t)
			r := httptest.NewRequest("POST", "http://router.test/api/logout", strings.NewReader(tc.body))
			r.AddCookie(cookie)
			r.Header.Set("Origin", "https://router.test")
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-CSRF-Token", s.csrf)
			switch tc.name {
			case "truncated":
				r.ContentLength++
			case "logout":
				r.Body = io.NopCloser(&adminReadHook{r.Body, func() { app.dropSession(cookie.Value) }})
			}
			w := httptest.NewRecorder()
			app.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatalf("status %d, want %d", w.Code, tc.want)
			}
		})
	}
}

func TestAdminSessionRevocation(t *testing.T) {
	for _, event := range []string{"logout", "reset", "expired", "evicted", "clear"} {
		t.Run(event, func(t *testing.T) {
			app, cookie, s := adminSessionFixture(t)
			ctx, stop := s.adminContext(t.Context())
			defer stop()
			if ctx.Err() != nil {
				t.Fatal(ctx.Err())
			}
			switch event {
			case "logout":
				_, other := app.createSession("fixture")
				if w := panelRequest(app, "POST", "/api/logout", M{}, cookie, s.csrf); w.Code != 200 || other.lifetime.Err() != nil {
					t.Fatal("logout should retire only its caller")
				}
			case "reset":
				writeTestJSON(t, app.acc.path, M{"username": "fixture", "password_hash": "changed-revision"})
			case "expired":
				s.expires = time.Now().Add(-time.Second)
			case "evicted":
				s.expires = time.Now().Add(time.Hour)
				for range 128 {
					app.createSession("fixture")
				}
			case "clear":
				app.clearSessions()
			}
			if app.session(cookie.Value) != nil {
				t.Fatal("retained revoked session")
			}
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
				t.Fatal("outstanding request not cancelled")
			}
			next, cancel := s.adminContext(t.Context())
			defer cancel()
			if next.Err() == nil {
				t.Fatal("revoked session started another request")
			}
		})
	}
}

func TestAdminSessionControllerBoundary(t *testing.T) {
	app, cookie, s := adminSessionFixture(t)
	calls := 0
	client := &http.Client{Transport: adminTestRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})}
	api := adminAPI{ctx: t.Context(), client: client, token: providerTestToken, base: "https://control.example", remaining: adminMaxBytes, sessionValid: func() bool { return app.session(cookie.Value) == s }}
	if err := api.call("GET", "/nodes", nil, "", &M{}); err != nil || calls != 1 {
		t.Fatalf("initial read: %v", err)
	}
	writeTestJSON(t, app.acc.path, M{"username": "fixture", "password_hash": "changed-revision"})
	if err := api.call("POST", "/users", M{}, "", nil); err == nil || calls != 1 {
		t.Fatal("attempted write after password change")
	}
	if _, _, err := api.requestPolicy("", "", false); err == nil || calls != 1 {
		t.Fatal("attempted policy read after password change")
	}
}

func TestAdminSessionRememberOnlyWhileActive(t *testing.T) {
	state := t.TempDir()
	active := true
	q := adminLoginRequest{adminRequest: adminRequest{Provider: "headscale", Action: "list", Server: "https://control.example", Token: providerTestToken, sessionValid: func() bool { return active }}, Remember: true}
	factory := func(context.Context, string, adminLookup) (*http.Client, error) {
		return &http.Client{Transport: adminTestRoundTrip(func(r *http.Request) (*http.Response, error) {
			if strings.HasSuffix(r.URL.Path, "/users") {
				active = false
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{\"nodes\":[],\"users\":[]}"))}, nil
		})}, nil
	}
	out, err := q.execute(t.Context(), state, savedTestOrigin, "r", factory)
	if active || out != nil || err == nil {
		t.Fatal("remembered a token for a stale session")
	}
	if files, err := os.ReadDir(state); err != nil || len(files) != 0 {
		t.Fatal("created token key after logout")
	}
}

func TestAdminRejectBadTokenBeforeClient(t *testing.T) {
	q := adminLoginRequest{adminRequest: adminRequest{Provider: "headscale", Action: "list", Server: "https://control.example", Token: providerTestToken + "\n"}}
	_, err := q.execute(t.Context(), t.TempDir(), savedTestOrigin, "r", func(context.Context, string, adminLookup) (*http.Client, error) {
		t.Fatal("invalid token reached client factory")
		return nil, nil
	})
	if err == nil {
		t.Fatal("malformed token accepted")
	}
}

func TestAdminRejectEscapedEcho(t *testing.T) {
	token := "fixture-with-<html>-&-quotes\""
	client := &http.Client{Transport: adminTestRoundTrip(func(*http.Request) (*http.Response, error) {
		body := jsonBytes(M{"name": "Bearer " + token})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
	})}
	api := adminAPI{ctx: t.Context(), client: client, base: "https://control.example", token: token, remaining: adminMaxBytes}
	if err := api.call("GET", "/nodes", nil, "", &M{}); err != errAdminInvalid {
		t.Fatal("escaped token echo was not rejected")
	}
}
