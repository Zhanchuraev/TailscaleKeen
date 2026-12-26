package main

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

func publicIP(ip netip.Addr) bool {
	if !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip == netip.MustParseAddr("168.63.129.16") {
		return false
	}
	for _, block := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24",
		"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4"} {
		if netip.MustParsePrefix(block).Contains(ip) {
			return false
		}
	}
	return true
}

func failure(err error, fallback string) result {
	var ne net.Error
	var cert *tls.CertificateVerificationError
	var header tls.RecordHeaderError
	var alert tls.AlertError
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return result{Result: "timeout"}
	case errors.As(err, &cert), errors.As(err, &header), errors.As(err, &alert):
		return result{Result: "tls"}
	}
	return result{Result: fallback}
}

type lookupFunc func(context.Context, string, string) ([]netip.Addr, error)

// Resolve exactly once and use the original hostname only for HTTP and TLS.
// No private member of a mixed DNS answer is ever dialled, even on retry.
func verify(ctx context.Context, q request, wan string, lookup lookupFunc, local func() ([]net.Addr, error)) result {
	host, port, explicit := strings.Cut(q.Domain, ":")
	if !explicit {
		port = "443"
	}
	ips, err := lookup(ctx, "ip4", host+".")
	if err != nil || len(ips) == 0 || len(ips) > 64 {
		return failure(err, "dns")
	}
	addrs, err := local()
	if err != nil || len(addrs) == 0 {
		return result{Result: "connect"}
	}
	own := make(map[netip.Addr]bool)
	for _, addr := range addrs {
		p, err := netip.ParsePrefix(addr.String())
		if err != nil {
			return result{Result: "connect"}
		}
		own[p.Addr().Unmap()] = true
	}
	for i, raw := range ips {
		ip := raw.Unmap()
		ips[i] = ip
		if !publicIP(ip) {
			return result{Result: "private"}
		}
		if own[ip] {
			return result{Result: "same"}
		}
	}
	dialer := net.Dialer{Timeout: 3 * time.Second, Control: bind(wan)}
	t := &http.Transport{
		DisableCompression: true, DisableKeepAlives: true, MaxResponseHeaderBytes: 32 << 10,
		TLSClientConfig:     &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout: 4 * time.Second,
		DialContext: func(dialCtx context.Context, network, addr string) (net.Conn, error) {
			if network != "tcp" || addr != net.JoinHostPort(host, port) {
				return nil, errors.New("target mismatch")
			}
			// http.Transport may detach its dial context from the request.
			dctx, cancel := context.WithTimeout(dialCtx, 6*time.Second)
			defer cancel()
			stop := context.AfterFunc(ctx, cancel)
			defer stop()
			var last error
			for _, ip := range ips {
				if err := dctx.Err(); err != nil {
					return nil, err
				}
				conn, err := dialer.DialContext(dctx, "tcp4", net.JoinHostPort(ip.String(), port))
				if err == nil {
					return conn, nil
				}
				last = err
			}
			return nil, last
		},
	}
	defer t.CloseIdleConnections()
	return fetch(ctx, q, t)
}

// A single RoundTrip cannot follow redirects. The dedicated synthetic
// endpoint and marker keep file responses out of the proof channel.
func fetch(ctx context.Context, q request, t http.RoundTripper) result {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+q.Domain+"/d/check/"+q.Challenge, nil)
	if err != nil {
		return result{Result: "denied"}
	}
	req.Header.Set("Range", "bytes=0-42")
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := t.RoundTrip(req)
	if err != nil {
		return failure(err, "connect")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK && resp.ContentLength == 64 && resp.Header.Get("Content-Type") == "application/octet-stream" {
		return result{Result: "range"}
	}
	if resp.Header.Get("X-TSK-Probe") != "1" {
		return result{Result: "other"}
	}
	if resp.StatusCode != http.StatusPartialContent || resp.Header.Get("Content-Range") != "bytes 0-42/64" {
		return result{Result: "range"}
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 44))
	if err != nil {
		return failure(err, "range")
	}
	if !token.Match(raw) {
		return result{Result: "other"}
	}
	return result{Result: "ok", Proof: string(raw)}
}
