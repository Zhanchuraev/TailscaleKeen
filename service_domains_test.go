package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestServiceDomainProfileAndValidation(t *testing.T) {
	s := NewService(t.TempDir())
	snap := lanTestSnapshot()
	c, err := s.serviceDomainRead(snap)
	if err != nil || c.enabled() || c.Engine != "builtin" {
		t.Fatal(c, err)
	}
	writeTestJSON(t, filepath.Join(s.state, "config.json"), M{"port": 17500})
	params := func(domain string, port int) M {
		return M{"revision": c.revision(), "port": 18081, "engine": "builtin", "rules": []M{{"domain": domain, "target_port": port, "enabled": true}}}
	}
	bad := func(p M) {
		t.Helper()
		if err := s.planServiceDomains(p, snap, M{}, M{}); err == nil {
			t.Fatal("accepted", p)
		}
	}
	for _, name := range []string{"", "a", "example.", "a..test", "*.test", "foo.test.", "Upper.test", "a.test/", "https://a.test", "a.test:42", "a.test\ninclude localhost;", "app.123", "_x.test", "-x.test", "x-.test", "169.254.169.254", "127.0.0.1", "metadata.google.internal", "foo.localhost", strings.Repeat("a", 64) + ".test"} {
		bad(params(name, 8080))
	}
	for _, port := range []int{-1, 0, 22, 53, 80, 222, 443, 5252, 8092, 17500, 18081, 42587, 42588, 42589, 65536} {
		bad(params("app.test", port))
		if port != 18081 {
			p := params("app.test", 8080)
			p["port"] = port
			bad(p)
		}
	}
	for k, v := range (M{"revision": "other", "port": 8080.5, "config": "/tmp/evil", "engine": "/usr/sbin/nginx", "rules": nil}) {
		p := params("app.test", 8080)
		p[k] = v
		bad(p)
	}
	for k, v := range (M{"enabled": nil, "target_port": "80", "ip": "169.254.169.254", "headers": M{"X-Forwarded-For": "host"}}) {
		p := params("app.test", 8080)
		p["rules"].([]M)[0][k] = v
		bad(p)
	}
	p := params("app.test", 8080)
	rows := p["rules"].([]M)
	p["rules"] = append(rows, rows[0])
	bad(p)
	p["rules"] = rows
	record, preview := M{}, M{}
	if err = s.planServiceDomains(p, snap, record, preview); err != nil || len(preview["changes"].([]M)) != 2 || gs(record, "domain_revision") == "" {
		t.Fatal(err, preview)
	}
	if _, err = os.Stat(s.serviceDomainPath(c.Realm)); !os.IsNotExist(err) {
		t.Fatal("plan wrote to disk")
	}
	c.Rules = []serviceDomainRule{{"app.test", 8080, true}}
	path := s.serviceDomainPath(c.Realm)
	if err = writeJSON(path, c); err != nil {
		t.Fatal(err)
	}
	bad(p)
	other := lanTestSnapshot()
	gm(other, "self")["ID"] = "other"
	if next, e := s.serviceDomainRead(other); e != nil || len(next.Rules) != 0 || c.Realm == next.Realm {
		t.Fatal("leaked profile", e)
	}
	for _, b := range [][]byte{append(jsonBytes(c), 'x'), jsonBytes(M{"realm": c.Realm, "engine": "builtin", "port": 18081, "rules": []M{}, "unknown": true}), jsonBytes(M{"realm": "wrong", "engine": "builtin", "port": 18081, "rules": []M{}})} {
		if err = os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = s.serviceDomainRead(snap); err == nil {
			t.Fatal("corrupt config was ignored")
		}
	}
}

