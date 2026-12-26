package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestMonitorIPv6Tunnel(t *testing.T) {
	for _, tc := range []struct {
		addrs any
		want  string
	}{
		{nil, "unknown"},
		{[]any{}, "unknown"},
		{[]any{"100.64.0.1", false}, "unknown"},
		{[]string{"100.64.0.1", "bad"}, "unknown"},
		{[]string{"fd7a::a", "bad"}, "unknown"},
		{[]string{"::"}, "unknown"},
		{[]string{"fe80::a"}, "unknown"},
		{[]string{"fd7a::a%tun0"}, "unknown"},
		{[]string{"::ffff:100.64.0.1"}, "unknown"},
		{[]string{"100.64.0.1"}, "absent"},
		{[]any{"100.64.0.1", "fd7a:115c:a1e0::1"}, "ok"},
		{[]string{"fd7a:115c:a1e0::1"}, "ok"},
	} {
		if got := monitorTunnel6(M{"self": M{"TailscaleIPs": tc.addrs}}); got != tc.want {
			t.Errorf("%v gave %q, want %q", tc.addrs, got, tc.want)
		}
	}
}

func TestMonitorIPv6DNSIncomplete(t *testing.T) {
	for _, tc := range []struct {
		name                string
		has4                bool
		addr6               string
		err6                error
		dns6, dns, control6 string
	}{
		{"A only", true, "", &net.DNSError{IsNotFound: true}, "absent", "ok", "na"},
		{"A and timeout", true, "", context.DeadlineExceeded, "unknown", "ok", "unknown"},
		{"A and wrong family", true, "192.0.2.1", nil, "unknown", "ok", "unknown"},
		{"no A and timeout", false, "", context.DeadlineExceeded, "unknown", "unknown", "unknown"},
		{"no A and no AAAA", false, "", nil, "absent", "warn", "na"},
		{"IPv6 only", false, "2001:db8::1", nil, "ok", "ok", "ok"},
		{"dual stack", true, "2001:db8::1", nil, "ok", "ok", "ok"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lookup := func(_ context.Context, family, host string) ([]netip.Addr, error) {
				if family == "ip4" {
					if tc.has4 {
						return []netip.Addr{netip.MustParseAddr("192.0.2.10")}, nil
					}
					return nil, &net.DNSError{IsNotFound: true}
				}
				if tc.addr6 == "" {
					return nil, tc.err6
				}
				return []netip.Addr{netip.MustParseAddr(tc.addr6)}, nil
			}
			health := func(_ context.Context, target string, ip netip.Addr) (string, bool) {
				if ip.String() == "192.0.2.1" {
					t.Error("probed an answer of the wrong family")
				}
				return "ok", true
			}
			got := probeControl(t.Context(), "https://control.example.test", lookup, health)
			if got["dns6"] != tc.dns6 || got["dns"] != tc.dns || got["control6"] != tc.control6 || (got["dns4"] == "ok") != tc.has4 {
				t.Fatal(got)
			}
		})
	}
}

func TestMonitorIPv6Netcheck(t *testing.T) {
	for _, tc := range []struct {
		report, want, derp string
	}{
		{`{"RegionLatency":{"1":5000000},"IPv6":true,"GlobalV6":"[2001:db8::1]:234"}`, "ok", "ok"},
		{`{"RegionLatency":{"1":5000000},"IPv6":false}`, "unconfirmed", "ok"},
		{`{"RegionLatency":{"1":5000000},"IPv6":"false"}`, "unknown", "ok"},
		{`{"RegionLatency":{"1":5000000},"IPv6":null}`, "unknown", "ok"},
		{`{"RegionLatency":{"1":5000000}}`, "unknown", "ok"},
		{`{"RegionLatency":{"2":5000000},"IPv6":true}`, "unknown", "unknown"},
		{`{"IPv6":true}`, "ok", "unknown"},
		{`{"IPv6":true,`, "unknown", "unknown"},
	} {
		got := M{"netcheck6": "unknown", "derp": "unknown"}
		probeTailnet(t.Context(), got, M{}, "fixture", func(_ context.Context, _ time.Duration, _ string, args ...string) []byte {
			switch strings.Join(args, " ") {
			case "debug derp-map":
				return []byte(`{"Regions":{"1":{"RegionID":1}}}`)
			case "netcheck --format=json":
				return []byte(tc.report)
			case "dns status --json":
				return nil
			default:
				t.Errorf("unexpected command %v", args)
				return nil
			}
		})
		data, err := json.Marshal(got)
		if err != nil || bytes.Contains(data, []byte("2001:db8")) || got["netcheck6"] != tc.want || got["derp"] != tc.derp {
			t.Errorf("%s gave %s (%v)", tc.report, data, err)
		}
	}
}

