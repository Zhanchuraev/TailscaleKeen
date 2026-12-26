package main

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

// A probe proves that the configured HTTPS path reaches this listener from
// the router. It cannot prove WAN reachability. Neither the file URL nor its
// password travels in the probe, including to a misconfigured reverse proxy.
type linkCheckState struct {
	mu      sync.Mutex
	next    time.Time
	pending *linkChallenge
}

type linkChallenge struct {
	server *linkServer
	ctx    context.Context
	path   string
	answer string
	used   bool
}

func (c *linkCheckState) start(ctx context.Context, h *linkServer) *linkChallenge {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending != nil || time.Now().Before(c.next) {
		return nil
	}
	c.next = time.Now().Add(5 * time.Second)
	c.pending = &linkChallenge{server: h, ctx: ctx, path: b64Token(), answer: b64Token()}
	return c.pending
}

func (c *linkCheckState) finish() {
	c.mu.Lock()
	c.pending = nil
	c.mu.Unlock()
}

func (c *linkCheckState) consume(h *linkServer, token string) *linkChallenge {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.pending
	if p == nil || p.server != h || p.path != token || p.used || p.ctx.Err() != nil {
		return nil
	}
	p.used = true
	return p
}

func (s *Service) replyLinkCheck(h *linkServer, w http.ResponseWriter, r *http.Request, token string) bool {
	if r.Method != http.MethodHead {
		return false
	}
	p := s.shares.public.check.consume(h, token)
	if p == nil {
		return false
	}
	if h.dead.Load() || !s.linkCaller(h.origin, r) || s.updateActive() || p.ctx.Err() != nil {
		http.NotFound(w, r)
		return true
	}
	w.Header().Set("X-TSK-Check", p.answer)
	w.WriteHeader(http.StatusNoContent)
	return true
}

// Use only A records, as the download service and both proxy paths use
// IPv4. adminClient pins the vetted addresses, verifies TLS for the DNS
// name, and disables proxies and redirects. A mixed A set fails closed.
func linkCheckClient(ctx context.Context, domain string, lookup adminLookup) (*http.Client, string) {
	result := "dns"
	client, err := adminClient(ctx, "https://"+domain, func(ctx context.Context, _, host string) ([]netip.Addr, error) {
		ips, err := lookup(ctx, "ip4", host+".")
		if err != nil {
			return nil, err
		}
		for _, raw := range ips {
			ip := raw.Unmap()
			if !ip.Is4() || !adminPublic(ip) || ip == netip.MustParseAddr("168.63.129.16") {
				result = "private"
				return nil, errAdminDial
			}
		}
		return ips, nil
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil, "timeout"
		}
		return nil, result
	}
	return client, ""
}

