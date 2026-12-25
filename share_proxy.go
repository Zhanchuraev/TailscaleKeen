package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// A listener has already performed WhoIs and checked its grant before calling
// this handler. One connection is one destination. Never run a second listener,
// inherit upstream proxy settings or pass untrusted hostnames to Dial.
func serveSharedProxy(ctx context.Context, conn net.Conn, kind string) {
	d := net.Dialer{Timeout: 3 * time.Second}
	p := sharedProxyIO{lookup: net.DefaultResolver.LookupNetIP, interfaces: net.InterfaceAddrs, dial: d.DialContext}
	p.serve(ctx, conn, kind)
}

type sharedProxyIO struct {
	lookup     func(context.Context, string, string) ([]netip.Addr, error)
	interfaces func() ([]net.Addr, error)
	dial       func(context.Context, string, string) (net.Conn, error)
}

var errShareTarget = errors.New("shared proxy destination refused")

func proxyPublicWebIP(ip netip.Addr) bool {
	if ip.Is4() {
		// Azure's platform endpoint uses an otherwise ordinary public IPv4.
		return ip != netip.MustParseAddr("168.63.129.16") && publicPrefix(netip.PrefixFrom(ip, 32))
	}
	return ip.Is6() && !ip.Is4In6() && adminPublic(ip) && !netip.MustParsePrefix("2620:4f:8000::/48").Contains(ip)
}

func proxyWebName(host string) string {
	for _, c := range host {
		if c > 127 {
			return ""
		}
	}
	name := clientDomain(host)
	dot := strings.LastIndexByte(name, '.')
	if dot < 1 || strings.Trim(name[dot+1:], "0123456789-") == "" {
		return ""
	}
	for _, s := range []string{"localhost", "local", "localdomain", "internal", "home", "lan", "arpa", "test", "invalid", "alt", "onion", "ts.net", "metadata.goog"} {
		if name == s || strings.HasSuffix(name, "."+s) {
			return ""
		}
	}
	return name
}

func (p sharedProxyIO) open(ctx context.Context, host string, port int) (net.Conn, error) {
	if ctx.Err() != nil || (port != 80 && port != 443) {
		return nil, errShareTarget
	}
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	var targets []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		targets = []netip.Addr{ip}
	} else {
		name := proxyWebName(host)
		if name == "" {
			return nil, errShareTarget
		}
		// The final dot avoids appending a local DNS search domain.
		targets, err = p.lookup(ctx, "ip", name+".")
		if err != nil || len(targets) == 0 || len(targets) > 64 {
			return nil, errShareTarget
		}
	}
	// Fail the whole request on mixed public/private responses. Exclude directly
	// attached networks even if the router holds a globally routable WAN IP.
	for _, ip := range targets {
		// LookupNetIP can represent ordinary IPv4 records as mapped IPv6.
		// Validate and dial the same canonical address in either case.
		if ip.Zone() != "" || !proxyPublicWebIP(ip.Unmap()) {
			return nil, errShareTarget
		}
	}
	local, err := p.interfaces()
	if err != nil || len(local) == 0 {
		return nil, errShareTarget
	}
	for _, a := range local {
		network, ok := a.(*net.IPNet)
		if !ok || network == nil || network.IP.To16() == nil {
			return nil, errShareTarget
		}
		_, bits := network.Mask.Size()
		if bits == 0 || (network.IP.To4() != nil) != (bits == 32) {
			return nil, errShareTarget
		}
		for _, ip := range targets {
			if network.Contains(ip.Unmap().AsSlice()) {
				return nil, errShareTarget
			}
		}
	}
	for _, ip := range targets {
		if ctx.Err() != nil {
			break
		}
		ip = ip.Unmap()
		remote := netip.AddrPortFrom(ip, uint16(port))
		c, err := p.dial(ctx, "tcp", remote.String())
		if err != nil {
			continue
		}
		addr, ok := c.RemoteAddr().(*net.TCPAddr)
		if !ok || addr == nil || addr.AddrPort().Addr().Unmap() != ip || addr.Port != port || ctx.Err() != nil {
			c.Close()
			return nil, errShareTarget
		}
		return c, nil
	}
	return nil, errShareTarget
}

