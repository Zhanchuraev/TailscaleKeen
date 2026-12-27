package main

import (
	"encoding/base32"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func accessFixture(t *testing.T) (*App, *http.Cookie, *Session) {
	t.Helper()
	a := testPanel(t)
	writeTestJSON(t, a.acc.path, M{"username": "fixture", "password_hash": "pbkdf2:sha256:100000$fixture$a08e70c6fdbce17ce889ac637e1a35a959b588ab7d0f922c0318f2c37f64ee53"})
	token, s := a.createSession("fixture")
	return a, &http.Cookie{Name: "ts_panel", Value: token}, s
}

func TestAdminSessionAdditionalRoles(t *testing.T) {
	a, owner, primary := accessFixture(t)
	if primary.rev != a.acc.revision() {
		t.Fatal("owner credential scope changed on upgrade")
	}
	const password = "not a real credential"
	change := func(op, role string) {
		t.Helper()
		w := panelRequest(a, "POST", "/api/access", M{"op": op, "username": "observer", "role": role, "password": password, "password_confirm": password, "current_password": "пароль-legacy"}, owner, primary.csrf)
		if w.Code != 200 {
			t.Fatal(op, w.Code, w.Body.String())
		}
		if a.session(owner.Value) != primary {
			t.Fatal("owner logged out by member change")
		}
	}
	change("add", "viewer")
	token, s, err := a.login("test", "observer", password)
	if err != nil || s.role != "viewer" {
		t.Fatal("viewer sign-in", err)
	}
	c := &http.Cookie{Name: "ts_panel", Value: token}
	for _, path := range []string{"/api/actions/apply", "/api/password", "/api/panel-port/begin", "/api/backup-store", "/api/admin", "/api/usb-manager", "/api/fleet-control", "/api/monitor/archive"} {
		if w := panelRequest(a, "POST", path, M{}, c, s.csrf); w.Code != 403 {
			t.Fatal("viewer POST", path, w.Code)
		}
	}
	for _, path := range []string{"/api/backups", "/api/public-links", "/api/taildrop", "/api/logs", "/api/jobs", "/api/usb-download"} {
		if w := panelRequest(a, "GET", path, nil, c, ""); w.Code != 403 {
			t.Fatal("viewer GET", path, w.Code)
		}
	}
	if w := panelRequest(a, "GET", "/api/dashboard", nil, c, ""); w.Code != 200 || strings.Contains(w.Body.String(), "auth_url") {
		t.Fatal("viewer summary", w.Code)
	}
	if w := panelRequest(a, "GET", "/api/access", nil, c, ""); w.Code != 200 || strings.Contains(w.Body.String(), "fixture") || strings.Contains(w.Body.String(), token) {
		t.Fatal("cross-account leak", w.Code)
	}
	if w := panelRequest(a, "POST", "/api/access", M{"op": "revoke", "id": primary.publicID}, c, s.csrf); w.Code != 409 {
		t.Fatal("viewer revoked owner")
	}
	change("role", "admin")
	if a.session(token) != nil {
		t.Fatal("session survived role change")
	}
	token, s, err = a.login("test", "observer", password)
	if err != nil || s.role != "admin" {
		t.Fatal("admin sign-in", err)
	}
	c.Value = token
	for _, path := range []string{"/api/route-sync", "/api/backup-schedule", "/api/fleet-extra"} {
		if w := panelRequest(a, "POST", path, M{"kind": "route-sync"}, c, s.csrf); w.Code != 403 {
			t.Fatalf("denied owner-only %s: %d", path, w.Code)
		}
	}
	if w := panelRequest(a, "POST", "/api/access", M{"op": "add", "username": "other", "current_password": password, "role": "admin"}, c, s.csrf); w.Code != 403 {
		t.Fatal("delegation permitted", w.Code)
	}
	if w := panelRequest(a, "POST", "/api/password", M{}, c, s.csrf); w.Code != 403 {
		t.Fatal("owner account mutable")
	}
	if w := panelRequest(a, "POST", "/api/access", M{"op": "revoke", "id": s.publicID}, owner, primary.csrf); w.Code != 200 || a.session(token) != nil {
		t.Fatal("session not revoked", w.Code)
	}
	change("remove", "")
	if _, _, err = a.login("test", "observer", password); err == nil {
		t.Fatal("removed user logged in")
	}
	log, err := os.ReadFile(a.svc.audit)
	if err != nil || !strings.Contains(string(log), "access/add") || strings.Contains(string(log), password) || strings.Contains(string(log), primary.csrf) || strings.Contains(string(log), "пароль-legacy") {
		t.Fatal("invalid audit")
	}
}

func TestAdminSessionOTP(t *testing.T) {
	// RFC 6238, Appendix B, first SHA-1 vector truncated to six digits.
	if otpCode([]byte("12345678901234567890"), 1) != "287082" {
		t.Fatal("otp vector")
	}
	app, c, s := accessFixture(t)
	const password = "пароль-legacy"
	start := panelRequest(app, "POST", "/api/access", M{"op": "begin", "current_password": password}, c, s.csrf)
	var result M
	if start.Code != 200 || json.Unmarshal(start.Body.Bytes(), &result) != nil || gs(result, "qr") == "" {
		t.Fatal("start", start.Code)
	}
	secret := gs(result, "secret")
	key, err := base32.StdEncoding.DecodeString(secret)
	if err != nil || len(key) != 20 {
		t.Fatal("invalid enrolment")
	}
	alt, other := app.createSession(s.user)
	if w := panelRequest(app, "POST", "/api/access", M{"op": "confirm", "otp": "123456"}, &http.Cookie{Name: "ts_panel", Value: alt}, other.csrf); w.Code != 409 {
		t.Fatal("other session confirmed")
	}
	step := time.Now().Unix() / 30
	used := otpCode(key, step)
	w := panelRequest(app, "POST", "/api/access", M{"op": "confirm", "otp": used}, c, s.csrf)
	if w.Code != 200 || app.session(c.Value) != nil || app.session(alt) != nil || len(w.Result().Cookies()) != 1 {
		t.Fatal("enrolment did not rotate sessions", w.Code)
	}
	if _, _, err = app.login("test", s.user, password); err == nil || err.Error() != otpChallenge {
		t.Fatal("missing challenge")
	}
	if _, _, err = app.loginOTP("test", s.user, password, used); err == nil {
		t.Fatal("replay")
	}
	code := otpCode(key, step+1)
	tok, login, err := app.loginOTP("test", s.user, password, code)
	if err != nil || app.session(tok) != login {
		t.Fatal("valid code", err)
	}
	if _, _, err = app.loginOTP("test", s.user, password, code); err == nil {
		t.Fatal("same code accepted twice")
	}
	for _, path := range []string{app.acc.path, app.svc.audit} {
		b, err := os.ReadFile(path)
		if err != nil || strings.Contains(string(b), secret) {
			t.Fatal("cleartext otp key")
		}
	}
	status := panelRequest(app, "GET", "/api/access", nil, &http.Cookie{Name: "ts_panel", Value: tok}, "")
	if status.Code != 200 || strings.Contains(status.Body.String(), secret) || strings.Contains(status.Body.String(), "password_hash") || strings.Contains(status.Body.String(), login.csrf) {
		t.Fatal("secret in response")
	}
}
