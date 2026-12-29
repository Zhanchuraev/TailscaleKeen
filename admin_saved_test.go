package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const savedTestOrigin = "http://192.168.10.1:8092"

func TestRotationOnlyDistinctOwnerCredentialSameScope(t *testing.T) {
	dir := t.TempDir()
	q := adminLoginRequest{adminRequest: adminRequest{Server: "https://control.example", Provider: "headscale", Action: "list", Token: providerTestToken, ownerName: "owner"}, Remember: true}
	scope := jsonBytes([5]string{"admin-v1", savedTestOrigin, "rev", q.Provider, q.Server})
	try := func(expect bool) {
		t.Helper()
		out, e := q.execute(t.Context(), dir, savedTestOrigin, "rev", savedTestClient(t, 200))
		if (e == nil) != expect || expect && !bytes.Contains(jsonBytes(out), []byte("savedToken")) {
			t.Fatal("unexpected credential check")
		}
	}
	q.Replaces, _ = sealAdminToken(dir, scope, q.Token)
	try(false)
	q.Replaces, _ = sealAdminToken(dir, scope, q.Token+"-old")
	try(true)
	q.ownerName = ""
	try(false)
	q.ownerName = "owner"
	q.Server = "https://other.example"
	try(false)
}

func savedTestClient(t *testing.T, status int) func(context.Context, string, adminLookup) (*http.Client, error) {
	t.Helper()
	return func(_ context.Context, server string, _ adminLookup) (*http.Client, error) {
		return &http.Client{Transport: adminTestRoundTrip(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get("Authorization") != "Bearer "+providerTestToken || "https://"+r.URL.Host != server {
				t.Fatal("wrong upstream or credential")
			}
			body := `{"nodes":[],"devices":[],"users":[]}`
			if r.Method == "POST" {
				body = "{}"
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}, nil
	}
}

func TestAdminRememberOptInAndReuse(t *testing.T) {
	for _, provider := range []string{"headscale", "tailscale"} {
		t.Run(provider, func(t *testing.T) {
			dir := t.TempDir()
			q := adminLoginRequest{adminRequest: adminRequest{
				Server: "https://control.example", Provider: provider, Action: "list", Token: providerTestToken,
			}}
			if provider == "tailscale" {
				q.Server = "https://api.tailscale.com"
			}
			request := func(code int) M {
				t.Helper()
				out, err := q.execute(t.Context(), dir, savedTestOrigin, "revision", savedTestClient(t, code))
				raw := jsonBytes(out)
				if bytes.Contains(raw, []byte(providerTestToken)) || (code == 200) != (err == nil) {
					t.Fatal("credential leak or wrong result")
				}
				var response M
				if err := json.Unmarshal(raw, &response); err != nil {
					t.Fatal(err)
				}
				return response
			}
			if request(200)["savedToken"] != nil {
				t.Fatal("saved token without consent")
			}
			q.Remember = true
			if request(401) != nil {
				t.Fatal("accepted rejected credential")
			}
			if items, err := os.ReadDir(dir); err != nil || len(items) != 0 {
				t.Fatal("created files without a successful opt-in")
			}
			out := request(200)
			saved := gs(out, "savedToken")
			if saved == "" || out["devices"] == nil || out["users"] == nil || out["saveFailed"] != nil {
				t.Fatal("successful opt-in did not preserve the overview")
			}
			if next := gs(request(200), "savedToken"); next == "" || next == saved {
				t.Fatal("expected fresh sealed record")
			}
			file := filepath.Join(dir, adminKeyFile)
			if raw, err := os.ReadFile(file); err != nil || len(raw) != 32 || bytes.Contains(raw, []byte(providerTestToken)) {
				t.Fatal("unexpected persistent state")
			}
			q.Remember, q.Token, q.SavedToken = false, "", saved
			if request(200)["savedToken"] != nil {
				t.Fatal("reissued stored token")
			}
			if provider == "headscale" {
				q.Action, q.Name = "createUser", "Alice"
				if !gb(request(200), "ok") {
					t.Fatal("saved token unavailable for writes")
				}
			}
			// A damaged key must not be overwritten. Normal login still works.
			if err := os.WriteFile(file, []byte("damaged"), 0600); err != nil {
				t.Fatal(err)
			}
			q.Action, q.Remember, q.Token, q.SavedToken = "list", true, providerTestToken, ""
			if r := request(200); !gb(r, "saveFailed") || r["savedToken"] != nil || r["users"] == nil {
				t.Fatal("expected an explicit save failure and a working session")
			}
		})
	}
}

func TestAdminSavedTokenIsolation(t *testing.T) {
	dir := t.TempDir()
	q := adminLoginRequest{adminRequest: adminRequest{Server: "https://control.example", Provider: "headscale", Action: "list", Token: providerTestToken}, Remember: true}
	out, err := q.execute(t.Context(), dir, savedTestOrigin, "revision", savedTestClient(t, 200))
	if err != nil {
		t.Fatal(err)
	}
	var login M
	if json.Unmarshal(jsonBytes(out), &login) != nil || gs(login, "savedToken") == "" {
		t.Fatal("missing record")
	}
	q.Remember, q.Token, q.SavedToken = false, "", gs(login, "savedToken")
	reject := func(req adminLoginRequest, state, origin, revision string) {
		t.Helper()
		stop := func(context.Context, string, adminLookup) (*http.Client, error) {
			t.Fatal("invalid request reached the network")
			return nil, nil
		}
		value, err := req.execute(t.Context(), state, origin, revision, stop)
		if value != nil || err == nil || strings.Contains(err.Error(), providerTestToken) || strings.Contains(err.Error(), q.SavedToken) {
			t.Fatal("invalid credential accepted or disclosed")
		}
	}
	reject(q, dir, savedTestOrigin, "new-password")
	reject(q, dir, "http://192.168.10.1:8093", "revision")
	other := t.TempDir()
	reject(q, other, savedTestOrigin, "revision")
	if _, err := os.Stat(filepath.Join(other, adminKeyFile)); !os.IsNotExist(err) {
		t.Fatal("restore generated a new key")
	}
	if _, err := adminCipher(other, true); err != nil {
		t.Fatal(err)
	}
	reject(q, other, savedTestOrigin, "revision")
	for _, change := range []func(*adminLoginRequest){
		func(r *adminLoginRequest) { r.Provider = "tailscale" },
		func(r *adminLoginRequest) { r.Server = "https://other.example" },
		func(r *adminLoginRequest) { r.Token = providerTestToken },
		func(r *adminLoginRequest) { r.Remember = true },
		func(r *adminLoginRequest) { r.SavedToken = "" },
		func(r *adminLoginRequest) { r.SavedToken = strings.Repeat("x", 8192) },
		func(r *adminLoginRequest) { r.SavedToken = r.SavedToken[1:] },
		func(r *adminLoginRequest) {
			r.Remember = true
			r.SavedToken = ""
			r.Token = providerTestToken
			r.Action = "createUser"
		},
	} {
		req := q
		change(&req)
		reject(req, dir, savedTestOrigin, "revision")
	}
}

func TestAdminSavedKeyConcurrency(t *testing.T) {
	dir := t.TempDir()
	scope := []byte("scope")
	var saved [12]string
	var wg sync.WaitGroup
	for i := range saved {
		wg.Go(func() {
			var err error
			saved[i], err = sealAdminToken(dir, scope, providerTestToken)
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for _, s := range saved {
		if token, err := openAdminToken(dir, scope, s); err != nil || token != providerTestToken {
			t.Fatal("different keys from parallel saves")
		}
	}
	items, err := os.ReadDir(dir)
	if err != nil || len(items) != 1 || items[0].Name() != adminKeyFile {
		t.Fatal("temporary files left behind")
	}
	path := filepath.Join(dir, adminKeyFile)
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := openAdminToken(dir, scope, saved[0]); err == nil {
		t.Fatal("accepted unsafe key permissions")
	}
}

func TestAdminSavedEndpointGuards(t *testing.T) {
	app := testPanel(t)
	writeTestJSON(t, app.acc.path, M{"username": "fixture", "password_hash": "dummy"})
	sid, s := app.createSession("fixture")
	const record = "invalid-record"
	for _, tc := range []struct {
		session, csrf bool
		status        int
	}{{false, false, 401}, {true, false, 403}, {true, true, 400}} {
		r := httptest.NewRequest("POST", savedTestOrigin+"/api/admin", strings.NewReader(`{"provider":"headscale","server":"https://control.example","action":"list","savedToken":"`+record+`"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", savedTestOrigin)
		r.RemoteAddr = "192.168.10.2:8901"
		if tc.session {
			r.AddCookie(&http.Cookie{Name: "ts_panel", Value: sid})
		}
		if tc.csrf {
			r.Header.Set("X-CSRF-Token", s.csrf)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != tc.status || strings.Contains(w.Body.String(), record) || tc.status == 400 && !strings.Contains(w.Body.String(), "Сохранённый токен недоступен") {
			t.Fatalf("unexpected saved-token response status %d", w.Code)
		}
	}
}
