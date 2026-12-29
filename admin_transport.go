package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var adminTailnetIPv4 = netip.MustParsePrefix("100.64.0.0/10")

// HTTP to a local address is a deliberate convenience on trusted networks.
// Treat socket metadata as authoritative, never trust forwarded headers here.
// Browser origin and panel session/CSRF checks apply to every operation.
func adminLocalIP(ip netip.Addr) bool {
	return ip.IsPrivate() || adminTailnetIPv4.Contains(ip)
}

func adminAllowedRequest(r *http.Request) bool {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if r.Host == "" || len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != scheme+"://"+r.Host {
		return false
	}
	if r.TLS != nil {
		return true
	}
	remote, err := netip.ParseAddr(clientIP(r))
	if err != nil {
		return false
	}
	remote = remote.Unmap()
	h := r.Host
	if name, _, err := net.SplitHostPort(h); err == nil {
		h = name
	} else if strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]") {
		h = h[1 : len(h)-1]
	}
	if h == "localhost" || h == "127.0.0.1" || h == "::1" {
		return remote.IsLoopback()
	}
	host, err := netip.ParseAddr(h)
	return err == nil && host.Zone() == "" && adminLocalIP(host) && (adminLocalIP(remote) || remote.IsLoopback())
}

var adminLabel = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

func adminOrigin(provider, raw string) (string, error) {
	const ts = "https://api.tailscale.com"
	if provider == "tailscale" && (raw == "" || raw == ts) {
		return ts, nil
	}
	if provider != "headscale" || len(raw) > 280 {
		return "", errAdminRequest
	}
	raw = strings.TrimSuffix(raw, "/")
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || raw != "https://"+u.Host ||
		strings.HasSuffix(u.Host, ":") || (u.Port() != "" && u.Port() != "443" && u.Port() != "8443") {
		return "", errAdminRequest
	}
	host := strings.ToLower(u.Hostname())
	if host == "api.tailscale.com" || len(host) > 253 || !strings.Contains(host, ".") {
		return "", errAdminRequest
	}
	for _, p := range strings.Split(host, ".") {
		if !adminLabel.MatchString(p) {
			return "", errAdminRequest
		}
	}
	if ip, err := netip.ParseAddr(host); err == nil && !adminPublic(ip) {
		return "", errAdminRequest
	}
	return raw, nil
}

func adminPublic(ip netip.Addr) bool {
	if ip.Is4() {
		return exitProbePublic(ip) && !netip.MustParsePrefix("192.88.99.0/24").Contains(ip)
	}
	// Only public IPv6 unicast. Exclude translation, documentation and transitional blocks.
	if !netip.MustParsePrefix("2000::/3").Contains(ip) || ip.Zone() != "" {
		return false
	}
	for _, s := range []string{"2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20"} {
		if netip.MustParsePrefix(s).Contains(ip) {
			return false
		}
	}
	return true
}

var errAdminDial = errors.New("Недоступен публичный HTTPS-адрес API.")

type adminLookup func(context.Context, string, string) ([]netip.Addr, error)

// Resolve once for the operation. Only connect to validated addresses. The DNS
// name stays in the URL and in TLS verification, including after paging.
func adminClient(ctx context.Context, origin string, lookup adminLookup) (*http.Client, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" {
		return nil, errAdminDial
	}
	host, port := u.Hostname(), u.Port()
	if port == "" {
		port = "443"
	}
	ips, err := lookup(ctx, "ip", host)
	if err != nil || len(ips) == 0 || len(ips) > 64 {
		return nil, errAdminDial
	}
	for i, addr := range ips {
		ip := addr.Unmap()
		ips[i] = ip
		if !adminPublic(ip) {
			return nil, errAdminDial
		}
	}
	address := net.JoinHostPort(host, port)
	d := &net.Dialer{Timeout: 4 * time.Second}
	tr := &http.Transport{
		Proxy: nil, DisableCompression: true, MaxResponseHeaderBytes: 64 << 10, MaxConnsPerHost: 2,
		ResponseHeaderTimeout: 10 * time.Second, TLSHandshakeTimeout: 6 * time.Second,
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, ServerName: host},
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if addr != address || network != "tcp" {
				return nil, errAdminDial
			}
			for _, ip := range ips {
				if ctx.Err() != nil {
					break
				}
				c, e := d.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), port))
				if e == nil {
					return c, nil
				}
			}
			return nil, errAdminDial
		},
	}
	return &http.Client{Transport: tr, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}

// Browser persistence is only handled here. Provider requests never contain
// the saved credential or instructions to store it.
type adminLoginRequest struct {
	adminRequest
	Remember   bool   `json:"remember"`
	SavedToken string `json:"savedToken"`
	Replaces   string `json:"replaces"`
}

// Do not hold the session lock while waiting for DNS or the controller.
// Bound each operation by both the request deadline and the session lifetime.
func (s *Session) adminContext(parent context.Context) (context.Context, context.CancelFunc) {
	end := time.Now().Add(25 * time.Second)
	if s.expires.Before(end) {
		end = s.expires
	}
	ctx, cancel := context.WithDeadline(parent, end)
	stop := context.AfterFunc(s.lifetime, cancel)
	if s.lifetime.Err() != nil {
		cancel()
	}
	return ctx, func() {
		stop()
		cancel()
	}
}