func TestMonitorProbeControlFamilies(t *testing.T) {
	lookup := func(ctx context.Context, network, host string) ([]netip.Addr, error) {
		if _, ok := ctx.Deadline(); !ok || host != "control.example.test" {
			t.Errorf("unbounded/unexpected lookup %q", host)
		}
		switch network {
		case "ip4":
			return []netip.Addr{netip.MustParseAddr("::ffff:192.0.2.1"), netip.MustParseAddr("192.0.2.2"), netip.MustParseAddr("192.0.2.3")}, nil
		case "ip6":
			return []netip.Addr{netip.MustParseAddr("2001:db8::1")}, nil
		default:
			t.Errorf("unexpected network %q", network)
			return nil, nil
		}
	}
	health := func(ctx context.Context, target string, ip netip.Addr) (string, bool) {
		if _, ok := ctx.Deadline(); !ok || target != "https://control.example.test:8443/health" {
			t.Errorf("unexpected probe %q", target)
		}
		switch ip.String() {
		case "192.0.2.1":
			return "warn", false
		case "192.0.2.2":
			return "ok", true
		case "2001:db8::1":
			return "warn", false
		default:
			t.Errorf("unexpected address %v", ip)
			return "unknown", false
		}
	}
	result := probeControl(t.Context(), "https://control.example.test:8443/", lookup, health)
	if gs(result, "dns") != "ok" || gs(result, "control4") != "ok" || gs(result, "control6") != "warn" || !gb(result, "https4") || gb(result, "https6") {
		t.Fatal(result)
	}
}

func TestMonitorProbeControlGuards(t *testing.T) {
	noProbe := func(context.Context, string, netip.Addr) (string, bool) {
		t.Error("unexpected HTTPS")
		return "unknown", false
	}
	noLookup := func(context.Context, string, string) ([]netip.Addr, error) {
		t.Error("unexpected DNS")
		return nil, nil
	}
	for _, raw := range []string{"", "http://host.example", "https://user:pw@host.example", "https://host.example/?token=x", "https://host.example/#", "https://host.example/api", "https://host.example:0", "https://host.example:65536", "https://127.0.0.1", "https://[fe80::1%25lo]"} {
		if result := probeControl(t.Context(), raw, noLookup, noProbe); gs(result, "dns") != "unknown" {
			t.Errorf("%q %v", raw, result)
		}
	}
	cloud := func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("192.0.2.1")}, nil
	}
	if result := probeControl(t.Context(), "https://controlplane.tailscale.com", cloud, noProbe); gs(result, "dns") != "ok" || gs(result, "control4") != "na" || gs(result, "control6") != "na" {
		t.Fatal(result)
	}
	missing := func(context.Context, string, string) ([]netip.Addr, error) {
		return nil, &net.DNSError{IsNotFound: true}
	}
	if result := probeControl(t.Context(), "https://absent.example", missing, noProbe); gs(result, "dns") != "warn" || gs(result, "control4") != "na" || gs(result, "control6") != "na" {
		t.Fatal(result)
	}
	literal := func(context.Context, string, netip.Addr) (string, bool) { return "unknown", true }
	if result := probeControl(t.Context(), "https://[2001:db8::1]", noLookup, literal); gs(result, "dns") != "na" || gs(result, "control4") != "na" || gs(result, "control6") != "unknown" || !gb(result, "https6") {
		t.Fatal(result)
	}
}

type probeTestRoundTrip func(*http.Request) (*http.Response, error)

func (f probeTestRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestMonitorProbeFamilyUnavailable(t *testing.T) {
	for _, e := range []error{syscall.ENETUNREACH, syscall.EHOSTUNREACH, syscall.EADDRNOTAVAIL, syscall.EAFNOSUPPORT, syscall.ECONNREFUSED} {
		state, https := probeHealthHTTP(t.Context(), "https://control.example/health", probeTestRoundTrip(func(*http.Request) (*http.Response, error) {
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: e}
		}))
		want := "unreachable"
		if e == syscall.ECONNREFUSED {
			want = "warn"
		}
		if state != want || https {
			t.Fatalf("dial %v: got %q", e, state)
		}
	}
}

