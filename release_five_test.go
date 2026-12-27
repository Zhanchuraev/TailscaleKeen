package main

import (
	"context"
	"net/netip"
	"slices"
	"tailscalekeen/internal/peerfeed"
	"testing"
	"time"
)

func TestReleaseFiveRetry(t *testing.T) {
	for _, msg := range []string{fleetBusy, fleetDenied, fleetStale} {
		calls := 0
		_, err := retryFleetView(t.Context(), func() (M, error) {
			calls++
			if calls == 1 {
				return nil, E(msg, 409)
			}
			return M{}, nil
		})
		if msg == fleetBusy && (err != nil || calls != 2) || msg != fleetBusy && (err == nil || calls != 1) {
			t.Fatal(calls, msg, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := retryFleetView(ctx, func() (M, error) { t.Fatal("cancelled"); return nil, nil }); err == nil {
		t.Fatal("ignored cancel")
	}
}

func TestReleaseFiveSiteRetries(t *testing.T) {
	a, b := netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("8.8.8.8")
	lookup := func(context.Context, string, string) ([]netip.Addr, error) { return []netip.Addr{a, b}, nil }
	var tries []netip.Addr
	got := siteAttempts(t.Context(), "example.org", lookup, func(ctx context.Context, h string, ip netip.Addr, v M) {
		tries = append(tries, ip)
		v["ip"] = ip.String()
		if ip == a {
			v["stage"] = "tls"
			v["retry"] = true
			return
		}
		v["stage"] = "done"
	})
	if !slices.Equal(tries, []netip.Addr{a, b}) || got["first_stage"] != "tls" || got["retry"] != nil {
		t.Fatal(got, tries)
	}
	snap := peerLANSnapshot("s1", "8.8.0.0/16", "8.8.8.0/24")
	describePrimary(got, snap)
	if got["primary"] != "phone" || got["prefix"] != "8.8.8.0/24" {
		t.Fatal(got)
	}
	got = siteAttempts(t.Context(), "example.org", lookup, func(ctx context.Context, h string, ip netip.Addr, v M) { v["stage"] = "http" })
	if got["attempts"] != 1 {
		t.Fatal(got)
	}
}

func TestReleaseFiveAggregation(t *testing.T) {
	// Enumerate all subsets of eight adjacent IPs; compare every bit including both edges.
	for n := 0; n < 256; n++ {
		set := map[netip.Prefix]bool{}
		addr := func(i int) netip.Addr { return netip.AddrFrom4([4]byte{8, 8, 8, byte(i)}) }
		for i := 0; i < 8; i++ {
			if n&(1<<i) != 0 {
				set[netip.PrefixFrom(addr(i), 32)] = true
			}
		}
		compactIPv4(set)
		for i := 0; i < 9; i++ {
			covered := false
			for p := range set {
				if p.Bits() < 29 || !listPrefix(p) {
					t.Fatal(n, p)
				}
				covered = covered || p.Contains(addr(i))
			}
			if covered != (n&(1<<i) != 0) {
				t.Fatal(n, set)
			}
		}
		if n == 255 && len(set) != 1 {
			t.Fatal(set)
		}
	}
	if v := compactListRoutes([]string{"1.1.1.2/32", "1.1.1.3/32", "1.1.1.5/32"}); !slices.Equal(v, []string{"1.1.1.2/31", "1.1.1.5/32"}) {
		t.Fatal(v)
	}
	row := M{"kind": "list", "name": "A", "policy": "system", "enabled": true, "entries": []string{"1.1.1.2/32", "one.example.org"}}
	lookup := func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("1.1.1.3")}, nil
	}
	r, e := resolveLists(t.Context(), []any{row}, lookup, false)
	if e != nil || len(r.routes) != 2 {
		t.Fatal(r, e)
	}
	row["compact"] = true
	r, e = resolveLists(t.Context(), []any{row}, lookup, false)
	if e != nil || len(r.routes) != 1 || r.routes[0].String() != "1.1.1.2/31" {
		t.Fatal(r, e)
	}
	conflict := M{"kind": "list", "name": "B", "policy": "policy:abc", "enabled": true, "entries": []string{"1.1.1.3/32"}}
	if _, e = resolveLists(t.Context(), []any{row, conflict}, lookup, false); e == nil {
		t.Fatal("conflict")
	}
}

func TestReleaseFivePreference(t *testing.T) {
	k := peerfeed.Key("Video")
	c := externalLANParams("manual", "home")
	c["public_sources"] = M{testHostA: []string{"home", "office"}}
	c["public_lists"] = M{testHostA: M{"home": []string{k}, "office": []string{k}}}
	c["public_primary"] = M{k: "home"}
	p, err := lanNormalize(c)
	if err != nil {
		t.Fatal(err)
	}
	routes := M{listRouteKey("home", k): []string{"1.1.1.1/32"}, listRouteKey("office", k): []string{"8.8.8.8/32"}}
	p["peer_routes"] = routes
	if v := lanPeerDestinations(p, testHostA); !slices.Equal(v, []string{"1.1.1.1/32"}) {
		t.Fatal(v, p)
	}
	delete(routes, listRouteKey("home", k))
	if v := lanPeerDestinations(p, testHostA); !slices.Equal(v, []string{"8.8.8.8/32"}) {
		t.Fatal(v)
	}
	delete(routes, listRouteKey("office", k))
	if v := lanPeerDestinations(p, testHostA); len(v) > 0 {
		t.Fatal(v)
	}
	snap := peerLANSnapshot("home")
	other := peersOf(peerLANSnapshot("office"))[0]
	other["TailscaleIPs"] = []string{"100.64.0.10"}
	snap["peers"] = append(peersOf(snap), other)
	list := peerfeed.List{Name: "Video", Key: k, Domains: []string{"video.example.org"}}
	catalogs := map[string][]peerfeed.List{"home": {list}, "office": {list}}
	for _, want := range []string{"home", "office"} {
		table := clientTable(p, snap, testHostA, catalogs)
		if table == nil {
			t.Fatal("missing table", want)
		}
		b := table.Match("sub.video.example.org")
		if b == nil || b.Peer != want || len(b.Allowed) > 0 {
			t.Fatal(want, b)
		}
		delete(catalogs, "home")
		peersOf(snap)[0]["Online"] = false
	}
	c["public_primary"] = M{k: "guest"}
	if _, err := lanNormalize(c); err == nil {
		t.Fatal("foreign peer accepted")
	}
}

func TestReleaseFiveObservation(t *testing.T) {
	snap := peerLANSnapshot("s")
	key := leaseScope("a", nil, snap)
	gm(snap, "prefs")["AdvertiseRoutes"] = []string{"8.8.8.8/32"}
	if leaseScope("a", nil, snap) != key {
		t.Fatal("own route update invalidated lease")
	}
	gm(snap, "prefs")["ControlURL"] = "https://other.invalid"
	if leaseScope("a", nil, snap) == key {
		t.Fatal("lease survived controller change")
	}
	l := publicationLeases{}
	until := time.Now().Add(time.Minute)
	ip := []netip.Addr{netip.MustParseAddr("1.1.1.1")}
	if l.observe("a", "host.", []netip.Addr{netip.MustParseAddr("192.168.1.2")}, until) || !l.observe("a", "host.", ip, until) || l.observe("b", "host.", ip, until) {
		t.Fatal("bad scope")
	}
	if !slices.Equal(l.live("a", "host."), ip) || l.live("b", "host.") != nil {
		t.Fatal("rotated lease")
	}
	calls := 0
	lookup := func(context.Context, string, string) ([]netip.Addr, time.Duration, error) {
		calls++
		return nil, 0, nil
	}
	got, e := l.bind("a", time.Now, lookup)(t.Context(), "ip4", "host.")
	if e != nil || !slices.Equal(got, ip) || calls != 0 {
		t.Fatal("miss")
	}
	_, _ = l.bind("b", time.Now, lookup)(t.Context(), "ip4", "host.")
	if calls != 1 {
		t.Fatal("profile leak")
	}
}

func TestReleaseFiveContinuity(t *testing.T) {
	j := linkJournal{}
	wan := M{"global": true, "description": "WAN", "connected": "yes"}
	snap := peerLANSnapshot("peer")
	p := peersOf(snap)[0]
	p["Active"] = true
	p["CurAddr"] = "endpoint"
	j.record(1000, snap, M{"ISP": wan})
	wan["connected"] = "no"
	delete(p, "CurAddr")
	p["Relay"] = "region"
	j.record(1060, snap, M{"ISP": wan})
	p["PeerRelay"] = "node"
	j.record(1120, snap, nil)
	delete(p, "PeerRelay")
	j.record(1300, snap, M{"ISP": wan})
	r := j.view(800, 1310)
	links := nativeMaps(r["providers"])
	if len(links) != 1 || links[0]["drops"] != 1 || links[0]["samples"] != 3 || len(nativeMaps(r["changes"])) != 2 {
		t.Fatal(r)
	}
	h := monitorHistory{}
	for _, p := range []monitorPoint{{at: 1000, up: true}, {at: 1060}, {at: 1120, up: true}, {at: 1300}, {at: 1360, invalid: true}} {
		h.appendPoint(p)
	}
	v := h.insightGaps(900, 1400)
	if v["drops"] != 1 || v["invalid"] != 1 || v["gaps"] != 1 || v["offline"] != 2 {
		t.Fatal(v)
	}
}
