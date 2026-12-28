package main

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// Keep Go's resolver (including /etc/hosts, server selection, retries and TCP
// fallback) responsible for the answer. Observe the TTL on its own UDP socket.
// An unobservable TTL is not evidence that an address is permanent.
type ttlSocket struct {
	*net.UDPConn
	id      uint16
	observe func([]byte)
}

func (c *ttlSocket) Write(p []byte) (int, error) {
	if len(p) >= 2 {
		c.id = binary.BigEndian.Uint16(p)
	}
	return c.UDPConn.Write(p)
}
func (c *ttlSocket) Read(p []byte) (int, error) {
	n, e := c.UDPConn.Read(p)
	if e == nil && n >= 12 && n <= 4096 && binary.BigEndian.Uint16(p[:2]) == c.id {
		c.observe(p[:n])
	}
	return n, e
}

func answerTTL(packet []byte, name string) (time.Duration, bool) {
	var m dnsmessage.Message
	if len(packet) > 4096 || m.Unpack(packet) != nil || !m.Response || m.Truncated || m.RCode != dnsmessage.RCodeSuccess || len(m.Questions) != 1 {
		return 0, false
	}
	q := m.Questions[0]
	if q.Class != dnsmessage.ClassINET || (q.Type != dnsmessage.TypeA && q.Type != dnsmessage.TypeAAAA) || !strings.EqualFold(q.Name.String(), name) {
		return 0, false
	}
	// Include alias TTLs. Ignore authority and additional sections.
	ttl := uint32(600)
	found := false
	for _, a := range m.Answers {
		h := a.Header
		if h.Class != dnsmessage.ClassINET || (h.Type != q.Type && h.Type != dnsmessage.TypeCNAME) {
			continue
		}
		found = found || h.Type == q.Type
		ttl = min(ttl, h.TTL)
	}
	return time.Duration(ttl) * time.Second, found
}

func lookupTTL(ctx context.Context, network, name string) ([]netip.Addr, time.Duration, error) {
	var lock sync.Mutex
	ttl := time.Minute
	r := net.Resolver{PreferGo: true, Dial: func(ctx context.Context, netw, server string) (net.Conn, error) {
		c, e := (&net.Dialer{}).DialContext(ctx, netw, server)
		if u, ok := c.(*net.UDPConn); ok && e == nil {
			return &ttlSocket{UDPConn: u, observe: func(p []byte) {
				if d, ok := answerTTL(p, name); ok {
					lock.Lock()
					ttl = d
					lock.Unlock()
				}
			}}, nil
		}
		return c, e
	}}
	ips, e := r.LookupNetIP(ctx, network, name)
	lock.Lock()
	defer lock.Unlock()
	return ips, ttl, e
}

type ttlEntry struct {
	ips   []netip.Addr
	until time.Time
}
type publicationLeases struct {
	mu      sync.Mutex
	scope   string
	entries map[string]ttlEntry
	count   int
}
type ttlQuery func(context.Context, string, string) ([]netip.Addr, time.Duration, error)

const maxLeaseNames = 8192

// Single refresh worker, up to eight parallel queries. Do not retain old
// answers on failure, reuse them across profiles or cache non-public IPs.
func (l *publicationLeases) bind(scope string, now func() time.Time, query ttlQuery) routeLookup {
	l.mu.Lock()
	if l.scope != scope || l.entries == nil {
		l.scope = scope
		l.entries = map[string]ttlEntry{}
		l.count = 0
	}
	stamp := now()
	for k, v := range l.entries {
		if !stamp.Before(v.until) {
			delete(l.entries, k)
			l.count -= len(v.ips)
		}
	}
	l.mu.Unlock()
	return func(ctx context.Context, network, name string) ([]netip.Addr, error) {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		l.mu.Lock()
		key := name
		if network == "ip6" {
			key = "ip6:" + name
		}
		v, ok := l.entries[key]
		hit := (network == "ip4" || network == "ip6") && l.scope == scope && ok && now().Before(v.until)
		l.mu.Unlock()
		if hit {
			return v.ips, nil
		}
		ips, ttl, e := query(ctx, network, name)
		if e != nil || network != "ip4" && network != "ip6" || len(ips) == 0 || len(ips) > 64 || ttl <= 0 {
			return ips, e
		}
		for _, ip := range ips {
			if network == "ip6" {
				if ip.Zone() != "" || !publicV6Prefix(netip.PrefixFrom(ip, 128)) {
					return ips, e
				}
				continue
			}
			if !ip.Unmap().Is4() || !publicPrefix(netip.PrefixFrom(ip.Unmap(), 32)) {
				return ips, e
			}
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.scope == scope && len(l.entries) < maxLeaseNames && l.count+len(ips) <= 32768 {
			l.count += len(ips) - len(l.entries[key].ips)
			l.entries[key] = ttlEntry{ips, now().Add(min(ttl, 10*time.Minute))}
		}
		return ips, e
	}
}

// Do not rotate a CDN answer between publication and the authorized
// consumer's DNS query. Shared lease data is immutable once inserted.
func (l *publicationLeases) live(scope, name string) []netip.Addr {
	l.mu.Lock()
	defer l.mu.Unlock()
	if v, ok := l.entries[name]; ok && l.scope == scope && time.Now().Before(v.until) {
		return v.ips
	}
	return nil
}

// Cache only a validated response obtained by the router itself. A reader
// cannot supply addresses. The first live answer wins for its observed TTL.
func (l *publicationLeases) observe(scope, name string, ips []netip.Addr, until time.Time) bool {
	now := time.Now()
	if scope == "" || !until.After(now) || len(ips) == 0 || len(ips) > 64 {
		return false
	}
	for _, ip := range ips {
		if !ip.Unmap().Is4() || !publicPrefix(netip.PrefixFrom(ip.Unmap(), 32)) {
			return false
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.entries == nil && l.scope == "" {
		l.entries = map[string]ttlEntry{}
		l.scope = scope
	}
	old, exists := l.entries[name]
	if scope != l.scope || exists && now.Before(old.until) || !exists && len(l.entries) >= maxLeaseNames || l.count+len(ips)-len(old.ips) > 32768 {
		return false
	}
	if until.Sub(now) > 10*time.Minute {
		until = now.Add(10 * time.Minute)
	}
	l.count += len(ips) - len(old.ips)
	l.entries[name] = ttlEntry{append([]netip.Addr(nil), ips...), until}
	return true
}

func (l *publicationLeases) next(now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	d := time.Minute
	for _, v := range l.entries {
		if v.until.After(now) {
			d = min(d, v.until.Sub(now))
		}
	}
	return max(15*time.Second, d)
}
