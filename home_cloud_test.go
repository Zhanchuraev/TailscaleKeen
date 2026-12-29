package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHomeCloudOwnerBoundary(t *testing.T) {
	for _, role := range []string{"viewer", "admin", "", "owner"} {
		for _, method := range []string{"GET", "HEAD", "POST"} {
			if (&Session{role: role}).allowed(httptest.NewRequest(method, "/api/home-cloud", nil)) != (role == "owner" && method == http.MethodPost) {
				t.Fatalf("permission for %s %s", role, method)
			}
		}
	}
	s := NewService(t.TempDir())
	for _, q := range []M{{"action": "stop"}, {"action": "start", "confirm": true, "command": "bad"}, {"action": "view", "path": "/"}, {"action": "sync-view", "offset": -1}, {"action": "sync-view", "path": "../other"}} {
		if _, e := s.homeCloud(t.Context(), q); e == nil {
			t.Fatalf("accepted %v", q)
		}
	}
}
func TestHomeCloudHealth(t *testing.T) {
	for _, tt := range []struct {
		status int
		body   string
		want   bool
	}{
		{200, "ok", true}, {200, "ok\r\n", true}, {200, "", false},
		{302, "ok", false}, {503, "ok", false}, {200, "<html>ok</html>", false},
		{200, "ok" + strings.Repeat(" ", 20) + "extra", false},
	} {
		if got := cloudHealthOK(tt.status, strings.NewReader(tt.body)); got != tt.want {
			t.Errorf("health %d %q = %v, want %v", tt.status, tt.body, got, tt.want)
		}
	}
}

func TestHomeCloudVerifiedDomain(t *testing.T) {
	const base = "/tmp/mnt/1234-abcd/"
	c := homeCloudConfig{Root: base + "Cloud", UsersDir: base + "CloudUsers", Owner: "owner", Admin: "controller", Password: strings.Repeat("X", 36), URL: "https://cloud.example.org:8443"}
	const conf = "ip http proxy cloud\n    upstream https 127.0.0.1 18444\n    domain ndns\n    ssl redirect\n    security-level public"
	n := linkNative{hint: "files.example.org:8443", config: conf, access: "direct"}
	if !c.valid() || !cloudDomainOK(n, c.URL) {
		t.Fatal("valid layout rejected")
	}
	for _, bad := range []string{"http://cloud.example.org", "https://cloud.example.org@evil.test", "https://cloud.example.org:8443/?x", "https://files.example.org"} {
		x := c
		x.URL = bad
		if x.valid() {
			t.Fatal("unsafe link")
		}
	}
	for _, cfg := range []string{
		conf + "\n" + conf,
		strings.ReplaceAll(conf, "18444", "18441"), strings.ReplaceAll(conf, "18444", "18442"),
		strings.ReplaceAll(conf, "18444", "18443"), strings.ReplaceAll(conf, "18444", "18445"),
		strings.ReplaceAll(conf, "public", "private"), strings.ReplaceAll(conf, "ssl redirect", ""),
		conf + "\n    upstream http 127.0.0.1 8092",
	} {
		n.config = cfg
		if cloudDomainOK(n, c.URL) {
			t.Fatal("unsafe binding")
		}
	}
	for _, p := range []string{"/opt/Cloud", base + "../Cloud", base + "CloudUsers", "/tmp/mnt/abcd/" + base + "Cloud"} {
		x := c
		x.Root = p
		if x.valid() {
			t.Fatal("unsafe source")
		}
	}
}