func TestServiceDomainNginxIsolation(t *testing.T) {
	c := serviceDomainConfig{"realm", "nginx", 18081, []serviceDomainRule{{"alpha.test", 8101, true}, {"beta.test", 8102, true}, {"off.test", 8103, false}}}
	cfg, err := domainNginxConfig(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"daemon off;", "master_process off;", "listen unix:proxy.sock default_server;", "return 421;", "server_name alpha.test;", "proxy_pass http://127.0.0.1:8101;", "server_name beta.test;", "proxy_pass http://127.0.0.1:8102;"} {
		if !strings.Contains(cfg, expected) {
			t.Fatal(expected, cfg)
		}
	}
	for _, bad := range []string{"off.test", "8103", "include ", "/opt/", "/etc/", "/usr/", "0.0.0.0", "listen 18081"} {
		if strings.Contains(cfg, bad) {
			t.Fatal(bad)
		}
	}
	c.Rules[0].Domain = "x.test; include bad"
	if _, err = domainNginxConfig(c); err == nil {
		t.Fatal("configuration injection")
	}
}

func domainTestPort(t *testing.T) int {
	t.Helper()
	for {
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		p := ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()
		if domainPortValid(p) {
			return p
		}
	}
}

func TestServiceDomainHTTPAndRevocation(t *testing.T) {
	s := NewService(t.TempDir())
	defer s.domains.stop()
	backend := func(label string) int {
		t.Helper()
		for {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				for _, key := range []string{"Forwarded", "X-Forwarded-For", "X-Real-Ip", "Tailscale-User-Login", "X-Original-URL", "X-Auth-Request-User", "X-Tailscale-User"} {
					if r.Header.Get(key) != "" {
						t.Errorf("leaked %s", key)
					}
				}
				_, _ = io.WriteString(w, label+" "+r.Host+" "+r.URL.RequestURI()+" "+r.Header.Get("Cookie"))
			}))
			t.Cleanup(srv.Close)
			if p := srv.Listener.Addr().(*net.TCPAddr).Port; domainPortValid(p) {
				return p
			}
		}
	}
	a, b := backend("first"), backend("second")
	c := serviceDomainConfig{"realm", "builtin", domainTestPort(t), []serviceDomainRule{{"app.test", a, true}, {"two.test", b, true}, {"off.test", b, false}}}
	save := func() error { return nil }
	if err := s.replaceServiceDomains(c, save); err != nil {
		t.Fatal(err)
	}
	if !s.serviceDomainPortBusy(a) || !s.serviceDomainPortBusy(c.Port) || s.domains.current.listener.Addr().String() != domainAddress(c.Port) {
		t.Fatal("wrong binding")
	}
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	check := func(host string, status int, expected string) {
		t.Helper()
		req, _ := http.NewRequest("GET", "http://"+domainAddress(c.Port)+"/path?q=1", nil)
		req.Host = host
		req.Header.Set("Cookie", "a=b")
		for _, key := range []string{"Forwarded", "X-Forwarded-For", "X-Real-Ip", "Tailscale-User-Login", "X-Original-URL", "X-Auth-Request-User", "X-Tailscale-User"} {
			req.Header.Set(key, "invalid")
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != status || expected != "" && string(body) != expected {
			t.Fatalf("%s %d %q", host, res.StatusCode, body)
		}
	}
	check("APP.test:9000", 200, "first app.test:9000 /path?q=1 a=b")
	check("two.test", 200, "second two.test /path?q=1 a=b")
	for _, host := range []string{"off.test", "unknown.test", "app.test.evil", "app.test:65536", "127.0.0.1"} {
		check(host, 421, "")
	}
	guard := domainHandler(c, "")
	for _, path := range []string{"http://app.test/", "//other.test/", "/"} {
		r := httptest.NewRequest("GET", path, nil)
		r.Host = "app.test"
		if path == "/" {
			r.Header.Set("Upgrade", "websocket")
		}
		w := httptest.NewRecorder()
		guard.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatal(path, w.Code)
		}
	}
	next := serviceDomainConfig{c.Realm, c.Engine, c.Port, []serviceDomainRule{{"two.test", b, true}}}
	failed := errors.New("disk full")
	if err := s.replaceServiceDomains(next, func() error { return failed }); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	check("app.test", 200, "first app.test /path?q=1 a=b")
	occupied := next
	occupied.Port = a
	if err := s.replaceServiceDomains(occupied, func() error { t.Fatal("saved with busy port"); return nil }); err == nil {
		t.Fatal("busy port accepted")
	}
	check("app.test", 200, "first app.test /path?q=1 a=b")
	if err := s.replaceServiceDomains(next, save); err != nil {
		t.Fatal(err)
	}
	check("app.test", 421, "")
	check("two.test", 200, "second two.test /path?q=1 a=b")
	if s.serviceDomainPortBusy(a) {
		t.Fatal("old port still reserved")
	}
	release := s.pauseServiceDomains()
	release()
	if conn, err := net.DialTimeout("tcp4", domainAddress(c.Port), time.Second); err == nil {
		conn.Close()
		t.Fatal("profile change kept listener")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s.watchServiceDomains(ctx)
	if s.replaceServiceDomains(c, save) == nil {
		t.Fatal("listener resurrected after shutdown")
	}
}

