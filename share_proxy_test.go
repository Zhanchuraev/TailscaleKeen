package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"
)

// No external network or system resolver is used, including the success paths.
type proxyTestConn struct {
	net.Conn
	dst string
}

func (c proxyTestConn) RemoteAddr() net.Addr {
	return net.TCPAddrFromAddrPort(netip.MustParseAddrPort(c.dst))
}

func proxyTestNet() ([]net.Addr, error) {
	return []net.Addr{
		&net.IPNet{IP: net.IPv4(192, 168, 10, 5), Mask: net.CIDRMask(24, 32)},
		&net.IPNet{IP: net.IPv4(8, 8, 8, 1), Mask: net.CIDRMask(24, 32)},
		&net.IPNet{IP: net.ParseIP("2001:4860:1234::1"), Mask: net.CIDRMask(64, 128)},
	}, nil
}

func TestShareProxyDestinations(t *testing.T) {
	var lookups, dials int
	p := sharedProxyIO{
		lookup: func(ctx context.Context, network, host string) ([]netip.Addr, error) {
			lookups++
			return []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("::ffff:10.0.0.1")}, nil
		},
		interfaces: proxyTestNet,
		dial:       func(ctx context.Context, n, addr string) (net.Conn, error) { dials++; return nil, io.EOF },
	}
	denied := func(host string, port int) {
		if c, e := p.open(t.Context(), host, port); c != nil || e == nil {
			t.Errorf("accepted %q %d", host, port)
		}
	}
	for _, host := range []string{"", "dev", "127.1", "127.0.0.1.", "127.0.0.1", "::1", "::", "::ffff:127.0.0.1", "10.0.0.1", "192.168.10.5", "172.16.0.8",
		"0.0.0.0", "100.64.0.3", "100.100.100.100", "fd7a:115c:a1e0::11", "fe80::1%eth0", "64:ff9b::a00:1", "169.254.169.254", "168.63.129.16", "metadata.google.internal", "metadata.goog",
		"router.ts.net", "nas.local", "host.home.arpa", "www.localhost", "example.org:8080", "user@example.org", "foo bar.net", "x\u0000.example.org",
		"192.0.0.1", "192.0.2.1", "192.52.193.1", "198.18.6.1", "203.0.113.1", "239.0.0.1", "255.255.255.255", "2001:db8::1", "2620:4f:8000::1", "2002::1", "3fff::1",
		"8.8.8.1", "8.8.8.9", "2001:4860:1234::2"} {
		denied(host, 443)
	}
	for _, port := range []int{-1, 0, 22, 53, 222, 8092, 42589, 65536} {
		denied("one.example.org", port)
	}
	if dials != 0 || lookups != 0 {
		t.Fatal("unexpected I/O", dials, lookups)
	}
	denied("mixed.example.org", 80)
	if dials != 0 || lookups != 1 {
		t.Fatal("mixed DNS", dials, lookups)
	}
	p.interfaces = func() ([]net.Addr, error) { return nil, io.EOF }
	denied("1.1.1.1", 80)
	p.interfaces = func() ([]net.Addr, error) { return nil, nil }
	denied("1.1.1.1", 80)
	p.interfaces = func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.IPv4(8, 8, 8, 1), Mask: net.IPMask{255, 0, 255, 0}}}, nil
	}
	denied("1.1.1.1", 80)
	if dials != 0 {
		t.Fatal("no interface inventory")
	}
	p.interfaces = proxyTestNet
	a, b := net.Pipe()
	defer b.Close()
	_ = b.SetReadDeadline(time.Now().Add(time.Second))
	p.dial = func(context.Context, string, string) (net.Conn, error) { return proxyTestConn{a, "127.0.0.1:80"}, nil }
	denied("1.1.1.1", 80)
	if _, e := b.Read(make([]byte, 1)); e != io.EOF {
		t.Fatal("unverified connection kept open", e)
	}
}

