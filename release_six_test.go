package main

import (
	"bytes"
	"context"
	"errors"
	"golang.org/x/net/dns/dnsmessage"
	"slices"
	"testing"
	"testing/synctest"
)

func TestSixParallelRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var g fleetReadGroup
		count := 0
		gate := make(chan struct{})
		fn := func() (M, error) { count++; <-gate; return M{"ok": true}, nil }
		check := func() {
			v, e := g.read(t.Context(), "a", fn)
			if e != nil || !gb(v, "ok") {
				t.Error(e)
			}
		}
		go check()
		synctest.Wait()
		ctx, cancel := context.WithCancel(t.Context())
		go func() {
			_, e := g.read(ctx, "a", fn)
			if !errors.Is(e, context.Canceled) {
				t.Error("cancellation", e)
			}
		}()
		synctest.Wait()
		cancel()
		synctest.Wait()
		if _, e := g.read(t.Context(), "b", fn); e == nil {
			t.Error("mixed realm")
		}
		for range 16 {
			go check()
		}
		synctest.Wait()
		if _, e := g.read(t.Context(), "a", fn); e == nil {
			t.Error("unbounded waiters")
		}
		close(gate)
		synctest.Wait()
		check()
		if count != 2 {
			t.Error("should share only in flight", count)
		}
	})
}

func TestSixFeedGuard(t *testing.T) {
	old := routeCopy{"Video", []string{"example.org"}}
	row := M{"kind": "list", "enabled": true, "policy": "system", "name": old.Name, "entries": old.Entries}
	pub := M{"catalog": []any{row}, "revision": "r"}
	d := routeDraft{Bound: feedBinding(pub, old), Spec: routeFeed{Kind: "url", URL: "https://example.org/a", Hours: 1, Names: []string{old.Name}}, Lists: []routeCopy{{old.Name, []string{"one.example.org"}}}}
	if d.Bound == "" {
		t.Fatal("no binding")
	}
	p, key, err := feedUpdate(pub, d)
	if err != nil || key == d.Bound || key == "" || gs(p, "revision") != "r" || !slices.Equal(strList(p["entries"]), d.Lists[0].Entries) || feedBinding(pub, old) != d.Bound {
		t.Fatal("update", err)
	}
	reject := func() {
		t.Helper()
		if _, _, err := feedUpdate(pub, d); err == nil {
			t.Error("stale authorization")
		}
	}
	d.Failed = true
	reject()
	d.Failed = false
	d.Paused = true
	reject()
	d.Paused = false
	d.Spec.Format = "geosite"
	reject()
	d.Spec.Format = ""
	pub["degraded"] = true
	reject()
	delete(pub, "degraded")
	row["policy"] = "policy:Policy0"
	reject()
	row["policy"] = "system"
	row["entries"] = []string{"other.example.org"}
	reject()
}

func TestSixGeo(t *testing.T) {
	msg := func(item, flags []byte) []byte {
		group := append([]byte{10, 2, 'D', 'E', 18, byte(len(item))}, item...)
		group = append(group, flags...)
		return append([]byte{10, byte(len(group))}, group...)
	}
	domain := append([]byte{8, 2, 18, 11}, []byte("example.org")...)
	ip := []byte{10, 4, 8, 8, 8, 0, 16, 24}
	for _, tc := range []struct {
		f    string
		src  []byte
		want string
	}{
		{"geosite", append(msg(domain, nil), msg(domain, nil)...), "example.org"},
		{"geoip", msg(ip, nil), "8.8.8.0/24"},
		{"geoip", msg(ip, []byte{24, 1}), ""},
		{"geoip", msg([]byte{10, 4, 192, 168, 0, 0, 16, 24}, nil), ""},
		{"geosite", msg(domain, nil)[:8], ""},
		{"geosite", msg(append([]byte{8, 1}, domain[2:]...), nil), ""},
	} {
		out, e := parseGeo(bytes.NewReader(tc.src), tc.f, "DE")
		if tc.want == "" {
			if e == nil {
				t.Errorf("accepted %x", tc.src)
			}
		} else if e != nil || len(out) != 1 || out[0] != tc.want {
			t.Error(tc.f, out, e)
		}
	}
}
func TestSixDNS(t *testing.T) {
	a := dnsRule{".", "tls://dns.google", "8.8.8.8"}
	b := dnsRule{"example.org", "https://dns.google/dns-query", "8.8.4.4"}
	cfg := resolverSettings{Enabled: true, Rules: []dnsRule{b, a}, Clients: []string{}, Checks: []probeRule{}}
	if !cfg.valid() || chooseDNS(cfg.Rules, "a.example.org") != &cfg.Rules[0] || chooseDNS(cfg.Rules, "notexample.org") != &cfg.Rules[1] {
		t.Fatal("upstream selection")
	}
	for _, bad := range []dnsRule{{".", a.Server, "192.168.1.1"}, {".", "https://me@dns.google/a", a.IP}, {".", "tls://dns.google/", a.IP}, {".", "http://dns.google/dns-query", b.IP}} {
		if bad.valid() {
			t.Error("accepted upstream", bad)
		}
	}
	var stats toolRuntime
	stats.observe("realm", "host", "example.org", "dns", "example", true)
	stats.observe("other", "host", "example.org", "dns", "example", true)
	if stats.totals["example"] != 1 || len(stats.journal) > 0 {
		t.Error("privacy")
	}
	cfg.Journal = true
	stats.set("realm", cfg)
	for range 145 {
		stats.observe("realm", "host", "example.org", "dns", "example", true)
	}
	if len(stats.journal) != 128 || stats.totals["example"] != 145 {
		t.Error("limits")
	}
	stats.set("other", cfg)
	if len(stats.journal)+len(stats.totals) != 0 {
		t.Error("realm")
	}
}
func TestSixWire(t *testing.T) {
	q := dnsmessage.Question{Name: dnsmessage.MustNewName("example.org."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}
	m := dnsmessage.Message{Header: dnsmessage.Header{ID: 99}, Questions: []dnsmessage.Question{q}}
	orig, _ := m.Pack()
	if _, name, ok := resolverQuestion(orig); !ok || name != "example.org" {
		t.Fatal("question")
	}
	m.Response = true
	m.ID = 20
	answer, _ := m.Pack()
	other := q
	other.Type = dnsmessage.TypeAAAA
	if wireReply(answer, 20, other, orig) != nil || wireReply(answer, 19, q, orig) != nil {
		t.Fatal("unrelated response")
	}
	if !bytes.HasPrefix(wireReply(answer, 20, q, orig), orig[:2]) {
		t.Fatal("request ID")
	}
}
func TestSixHysteresis(t *testing.T) {
	h := healthStep(sourceHealth{}, "failed", "ok", 1000)
	if h.Switched {
		t.Fatal("single failure")
	}
	h = healthStep(h, "failed", "ok", 1090)
	if !h.Switched || healthStep(h, "unknown", "ok", 1180).Switched || healthStep(h, "failed", "ok", 1590).Switched || healthStep(h, "failed", "failed", 1180).Switched {
		t.Fatal("unconfirmed backup")
	}
	h = healthStep(h, "ok", "ok", 1180)
	if !h.Switched || healthStep(h, "ok", "ok", 1270).Switched {
		t.Fatal("recovery")
	}
}
