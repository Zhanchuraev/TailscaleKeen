package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
)

func TestFleetThermalCompatibility(t *testing.T) {
	temp := int64(73490)
	v := fleetSummary(M{})
	v.Thermal = &thermalSample{Sensor: "SoC", MilliC: &temp}
	v.Alerts = 2
	old := context.WithValue(t.Context(), fleetFeaturesKey{}, true)
	current := context.WithValue(old, fleetThermalKey{}, true)
	for _, test := range []struct {
		ctx     context.Context
		thermal bool
		alerts  bool
	}{
		{t.Context(), false, false},
		{old, false, true},
		{current, true, true},
	} {
		out := v
		out.limitFeatures(test.ctx)
		data := string(jsonBytes(out))
		if !out.valid(false) || strings.Contains(data, `"thermal":`) != test.thermal || strings.Contains(data, `"alerts":`) != test.alerts {
			t.Fatal("incompatible projected report")
		}
		var decoded fleetReport
		if !catalogDecode(strings.NewReader(data), fleetMaxReply, &decoded) || !decoded.valid(false) || (decoded.Thermal != nil) != test.thermal {
			t.Fatal("invalid reply")
		}
		if test.thermal && (decoded.Thermal.Sensor != "SoC" || *decoded.Thermal.MilliC != temp) {
			t.Fatal("changed reading")
		}
	}
}

func TestFleetThermalValidation(t *testing.T) {
	v := fleetSummary(M{})
	for _, sample := range []string{
		`{}`, `{"sensor":"CPU"}`, `{"milli_c":23}`, `{"sensor":"CPU","milli_c":null}`,
		`{"sensor":"Wi-Fi","milli_c":42000}`, `{"sensor":"SoC","milli_c":2147483647}`,
		`{"sensor":"CPU","milli_c":-273151}`, `{"sensor":"CPU","milli_c":4,"path":"private"}`,
	} {
		var r thermalSample
		v.Thermal = &r
		if catalogDecode(strings.NewReader(sample), 1024, &r) && v.valid(false) {
			t.Fatalf("invalid sensor accepted: %s", sample)
		}
	}
	for _, n := range []int64{0, -3000, 70100} {
		v.Thermal = &thermalSample{Sensor: "CPU", MilliC: &n}
		if !v.valid(false) || !v.valid(true) {
			t.Fatalf("rejected %d", n)
		}
	}
}

func TestFleetDataOnlyOwnRoutes(t *testing.T) {
	s := &Service{state: t.TempDir()}
	snap := M{
		"self":    M{"ID": "self", "AllowedIPs": []string{"10.2.0.0/16"}, "HostName": "private-router"},
		"peers":   []M{{"AllowedIPs": []string{"10.3.0.0/16"}}},
		"version": "1.106.6-tcustom",
		"prefs": M{
			"ControlURL": "https://private.example", "CorpDNS": true, "RouteAll": true, "NoSNAT": true, "ShieldsUp": true,
			"AdvertiseRoutes": []any{"0.0.0.0/0", "::/0", "192.168.3.9/24", "192.168.3.0/24", "1.1.1.1/32", "2001:db8::8/64"},
			"ExitNodeIP":      "invalid IP", "ExitNodeAllowLANAccess": true, "AdvertiseTags": []string{"tag:test"},
		},
		"auth_url": "https://private.example/login", "health": []string{"sensitive"},
	}
	v, e := s.fleetReport(snap, false)
	if e != nil || !v.valid(false) || v.ClientVersion != "1.106.6" || v.RouteCount != 3 || !v.ExitAdvertised || v.ExitSelected || !v.AllowLAN || !v.AcceptDNS || !v.AcceptRoutes || !v.ShieldsUp || !v.NoSNAT {
		t.Fatalf("invalid projection: %#v %v", v, e)
	}
	if !slices.Equal(v.Routes, []string{"192.168.3.0/24", "1.1.1.1/32", "2001:db8::/64"}) {
		t.Fatal(v.Routes)
	}
	data := jsonBytes(v)
	for _, forbidden := range []string{"private", "sensitive", "10.2.", "10.3.", "ControlURL", "tag:test", "/0", "\"clients\":"} {
		if strings.Contains(string(data), forbidden) {
			t.Fatalf("summary contains %s", forbidden)
		}
	}
	p := gm(snap, "prefs")
	p["ExitNodeIP"] = "100.64.0.2"
	p["AdvertiseRoutes"] = []string{"0.0.0.0/0"}
	if test := fleetSummary(snap); test.ExitAdvertised || !test.ExitSelected || test.RouteCount != 0 {
		t.Fatal(test)
	}
	if _, e = s.fleetReport(M{}, false); e == nil {
		t.Fatal("missing snapshot accepted")
	}
}

func TestFleetDataLoadAndMemory(t *testing.T) {
	v := fleetSummary(M{})
	v.resources("0.12 3.4 4.5 2/20", "MemFree: 1 kB\nMemTotal: 1024 kB\nMemAvailable: 800 kB\n")
	if v.Load1 == nil || *v.Load1 != 0.12 || v.MemoryTotal != 1024*1024 || v.MemoryAvailable != 800*1024 || !v.valid(false) {
		t.Fatal(v)
	}
	for _, x := range []string{"NaN", "+Inf", "-1", "bad", ""} {
		v.resources(x, "MemTotal: 10 kB\nMemAvailable: 11 kB")
		if v.Load1 != nil || v.MemoryAvailable != 0 || v.MemoryTotal != 0 {
			t.Fatal("invented metrics", v)
		}
	}
	bad := math.NaN()
	v.Load1 = &bad
	if v.valid(false) {
		t.Fatal("accepted NaN")
	}
}