func proxyFixture(t *testing.T, kind, dst string) (net.Conn, net.Conn, context.CancelFunc) {
	t.Helper()
	client, accepted := net.Pipe()
	uplink, origin := net.Pipe()
	for _, c := range []net.Conn{client, origin} {
		_ = c.SetDeadline(time.Now().Add(4 * time.Second))
	}
	var resolved, connected bool
	p := sharedProxyIO{
		interfaces: proxyTestNet,
		lookup: func(_ context.Context, network, host string) ([]netip.Addr, error) {
			if host != "app.example.org." || network != "ip" || resolved {
				t.Errorf("wrong or repeated lookup of %q on %q", host, network)
				return nil, io.EOF
			}
			resolved = true
			return []netip.Addr{netip.MustParseAddr("::ffff:1.1.1.1")}, nil
		},
		dial: func(_ context.Context, n, addr string) (net.Conn, error) {
			if n != "tcp" || addr != dst || connected {
				t.Errorf("unexpected dial %q %q", n, addr)
				return nil, io.EOF
			}
			connected = true
			return proxyTestConn{uplink, dst}, nil
		},
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); p.serve(ctx, accepted, kind) }()
	t.Cleanup(func() {
		cancel()
		client.Close()
		origin.Close()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("proxy did not terminate")
		}
		uplink.Close()
	})
	return client, origin, cancel
}

func proxySend(t *testing.T, c net.Conn, b []byte) {
	t.Helper()
	if n, e := c.Write(b); e != nil || n != len(b) {
		t.Fatal(n, e)
	}
}

func proxyReceive(t *testing.T, c net.Conn, want []byte) {
	t.Helper()
	got := make([]byte, len(want))
	if _, e := io.ReadFull(c, got); e != nil || !bytes.Equal(got, want) {
		t.Fatalf("received %q instead of %q (%v)", got, want, e)
	}
}

func TestShareProxySOCKS(t *testing.T) {
	for _, tc := range []struct {
		name string
		addr []byte
		dst  string
	}{
		{"domain", append([]byte{3, 15}, []byte("app.example.org")...), "1.1.1.1:443"},
		{"IPv4", []byte{1, 1, 1, 1, 1}, "1.1.1.1:443"},
		{"IPv6", append([]byte{4}, netip.MustParseAddr("2606:4700:4700::1111").AsSlice()...), "[2606:4700:4700::1111]:443"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, backend, cancel := proxyFixture(t, "socks5", tc.dst)
			proxySend(t, c, []byte{5, 2, 2, 0})
			proxyReceive(t, c, []byte{5, 0})
			proxySend(t, c, append(append([]byte{5, 1, 0}, tc.addr...), 1, 187))
			proxyReceive(t, c, []byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
			proxySend(t, c, []byte("Hello"))
			proxyReceive(t, backend, []byte("Hello"))
			proxySend(t, backend, []byte("Hi"))
			proxyReceive(t, c, []byte("Hi"))
			cancel()
			for _, side := range []net.Conn{c, backend} {
				if _, e := side.Read(make([]byte, 1)); e != io.EOF {
					t.Fatal("grant revocation", e)
				}
			}
		})
	}
}

func TestShareProxySOCKSDenied(t *testing.T) {
	for _, tc := range []struct {
		request []byte
		code    byte
	}{
		{[]byte{5, 3, 0, 1}, 7}, {[]byte{5, 2, 0, 1}, 7}, {[]byte{5, 1, 0, 7}, 8},
		{[]byte{5, 1, 0, 1, 127, 0, 0, 1, 0, 80}, 2},
		{[]byte{5, 1, 0, 1, 1, 1, 1, 1, 0, 22}, 2},
	} {
		c, _, _ := proxyFixture(t, "socks5", "")
		proxySend(t, c, []byte{5, 1, 0})
		proxyReceive(t, c, []byte{5, 0})
		proxySend(t, c, tc.request)
		proxyReceive(t, c, []byte{5, tc.code, 0, 1, 0, 0, 0, 0, 0, 0})
	}
	c, _, _ := proxyFixture(t, "socks5", "")
	proxySend(t, c, []byte{5, 1, 2})
	proxyReceive(t, c, []byte{5, 255})
}