func TestMonitorProbeHealthHTTP(t *testing.T) {
	for _, test := range []struct {
		code           int
		body, expected string
	}{
		{200, `{"status":"pass"}`, "ok"},
		{200, `{"status":"ok"}`, "ok"},
		{200, `{"status":"fail"}`, "warn"},
		{200, `{"status":"pass"}` + strings.Repeat(" ", 4096), "unknown"},
		{200, "<html>login</html>", "unknown"},
		{302, "", "unknown"},
		{404, "", "unknown"},
		{503, "", "warn"},
	} {
		got, https := probeHealthHTTP(t.Context(), "https://control.example/health", probeTestRoundTrip(func(r *http.Request) (*http.Response, error) {
			if r.Method != "GET" || r.URL.String() != "https://control.example/health" || len(r.Header) != 0 || r.Body != nil {
				t.Errorf("unexpected request %v", r)
			}
			return &http.Response{StatusCode: test.code, Body: io.NopCloser(strings.NewReader(test.body)), Header: http.Header{"Location": {"https://elsewhere.example/"}}}, nil
		}))
		if got != test.expected || !https {
			t.Errorf("%d: %s %v", test.code, got, https)
		}
	}
}

func TestMonitorProbeTailnet(t *testing.T) {
	snap := M{"self": M{"DNSName": "router.example.test.", "TailscaleIPs": []any{"100.64.10.5"}}, "tailnet": M{"MagicDNSEnabled": true, "MagicDNSSuffix": "example.test"}}
	replies := map[string]string{
		"dns status --json":                       `{"TailscaleDNS":false,"CurrentTailnet":{"MagicDNSEnabled":true,"MagicDNSSuffix":"example.test","SelfDNSName":"router.example.test."},"Resolvers":[{"Addr":"https://dns.adguard-dns.com/secret"}]}`,
		"dns query --json router.example.test. A": `{"Name":"router.example.test.","QueryType":"A","ResponseCode":"RCodeSuccess","Answers":[{"Name":"router.example.test.","Type":"TypeA","Class":"ClassINET","Body":"100.64.10.5"}]}`,
		"debug derp-map":                          `{"Regions":{"909":{"RegionID":909,"RegionCode":"secret"},"1":{"RegionID":1}}}`,
		"netcheck --format=json":                  `{"RegionLatency":{"909":12340000,"1":3150000},"GlobalV4":"192.0.2.10:12345"}`,
	}
	run := func(ctx context.Context, limit time.Duration, bin string, args ...string) []byte {
		key := strings.Join(args, " ")
		raw, ok := replies[key]
		if !ok || bin != "fixture" || limit <= 0 || limit > 6*time.Second {
			t.Errorf("unexpected command %q %q", bin, args)
		}
		return []byte(raw)
	}
	result := M{}
	probeTailnet(t.Context(), result, snap, "fixture", run)
	if gs(result, "magic") != "ok" || !gb(result, "adguard_configured") || gs(result, "derp") != "ok" {
		t.Fatal(result)
	}
	regions := result["regions"].([]M)
	if len(regions) != 2 || regions[0]["code"] != "1" || regions[0]["ms"] != 3.15 || regions[1]["ms"] != 12.34 {
		t.Fatal(regions)
	}
	raw, _ := json.Marshal(result)
	for _, forbidden := range []string{"example.test", "secret", "192.0.2.10", "100.64.10.5", "adguard-dns.com"} {
		if bytes.Contains(raw, []byte(forbidden)) {
			t.Fatalf("private field returned: %s", raw)
		}
	}
	// A switched profile must not issue a query using an old name. A report
	// for a different map is not evidence that these DERP regions are reachable.
	delete(replies, "dns query --json router.example.test. A")
	gm(snap, "self")["DNSName"] = "old.example.test"
	replies["netcheck --format=json"] = `{"RegionLatency":{"2":12500000}}`
	result = M{"derp": "unknown"}
	probeTailnet(t.Context(), result, snap, "fixture", run)
	if result["magic"] != "unknown" || result["derp"] != "unknown" || result["regions"] != nil {
		t.Fatal(result)
	}
	delete(replies, "netcheck --format=json")
	replies["debug derp-map"] = `{"Regions":{}}`
	probeTailnet(t.Context(), result, snap, "fixture", run)
	if result["derp"] != "off" {
		t.Fatal(result)
	}
}

func TestMonitorProbeAdguardResolver(t *testing.T) {
	for addr, want := range map[string]bool{
		"94.140.14.14:53":                              true,
		"[2a10:50c0::ad1:ff]:53":                       true,
		"https://family.adguard-dns.com":               true,
		"https://dns.adguard-dns.com.example.test":     false,
		"https://dns.example.test/dns.adguard-dns.com": false,
		"192.0.2.4": false,
	} {
		if got := probeAdguardResolver(addr); got != want {
			t.Errorf("%q: %v", addr, got)
		}
	}
}
