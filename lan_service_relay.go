package main

import (
	"context"
	"io"
	"net"
	"net/netip"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"time"
)

// Each listener owns one immutable grant. Replacing it revokes even
// established connections. Admission and LAN discovery never hold mu.
type lanServiceRelay struct {
	syncMu  sync.Mutex
	mu      sync.RWMutex
	stopped bool
	ports   map[int]*lanServiceListener
	slots   chan struct{}
}

type lanServiceIO struct {
	listen  func(context.Context, string, string) (net.Listener, error)
	caller  func(context.Context, string) string
	allowed func(string, lanServiceRule, string, string) bool
	dial    func(context.Context, string, string, int) (net.Conn, error)
}

type lanServiceListener struct {
	tun, realm, ip string
	rule           lanServiceRule
	ln             net.Listener
	ctx            context.Context
	cancel         context.CancelFunc
	mu             sync.Mutex
	streams        map[net.Conn]struct{}
}

func (s *Service) watchLANServices(ctx context.Context) {
	r := &s.lanRelay
	stop := context.AfterFunc(ctx, r.shutdown)
	defer stop()
	defer r.shutdown()
	tick := time.NewTicker(12 * time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		_ = s.syncLANServices()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (r *lanServiceRelay) shutdown() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopped = true
	r.clear()
}

func (r *lanServiceRelay) clear() {
	for port, l := range r.ports {
		l.stop()
		delete(r.ports, port)
	}
}

func (s *Service) lanServiceActive(realm string, rule lanServiceRule) bool {
	r := &s.lanRelay
	r.mu.RLock()
	defer r.mu.RUnlock()
	l := r.ports[rule.Port]
	return rule.Enabled && l != nil && l.ctx.Err() == nil && l.realm == realm &&
		l.rule.ID == rule.ID && l.rule.IP == rule.IP && l.rule.MAC == rule.MAC && l.rule.TargetPort == rule.TargetPort
}

func (s *Service) syncLANServices() error {
	r := &s.lanRelay
	// Serialize the read too, so a slow previous poll cannot undo a save.
	r.syncMu.Lock()
	defer r.syncMu.Unlock()
	realm, ip, rules, err := s.lanServiceTargets()
	if err != nil {
		r.mu.Lock()
		r.clear()
		r.mu.Unlock()
		return err
	}
	lc := net.ListenConfig{Control: listSocket(s.tun)}
	return r.apply(s.tun, realm, ip, rules, lanServiceIO{
		listen: lc.Listen, caller: listCaller, allowed: s.lanServiceAllowed, dial: s.lanServiceDial,
	})
}

func lanServiceTunnelIP(ip netip.Addr) bool {
	return adminTailnetIPv4.Contains(ip) && ip.String() != "100.100.100.100"
}

func (r *lanServiceRelay) apply(tun, realm, ip string, rules []lanServiceRule, transport lanServiceIO) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return context.Canceled
	}
	if len(rules) == 0 {
		r.clear()
		return nil
	}
	self, _ := netip.ParseAddr(ip)
	if !netTun.MatchString(tun) || realm == "" || !lanServiceTunnelIP(self) {
		r.clear()
		return E(lanServiceBlocked, 409)
	}
	want := make(map[int]lanServiceRule, len(rules))
	for _, rule := range rules {
		_, dup := want[rule.Port]
		if dup || !rule.Enabled || !rule.valid() {
			r.clear()
			return E(lanServiceBad, 409)
		}
		want[rule.Port] = rule
	}
	for port, l := range r.ports {
		if l.ctx.Err() != nil || l.tun != tun || l.realm != realm || l.ip != ip || !reflect.DeepEqual(l.rule, want[port]) {
			l.stop()
			delete(r.ports, port)
		}
	}
	if r.ports == nil {
		r.ports = make(map[int]*lanServiceListener)
		r.slots = make(chan struct{}, 32)
	}
	// Each port is independent. A collision on restart must not strand
	// unrelated services. The save path checks its specific grant for rollback.
	var bindErr error
	for _, rule := range rules {
		if r.ports[rule.Port] != nil {
			continue
		}
		address := net.JoinHostPort(ip, strconv.Itoa(rule.Port))
		ln, err := transport.listen(context.Background(), "tcp4", address)
		if err != nil || ln == nil || ln.Addr().String() != address {
			if ln != nil {
				ln.Close()
			}
			bindErr = E(lanServiceBusy, 409)
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		rule.Peers = slices.Clone(rule.Peers)
		l := &lanServiceListener{tun: tun, realm: realm, ip: ip, rule: rule, ln: ln,
			ctx: ctx, cancel: cancel, streams: make(map[net.Conn]struct{})}
		r.ports[l.rule.Port] = l
		go l.accept(r.slots, transport)
	}
	return bindErr
}