func TestShareProxyConnect(t *testing.T) {
	c, up, _ := proxyFixture(t, "http-proxy", "1.1.1.1:443")
	proxySend(t, c, []byte("CONNECT app.example.org:443 HTTP/1.1\r\nHost: app.example.org:443\r\nProxy-Authorization: Basic private\r\n\r\nhello"))
	proxyReceive(t, c, []byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
	proxyReceive(t, up, []byte("hello"))
	proxySend(t, up, []byte("reply"))
	proxyReceive(t, c, []byte("reply"))
}

func TestShareProxyHTTP(t *testing.T) {
	c, up, _ := proxyFixture(t, "http-proxy", "1.1.1.1:80")
	proxySend(t, c, []byte("POST http://app.example.org/folder?q=x HTTP/1.1\r\nContent-Length: 4\r\nProxy-Authorization: Basic private\r\nHost: other.example.org\r\nConnection: X-Drop\r\nX-Drop: no\r\nX-Forwarded-For: 10.1.1.1\r\n\r\nbodyGET http://app.example.org/ HTTP/1.1\r\n\r\n"))
	req, e := http.ReadRequest(bufio.NewReader(up))
	if e != nil {
		t.Fatal(e)
	}
	b, e := io.ReadAll(req.Body)
	if e != nil || string(b) != "body" || req.RequestURI != "/folder?q=x" || req.Host != "app.example.org" || req.Method != "POST" || !req.Close {
		t.Fatal("wrong forwarded request", e)
	}
	for _, key := range []string{"Proxy-Authorization", "X-Drop", "X-Forwarded-For"} {
		if req.Header.Get(key) != "" {
			t.Fatal("unsafe header", key)
		}
	}
	proxySend(t, up, []byte("HTTP/1.1 302 Found\r\nLocation: http://127.0.0.1/\r\nContent-Length: 3\r\nProxy-Authenticate: private\r\n\r\nfoo"))
	response, e := http.ReadResponse(bufio.NewReader(c), req)
	if e != nil {
		t.Fatal(e)
	}
	b, e = io.ReadAll(response.Body)
	if e != nil || string(b) != "foo" || response.StatusCode != 302 || response.Header.Get("Proxy-Authenticate") != "" || !response.Close {
		t.Fatal("wrong reply", e)
	}
	if _, e := c.Read(make([]byte, 1)); e != io.EOF {
		t.Fatal("pipeline not closed", e)
	}
}

func TestShareProxyHTTPRevoke(t *testing.T) {
	c, up, cancel := proxyFixture(t, "http-proxy", "1.1.1.1:80")
	proxySend(t, c, []byte("PUT http://app.example.org/upload HTTP/1.1\r\nHost: app.example.org\r\nExpect: 100-continue\r\nContent-Length: 4\r\n\r\n"))
	proxyReceive(t, c, []byte("HTTP/1.1 100 Continue\r\n\r\n"))
	go func() { _, _ = io.WriteString(c, "body") }()
	req, e := http.ReadRequest(bufio.NewReader(up))
	if e != nil {
		t.Fatal(e)
	}
	body, e := io.ReadAll(req.Body)
	if e != nil || string(body) != "body" || req.Header.Get("Expect") != "" {
		t.Fatal("expect handshake", e)
	}
	cancel()
	// Client and upstream must close before either side's deadline.
	for _, conn := range []net.Conn{c, up} {
		if _, e := io.ReadAll(conn); e != nil {
			t.Fatal("revocation", e)
		}
	}
}

func TestShareProxyHTTPDenied(t *testing.T) {
	for _, request := range []string{
		"GET / HTTP/1.1", "GET https://app.example.org/ HTTP/1.1", "GET http://user@app.example.org/ HTTP/1.1",
		"GET http://localhost/ HTTP/1.1", "GET http://169.254.169.254/ HTTP/1.1", "CONNECT app.example.org:8092 HTTP/1.1",
		"CONNECT [::1]:443 HTTP/1.1", "CONNECT app.example.org:443 HTTP/1.1\r\nContent-Length: 1",
		"GET http://app.example.org/ HTTP/1.1\r\nUpgrade: websocket",
		"GET http://app.example.org/ HTTP/1.1\r\nExpect: unknown",
		"GET http://app.example.org/ HTTP/1.1\r\nX-Too-Long: " + strings.Repeat("x", proxyHeaderLimit),
	} {
		c, _, _ := proxyFixture(t, "http-proxy", "")
		go func() { _, _ = io.WriteString(c, request+"\r\nHost: app.example.org\r\n\r\n") }()
		res, e := http.ReadResponse(bufio.NewReader(c), nil)
		if e != nil || res.StatusCode < 400 || res.StatusCode > 499 {
			t.Fatal("wrong rejection", e)
		}
	}
}