func TestServiceDomainPanelPortTrials(t *testing.T) {
	s := NewService(t.TempDir())
	defer s.domains.stop()
	ports := &Ports{app: &App{svc: s}, bind: "127.0.0.1", timeout: time.Minute, servers: map[int]*http.Server{}}
	defer ports.close()
	s.reboot = &routerReboot{ports: ports}
	c := serviceDomainConfig{"realm", "builtin", domainTestPort(t), []serviceDomainRule{{"demo.test", 8123, true}}}
	save := func() error { return nil }
	if err := s.replaceServiceDomains(c, save); err != nil {
		t.Fatal(err)
	}
	if _, err := ports.begin(8123); err == nil {
		t.Fatal("panel trial on active HTTP backend")
	}
	if _, err := ports.begin(c.Port); err == nil {
		t.Fatal("panel trial on loopback listener")
	}
	p := domainTestPort(t)
	if _, err := ports.begin(p); err != nil {
		t.Fatal(err)
	}
	defer ports.cancel("")
	next := serviceDomainConfig{c.Realm, c.Engine, c.Port, []serviceDomainRule{{"demo.test", p, true}}}
	if err := s.replaceServiceDomains(next, save); err == nil {
		t.Fatal("proxy forwarded to pending panel")
	}
	if !s.domains.current.matches(c) || !s.serviceDomainPortBusy(8123) || s.serviceDomainPortBusy(p) {
		t.Fatal("failed replacement changed port reservations")
	}
}

func TestServiceDomainCLIPlanAndApply(t *testing.T) {
	s := NewService(t.TempDir())
	defer s.domains.stop()
	s.ts.bin = filepath.Join(s.state, "tailscale")
	script := `#!/bin/sh
case "$*" in
 'status --json') echo '{"Self":{"ID":"123","Online":true,"TailscaleIPs":["100.65.0.17"]},"BackendState":"Running"}' ;;
 'debug prefs') echo '{"ControlURL":"https://controller.example.test"}' ;;
 *) exit 1 ;;
esac
`
	if err := os.WriteFile(s.ts.bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	snap, err := s.ts.snapshot(true)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := s.serviceDomainRead(snap)
	p := M{"revision": c.revision(), "engine": "builtin", "port": domainTestPort(t), "rules": []serviceDomainRule{{"test.home", 8080, true}}}
	r := M{"realm": c.Realm, "params": p}
	if err := s.planServiceDomains(p, snap, r, M{}); err != nil {
		t.Fatal(err)
	}
	old := r["domain_revision"]
	r["domain_revision"] = "wrong"
	if _, err := s.applyServiceDomains(r); err == nil {
		t.Fatal("changed fingerprint accepted")
	}
	r["domain_revision"] = old
	if _, err := s.applyServiceDomains(r); err != nil {
		t.Fatal(err)
	}
	view, err := s.serviceDomainView()
	if err != nil || !gb(view, "active") || gs(view, "revision") != old {
		t.Fatal(err, view)
	}
	if _, err := s.applyServiceDomains(r); err == nil {
		t.Fatal("stale plan applied")
	}
	p["revision"] = old
	p["rules"] = []serviceDomainRule{}
	if err := s.planServiceDomains(p, snap, r, M{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.applyServiceDomains(r); err != nil {
		t.Fatal(err)
	}
	if s.domains.current != nil {
		t.Fatal("last domain removed, listener active")
	}
}
