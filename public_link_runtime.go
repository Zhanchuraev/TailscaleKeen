package main

import (
	"context"
	"encoding/json"
	"maps"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"sync/atomic"
	"time"
)

// All listener changes run under shares.mu, including profile changes.
// Readers get an immutable set of grants and never take this mutex.
type publicLinkRuntime struct {
	inbox        uploadReceiver
	transfers    linkTransfers
	journal      downloadJournal
	check        linkCheckState
	external     linkCheckState
	reserved     atomic.Pointer[linkConfig]
	servers      map[int]*linkServer
	counts       map[string]*atomic.Int64
	traffic      map[string]*atomic.Int64
	savedTraffic map[string]int64
	autoRunning  atomic.Bool
	slots        chan struct{}
	auth         chan struct{}
	connections  chan struct{}
}
type linkGrant struct {
	inbox       uploadGrant
	receiving   atomic.Bool
	resumes     linkResumes
	accountPace [extraRecipients + 1]linkPacer
	charged     [extraRecipients + 1]atomic.Int64
	pace        linkPacer
	upload      uploadThrottle
	link        publicLink
	count       *atomic.Int64
	traffic     *atomic.Int64
	probe       atomic.Pointer[linkProbeStatus]
	ctx         context.Context
	cancel      context.CancelFunc
}
type linkServer struct {
	origin linkOrigin
	server *http.Server
	ln     net.Listener
	grants atomic.Pointer[map[string]*linkGrant]
	dead   atomic.Bool
}

func (a *publicLinkRuntime) reserves(port int) bool {
	cfg := a.reserved.Load()
	return cfg != nil && slices.ContainsFunc(cfg.Links, func(l publicLink) bool { return l.Port == port })
}

// A domain is an address on the upstream proxy. Changing it does not
// change which socket or authenticated source can send us requests.
func (o linkOrigin) sameSocket(other linkOrigin) bool {
	o.Domain = other.Domain
	return o == other
}
func (a *publicLinkRuntime) active(l publicLink) bool {
	h := a.servers[l.Port]
	if h == nil || h.dead.Load() || !h.origin.sameSocket(l.linkOrigin) {
		return false
	}
	g := h.grant(l.Token)
	return g != nil && g.link.linkOrigin == l.linkOrigin
}
func (a *publicLinkRuntime) closeAll() {
	for k, h := range a.servers {
		h.close()
		delete(a.servers, k)
	}
}
func (h *linkServer) grant(token string) *linkGrant {
	if g := h.grants.Load(); g != nil {
		if len(token) != 43 && token != "" {
			for _, entry := range *g {
				if entry.link.Style.Alias == token && entry.link.Password != "" {
					return entry
				}
			}
		}
		return (*g)[token]
	}
	return nil
}
func (h *linkServer) close() {
	h.dead.Store(true)
	if g := h.grants.Swap(nil); g != nil {
		for _, l := range *g {
			l.cancel()
		}
	}
	_ = h.ln.Close()
	_ = h.server.Close()
}
func (a *publicLinkRuntime) merge(cfg *linkConfig) bool {
	dirty := false
	for i, l := range cfg.Links {
		if n := a.traffic[l.ID]; n != nil {
			if total := n.Load(); total > l.Bytes {
				cfg.Links[i].Bytes = total
			}
		}
		if n := a.counts[l.ID]; n != nil {
			if total := n.Load(); total > l.Downloads {
				cfg.Links[i].Downloads = total
				dirty = true
			}
		}
	}
	return dirty
}
func (s *Service) flushPublicLinks() {
	s.flushLinkTraffic()
	if len(s.shares.public.counts) == 0 {
		return
	}
	cfg, e := s.readLinks()
	if e == nil {
		s.syncLinkJournal(cfg, true)
	}
	if e == nil && s.shares.public.merge(&cfg) {
		_ = writeJSON(s.linkPath(), cfg)
	}
}

// Keep counters outside the grants so an ordinary download does not
// upgrade the configuration format on an existing 1.44 installation.
func (s *Service) flushLinkTraffic() {
	a := &s.shares.public
	if a.traffic == nil {
		return
	}
	next := make(map[string]int64, len(a.traffic))
	for id, n := range a.traffic {
		if total := n.Load(); total > 0 {
			next[id] = total
		}
	}
	if !maps.Equal(next, a.savedTraffic) && writeJSON(s.linkPath()+".traffic", next) == nil {
		a.savedTraffic = next
	}
}
func (s *Service) openOrigin(o linkOrigin, snap M) (*linkServer, error) {
	if !o.valid() || s.updateActive() || o.Port == s.lanServicePort() || localTCPListeners()[o.Port] || s.serviceDomainPortBusy(o.Port) || s.funnelTargetBusy(o.Port) {
		return nil, E("link_busy", 409)
	}
	if snap != nil {
		cfg, e := s.shareRead(snap)
		lan, le := s.lanServiceRead(snap)
		if e != nil || le != nil || slices.ContainsFunc(cfg.Rules, func(r shareRule) bool { return r.Enabled && r.Port == o.Port }) ||
			slices.ContainsFunc(lan.Rules, func(r lanServiceRule) bool { return r.Enabled && r.Port == o.Port }) {
			return nil, E("link_busy", 409)
		}
	}
	dev := "lo"
	if o.Mode == "vps" {
		if !netTun.MatchString(s.tun) {
			return nil, E("link_source", 409)
		}
		dev = s.tun
	}
	lc := net.ListenConfig{Control: listSocket(dev)}
	ln, e := lc.Listen(context.Background(), "tcp4", net.JoinHostPort(o.Bind, strconv.Itoa(o.Port)))
	if e != nil {
		return nil, E("link_busy", 409)
	}
	h := &linkServer{origin: o, ln: ln}
	h.server = &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.downloadLink(h, w, r) }),
		ReadHeaderTimeout: 6 * time.Second, ReadTimeout: 12 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 12 << 10}
	h.server.SetKeepAlivesEnabled(false)
	return h, nil
}

