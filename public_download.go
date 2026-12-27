package main

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// Both the route importer and file manager use direct public HTTPS. Resolve
// and validate addresses inside DialContext so a second lookup, redirects,
// proxy environment or a local DNS search suffix cannot change the target.
func publicDownloadURL(raw string) bool {
	if len(raw) > 4096 || !strings.HasPrefix(raw, "https://") || strings.ContainsAny(raw, "#\\ \t\r\n") {
		return false
	}
	u, e := url.Parse(raw)
	if e != nil || u.User != nil || u.Host == "" || strings.HasSuffix(u.Host, ":") || u.Port() != "" && u.Port() != "443" {
		return false
	}
	host := u.Hostname()
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.Zone() == "" && proxyPublicWebIP(addr)
	}
	return proxyWebName(host) != "" && proxyWebName(host) == strings.ToLower(host)
}

func publicDownloadClient() *http.Client {
	dial := &net.Dialer{Timeout: 4 * time.Second}
	web := sharedProxyIO{lookup: net.DefaultResolver.LookupNetIP, interfaces: net.InterfaceAddrs, dial: dial.DialContext}
	return &http.Client{Transport: &http.Transport{
		Proxy: nil, DisableCompression: true, DisableKeepAlives: true, MaxResponseHeaderBytes: 64 << 10,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		ResponseHeaderTimeout: 15 * time.Second, TLSHandshakeTimeout: 8 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, e := net.SplitHostPort(addr)
			if e != nil || port != "443" || network != "tcp" {
				return nil, errShareTarget
			}
			return web.open(ctx, host, 443)
		},
	}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
