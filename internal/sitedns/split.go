// Package sitedns handles only questions in the selected public suffixes.
// Other requests, including MagicDNS and local names, keep their original path.
package sitedns

import (
	"context"
	"golang.org/x/net/dns/dnsmessage"
	"net/netip"
	"slices"
	"strings"
	"tailscalekeen/internal/peerfeed"
	"time"
)

type Binding struct {
	Peer    string
	IP      netip.Addr
	List    peerfeed.List
	Allowed []netip.Prefix
}
type Table struct {
	BySuffix map[string]*Binding
	Until    time.Time
	large    []*Binding
}

// Keep a bounded per-client fast path. For large selections search the
// catalog's sorted name slices instead of duplicating every name for up to
// 16 LAN clients. The wire limits apply to the catalogs, not to this index.
func (t *Table) Add(b Binding) {
	if len(b.List.Domains) == 0 {
		return
	}
	if len(b.List.Domains) > peerfeed.MaxDomains-len(t.BySuffix) {
		if !slices.IsSorted(b.List.Domains) {
			b.List.Domains = slices.Clone(b.List.Domains)
			slices.Sort(b.List.Domains)
		}
		t.large = append(t.large, &b)
		return
	}
	if t.BySuffix == nil {
		t.BySuffix = map[string]*Binding{}
	}
	for _, host := range b.List.Domains {
		if old, ok := t.BySuffix[host]; ok {
			if old == nil || old.Peer != b.Peer || old.List.Key != b.List.Key {
				t.BySuffix[host] = nil
			}
		} else {
			t.BySuffix[host] = &b
		}
	}
}

func (t *Table) Empty() bool {
	return t == nil || len(t.BySuffix) == 0 && len(t.large) == 0
}

// A conflict at an exact suffix blocks fallback to any less specific peer.
func (t *Table) exact(host string) (*Binding, bool) {
	b, found := t.BySuffix[host]
	if found && b == nil {
		return nil, true
	}
	for _, next := range t.large {
		if _, ok := slices.BinarySearch(next.List.Domains, host); !ok {
			continue
		}
		if found && (next.Peer != b.Peer || next.List.Key != b.List.Key) {
			return nil, true
		}
		b, found = next, true
	}
	return b, found
}

func (t *Table) Match(host string) *Binding {
	if t == nil || time.Now().After(t.Until) {
		return nil
	}
	for {
		if b, ok := t.exact(host); ok {
			return b
		}
		i := strings.IndexByte(host, '.')
		if i < 1 {
			return nil
		}
		host = host[i+1:]
	}
}
func (t *Table) Domains() []string {
	a := []string{}
	if t != nil {
		for k := range t.BySuffix {
			a = append(a, k)
		}
		for _, b := range t.large {
			a = append(a, b.List.Domains...)
		}
		slices.Sort(a)
		a = slices.DeleteFunc(slices.Compact(a), func(host string) bool {
			b, _ := t.exact(host)
			return b == nil
		})
	}
	return a
}

// Return no alternate transport hints for a selected IPv4-only site.
// Never invent or forward an address that lacks an allowed primary route.
func (t *Table) Answer(ctx context.Context, packet []byte, dial peerfeed.Dial, valid peerfeed.Valid, domain peerfeed.DomainCheck) ([]byte, bool) {
	if t == nil || len(packet) > 4096 || len(packet) < 12 || packet[4] != 0 || packet[5] != 1 {
		return nil, false
	}
	var parser dnsmessage.Parser
	h, e := parser.Start(packet)
	if e != nil || h.Response || h.OpCode != 0 || h.Truncated {
		return nil, false
	}
	q, e := parser.Question()
	if e != nil || q.Class != dnsmessage.ClassINET {
		return nil, false
	}
	host := strings.TrimSuffix(strings.ToLower(q.Name.String()), ".")
	b := t.Match(host)
	if b == nil || !domain(host) {
		return nil, false
	}
	msg := dnsmessage.Message{Header: dnsmessage.Header{ID: h.ID, Response: true, RecursionDesired: h.RecursionDesired, RecursionAvailable: true}, Questions: []dnsmessage.Question{q}}
	switch q.Type {
	case dnsmessage.TypeAAAA, 64, 65:
	case dnsmessage.TypeA:
		ctx, cancel := context.WithTimeout(ctx, 2400*time.Millisecond)
		defer cancel()
		reply, err := peerfeed.Exchange(ctx, dial, b.IP, peerfeed.Request{Version: 1, Target: b.Peer, Key: b.List.Key, Domain: host}, valid, domain)
		if err != nil || time.Now().After(t.Until) {
			return nil, false
		}
		for _, s := range reply.IPv4 {
			a, e := netip.ParseAddr(s)
			if e != nil || !a.Is4() || !slices.ContainsFunc(b.Allowed, func(p netip.Prefix) bool { return p.Contains(a) }) {
				continue
			}
			msg.Answers = append(msg.Answers, dnsmessage.Resource{Header: dnsmessage.ResourceHeader{Name: q.Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 20}, Body: &dnsmessage.AResource{A: a.As4()}})
			if len(msg.Answers) >= 12 {
				break
			}
		}
		if len(msg.Answers) == 0 {
			return nil, false
		}
	default:
		return nil, false
	}
	wire, e := msg.Pack()
	return wire, e == nil && len(wire) <= 512
}