func (l *lanServiceListener) stop() {
	l.cancel()
	l.ln.Close()
	l.mu.Lock()
	defer l.mu.Unlock()
	for c := range l.streams {
		c.Close()
	}
}

func (l *lanServiceListener) track(c net.Conn) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ctx.Err() != nil {
		c.Close()
		return false
	}
	l.streams[c] = struct{}{}
	return true
}

func (l *lanServiceListener) release(c net.Conn) {
	c.Close()
	l.mu.Lock()
	delete(l.streams, c)
	l.mu.Unlock()
}

func (l *lanServiceListener) accept(slots chan struct{}, transport lanServiceIO) {
	defer l.stop()
	for {
		c, err := l.ln.Accept()
		if err != nil {
			return
		}
		select {
		case slots <- struct{}{}:
			if !l.track(c) {
				<-slots
				return
			}
			go func() {
				defer func() { <-slots }()
				defer l.release(c)
				l.forward(c, transport)
			}()
		default:
			c.Close()
		}
	}
}

func (l *lanServiceListener) forward(c net.Conn, transport lanServiceIO) {
	remote := c.RemoteAddr().String()
	a, err := netip.ParseAddrPort(remote)
	if err != nil || !lanServiceTunnelIP(a.Addr()) || a.Addr().String() == l.ip {
		return
	}
	ctx, cancel := context.WithTimeout(l.ctx, 8*time.Second)
	defer cancel()
	id := transport.caller(ctx, remote)
	if ctx.Err() != nil || !lanPeerID.MatchString(id) || !slices.Contains(l.rule.Peers, id) ||
		!transport.allowed(l.realm, l.rule, id, a.Addr().String()) || ctx.Err() != nil {
		return
	}
	up, err := transport.dial(ctx, l.rule.IP, l.rule.MAC, l.rule.TargetPort)
	if err != nil || !l.track(up) {
		return
	}
	defer l.release(up)
	if ctx.Err() != nil {
		return
	}
	cancel()
	lanServicePipe(c, up, 5*time.Minute)
}

// Any traffic extends the shared idle timeout, including one-way streams.
type lanServiceWriter struct {
	dst   net.Conn
	timer *time.Timer
	idle  time.Duration
}

func (w lanServiceWriter) Write(b []byte) (int, error) {
	n, err := w.dst.Write(b)
	if n > 0 {
		w.timer.Reset(w.idle)
	}
	return n, err
}

func lanServicePipe(a, b net.Conn, idle time.Duration) {
	closeBoth := func() { a.Close(); b.Close() }
	timer := time.AfterFunc(idle, closeBoth)
	defer timer.Stop()
	pump := func(dst, src net.Conn) {
		_, err := io.Copy(lanServiceWriter{dst, timer, idle}, src)
		// A TCP FIN can be the end of a request. Preserve the reply path.
		if half, ok := dst.(interface{ CloseWrite() error }); err == nil && ok && half.CloseWrite() == nil {
			return
		}
		closeBoth()
	}
	done := make(chan struct{})
	go func() { defer close(done); pump(a, b) }()
	pump(b, a)
	<-done
}