func TestFleetDataClientProjection(t *testing.T) {
	id := strings.Repeat("a", 64)
	rows := []routerClient{
		{MAC: "00:11:22:33:44:55", Name: "ПК в офисе", IP: "192.168.0.5", Bridge: "br0", Segment: "Wi-Fi", Policy: "secret-policy"},
		{MAC: "00:11:22:33:44:56", Name: "https://private.example", Segment: "tskey-secret", IP: "192.168.0.6", Online: true},
	}
	w := wakeTarget{MAC: rows[0].MAC, IP: rows[0].IP, State: "offline", Bridge: "br0", ID: id}
	v := fleetSummary(M{})
	v.inventory(rows, []wakeTarget{w})
	if !v.valid(true) || v.valid(false) || v.ClientCount != 2 || v.Clients[0].Wake != id || v.Clients[0].Name != rows[0].Name {
		t.Fatal(v)
	}
	raw := jsonBytes(v)
	if strings.Contains(string(raw), "private") || strings.Contains(string(raw), "secret") {
		t.Fatal("leaked raw client data")
	}
	var decoded fleetReport
	if err := json.Unmarshal(raw, &decoded); err != nil || !decoded.valid(true) {
		t.Fatal(err)
	}
	for _, mutate := range []func(*wakeTarget){
		func(t *wakeTarget) { t.ManualBridge = true }, func(t *wakeTarget) { t.Bridge = "br1" }, func(t *wakeTarget) { t.IP = "192.168.0.7" }, func(t *wakeTarget) { t.State = "online" },
	} {
		other := w
		mutate(&other)
		v.inventory(rows, []wakeTarget{other})
		if v.Clients[0].Wake != "" {
			t.Fatal("unsafe wake target", other)
		}
	}
	v.inventory(rows, []wakeTarget{w, w})
	if v.Clients[0].Wake != "" {
		t.Fatal("ambiguous device")
	}
	for _, edit := range []func(*fleetClient){
		func(c *fleetClient) { c.Online = true }, func(c *fleetClient) { c.IP = "127.0.0.1" }, func(c *fleetClient) { c.MAC = "ff:ff:ff:ff:ff:ff" },
		func(c *fleetClient) { c.Segment = "bad\nline" }, func(c *fleetClient) { c.Name = "https://invalid/" }, func(c *fleetClient) { c.Wake = "fake" },
	} {
		v.inventory(rows, []wakeTarget{w})
		edit(&v.Clients[0])
		if v.valid(true) {
			t.Fatal("malformed remote client accepted", v.Clients[0])
		}
	}
}

func TestFleetDataComparison(t *testing.T) {
	a := fleetSummary(M{"version": "1.2.3", "prefs": M{"AdvertiseRoutes": []string{"10.1.2.0/24", "2001:db8::/64", "::/0", "0.0.0.0/0"}}})
	b := fleetSummary(M{"version": "1.2.3", "prefs": M{"RouteAll": true, "AdvertiseRoutes": []string{"10.1.2.0/24", "2001:db8::/96", "192.168.7.0/24"}}})
	x := fleetCompare(a, b)
	if !slices.Equal(strList(x["differences"]), []string{"accept_routes", "exit_advertised"}) || gb(x, "truncated") {
		t.Fatal(x)
	}
	pairs := x["overlaps"].([]M)
	if len(pairs) != 2 || !gb(pairs[0], "duplicate") || gb(pairs[1], "duplicate") || gs(pairs[1], "local") != "2001:db8::/64" || gs(pairs[1], "remote") != "2001:db8::/96" {
		t.Fatal(x)
	}
	for _, routes := range [][]string{{"0.0.0.0/0"}, {"::/0"}, {"foo"}, {"10.0.0.1/8"}, {"10.0.0.0/8", "10.0.0.0/8"}, {"::ffff:10.0.0.0/104"}} {
		bad := fleetReport{Routes: routes, RouteCount: len(routes)}
		if bad.valid(false) {
			t.Fatal("bad routes accepted", bad)
		}
	}
}

func TestFleetDataBounds(t *testing.T) {
	routes := []string{"192.168.100.0/24"}
	for i := range fleetRouteLimit + 20 {
		routes = append(routes, fmt.Sprintf("8.8.%d.%d/32", i/256, i%256))
	}
	v := fleetSummary(M{"prefs": M{"AdvertiseRoutes": routes}})
	if !v.valid(false) || v.RouteCount != len(routes) || len(v.Routes) != fleetRouteLimit || v.Routes[0] != routes[0] {
		t.Fatal("truncation or ordering")
	}
	x := fleetCompare(v, v)
	if !gb(x, "truncated") || len(x["overlaps"].([]M)) != fleetOverlapLimit {
		t.Fatal("unbounded comparison")
	}
	many := make([]routerClient, fleetClientLimit+5)
	var choices []wakeTarget
	for i := range many {
		m := fmt.Sprintf("00:11:22:33:%02x:%02x", i/256, i%256)
		many[i] = routerClient{MAC: m, Name: strings.Repeat("А", 80), Segment: strings.Repeat("Я", 80)}
		choices = append(choices, wakeTarget{MAC: m, ID: fmt.Sprintf("%064x", i), State: "offline"})
	}
	v.inventory(many, choices)
	if len(v.Clients) != fleetClientLimit || v.ClientCount != len(many) || !v.valid(true) || len(jsonBytes(v)) > 200<<10 {
		t.Fatal("inventory projection out of bounds")
	}
	v.RouteCount = 0
	if v.valid(true) {
		t.Fatal("route count mismatch")
	}
}