// Reserve the new listener before persistence. It cannot accept any request
// until the entire configuration has been atomically saved.
func (s *Service) installLinks(c linkConfig, selected *publicLink, snap M, lan []string) error {
	a := &s.shares.public
	var prepared *linkServer
	if selected != nil {
		h := a.servers[selected.Port]
		if h == nil || h.dead.Load() || !h.origin.sameSocket(selected.linkOrigin) {
			var e error
			prepared, e = s.openOrigin(selected.linkOrigin, snap)
			if e != nil {
				return e
			}
		}
	}
	if s.updateActive() || writeJSON(s.linkPath(), c) != nil {
		if prepared != nil {
			prepared.close()
		}
		return E("link_store", 500)
	}
	s.syncPublicLinks(c, snap, lan, prepared)
	s.syncLinkJournal(c, true)
	s.flushLinkTraffic()
	return nil
}
func (s *Service) refreshPublicLinks() {
	a := &s.shares.public
	if len(a.servers) == 0 && len(a.counts) == 0 {
		if _, e := os.Stat(s.linkPath()); os.IsNotExist(e) {
			return
		}
	}
	if s.updateActive() {
		a.closeAll()
		return
	}
	cfg, e := s.readLinks()
	if e != nil {
		a.closeAll()
		return
	}
	if len(cfg.Links) == 0 {
		a.closeAll()
		a.reserved.Store(nil)
		a.counts = nil
		a.traffic = nil
		return
	}
	// Coalesce writes to flash instead of writing on every GET.
	s.flushLinkTraffic()
	if a.merge(&cfg) {
		_ = writeJSON(s.linkPath(), cfg)
	}
	var snap M
	if s.ts != nil {
		snap, _ = s.ts.snapshot(false)
	}
	s.syncLinkJournal(cfg, false)
	s.syncPublicLinks(cfg, snap, linkLAN(), nil)
	s.scheduleLinkProbe(cfg)
}
func (s *Service) syncPublicLinks(c linkConfig, snap M, lan []string, prepared *linkServer) {
	a := &s.shares.public
	a.reserved.Store(&c)
	if a.servers == nil {
		if b, err := os.ReadFile(s.linkPath() + ".traffic"); err == nil && len(b) <= 8192 {
			var counters map[string]int64
			if json.Unmarshal(b, &counters) == nil {
				a.savedTraffic = counters
			}
		}
		a.servers = map[int]*linkServer{}
		a.slots = make(chan struct{}, 8)
		a.connections = make(chan struct{}, 16)
		a.auth = make(chan struct{}, 1)
	}
	wanted := map[int][]publicLink{}
	counts := map[string]*atomic.Int64{}
	traffic := map[string]*atomic.Int64{}
	for _, l := range c.Links {
		count := a.counts[l.ID]
		if count == nil {
			count = new(atomic.Int64)
			count.Store(l.Downloads)
		}
		counts[l.ID] = count
		n := a.traffic[l.ID]
		if n == nil {
			n = new(atomic.Int64)
			n.Store(max(l.Bytes, a.savedTraffic[l.ID]))
		}
		traffic[l.ID] = n
		if !l.Paused && !l.expired() && l.ready(snap, lan) {
			wanted[l.Port] = append(wanted[l.Port], l)
		}
	}
	a.counts = counts
	a.traffic = traffic
	for p, h := range a.servers {
		if set := wanted[p]; len(set) == 0 || !set[0].linkOrigin.sameSocket(h.origin) || h.dead.Load() {
			h.close()
			delete(a.servers, p)
		}
	}
	for port, set := range wanted {
		h := a.servers[port]
		start := h == nil
		if start {
			if prepared != nil && prepared.origin == set[0].linkOrigin {
				h, prepared = prepared, nil
			} else {
				var e error
				h, e = s.openOrigin(set[0].linkOrigin, snap)
				if e != nil {
					continue
				}
			}
			a.servers[port] = h
		}
		next := map[string]*linkGrant{}
		for _, l := range set {
			original := l
			l = l.withoutStats()
			prev := h.grant(l.Token)
			if prev != nil && prev.link == l {
				next[l.Token] = prev
				continue
			}
			ctx, cancel := context.WithCancel(context.Background())
			next[l.Token] = &linkGrant{link: l, count: counts[l.ID], traffic: traffic[l.ID], ctx: ctx, cancel: cancel}
			next[l.Token].charged[0].Store(original.Primary.Used)
			for i, u := range original.Guests {
				next[l.Token].charged[i+1].Store(u.Allowance.Used)
			}
		}
		if prior := h.grants.Swap(&next); prior != nil {
			for k, v := range *prior {
				if next[k] != v {
					v.cancel()
				}
			}
		}
		if start {
			go func() { _ = h.server.Serve(&limitListener{Listener: h.ln, sem: a.connections}); h.dead.Store(true) }()
		}
	}
	if prepared != nil {
		prepared.close()
	}
}
