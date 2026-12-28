package main

import (
	"context"
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestNineLegacyProfileDoesNotGainTrafficOrGrants(t *testing.T) {
	const tools = `{"enabled":false,"journal":true,"rules":[],"clients":[],"checks":[{"key":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","host":"example.org","primary":"home","backup":"office","smart":true}]}`
	var cfg resolverSettings
	if err := json.Unmarshal([]byte(tools), &cfg); err != nil || !cfg.valid() || string(jsonBytes(cfg)) != tools || cfg.AllowSample {
		t.Fatal("old DNS settings changed", err, string(jsonBytes(cfg)))
	}
	r := cfg.Checks[0]
	f := func(ctx context.Context, id, host string) routeTiming {
		if host != "example.org" {
			t.Error("wrong host")
		}
		return routeTiming{State: "ok", MS: map[string]int64{"home": 1000, "office": 100}[id]}
	}
	old := r.measureGranted(t.Context(), []string{"office"}, f)
	times, details := r.measureAll(t.Context(), []string{"office"}, func(ctx context.Context, id, host string, speed bool) siteMeasure {
		if speed {
			t.Error("sample not authorized")
		}
		return siteMeasure{routeTiming: f(ctx, id, host)}
	})
	if details != nil || string(jsonBytes(old)) != string(jsonBytes(times)) || string(jsonBytes(r.step(sourceHealth{}, old, 1234))) != string(jsonBytes(r.choose(sourceHealth{}, times, details, 1234))) {
		t.Fatal("old ranking changed")
	}
	const grants = `{"id":"home","role":"admin","extras":{"probe":true,"files":true}}`
	var access fleetGrant
	if err := json.Unmarshal([]byte(grants), &access); err != nil || string(jsonBytes(access)) != grants || access.Extras.allows("packages", "admin") || !access.Extras.allows("probe", "admin") {
		t.Fatal("existing permissions changed", err)
	}
}

func TestNineIPv6ExplicitList(t *testing.T) {
	raw := "2001:4860:4805::/48"
	row := sampleList("Video", "system", raw, "8.8.8.8/32")
	rows := []any{row}
	v4, err := catalogProjection(rows)
	if err != nil || !slices.Equal(v4, []string{"8.8.8.8/32"}) {
		t.Fatal(v4, err)
	}
	row["ipv6"] = true
	values, err := catalogProjection(rows)
	if err != nil || !slices.Equal(values, []string{raw, "8.8.8.8/32"}) {
		t.Fatal(values, err)
	}
	r, e := resolveLists(t.Context(), rows, nil, false)
	if e != nil || len(r.byPolicy) != 0 || !slices.Contains(r.routes, netip.MustParsePrefix(raw)) {
		t.Fatal(r, e)
	}
	snap := M{"prefs": M{"AdvertiseRoutes": []string{"0.0.0.0/0", "::/0", "192.168.10.0/24"}}}
	desired, err := publicMerge(publicLive(snap), nil, r.routes)
	if err != nil || !slices.Contains(desired, raw) {
		t.Fatal(desired, err)
	}
	args, _, err := setArgs(M{"routes": publicList(desired)}, snap)
	if err != nil || len(args) != 1 || !strings.Contains(args[0], raw) || !strings.Contains(args[0], "0.0.0.0/0,::/0") {
		t.Fatal(args, err)
	}
	row["policy"] = "policy:Policy0"
	if _, err = catalogProjection(rows); err == nil {
		t.Fatal("IPv4 mark with v6 list")
	}
	row["policy"] = "system"
	for _, input := range []string{"2001::/32", "2002::/32", "3fff::/32", "2001:db8::/32", "fd00::/64", "2800::/24", "2001:4860::1/32", "::/0"} {
		row["entries"] = []string{input}
		if _, err = catalogProjection(rows); err == nil {
			t.Fatal(input)
		}
	}
}

func TestNineIPv6Guards(t *testing.T) {
	n := testNet(t)
	n.tun = "tailscale0"
	route := "default via fe80::1 dev eth0 metric 1\n"
	addr := "2: eth0 inet6 2606:4700:1::1/64 scope global"
	n.exec = func(args []string, _ time.Duration, _ bool, _ string) (*RunResult, error) {
		switch strings.Join(args, " ") {
		case "ip -6 -o addr show":
			return &RunResult{Stdout: addr}, nil
		case "ip -6 route show table all":
			return &RunResult{Stdout: route}, nil
		default:
			t.Fatal("unexpected operation", args)
		}
		return nil, nil
	}
	snap := M{"peers": []M{}}
	check := func(want string) {
		t.Helper()
		err := n.checkPublicDestinations(snap, []netip.Prefix{netip.MustParsePrefix("2001:4860:4805::/48")})
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != want {
			t.Fatalf("got %s, expected %s", got, want)
		}
	}
	check(publicRouteUnknown) // The panel requires a Keenetic OpkgTun interface.
	n.tun = "opkgtun0"
	check("")
	route += "2001:4860:4805::/64 dev eth0\n"
	check(publicRouteConflict)
	route = "default dev tailscale0 table 52\n"
	check(ipv6Unavailable)
	route = "default dev opkgtun0\n"
	addr = "2: opkgtun0 inet6 2606:4700:1::1/64 scope global"
	check(ipv6Unavailable)
	route = "default dev eth0\n"
	addr = "2: eth0 inet6 2001:4860:4805::1/64 scope global"
	check(publicRouteConflict)
	addr = "2: eth0 inet6 fe80::1/64 scope link"
	check(ipv6Unavailable)
	snap["peers"] = []M{{"HostName": "Router", "Online": true, "PrimaryRoutes": []string{"2001:4860::/32", "fd00::/8", "::/0"}}}
	check(publicRouteConflict)
	if rows := primaryIPv6(snap); len(rows) != 1 || rows[0]["name"] != "Router" {
		t.Fatal(rows)
	}
}

func TestNineAllListConflicts(t *testing.T) {
	rows := []any{sampleList("Default", "system", "8.8.0.0/16", "example.org"), sampleList("Second", "policy:Policy0", "8.8.8.0/24", "1.1.1.1/32"), sampleList("Third", "policy:Policy1", "example.org"), sampleList("Off", "", "4.3.2.1/32")}
	lookup := func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("9.9.9.9")}, nil
	}
	_, e := resolveLists(t.Context(), rows, lookup, false)
	conflict, ok := e.(*listConflictError)
	if !ok || len(conflict.groups) != 3 || len(conflict.rows) != 2 {
		t.Fatal("conflicts", e)
	}
	for i, want := range []conflictGroup{{"1.1.1.1", []int{1, 3}}, {"8.8.8.0/24", []int{0, 2}}, {"9.9.9.9", []int{1}}} {
		got := conflict.groups[i]
		if got.Address != want.Address || !slices.Equal(got.Values, want.Values) {
			t.Fatal(i, got, want)
		}
	}
}

