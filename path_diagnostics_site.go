package main

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"syscall"
)

// Report only fixed categories. Never send resolver errors, TLS chains,
// redirected URLs, response bodies, or headers to the browser or a peer.
func siteCause(err error) string {
	var dns *net.DNSError
	var invalid x509.CertificateInvalidError
	var unknown x509.UnknownAuthorityError
	var mismatch x509.HostnameError
	var failure net.Error
	switch {
	case errors.As(err, &dns) && dns.IsNotFound:
		return "dns_missing"
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return "cert_time"
	case errors.As(err, &mismatch):
		return "cert_name"
	case errors.As(err, &unknown):
		return "cert_authority"
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &failure) && failure.Timeout():
		return "timeout"
	case errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ENETUNREACH):
		return "unreachable"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "refused"
	case errors.Is(err, syscall.ECONNRESET):
		return "reset"
	case errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES):
		return "policy"
	case errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF):
		return "closed"
	case errors.As(err, &dns) && dns.IsTemporary:
		return "dns_temporary"
	default:
		return ""
	}
}

func siteHTTPResult(status int) string {
	switch {
	case status == 401 || status == 407:
		return "auth"
	case status == 403:
		return "forbidden"
	case status == 404:
		return "missing_path"
	case status == 405 || status == 501:
		return "head_unsupported"
	case status == 429:
		return "rate_limit"
	case status == 451:
		return "legal"
	case status >= 500 && status < 600:
		return "server"
	case status >= 300 && status < 400 && status != 304:
		return "redirect"
	default:
		return ""
	}
}
func noteSiteError(v M, err error) {
	if code := siteCause(err); code != "" {
		v["cause"] = code
	}
}
