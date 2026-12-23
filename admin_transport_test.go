package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestAdminLocalTransport(t *testing.T) {
	for _, c := range []struct {
		url, remote, origin string
		ok                  bool
	}{
		{"http://127.0.0.1:18092", "127.0.0.1:1234", "http://127.0.0.1:18092", true},
		{"http://127.0.0.1:18092", "192.168.1.10:1234", "http://127.0.0.1:18092", false},
		{"http://127.0.0.1:18092", "127.0.0.1:1234", "http://attacker.example", false},
		{"http://127.0.0.1:18092", "127.0.0.1:1234", "", false},
		{"http://router.example:8092", "127.0.0.1:1234", "http://router.example:8092", false},
		{"http://192.168.9.1:8092", "192.168.9.10:4321", "http://192.168.9.1:8092", true},
		{"http://192.168.9.1:8092", "100.72.0.3:4321", "http://192.168.9.1:8092", true},
		{"http://192.168.9.1:8092", "198.51.100.4:4321", "http://192.168.9.1:8092", false},
		{"http://192.168.9.1:8092", "10.1.1.2:9999", "http://192.168.9.2:8092", false},
		{"http://100.64.0.10:8092", "172.20.2.3:4242", "http://100.64.0.10:8092", true},
		{"http://[fd12::1]:8092", "[fd13::2]:4321", "http://[fd12::1]:8092", true},
		{"http://10.1.2.3", "[::ffff:192.168.9.11]:2222", "http://10.1.2.3", true},
		{"http://192.168.9.1", "192.168.9.5:8080", "", false},
		{"http://100.128.0.1", "10.1.2.3:1234", "http://100.128.0.1", false},
		{"http://172.32.0.1", "10.1.2.3:1234", "http://172.32.0.1", false},
		{"http://router.example", "10.1.2.3:7654", "http://router.example", false},
		{"http://localhost:8092", "[::1]:7654", "http://localhost:8092", true},
		{"https://router.example", "192.168.2.1:8431", "https://router.example", true},
		{"https://router.example", "192.168.2.1:8431", "http://router.example", false},
	} {
		r := httptest.NewRequest("POST", c.url+"/api/admin", nil)
		r.RemoteAddr = c.remote
		r.Header.Set("Origin", c.origin)
		r.Header.Set("X-Forwarded-Proto", "https")
		r.Header.Set("X-Forwarded-For", "127.0.0.1")
		if adminAllowedRequest(r) != c.ok {
			t.Errorf("wrong transport decision %v", c)
		}
	}
}

func TestAdminOriginRestrictions(t *testing.T) {
	for _, raw := range []string{"http://hs.example", "https://user@hs.example", "https://127.0.0.1", "https://hs.example:10250", "https://hs.example/v1", "https://hs.example#admin", "https://hs.example?x=y", "https://hs.example:", "https://api.tailscale.com", "https://API.TAILSCALE.COM:443", "https://localhost", "https://[::1]", "https://hs.example@127.0.0.1"} {
		if _, err := adminOrigin("headscale", raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	if _, err := adminOrigin("tailscale", "https://another.example"); err == nil {
		t.Fatal("official token origin not fixed")
	}
	if s, e := adminOrigin("headscale", "https://hs.example:8443/"); e != nil || s != "https://hs.example:8443" {
		t.Fatal("valid domain rejected")
	}
}

func TestAdminPinAndAddressPolicy(t *testing.T) {
	public := netip.MustParseAddr("::ffff:8.8.8.8")
	for _, ip := range []string{"127.0.0.1", "::ffff:10.0.0.1", "192.168.1.1", "100.64.1.1", "169.254.169.254", "224.0.0.1", "::1", "fc00::1", "fe80::1", "2001:db8::1", "2002:7f00:1::", "64:ff9b::a9fe:a9fe"} {
		_, err := adminClient(context.Background(), "https://hs.example", func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{public, netip.MustParseAddr(ip)}, nil
		})
		if err == nil {
			t.Errorf("allowed mixed public/private %s", ip)
		}
	}
	calls := 0
	c, err := adminClient(context.Background(), "https://hs.example", func(context.Context, string, string) ([]netip.Addr, error) {
		calls++
		return []netip.Addr{public}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseIdleConnections()
	tr := c.Transport.(*http.Transport)
	if tr.Proxy != nil || tr.TLSClientConfig.InsecureSkipVerify || tr.TLSClientConfig.ServerName != "hs.example" {
		t.Fatal("bad TLS/proxy configuration")
	}
	if _, err := tr.DialContext(context.Background(), "tcp", "other.example:443"); err == nil || calls != 1 {
		t.Fatal("unpinned dial")
	}
	if c.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
		t.Fatal("unexpected redirect handling")
	}
}

func TestAdminEndpointBoundaries(t *testing.T) {
	app := testPanel(t)
	pw := b64Token()
	if err := app.acc.setup(M{"username": "test", "password": pw, "password_confirm": pw}); err != nil {
		t.Fatal(err)
	}
	sid, s := app.createSession("test")
	const canary = "credential-do-not-log"
	for _, tc := range []struct {
		session, csrf bool
		addr          string
		code          int
	}{
		{false, false, "127.0.0.1:3232", 401}, {true, false, "127.0.0.1:3232", 403},
		{true, true, "192.168.0.1:5555", 403}, {true, true, "127.0.0.1:3232", 400},
	} {
		r := httptest.NewRequest("POST", "http://127.0.0.1:18092/api/admin", strings.NewReader(`{"provider":"tailscale","action":"list","server":"https://malicious.example","token":"`+canary+`"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://127.0.0.1:18092")
		r.RemoteAddr = tc.addr
		if tc.session {
			r.AddCookie(&http.Cookie{Name: "ts_panel", Value: sid})
		}
		if tc.csrf {
			r.Header.Set("X-CSRF-Token", s.csrf)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != tc.code || strings.Contains(w.Body.String(), canary) || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("decision %v got %d", tc, w.Code)
		}
	}
}