func TestNineRouteProbe(t *testing.T) {
	r := probeRule{Key: "video", Primary: "home", Backup: "office", Host: "example.org", Sites: []string{"video.example.org", "image.example.org"}, Speed: true}
	if !r.validSites() {
		t.Fatal("valid rule rejected")
	}
	for _, extra := range [][]string{{r.Host}, {"192.168.1.1"}, {"foo.com", "foo.com"}, {"https://example.org"}, {"a.org", "b.org", "c.org"}} {
		other := r
		other.Sites = extra
		if other.validSites() {
			t.Fatal(extra)
		}
	}
	probe := func(ctx context.Context, id, host string, speed bool) siteMeasure {
		m := siteMeasure{routeTiming: routeTiming{State: "ok", MS: 30}}
		if speed {
			m.BPS = 100000
			if id == "office" {
				m.BPS = 121000
			}
		}
		if speed != (host == r.Host) {
			t.Error("wrong sample site")
		}
		return m
	}
	times, details := r.measureAll(t.Context(), []string{"office"}, probe)
	if len(details["home"]) != 3 || times["office"].State != "ok" {
		t.Fatal(times, details)
	}
	h := r.choose(sourceHealth{}, times, details, 1000)
	if h.Switched || h.Lead != 1 {
		t.Fatal(h)
	}
	if !r.choose(h, times, details, 1100).Switched {
		t.Fatal("faster source ignored")
	}
	details["home"][0].BPS = 0
	if r.choose(h, times, details, 1100).Switched {
		t.Fatal("insufficient sample")
	}
	bad, _ := r.measureAll(t.Context(), []string{"office"}, func(c context.Context, id, host string, speed bool) siteMeasure {
		m := probe(c, id, host, speed)
		if host == "image.example.org" {
			m.State = "failed"
		}
		if id == "office" && host == "video.example.org" {
			m.State = "unknown"
		}
		return m
	})
	if bad["home"].State != "failed" || bad["office"].State != "unknown" {
		t.Fatal(bad)
	}
}
func TestNineSiteSampleBounds(t *testing.T) {
	var gate routeSampleGate
	now := time.Now()
	for range 8 {
		if !gate.take(now) {
			t.Fatal("early throttle")
		}
	}
	if gate.take(now) || !gate.take(now.Add(time.Minute)) {
		t.Fatal("rate gate")
	}
	r := strings.NewReader(strings.Repeat("x", routeSampleBytes+5))
	if bps := bodySample(r, now); bps <= 0 || r.Len() != 5 {
		t.Fatal(bps, r.Len())
	}
	if bps := bodySample(r, time.Now()); bps != 0 {
		t.Fatal("insufficient sample", bps)
	}
	sample := fleetExtraCommand{"probe", M{"action": "sample", "host": "www.example.org"}}
	if !sample.valid() {
		t.Fatal("sample refused")
	}
	if res := NewService(t.TempDir()).runFleetExtra(t.Context(), M{}, "node9", sample, fleetExtras{Probe: true}); res.Error != "denied" {
		t.Fatal("sample access enabled without consent")
	}
}
