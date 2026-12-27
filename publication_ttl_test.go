package main

import (
	"context"
	"golang.org/x/net/dns/dnsmessage"
	"net/netip"
	"testing"
	"time"
)

func TestPublicationTTL(t *testing.T) {
	name := dnsmessage.MustNewName("video.example.org.")
	target := dnsmessage.MustNewName("edge.example.org.")
	m := dnsmessage.Message{Header: dnsmessage.Header{Response: true}, Questions: []dnsmessage.Question{{Name: name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}}, Answers: []dnsmessage.Resource{
		{Header: dnsmessage.ResourceHeader{Name: name, Class: dnsmessage.ClassINET, TTL: 21}, Body: &dnsmessage.CNAMEResource{CNAME: target}},
		{Header: dnsmessage.ResourceHeader{Name: target, Class: dnsmessage.ClassINET, TTL: 300}, Body: &dnsmessage.AResource{A: [4]byte{8, 8, 8, 8}}},
	}}
	p, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	if d, ok := answerTTL(p, "VIDEO.example.org."); !ok || d != 21*time.Second {
		t.Fatal(d, ok)
	}
	if _, ok := answerTTL(p, "evil.example.org."); ok {
		t.Fatal("wrong question")
	}
	for _, buf := range [][]byte{p[:len(p)-1], make([]byte, 4097)} {
		if _, ok := answerTTL(buf, name.String()); ok {
			t.Fatal("malformed")
		}
	}
	m.Truncated = true
	p, _ = m.Pack()
	if _, ok := answerTTL(p, name.String()); ok {
		t.Fatal("TC must defer to TCP")
	}
}

func TestPublicationTTLIsolation(t *testing.T) {
	var l publicationLeases
	now := time.Unix(1, 0)
	clock := func() time.Time { return now }
	calls := 0
	ip := netip.MustParseAddr("8.8.8.8")
	ttl := 25 * time.Second
	q := func(context.Context, string, string) ([]netip.Addr, time.Duration, error) {
		calls++
		return []netip.Addr{ip}, ttl, nil
	}
	lookup := l.bind("a", clock, q)
	check := func(want int) {
		t.Helper()
		_, err := lookup(t.Context(), "ip4", "example.org.")
		if err != nil || calls != want {
			t.Fatal(err, calls, want)
		}
	}
	check(1)
	check(1)
	if l.next(now) != ttl {
		t.Fatal("deadline lost")
	}
	now = now.Add(24 * time.Second)
	check(1)
	if l.next(now) != 15*time.Second {
		t.Fatal("tight loop")
	}
	now = now.Add(time.Second)
	check(2)
	lookup = l.bind("b", clock, q)
	check(3)
	canceled, stop := context.WithCancel(t.Context())
	stop()
	if _, err := lookup(canceled, "ip4", "example.org."); err == nil {
		t.Fatal("canceled cache hit")
	}
	ip = netip.MustParseAddr("192.168.10.1")
	lookup = l.bind("c", clock, q)
	check(4)
	check(5)
	ip = netip.MustParseAddr("1.1.1.1")
	ttl = 0
	check(6)
	check(7)
	ttl = time.Hour
	check(8)
	now = now.Add(10 * time.Minute)
	check(9)
}
