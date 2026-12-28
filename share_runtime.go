package main

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// All writes and profile transitions are serialized. Port trials use immutable
// snapshots because they already hold the main panel's port lock.
type shareRuntime struct {
	public   publicLinkRuntime
	mu       sync.Mutex
	stopped  bool
	slots    chan struct{}
	live     atomic.Pointer[map[int]*shareListener]
	reserved atomic.Pointer[shareConfig]
	staged   atomic.Pointer[shareConfig]
}
type shareListener struct {
	realm, ip, tun, grants string
	rule                   shareRule
	ctx                    context.Context
	cancel                 context.CancelFunc
	ln                     net.Listener
	server                 *http.Server
}

func (a *shareRuntime) reserves(port int) bool {
	if a.public.reserves(port) {
		return true
	}
	for _, cfg := range []*shareConfig{a.staged.Load(), a.reserved.Load()} {
		if cfg != nil && slices.ContainsFunc(cfg.Rules, func(r shareRule) bool { return r.Enabled && r.Port == port }) {
			return true
		}
	}
	return false
}
func (a *shareRuntime) current() map[int]*shareListener {
	if v := a.live.Load(); v != nil {
		return *v
	}
	return nil
}
func (a *shareRuntime) active(realm string, r shareRule) bool {
	l := a.current()[r.Port]
	return l != nil && l.realm == realm && l.ctx.Err() == nil && netEqual(l.rule, r)
}
func (l *shareListener) close() {
	l.cancel()
	_ = l.ln.Close()
	if l.server != nil {
		_ = l.server.Close()
	}
}
func (a *shareRuntime) clear() {
	for _, l := range a.current() {
		l.close()
	}
	a.live.Store(nil)
	a.reserved.Store(nil)
}
func (s *Service) pauseShares() func() {
	a := &s.shares
	a.mu.Lock()
	a.clear()
	a.public.closeAll()
	return func() { s.ts.invalidate(); a.mu.Unlock() }
}

