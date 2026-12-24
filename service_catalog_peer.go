package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// One request per Tailscale TCP connection, delimited by a half-close. Never
// accept addresses, URLs, proxy targets or paths over the wire.
type catalogRequest struct {
	Version int    `json:"version"`
	Target  string `json:"target"`
}
type catalogReply struct {
	Version  int            `json:"version"`
	Source   string         `json:"source"`
	Services []catalogEntry `json:"services"`
}
type catalogEntry struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	Port     int    `json:"port"`
}

const catalogMaxReply = 64 << 10
const catalogMaxEntries = 256

func catalogDecode(r io.Reader, max int, dst any) bool {
	b, e := io.ReadAll(io.LimitReader(r, int64(max)+1))
	if e != nil || len(b) > max || !utf8.Valid(b) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	return d.Decode(dst) == nil && d.Decode(new(any)) == io.EOF
}

var catalogNameRE = regexp.MustCompile(`^[\pL\pN _().+-]{1,64}$`)
var catalogPrivateRE = regexp.MustCompile(`(?i)([0-9]{1,3}\.){3}[0-9]{1,3}|([0-9a-f]{2}[-.]){5}[0-9a-f]{2}|[0-9a-f]{12}|tskey-|hskey-`)

func catalogLabel(s string) bool {
	return strings.TrimSpace(s) == s && catalogNameRE.MatchString(s) && !catalogPrivateRE.MatchString(s)
}

func (r catalogEntry) valid() bool {
	if r.Port < 1 || r.Port > 65535 || lanServiceManagementPort(r.Port, 0) {
		return false
	}
	if r.Protocol != "tcp" && r.Protocol != "http" && r.Protocol != "https" && r.Protocol != "tls-terminated-tcp" {
		return false
	}
	switch r.Kind {
	case "lan":
		return r.Protocol != "tls-terminated-tcp" && catalogLabel(r.Name)
	case "router":
		return r.Name == ""
	case "service":
		return serveServiceRE.MatchString(r.Name) && !catalogPrivateRE.MatchString(r.Name)
	}
	return false
}

// The relay must still be listening on this profile and the current address,
// and both its live grant and the saved rule must include this caller.
func (s *Service) catalogEntries(snap M, caller string, st *serveState, cfg lanServiceConfig) []catalogEntry {
	out := []catalogEntry{}
	if !lanServiceReady(snap) || !catalogPeer(snap, caller).IsValid() || cfg.Realm != lanPeerRealm(snap) || st == nil || !st.enabled {
		return out
	}
	panel := s.lanServicePort()
	for _, r := range st.rules {
		if r.Public || !r.Editable || r.Target == "" || r.Address == "" || (r.web() && r.Path != "/") ||
			(r.tls() && !st.tls) || st.locked[servePortID{r.Service, r.Port}] != "" || r.Port == panel {
			continue
		}
		kind := "router"
		if r.Service != "" {
			vip := st.vips[r.Service]
			if !st.tagged || !st.services || !gb(vip, "approved") || !gb(vip, "advertised") || !gb(vip, "editable") {
				continue
			}
			kind = "service"
		}
		item := catalogEntry{kind, r.Service, r.Protocol, r.Port}
		if item.valid() {
			out = append(out, item)
		}
	}
	ip := listIP(gm(snap, "self")).String()
	s.lanRelay.mu.RLock()
	defer s.lanRelay.mu.RUnlock()
	for _, r := range cfg.Rules {
		l := s.lanRelay.ports[r.Port]
		if !r.Enabled || !slices.Contains(r.Peers, caller) || lanServiceReserved(r.Port, panel, st) ||
			l == nil || l.ctx.Err() != nil || l.realm != cfg.Realm || l.ip != ip || l.tun != s.tun ||
			l.rule.ID != r.ID || l.rule.IP != r.IP || l.rule.MAC != r.MAC || l.rule.TargetPort != r.TargetPort ||
			!l.rule.Enabled || !slices.Contains(l.rule.Peers, caller) {
			continue
		}
		name := r.Name
		if !catalogLabel(name) {
			name = "LAN"
		}
		item := catalogEntry{"lan", name, r.Protocol, r.Port}
		if item.valid() {
			out = append(out, item)
		}
	}
	return out
}