func (p sharedProxyIO) serve(ctx context.Context, c net.Conn, kind string) {
	defer c.Close()
	if ctx.Err() != nil || c.SetDeadline(time.Now().Add(12*time.Second)) != nil {
		return
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	switch kind {
	case "socks5":
		p.socks(ctx, c)
	case "http-proxy":
		p.http(ctx, c)
	}
}

func (p sharedProxyIO) tunnel(ctx context.Context, c net.Conn, host string, port int, buffered *bufio.Reader, success, refused []byte) {
	up, err := p.open(ctx, host, port)
	if err != nil {
		_, _ = c.Write(refused)
		return
	}
	defer up.Close()
	stop := context.AfterFunc(ctx, func() { up.Close() })
	defer stop()
	if _, err = c.Write(success); err != nil {
		return
	}
	// ReadRequest may have buffered the beginning of a TLS ClientHello.
	if buffered != nil && buffered.Buffered() > 0 {
		if up.SetWriteDeadline(time.Now().Add(10*time.Second)) != nil {
			return
		}
		if _, err = io.CopyN(up, buffered, int64(buffered.Buffered())); err != nil {
			return
		}
		if up.SetWriteDeadline(time.Time{}) != nil {
			return
		}
	}
	if c.SetDeadline(time.Time{}) != nil {
		return
	}
	lanServicePipe(c, up, 5*time.Minute)
}

// SOCKS5 authentication is provided by the surrounding tailnet grant.
// Only NO AUTHENTICATION REQUIRED and TCP CONNECT are implemented.
func (p sharedProxyIO) socks(ctx context.Context, c net.Conn) {
	read := func(b []byte) bool { _, err := io.ReadFull(c, b); return err == nil }
	var b [255]byte
	if !read(b[:2]) || b[0] != 5 {
		return
	}
	methods := b[:b[1]]
	if !read(methods) {
		return
	}
	noAuth := false
	for _, m := range methods {
		if m == 0 {
			noAuth = true
		}
	}
	if !noAuth {
		_, _ = c.Write([]byte{5, 255})
		return
	}
	if _, err := c.Write([]byte{5, 0}); err != nil {
		return
	}
	if !read(b[:4]) || b[0] != 5 || b[2] != 0 {
		return
	}
	reply := func(code byte) []byte { return []byte{5, code, 0, 1, 0, 0, 0, 0, 0, 0} }
	if b[1] != 1 {
		_, _ = c.Write(reply(7))
		return
	}
	var host string
	switch b[3] {
	case 1, 4:
		n := 4
		if b[3] == 4 {
			n = 16
		}
		if !read(b[:n]) {
			return
		}
		ip, _ := netip.AddrFromSlice(b[:n])
		host = ip.String()
	case 3:
		if !read(b[:1]) {
			return
		}
		name := b[:b[0]]
		if !read(name) {
			return
		}
		host = string(name)
	default:
		_, _ = c.Write(reply(8))
		return
	}
	if !read(b[:2]) {
		return
	}
	p.tunnel(ctx, c, host, int(binary.BigEndian.Uint16(b[:2])), nil, reply(0), reply(2))
}

const proxyHeaderLimit = 32 << 10

func proxyHTTPError(c net.Conn, status int) {
	_, _ = io.WriteString(c, "HTTP/1.1 "+strconv.Itoa(status)+" "+http.StatusText(status)+"\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
}

func proxyCleanHeaders(h http.Header) {
	for _, k := range []string{"Connection", "Proxy-Connection"} {
		for _, s := range h.Values(k) {
			for name := range strings.SplitSeq(s, ",") {
				h.Del(strings.TrimSpace(name))
			}
		}
	}
	for _, name := range []string{"Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization", "TE", "Trailer", "Transfer-Encoding", "Upgrade", "Forwarded", "X-Real-IP"} {
		h.Del(name)
	}
	for k := range h {
		if strings.HasPrefix(k, "X-Forwarded-") {
			delete(h, k)
		}
	}
}

func (p sharedProxyIO) http(ctx context.Context, c net.Conn) {
	lr := &io.LimitedReader{R: c, N: proxyHeaderLimit + 1}
	br := bufio.NewReader(lr)
	req, err := http.ReadRequest(br)
	if err != nil || lr.N+int64(br.Buffered()) < 1 || req.ProtoMajor != 1 || req.ProtoMinor > 1 || req.URL.User != nil || req.URL.Fragment != "" || len(req.Trailer) > 0 || req.Header.Get("Upgrade") != "" {
		proxyHTTPError(c, 400)
		return
	}
	// Subsequent reads consume the parsed body only. Close after one request.
	lr.N = 1<<63 - 1
	if req.Method == "CONNECT" {
		host, port, err := net.SplitHostPort(req.RequestURI)
		if err != nil || req.URL.Host != req.RequestURI || req.ContentLength != 0 || len(req.TransferEncoding) > 0 || (port != "80" && port != "443") {
			proxyHTTPError(c, 403)
			return
		}
		n, _ := strconv.Atoi(port)
		p.tunnel(ctx, c, host, n, br, []byte("HTTP/1.1 200 Connection Established\r\n\r\n"), []byte("HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"))
		return
	}
	if req.URL.Scheme != "http" || req.URL.Host == "" || req.URL.Opaque != "" || strings.HasSuffix(req.URL.Host, ":") ||
		req.URL.Port() != "" && req.URL.Port() != "80" && req.URL.Port() != "443" {
		proxyHTTPError(c, 400)
		return
	}
	expect := req.Header.Get("Expect")
	if expect != "" && (!strings.EqualFold(expect, "100-continue") || req.ProtoMinor != 1 || req.ContentLength == 0 || len(req.Header.Values("Expect")) != 1) {
		proxyHTTPError(c, 417)
		return
	}
	port := 80
	if req.URL.Port() == "443" {
		port = 443
	}
	up, err := p.open(ctx, req.URL.Hostname(), port)
	if err != nil {
		proxyHTTPError(c, 403)
		return
	}
	defer up.Close()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	deadline, _ := ctx.Deadline()
	if c.SetDeadline(deadline) != nil || up.SetDeadline(deadline) != nil {
		return
	}
	stop := context.AfterFunc(ctx, func() { up.Close() })
	defer stop()
	if expect != "" {
		// ReadRequest is used directly, so net/http.Server won't send it.
		if _, err := io.WriteString(c, "HTTP/1.1 100 Continue\r\n\r\n"); err != nil {
			return
		}
		req.Header.Del("Expect")
	}
	proxyCleanHeaders(req.Header)
	req.Host = req.URL.Host
	req.RequestURI = ""
	req.Close = true
	// A single transport per request avoids connection reuse across peers.
	// RoundTrip does not follow redirects or consult the environment proxy.
	tr := http.Transport{
		DialContext:        func(context.Context, string, string) (net.Conn, error) { return up, nil },
		DisableCompression: true, DisableKeepAlives: true, MaxResponseHeaderBytes: proxyHeaderLimit,
		ResponseHeaderTimeout: 20 * time.Second,
	}
	defer tr.CloseIdleConnections()
	res, err := tr.RoundTrip(req.WithContext(ctx))
	if err != nil {
		proxyHTTPError(c, 502)
		return
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusSwitchingProtocols {
		proxyHTTPError(c, 502)
		return
	}
	proxyCleanHeaders(res.Header)
	res.Close = true
	res.Trailer = nil
	_ = res.Write(c)
}
