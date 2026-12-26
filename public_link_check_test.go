package main

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func TestPublicLinkCheckAddresses(t *testing.T) {
	const domain = "files.router.example:8443"
	pub := netip.MustParseAddr("8.8.8.8")
	lookup := func(ips ...netip.Addr) adminLookup {
		return func(_ context.Context, network, host string) ([]netip.Addr, error) {
			if network != "ip4" || host != "files.router.example." {
				t.Fatal("lookup must be absolute IPv4")
			}
			return ips, nil
		}
	}
	for _, v := range []string{"0.0.0.0", "127.0.0.1", "10.1.1.1", "192.168.10.1", "169.254.169.254",
		"100.100.100.200", "168.63.129.16", "::ffff:127.0.0.1", "::1", "fe80::1", "2001:4860:4860::8888"} {
		c, result := linkCheckClient(t.Context(), domain, lookup(pub, netip.MustParseAddr(v)))
		if c != nil || result != "private" {
			t.Errorf("mixed DNS accepted: %s", v)
		}
	}
	if c, result := linkCheckClient(t.Context(), domain, lookup()); c != nil || result != "dns" {
		t.Fatal("empty DNS")
	}
	c, result := linkCheckClient(t.Context(), domain, lookup(pub))
	if c == nil || result != "" || c.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
		t.Fatal("client follows redirects")
	}
	tr := c.Transport.(*http.Transport)
	if tr.Proxy != nil || tr.TLSClientConfig.InsecureSkipVerify || tr.TLSClientConfig.ServerName != "files.router.example" {
		t.Fatal("unexpected proxy or TLS settings")
	}
	if _, err := tr.DialContext(t.Context(), "tcp", "127.0.0.1:8443"); err != errAdminDial {
		t.Fatal("unrelated address accepted")
	}
}

func TestPublicLinkCheckSavedOnly(t *testing.T) {
	_, cfg, l := linkFixture(t)
	s := NewService(t.TempDir())
	if err := writeJSON(s.linkPath(), cfg); err != nil {
		t.Fatal(err)
	}
	in := M{"action": "check", "id": l.ID, "revision": cfg.revision()}
	if m, err := s.checkPublicLink(in); err != nil || m["result"] != "inactive" {
		t.Fatal("no listener", err)
	}
	in["domain"] = "replacement.example"
	if _, err := s.checkPublicLink(in); err == nil {
		t.Fatal("accepted injected origin")
	}
	delete(in, "domain")
	in["revision"] = "stale"
	if _, err := s.checkPublicLink(in); err == nil {
		t.Fatal("accepted stale snapshot")
	}
	in["revision"] = cfg.revision()
	in["id"] = randHex(16)
	if _, err := s.checkPublicLink(in); err == nil {
		t.Fatal("accepted missing grant")
	}
}

func TestPublicLinkLocalTLSCheckScope(t *testing.T) {
	_, _, l := linkFixture(t)
	l.Domain = "files.router.example:8443"
	n := linkNative{hint: l.Domain, config: linkBaseConfig + linkProxyBlock, access: "cloud"}
	c := n.localCheckClient(l)
	if c == nil || c.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
		t.Fatal("missing protected local client")
	}
	tr := c.Transport.(*http.Transport)
	if tr.Proxy != nil || tr.TLSClientConfig.InsecureSkipVerify || tr.TLSClientConfig.ServerName != "files.router.example" {
		t.Fatal("local proxy or TLS name")
	}
	for _, addr := range []string{"127.0.0.1:8443", "files.router.example:8092", "other.example:8443"} {
		if _, err := tr.DialContext(t.Context(), "tcp", addr); err != errAdminDial {
			t.Fatal("unexpected target", addr)
		}
	}
	for _, mutate := range []func(*publicLink){
		func(x *publicLink) { x.Domain = "other.example:8443" },
		func(x *publicLink) { x.Mode = "vps" },
		func(x *publicLink) { x.Bind = "10.0.0.1" },
		func(x *publicLink) { x.Port = 18101 },
	} {
		v := l
		mutate(&v)
		if n.localCheckClient(v) != nil {
			t.Fatal("unrelated origin")
		}
	}
	n.config = linkBaseConfig
	if n.localCheckClient(l) != nil {
		t.Fatal("missing proxy")
	}
	n.config = linkProxyBlock
	if n.localCheckClient(l) != nil {
		t.Fatal("disabled HTTPS")
	}
}

func TestPublicLinkCheckChallenge(t *testing.T) {
	s := NewService(t.TempDir())
	h := &linkServer{origin: linkOrigin{Mode: "keendns", Domain: "old.router.example", Bind: "127.0.0.1"}}
	state := &s.shares.public.check
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := state.start(ctx, h)
	if p == nil || p.path == p.answer || !linkTokenPattern.MatchString(p.path) || state.start(ctx, h) != nil {
		t.Fatal("challenge generation or concurrency")
	}
	url := "/d/" + p.path
	test := func(server *linkServer, method, uri string) int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, uri, nil)
		r.RemoteAddr = "127.0.0.1:4521"
		s.downloadLink(server, w, r)
		return w.Code
	}
	if test(&linkServer{origin: h.origin}, "HEAD", url) != 404 || test(h, "GET", url) != 404 || test(h, "HEAD", url+"?bad") != 404 {
		t.Fatal("must match request and listener")
	}
	const domain = "new.router.example:8443"
	client := &http.Client{Transport: adminTestRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method != "HEAD" || r.URL.String() != "https://"+domain+url || len(r.Header) != 0 || r.Body != nil {
			t.Fatal("must use fresh challenge on current grant domain only")
		}
		r.RemoteAddr = "127.0.0.1:4521"
		r.URL.Scheme, r.URL.Host = "", ""
		w := httptest.NewRecorder()
		s.downloadLink(h, w, r)
		return w.Result(), nil
	})}
	if result := p.run(client, domain); result != "ok" || test(h, "HEAD", url) != 404 {
		t.Fatal("probe or replay", result)
	}
	state.finish()
	if state.start(ctx, h) != nil {
		t.Fatal("rate limit missing")
	}
	state.next = time.Time{}
	p = state.start(ctx, h)
	cancel()
	if test(h, "HEAD", "/d/"+p.path) != 404 {
		t.Fatal("cancelled grant")
	}
	state.finish()
}

func TestPublicLinkCheckResponse(t *testing.T) {
	p := linkChallenge{ctx: t.Context(), path: b64Token(), answer: b64Token()}
	for _, tc := range []struct {
		code int
		err  error
		want string
	}{
		{200, nil, "other"},
		{204, nil, "other"},
		{401, nil, "other"},
		{0, &tls.CertificateVerificationError{Err: errors.New("certificate")}, "tls"},
		{0, context.DeadlineExceeded, "timeout"},
		{0, errors.New("dial"), "connect"},
	} {
		c := &http.Client{Transport: adminTestRoundTrip(func(r *http.Request) (*http.Response, error) {
			if tc.err != nil {
				return nil, tc.err
			}
			w := httptest.NewRecorder()
			w.Header().Set("X-TSK-Check", p.path)
			w.WriteHeader(tc.code)
			return w.Result(), nil
		})}
		if got := p.run(c, "files.router.example"); got != tc.want {
			t.Errorf("got %s, want %s", got, tc.want)
		}
	}
}