func catalogPeer(snap M, id string) netip.Addr {
	ip := listPeer(snap, id)
	if !ip.IsValid() || ip == listIP(gm(snap, "self")) {
		return netip.Addr{}
	}
	matches := 0
	for _, p := range nativeMaps(snap["peers"]) {
		if idOf(p) == id {
			matches++
		} else if listIP(p) == ip {
			return netip.Addr{}
		}
	}
	if matches != 1 {
		return netip.Addr{}
	}
	return ip
}

func (s *Service) catalogAllowed(l *catalogListener, snap M, caller string, ip netip.Addr) bool {
	if !l.matches(snap) || !s.catalogOnline(snap) || !lanServiceReady(snap) || !lanServiceTunnelIP(ip) || catalogPeer(snap, caller) != ip {
		return false
	}
	ids, e := s.catalogReaders(snap)
	return e == nil && slices.Contains(ids, caller)
}

func (s *Service) serveCatalog(l *catalogListener) {
	defer l.cancel()
	defer l.Close()
	slots := make(chan struct{}, 4)
	for l.ctx.Err() == nil {
		c, e := l.Accept()
		if e != nil {
			return
		}
		select {
		case slots <- struct{}{}:
			go func() {
				defer func() { <-slots }()
				s.answerCatalog(l, c, listCaller)
			}()
		default:
			c.Close()
		}
	}
}