func (l *shareListener) allowed(snap M, config shareConfig, id string, remote netip.AddrPort) bool {
	if !lanServiceReady(snap) || l.realm != lanPeerRealm(snap) || l.realm != config.Realm || !l.rule.Enabled ||
		listIP(gm(snap, "self")).String() != l.ip || !remote.IsValid() || remote.Port() == 0 || !slices.Contains(l.rule.Peers, id) || catalogPeer(snap, id) != remote.Addr() {
		return false
	}
	i := config.index(l.rule.ID)
	return i >= 0 && netEqual(l.rule, config.Rules[i])
}
func (s *Service) admitShare(l *shareListener, remote string) bool {
	return s.shareCaller(l, remote) != ""
}
func (s *Service) shareCaller(l *shareListener, remote string) string {
	addr, e := netip.ParseAddrPort(remote)
	if e != nil || !lanServiceTunnelIP(addr.Addr()) || l.ctx.Err() != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(l.ctx, 4*time.Second)
	defer cancel()
	id := listCaller(ctx, remote)
	if !slices.Contains(l.rule.Peers, id) {
		return ""
	}
	snap, e := s.ts.snapshot(false)
	if e != nil {
		return ""
	}
	cfg, e := s.shareRead(snap)
	if e == nil && l.allowed(snap, cfg, id, addr) && ctx.Err() == nil && !s.updateActive() {
		return id
	}
	return ""
}
func (s *Service) prepareShare(realm, ip string, r shareRule) (*shareListener, error) {
	address, e := netip.ParseAddr(ip)
	if e != nil || !lanServiceTunnelIP(address) || !netTun.MatchString(s.tun) || !r.Enabled || !r.valid() {
		return nil, E(lanServiceBlocked, 409)
	}
	lc := net.ListenConfig{Control: listSocket(s.tun)}
	ln, e := lc.Listen(context.Background(), "tcp4", net.JoinHostPort(ip, strconv.Itoa(r.Port)))
	if e != nil {
		return nil, E(lanServiceBusy, 409)
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &shareListener{ctx: ctx, cancel: cancel, rule: r, ln: ln, ip: ip, tun: s.tun, realm: realm}, nil
}
func (l *shareListener) start(s *Service, slots chan struct{}) {
	if l.rule.proxy() {
		go func() {
			defer l.cancel()
			defer l.ln.Close()
			for {
				c, e := l.ln.Accept()
				if e != nil {
					return
				}
				select {
				case slots <- struct{}{}:
					go func() {
						defer func() { <-slots }()
						defer c.Close()
						if s.admitShare(l, c.RemoteAddr().String()) {
							serveSharedProxy(l.ctx, c, l.rule.Kind)
						}
					}()
				default:
					_ = c.Close()
				}
			}
		}()
		return
	}
	host := net.JoinHostPort(l.ip, strconv.Itoa(l.rule.Port))
	l.server = &http.Server{ReadHeaderTimeout: 6 * time.Second, ReadTimeout: 12 * time.Second, IdleTimeout: 15 * time.Second, WriteTimeout: 20 * time.Minute, MaxHeaderBytes: 12 << 10,
		BaseContext: func(net.Listener) context.Context { return l.ctx },
		Handler: http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if req.Host != host {
				http.NotFound(w, req)
				return
			}
			id := s.shareCaller(l, req.RemoteAddr)
			if id == "" {
				http.NotFound(w, req)
				return
			}
			if l.rule.Kind == "webdav" {
				if !davSameOrigin(req) {
					http.NotFound(w, req)
					return
				}
				if req.Method == http.MethodPut {
					rc := http.NewResponseController(w)
					_ = rc.SetReadDeadline(time.Now().Add(dropTimeout))
					_ = rc.SetWriteDeadline(time.Now().Add(dropTimeout + time.Minute))
				}
				s.serveSharedDAV(l.rule, slices.Contains(l.rule.Writers, id), w, req, func() bool {
					return s.shares.active(l.realm, l.rule) && s.shareCaller(l, req.RemoteAddr) == id
				})
				return
			}
			s.serveUSBShare(l.rule, w, req)
		})}
	go func() {
		defer l.cancel()
		_ = l.server.Serve(&limitListener{Listener: l.ln, sem: slots})
	}()
}