func (a *App) adminCall(r *http.Request, data M, session *Session) (any, error) {
	if !adminAllowedRequest(r) {
		return nil, E("Откройте панель по локальному IP-адресу роутера или по HTTPS.", 403)
	}
	if gs(data, "action") == "controllerJournal" {
		if session.role != "owner" || len(data) != 1 {
			return nil, E(errAdminRequest.Error(), 403)
		}
		select {
		case a.adminSem <- struct{}{}:
			defer func() { <-a.adminSem }()
		default:
			return nil, E(errPolicyBusy.Error(), 429)
		}
		rows := a.controllerJournal()
		if _, current := a.current(r); current != session {
			return nil, E("Войдите в панель", 401)
		}
		return M{"events": rows}, nil
	}
	if action := gs(data, "action"); action == "certView" || action == "certIssue" || action == "tailLockView" || action == "tailLockSign" {
		if session.role != "owner" {
			return nil, E(errAdminRequest.Error(), 403)
		}
		ctx, cancel := session.adminContext(r.Context())
		defer cancel()
		if strings.HasPrefix(action, "tailLock") {
			return a.tailLock(ctx, data, func() bool { _, current := a.current(r); return current == session })
		}
		return a.localCertificate(ctx, data, func() bool { _, current := a.current(r); return current == session })
	}
	var q adminLoginRequest
	raw := jsonBytes(data)
	defer clear(raw)
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&q) != nil || q.Action == "" {
		return nil, E(errAdminRequest.Error())
	}
	origin, err := adminOrigin(q.Provider, q.Server)
	if err != nil {
		return nil, E("Укажите адрес HTTPS без пути и параметров. Доступны порты 443 и 8443.")
	}
	q.Server = origin
	if session.role == "owner" {
		q.ownerName = session.user
		q.ownerRevision = session.rev
	}
	q.policyCtx = adminPolicyContext{state: a.state, runtime: &a.policyEditor, session: session.csrf}
	q.sessionValid = func() bool {
		_, current := a.current(r)
		return current == session
	}
	select {
	case a.adminSem <- struct{}{}:
		defer func() { <-a.adminSem }()
	default:
		return nil, E("Дождитесь окончания предыдущего запроса к API.", 429)
	}
	ctx, cancel := session.adminContext(r.Context())
	defer cancel()
	result, err := q.execute(ctx, a.state, r.Header.Get("Origin"), session.rev, adminClient)
	if !q.sessionValid() {
		return nil, E("Войдите в панель", 401)
	}
	return result, err
}

func (q adminLoginRequest) execute(ctx context.Context, state, origin, revision string,
	newClient func(context.Context, string, adminLookup) (*http.Client, error)) (any, error) {
	if (q.Token == "") == (q.SavedToken == "") || len(q.Token) > 4096 || revision == "" ||
		q.Remember && (q.Action != "list" || q.SavedToken != "") {
		return nil, E(errAdminRequest.Error())
	}
	// The panel session revision covers the username and salted password hash.
	// Use the authenticated snapshot even if a password change races the API.
	scope := jsonBytes([5]string{"admin-v1", origin, revision, q.Provider, q.Server})
	if q.Replaces != "" {
		if !q.Remember || q.Provider != "headscale" || q.ownerName == "" || len(q.Replaces) > 5600 {
			return nil, E(errAdminRequest.Error())
		}
		current, err := openAdminToken(state, scope, q.Replaces)
		if err != nil || current == q.Token {
			return nil, E("Укажите другой API-токен для текущего профиля Headscale.")
		}
	}
	if q.SavedToken != "" {
		var err error
		q.Token, err = openAdminToken(state, scope, q.SavedToken)
		if err != nil {
			return nil, E("Сохранённый токен недоступен. Введите API-токен заново.")
		}
	}
	if !validAdminToken(q.Token) || (q.Provider == "headscale" && strings.HasPrefix(q.Token, "tskey-")) ||
		(q.Provider == "tailscale" && strings.HasPrefix(q.Token, "hskey-")) ||
		strings.HasPrefix(q.Token, "tskey-auth-") || strings.HasPrefix(q.Token, "tskey-client-") ||
		strings.HasPrefix(q.Token, "hskey-auth-") || strings.HasPrefix(q.Token, "hskey-authreq-") {
		return nil, E(errAdminRequest.Error())
	}
	client, err := newClient(ctx, q.Server, net.DefaultResolver.LookupNetIP)
	if err != nil {
		return nil, E(errAdminDial.Error())
	}
	defer client.CloseIdleConnections()
	result, err := adminProvider(ctx, client, q.adminRequest)
	if err != nil {
		return nil, E(err.Error(), 400)
	}
	if overview, ok := result.(adminOverview); ok && q.Remember {
		if ctx.Err() != nil || (q.sessionValid != nil && !q.sessionValid()) {
			return nil, E("Войдите в панель", 401)
		}
		saved, err := sealAdminToken(state, scope, q.Token)
		return struct {
			adminOverview
			SavedToken string `json:"savedToken,omitempty"`
			SaveFailed bool   `json:"saveFailed,omitempty"`
		}{overview, saved, err != nil}, nil
	}
	return result, nil
}