// A router may resolve its own domain to a synthetic address or lack NAT
// loopback. Never dial the non-public DNS answer. Verify only the local
// configurator's exact HTTPS listener with the original TLS name, using
// a fresh, single-use challenge. This is not a WAN reachability check.
func (n linkNative) localCheckClient(l publicLink) *http.Client {
	if n.status(l) != "configured" || !slices.Contains(strings.Split(n.config, "\n"), "ip http ssl enable") {
		return nil
	}
	host, port, explicit := strings.Cut(l.Domain, ":")
	if !explicit {
		port = "443"
	}
	if linkDomain(l.Domain) != l.Domain || host == "" {
		return nil
	}
	d := &net.Dialer{Timeout: 2 * time.Second}
	tr := &http.Transport{
		DisableCompression: true, MaxResponseHeaderBytes: 64 << 10,
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, ServerName: host},
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if network != "tcp" || addr != net.JoinHostPort(host, port) {
				return nil, errAdminDial
			}
			return d.DialContext(ctx, "tcp4", net.JoinHostPort("127.0.0.1", port))
		},
	}
	return &http.Client{Transport: tr, Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (p *linkChallenge) run(client *http.Client, domain string) string {
	defer client.CloseIdleConnections()
	url := "https://" + domain + "/d/" + p.path
	req, err := http.NewRequestWithContext(p.ctx, http.MethodHead, url, nil)
	if err != nil {
		return "connect"
	}
	resp, err := client.Do(req)
	if err != nil {
		var cert *tls.CertificateVerificationError
		var record tls.RecordHeaderError
		var ne net.Error
		switch {
		case p.ctx.Err() != nil || errors.As(err, &ne) && ne.Timeout():
			return "timeout"
		case errors.As(err, &cert), errors.As(err, &record):
			return "tls"
		}
		return "connect"
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || resp.Header.Get("X-TSK-Check") != p.answer {
		return "other"
	}
	return "ok"
}

func (s *Service) checkPublicLink(data M) (M, error) {
	external := gs(data, "action") == "external-check"
	if len(data) != 3 || (!external && gs(data, "action") != "check") || !linkIDPattern.MatchString(gs(data, "id")) {
		return nil, E("link_invalid")
	}
	h, g, err := s.publicLinkForCheck(data)
	if err != nil {
		return nil, err
	}
	if g == nil {
		return M{"result": "inactive"}, nil
	}
	state := &s.shares.public.check
	timeout := 9 * time.Second
	if external {
		state = &s.shares.public.external
		timeout = 13 * time.Second
	}
	ctx, cancel := context.WithTimeout(g.ctx, timeout)
	defer cancel()
	probe := state.start(ctx, h)
	if probe == nil {
		return M{"result": "busy"}, nil
	}
	defer state.finish()
	finish := func(code string) (M, error) {
		if external && code != "busy" {
			g.probe.Store(&linkProbeStatus{time.Now().Unix(), code})
		}
		return M{"result": code}, nil
	}
	disks, err := usbDisks()
	if err != nil {
		return finish("file")
	}
	f, err := g.link.open(disks)
	if err != nil {
		return finish("file")
	}
	f.Close()
	var result string
	if external {
		result = s.checkFromInternet(probe, g.link)
	} else {
		result = s.checkFromRouter(probe, g)
	}
	if g.ctx.Err() != nil || g.link.expired() || h.dead.Load() || h.grant(g.link.Token) != g || s.updateActive() {
		result = "inactive"
	}
	return finish(result)
}

func (s *Service) checkFromRouter(probe *linkChallenge, g *linkGrant) string {
	ctx := probe.ctx
	client, result := linkCheckClient(ctx, g.link.Domain, net.DefaultResolver.LookupNetIP)
	if client != nil {
		result = probe.run(client, g.link.Domain)
	}
	if (result == "private" || result == "dns" || result == "connect") && g.link.Mode == "keendns" && ctx.Err() == nil {
		n := routerAt(s, "/").linkNative()
		if local := n.localCheckClient(g.link); local != nil && probe.run(local, g.link.Domain) == "ok" {
			result = "local"
		}
	}
	return result
}

// Never hold shares.mu across DNS or HTTPS. Replacing or revoking the
// grant cancels g.ctx, stopping an in-flight check of the old publication.
func (s *Service) publicLinkForCheck(data M) (*linkServer, *linkGrant, error) {
	a := &s.shares
	a.mu.Lock()
	defer a.mu.Unlock()
	cfg, err := s.readLinks()
	if err != nil {
		return nil, nil, err
	}
	i := slices.IndexFunc(cfg.Links, func(l publicLink) bool { return l.ID == gs(data, "id") })
	if i < 0 || gs(data, "revision") != cfg.revision() || a.stopped || s.updateActive() {
		return nil, nil, E("link_changed", 409)
	}
	l := cfg.Links[i]
	if l.expired() || !a.public.active(l) {
		return nil, nil, nil
	}
	h := a.public.servers[l.Port]
	g := h.grant(l.Token)
	l = l.withoutStats()
	if g == nil || g.ctx.Err() != nil || g.link != l || l.spent(g.count.Load()) {
		return nil, nil, nil
	}
	return h, g, nil
}
