package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

const target = "files.router.example:8443"

var sample = request{target, strings.Repeat("x", 43)}

func TestScope(t *testing.T) {
	const peer = "100.77.1.5"
	cfg := config{"100.77.1.4:19843", "tailscale0", "eth0", map[string][]string{peer: {target}}}
	if !cfg.valid() || !allowedDomain("files.router.example") {
		t.Fatal("valid config")
	}
	for _, host := range []string{"127.0.0.1", "127.0.0.1:443", "example.org:443", "example.org:0", "example.org:99999", "x.invalid", "x:22", "foo..org", "foo.org/d/", "user@a.example", "a.b#c", "a.b\n", "a.b:0443", "*.example.org", "a.b."} {
		if allowedDomain(host) {
			t.Fatalf("invalid domain %q", host)
		}
	}
	for _, ip := range []string{"127.0.0.1", "0.0.0.0", "192.168.10.1", "100.100.100.100", "8.8.8.8", "::1"} {
		mod := cfg
		mod.Listen = net.JoinHostPort(ip, "19843")
		if mod.valid() {
			t.Fatal("unsafe bind", ip)
		}
		mod = cfg
		mod.Clients = map[string][]string{ip: {target}}
		if mod.valid() {
			t.Fatal("unsafe peer", ip)
		}
	}
	calls := 0
	h := &checker{clients: cfg.Clients, next: map[string]time.Time{}, slots: make(chan struct{}, 1), check: func(ctx context.Context, q request) result {
		end, ok := ctx.Deadline()
		if !ok || time.Until(end) > 8*time.Second || q != sample {
			t.Fatal("unchecked request")
		}
		calls++
		return result{"ok", strings.Repeat("z", 43)}
	}}
	raw, _ := json.Marshal(sample)
	run := func(ip, path, body string) string {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.RemoteAddr = ip + ":12345"
		r.Header.Set("X-Forwarded-For", peer)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var got result
		if w.Code != 200 || !decode(w.Body, &got) {
			t.Fatal("bad response")
		}
		return got.Result
	}
	const path = "/v1/check"
	if run("100.77.1.7", path, string(raw)) != "denied" || run(peer, path+"?q=v", string(raw)) != "denied" {
		t.Fatal("caller/path")
	}
	for _, body := range []string{string(raw) + "{}", string(raw) + strings.Repeat(" ", 1024), strings.Replace(string(raw), target, "other.example", 1), strings.Replace(string(raw), "xx", "/x", 1), strings.Replace(string(raw), "{", "{\"url\":\"x\",", 1)} {
		if run(peer, path, body) != "denied" {
			t.Fatal("bad input")
		}
	}
	h.slots <- struct{}{}
	if run(peer, path, string(raw)) != "busy" {
		t.Fatal("concurrency")
	}
	<-h.slots
	if run(peer, path, string(raw)) != "ok" || run(peer, path, string(raw)) != "busy" || calls != 1 {
		t.Fatal("per-peer rate")
	}
}

func TestDNSGuard(t *testing.T) {
	local := func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.IPv4(8, 8, 8, 8), Mask: net.CIDRMask(24, 32)}}, nil
	}
	for _, addr := range []string{"0.1.2.3", "10.1.2.3", "127.0.0.1", "100.64.0.2", "::ffff:169.254.169.254", "255.255.255.255", "192.168.0.1", "192.0.2.1", "203.0.113.1", "198.51.100.1", "198.18.1.1", "192.88.99.2", "168.63.129.16", "224.10.10.10", "250.0.0.1", "::1", "8.8.8.8"} {
		lookup := func(_ context.Context, n, h string) ([]netip.Addr, error) {
			if n != "ip4" || h != "files.router.example." {
				t.Fatal("resolver")
			}
			return []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr(addr)}, nil
		}
		want := "private"
		if addr == "8.8.8.8" {
			want = "same"
		}
		if got := verify(t.Context(), sample, "dummy", lookup, local); got.Result != want {
			t.Fatal(addr, got)
		}
	}
}

type responder func(*http.Request) (*http.Response, error)

func (fn responder) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestSyntheticRange(t *testing.T) {
	proof := strings.Repeat("a", 43)
	for _, test := range []struct {
		status                   int
		marker, span, body, want string
	}{
		{206, "1", "bytes 0-42/64", proof, "ok"},
		{206, "", "bytes 0-42/64", proof, "other"},
		{206, "1", "bytes 0-42/44", proof, "range"},
		{206, "1", "bytes 0-42/64", proof + "b", "other"},
		{206, "1", "bytes 0-42/64", "bad", "other"},
		{200, "", "", strings.Repeat("z", 64), "range"},
		{200, "", "", "<html>", "other"},
		{302, "", "", "", "other"},
		{404, "", "", "", "other"},
	} {
		got := fetch(t.Context(), sample, responder(func(r *http.Request) (*http.Response, error) {
			if r.Method != "GET" || r.URL.String() != "https://"+target+"/d/check/"+sample.Challenge || r.Header.Get("Range") != "bytes=0-42" || r.Header.Get("Accept-Encoding") != "identity" {
				t.Fatal("unexpected HTTPS request")
			}
			h := http.Header{}
			h.Set("X-TSK-Probe", test.marker)
			h.Set("Content-Range", test.span)
			h.Set("Content-Type", "application/octet-stream")
			h.Set("Location", "https://other.example/")
			return &http.Response{StatusCode: test.status, Header: h, ContentLength: int64(len(test.body)), Body: io.NopCloser(strings.NewReader(test.body))}, nil
		}))
		if got.Result != test.want || test.want == "ok" && got.Proof != proof || test.want != "ok" && got.Proof != "" {
			t.Fatal(test, got)
		}
	}
	if failure(context.DeadlineExceeded, "connect").Result != "timeout" || failure(&tls.CertificateVerificationError{}, "connect").Result != "tls" {
		t.Fatal("error mapping")
	}
}