func (s *Service) answerCatalog(l *catalogListener, c net.Conn, whoIs func(context.Context, string) string) {
	defer c.Close()
	ctx, cancel := context.WithTimeout(l.ctx, 10*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	remote := c.RemoteAddr().String()
	a, e := netip.ParseAddrPort(remote)
	if e != nil || !lanServiceTunnelIP(a.Addr()) || a.Addr() == l.ip || c.SetReadDeadline(time.Now().Add(3*time.Second)) != nil {
		return
	}
	var q catalogRequest
	if !catalogDecode(c, 512, &q) || q.Version != 1 || q.Target != l.id || ctx.Err() != nil {
		return
	}
	caller := whoIs(ctx, remote)
	// Check the local grant before triggering any CLI queries.
	ids, e := s.catalogReadersFor(l.realm, l.id)
	if e != nil || caller == "" || !slices.Contains(ids, caller) || ctx.Err() != nil || !s.catalog.busy.CompareAndSwap(false, true) {
		return
	}
	defer s.catalog.busy.Store(false)
	snap, e := s.ts.snapshot(true)
	if e != nil || !s.catalogAllowed(l, snap, caller, a.Addr()) || ctx.Err() != nil {
		return
	}
	st, cfg, e := s.catalogSources(snap)
	if e != nil || ctx.Err() != nil {
		return
	}
	after, e := s.ts.snapshot(true)
	if e != nil || !s.catalogAllowed(l, after, caller, a.Addr()) || ctx.Err() != nil || whoIs(ctx, remote) != caller {
		return
	}
	// Another panel job or a CLI session can remove a rule or enable Funnel
	// while the request is in progress. Never send a previous projection.
	latest, current, e := s.catalogSources(after)
	if e != nil || ctx.Err() != nil || latest.revision != st.revision || current.revision() != cfg.revision() || !netEqual(snap["service_hosts"], after["service_hosts"]) ||
		!netEqual(snap["prefs"], after["prefs"]) || !netEqual(snap["tailnet"], after["tailnet"]) {
		return
	}
	rows := s.catalogEntries(after, caller, latest, current)
	if len(rows) > catalogMaxEntries {
		return
	}
	b := jsonBytes(catalogReply{1, l.id, rows})
	if len(b) > catalogMaxReply || !s.catalog.mu.TryLock() {
		return
	}
	defer s.catalog.mu.Unlock()
	if ctx.Err() == nil && s.catalog.listener == l && s.catalogAllowed(l, after, caller, a.Addr()) && c.SetWriteDeadline(time.Now().Add(time.Second)) == nil {
		_, _ = c.Write(b)
	}
}

func (reply catalogReply) view(snap M, id string) (M, error) {
	ip := catalogPeer(snap, id)
	if reply.Version != 1 || reply.Source != id || !ip.IsValid() || reply.Services == nil || len(reply.Services) > catalogMaxEntries {
		return nil, E(catalogRefused, 409)
	}
	host := ip.String()
	suffix := serveName(gs(gm(snap, "tailnet"), "MagicDNSSuffix"))
	for _, p := range nativeMaps(snap["peers"]) {
		if idOf(p) == id {
			dns := serveName(gs(p, "DNSName"))
			if suffix != "" && strings.HasSuffix(dns, "."+suffix) {
				host = dns
			}
		}
	}
	rows := []M{}
	seen := map[servePortID]bool{}
	for _, r := range reply.Services {
		if !r.valid() {
			return nil, E(catalogRefused, 409)
		}
		name, dns, svc := r.Name, host, ""
		if r.Kind == "service" {
			if suffix == "" {
				return nil, E(catalogRefused, 409)
			}
			svc = r.Name
			dns = strings.TrimPrefix(svc, "svc:") + "." + suffix
		} else if r.Kind == "router" {
			name = host
		}
		key := servePortID{svc, r.Port}
		if seen[key] {
			return nil, E(catalogRefused, 409)
		}
		seen[key] = true
		address := serveRule{Protocol: r.Protocol, Port: r.Port}.endpoint(dns)
		rows = append(rows, M{"kind": r.Kind, "name": name, "protocol": r.Protocol, "port": r.Port, "address": address})
	}
	return M{"services": rows}, nil
}

func (s *Service) readServiceCatalog(parent context.Context, p M) (M, error) {
	if len(p) != 2 || !lanPeerID.MatchString(gs(p, "source")) || gs(p, "realm") == "" {
		return nil, E(catalogStale, 409)
	}
	c := &s.catalog
	if !c.mu.TryLock() {
		return nil, E(catalogRefused, 409)
	}
	if c.readCancel != nil || c.stopped {
		c.mu.Unlock()
		return nil, E(catalogRefused, 409)
	}
	ctx, cancel := context.WithTimeout(parent, 14*time.Second)
	c.readCancel = cancel
	c.mu.Unlock()
	defer func() { cancel(); c.mu.Lock(); c.readCancel = nil; c.mu.Unlock() }()
	id := gs(p, "source")
	snap, e := s.ts.snapshot(true)
	ip := catalogPeer(snap, id)
	if e != nil || !s.catalogOnline(snap) || lanPeerRealm(snap) != gs(p, "realm") || !ip.IsValid() || ctx.Err() != nil {
		return nil, E(catalogStale, 409)
	}
	remote := netip.AddrPortFrom(ip, catalogPort).String()
	if listCaller(ctx, remote) != id {
		return nil, E(catalogRefused, 409)
	}
	conn, e := listDialer(s.tun, snap)(ctx, "tcp4", remote)
	if e != nil {
		return nil, E(catalogRefused, 409)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	tcp, ok := conn.(*net.TCPConn)
	if !ok || tcp.RemoteAddr().String() != remote {
		return nil, E(catalogRefused, 409)
	}
	var reply catalogReply
	if _, e = tcp.Write(jsonBytes(catalogRequest{1, id})); e != nil || tcp.CloseWrite() != nil ||
		!catalogDecode(tcp, catalogMaxReply, &reply) || ctx.Err() != nil {
		return nil, E(catalogRefused, 409)
	}
	after, e := s.ts.snapshot(true)
	if e != nil || !s.catalogOnline(after) || lanPeerRealm(after) != gs(p, "realm") || listIP(gm(after, "self")) != listIP(gm(snap, "self")) ||
		catalogPeer(after, id) != ip || listCaller(ctx, remote) != id || ctx.Err() != nil {
		return nil, E(catalogStale, 409)
	}
	return reply.view(after, id)
}
