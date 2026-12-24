package main

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"testing"

	"tailscalekeen/internal/peerfeed"
)

func TestLANIndexOwnership(t *testing.T) {
	// Include nested announcements from the same owner, ambiguous primaries,
	// excluded local destinations and a host at the start of its parent.
	owners := map[netip.Prefix]string{}
	for i := range 256 {
		for j, width := range []int{16, 20, 24, 28, 32} {
			p := netip.MustParsePrefix(fmt.Sprintf("8.8.%d.%d/%d", i, i%17, width)).Masked()
			owners[p] = []string{"a", "b", "", "a", "a"}[(i+j)%5]
		}
	}
	excluded := []netip.Prefix{netip.MustParsePrefix("8.8.16.0/20"), netip.MustParsePrefix("8.8.170.0/32")}
	got := lanOwnedRoutes(owners, excluded)
	want := map[string][]lanOwnedPrefix{}
	for p, id := range owners {
		if id == "" || slices.ContainsFunc(excluded, p.Overlaps) {
			continue
		}
		var child, parent bool
		for q, other := range owners {
			if other != id && q.Overlaps(p) {
				if q.Bits() > p.Bits() {
					child = true
				} else {
					parent = true
				}
			}
		}
		if !child {
			want[id] = append(want[id], lanOwnedPrefix{p, parent})
		}
	}
	if len(got) != len(want) {
		t.Fatal("different owner count", len(got), len(want))
	}
	for id, expected := range want {
		slices.SortFunc(expected, func(a, b lanOwnedPrefix) int { return a.prefix.Compare(b.prefix) })
		if !slices.Equal(got[id], expected) {
			t.Fatalf("wrong primary ownership or order for %s", id)
		}
	}
}

func TestLANIndexLargeNamedLists(t *testing.T) {
	one, two := peerfeed.Key("one"), peerfeed.Key("two")
	c := M{"public_lists": M{testHostA: M{"peer": []string{one}}, testHostB: M{"peer": []string{two}}}}
	owners := map[netip.Prefix]string{netip.MustParsePrefix("8.8.0.0/16"): "peer"}
	var items []string
	for i := range 513 {
		items = append(items, fmt.Sprintf("8.8.%d.%d/32", i/256, i%256))
	}
	out := M{"@peer": []string{"1.1.1.1/32"}}
	manual := []string{"8.8.0.0/24", "8.8.1.4/32"}
	lanListRoutes(c, out, owners, nil, manual, func(context.Context, string) ([]peerfeed.List, error) {
		return []peerfeed.List{
			{Key: one, Routes: append(items, "9.9.9.9/32", "8.8.1.4/32")},
			{Key: two, Routes: []string{"8.8.4.4/32"}},
		}, nil
	})
	if got := strList(out[listRouteKey("peer", one)]); !slices.Equal(got, items[256:]) {
		t.Fatalf("lost or widened a named grant, got %d entries", len(got))
	}
	if !slices.Equal(strList(out[listRouteKey("peer", two)]), []string{"8.8.4.4/32"}) {
		t.Fatal("selection leaked between lists")
	}
}

func TestLANIndexNamedExpansionFailsAsOneSet(t *testing.T) {
	owners := map[netip.Prefix]string{}
	for i := range 1024 {
		owners[netip.MustParsePrefix(fmt.Sprintf("8.8.%d.%d/32", i/256, i%256))] = "peer"
	}
	var keys []string
	var lists []peerfeed.List
	for i := range 42 {
		key := peerfeed.Key(fmt.Sprint(i))
		keys = append(keys, key)
		lists = append(lists, peerfeed.List{Key: key, Routes: []string{"8.8.0.0/16"}})
	}
	c := M{"public_lists": M{testHostA: M{"peer": keys}}}
	out := M{"@peer": []string{"1.1.1.1/32"}}
	lanListRoutes(c, out, owners, nil, nil, func(context.Context, string) ([]peerfeed.List, error) {
		return lists, nil
	})
	if len(out) != 1 || !gb(out, "!overflow") {
		t.Fatal("partial selection after exceeding the peer budget", len(out))
	}
}

func TestLANIndexLargeSubscriptions(t *testing.T) {
	routes := make([]string, 20000)
	for i := range routes {
		routes[i] = fmt.Sprintf("10.55.%d.%d/32", i/256, i%256)
	}
	snap := peerLANSnapshot("phone", routes...)
	c := M{"peer_realm": lanPeerRealm(snap), "peer_grants": M{testHostA: []string{"phone"}}}
	got := lanResolvePeers(c, snap, nil)
	if !slices.Equal(strList(got["phone"]), routes) {
		t.Fatal("subscription did not retain all grants in prefix order")
	}
	c["device_modes"] = M{testHostB: "all"}
	if got = lanResolvePeers(c, snap, nil); len(got) != 1 || !gb(got, "!overflow") {
		t.Fatal("partial state after adding an oversized wildcard subscription")
	}
}

func TestLANIndexManualAndPeerBoundaries(t *testing.T) {
	var manual []string
	for i := range 192 {
		manual = append(manual, fmt.Sprintf("10.40.%d.0/24", i))
	}
	snap := peerLANSnapshot("source", "10.40.0.0/16", "10.40.191.1/32", "10.40.191.0/24", "10.40.192.0/24")
	c := M{"peer_realm": lanPeerRealm(snap), "peer_grants": M{testHostA: []string{"source"}}, "subnets": manual}
	got := lanResolvePeers(c, snap, nil)
	if !slices.Equal(strList(got["source"]), []string{"10.40.191.0/24", "10.40.192.0/24"}) {
		t.Fatal("manual overlap filtering changed", got)
	}
}
