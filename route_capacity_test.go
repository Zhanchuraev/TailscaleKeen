package main

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func TestRouteCapacityRoundTrip(t *testing.T) {
	s, snap, _ := publicFixture(t)
	ips := make([]string, 6000)
	for i := range ips {
		ips[i] = fmt.Sprintf("8.9.%d.%d/32", i/256, i%256)
	}
	rows := []any{sampleList("Large", "system", ips...)}
	res, err := resolveLists(t.Context(), rows, nil, false)
	if err != nil || len(res.routes) != len(ips) {
		t.Fatal(len(res.routes), err)
	}
	record := M{}
	if err = s.publicChange(snap, ips, res.routes, true, false, record, M{}); err != nil {
		t.Fatal(err)
	}
	wanted := strList(record["route_desired"])
	args, _, err := setArgs(M{"routes": publicList(wanted)}, snap)
	if err != nil || len(args) != 1 || !strings.HasPrefix(args[0], routeFlag) {
		t.Fatal(len(args), err)
	}
	actual := strings.Split(strings.TrimPrefix(args[0], routeFlag), ",")
	expected := append(slices.Clone(ips), "192.168.10.0/24", "0.0.0.0/0", "::/0")
	slices.Sort(actual)
	slices.Sort(expected)
	if !slices.Equal(actual, expected) {
		t.Fatal("missing or unexpected prefix")
	}
	after := gm(record, "route_after")
	after["catalog"] = rows
	writeTestJSON(t, s.publicPath(snap), after)
	gm(snap, "prefs")["AdvertiseRoutes"] = actual
	view, err := s.publicView(snap)
	if err != nil || gb(view, "drift") || len(strList(view["owned"])) != len(ips) {
		t.Fatal("readback", err)
	}
	if err = s.protectPublic(M{"routes": publicList(wanted[:len(wanted)-1])}, snap); err == nil {
		t.Fatal("allowed lost public prefix")
	}
	off := M{}
	if err = s.publicChange(snap, nil, nil, false, false, off, nil); err != nil || !slices.Equal(strList(off["route_desired"]), []string{"192.168.10.0/24"}) {
		t.Fatal("disable", err)
	}
	admin := adminRoutes{Advertised: ips}
	if err = admin.check(adminRequest{Approved: ips, Previous: []string{}}); err != nil {
		t.Fatal("approval rejected", err)
	}
	t.Logf("%d mixed routes in one %d-byte argument", len(actual), len(args[0]))
}

func TestRouteCapacityAtomicOverflow(t *testing.T) {
	s, snap, cfg := publicFixture(t)
	arg := strings.Repeat("x", routeArgBytes-len(routeFlag)-1)
	if !routeArgFits([]string{arg}) || routeArgFits([]string{arg + "x"}) || routeArgFits([]string{arg, ""}) {
		t.Fatal("flag, comma or NUL miscounted")
	}
	entries := []string{}
	var prefixes []netip.Prefix
	total := len(routeFlag) + 1 + len("192.168.10.0/24")
	for i := 0; ; i++ {
		v := fmt.Sprintf("8.9.%d.%d/32", i/256, i%256)
		if total+1+len(v) > routeArgBytes {
			break
		}
		total += len(v) + 1
		entries = append(entries, v)
		prefixes = append(prefixes, netip.MustParsePrefix(v))
	}
	tooLarge := append(slices.Clone(entries), "9.200.200.200/32", "9.201.201.201/32")
	resolved, err := resolveLists(t.Context(), []any{sampleList("Too big", "system", tooLarge...)}, nil, false)
	if err == nil || err.Error() != listRoutes || len(resolved.routes) != 0 {
		t.Fatal("partial oversized resolution", len(resolved.routes), err)
	}
	// Fits by itself, but not with both default routes preserved.
	desired, e := publicMerge(publicLive(snap), strList(cfg["owned"]), prefixes)
	if e != nil || len(desired) != len(entries)+1 {
		t.Fatal("wrong size check", e)
	}
	for _, raw := range [][]netip.Prefix{prefixes, append(prefixes, netip.MustParsePrefix("9.200.200.200/32"))} {
		record, preview := M{}, M{}
		err := s.publicChange(snap, entries, raw, true, false, record, preview)
		if err == nil || err.Error() != listRoutes || len(record) != 0 || len(preview) != 0 || !netEqual(readJSON(s.publicPath(snap)), cfg) {
			t.Fatal("partial or ambiguous update", err)
		}
	}
}

func TestRouteCapacityOverlap(t *testing.T) {
	raw := []string{"8.0.8.4/32", "8.0.8.0/24", "8.0.10.1/32", "8.0.8.0/28", "1.1.1.1/32"}
	var src []netip.Prefix
	for _, s := range raw {
		src = append(src, netip.MustParsePrefix(s))
	}
	original := slices.Clone(src)
	overlaps := routeOverlapCheck(src)
	for _, s := range append(raw, "8.0.8.255/32", "8.0.9.0/24", "8.0.10.0/24", "8.0.0.0/16", "0.0.0.0/0", "fd00::/8", "9.9.9.9/32") {
		p := netip.MustParsePrefix(s)
		if overlaps(p) != slices.ContainsFunc(original, p.Overlaps) {
			t.Fatal("conflict", s)
		}
	}
	if !slices.Equal(original, src) {
		t.Fatal("changed input")
	}
}