// Changed grants always replace the listener and close old streams, including
// CONNECT tunnels. Re-authenticate if a device disappears or its address changes.
func shareGrants(peers map[string]string, r shareRule) string {
	grants := M{}
	for _, id := range r.Peers {
		if ip := peers[id]; ip != "" {
			grants[id] = ip
		}
	}
	if len(grants) == 0 {
		return ""
	}
	return policyRevision(grants)
}
func (s *Service) syncSharesLocked(snap M, c shareConfig, prepared *shareListener) {
	a := &s.shares
	a.reserved.Store(&c)
	pending := prepared
	defer func() {
		if pending != nil {
			pending.close()
		}
	}()
	if a.stopped || s.updateActive() || !lanServiceReady(snap) || !netTun.MatchString(s.tun) || lanPeerRealm(snap) != c.Realm || c.validate() != nil {
		a.clear()
		return
	}
	ip := listIP(gm(snap, "self")).String()
	peers := map[string]string{}
	rows, _ := lanServicePeerRows(snap)
	for _, p := range rows {
		id := gs(p, "id")
		peers[id] = gs(p, "ip") + "/offline"
		if gb(p, "online") && catalogPeer(snap, id).IsValid() {
			peers[id] = gs(p, "ip")
		}
	}
	desired := map[int]shareRule{}
	if slices.ContainsFunc(c.Rules, func(r shareRule) bool { return r.Enabled }) {
		st, e := s.serveState(snap)
		lan, err := s.lanServiceRead(snap)
		if e == nil && err == nil {
			panel := s.lanServicePort()
			for _, r := range c.Rules {
				if !r.Enabled || a.public.reserves(r.Port) || lanServiceReserved(r.Port, panel, st) || s.serviceDomainPortBusy(r.Port) || s.funnelTargetBusy(r.Port) ||
					slices.ContainsFunc(lan.Rules, func(o lanServiceRule) bool { return o.Enabled && o.Port == r.Port }) ||
					shareGrants(peers, r) == "" || !r.proxy() && s.validateUSBShare(r) != nil {
					continue
				}
				desired[r.Port] = r
			}
		}
	}
	if a.slots == nil {
		a.slots = make(chan struct{}, 24)
	}
	next := map[int]*shareListener{}
	for port, l := range a.current() {
		r, ok := desired[port]
		if ok && l.realm == c.Realm && l.ip == ip && l.tun == s.tun && l.ctx.Err() == nil && netEqual(l.rule, r) && shareGrants(peers, r) == l.grants {
			next[port] = l
			delete(desired, port)
		} else {
			l.close()
		}
	}
	if len(desired) > 0 {
		busy := localTCPListeners()
		for port, r := range desired {
			var l *shareListener
			if pending != nil && pending.rule.ID == r.ID && pending.ip == ip {
				l, pending = pending, nil
			} else if !busy[port] {
				l, _ = s.prepareShare(c.Realm, ip, r)
			}
			if l != nil {
				l.grants = shareGrants(peers, r)
				l.start(s, a.slots)
				next[port] = l
			}
		}
	}
	a.live.Store(&next)
}
func (s *Service) applyShare(record M) (any, error) {
	a := &s.shares
	a.mu.Lock()
	defer a.mu.Unlock()
	snap, e := s.ts.snapshot(true)
	if e != nil {
		return nil, e
	}
	if a.stopped || s.updateActive() || gs(record, "realm") != lanPeerRealm(snap) {
		return nil, E(lanServiceChanged, 409)
	}
	old, next, before, r, e := s.shareChange(gm(record, "params"), snap, gs(record, "share_id"))
	if e != nil {
		return nil, e
	}
	a.staged.Store(&next)
	defer a.staged.Store(nil)
	var prepared *shareListener
	if r.Enabled && (before.Port != r.Port || !a.active(next.Realm, before)) {
		prepared, e = s.prepareShare(next.Realm, listIP(gm(snap, "self")).String(), r)
		if e != nil {
			return nil, e
		}
	}
	save := func(c shareConfig) bool {
		if writeJSON(s.sharePath(c.Realm), c) != nil {
			return false
		}
		got, err := s.shareRead(snap)
		return err == nil && got.revision() == c.revision()
	}
	if !save(next) {
		if prepared != nil {
			prepared.close()
		}
		if !save(old) {
			a.clear()
		}
		return nil, E(shareError, 500)
	}
	s.syncSharesLocked(snap, next, prepared)
	if r.Enabled && !a.active(next.Realm, r) {
		if !save(old) {
			a.clear()
			return nil, E(shareError, 500)
		}
		s.syncSharesLocked(snap, old, nil)
		return nil, E(lanServiceBusy, 409)
	}
	return M{"ok": true}, nil
}
func (s *Service) watchShares(ctx context.Context) {
	a := &s.shares
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	defer func() {
		a.mu.Lock()
		a.stopped = true
		a.clear()
		a.public.closeAll()
		s.flushPublicLinks()
		a.mu.Unlock()
	}()
	for {
		a.mu.Lock()
		s.refreshPublicLinks()
		s.scheduleFolderSync(ctx)
		files, _ := filepath.Glob(filepath.Join(s.state, "share-rules-*.json"))
		if len(files) == 0 || s.updateActive() {
			a.clear()
		} else if snap, e := s.ts.snapshot(false); e != nil {
			a.clear()
		} else if cfg, e := s.shareRead(snap); e != nil {
			a.clear()
		} else {
			s.syncSharesLocked(snap, cfg, nil)
		}
		a.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
