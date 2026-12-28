package main

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"syscall"
	"testing"
)

func TestFleetRouteWitness(t *testing.T) {
	const prefix = "10.44.0.0/16"
	const prefix6 = "fd12:2::/64"
	const target = "peerA"
	cmd := fleetExtraCommand{Kind: "topology", Params: M{"action": "route", "target": target, "prefix": prefix}}
	if !cmd.valid() || cmd.activePath() || !cmd.measuresPath() {
		t.Fatal(cmd)
	}
	for _, bad := range []string{"0.0.0.0/0", "10.44.0.3/16", "1.1.1.1/32", "100.64.0.1/32", "fd7a:115c:a1e0::/48", "fd12::/64 dev br0", "::ffff:10.1.2.3/128", "192.0.2.0/24"} {
		cmd.Params["prefix"] = bad
		if cmd.valid() || routeWitness(bad).IsValid() {
			t.Fatal("untrusted route", bad)
		}
	}
	cmd.Params["prefix"] = prefix
	cmd.Params["host"] = "10.44.3.8"
	if cmd.valid() {
		t.Fatal("host override accepted")
	}
	delete(cmd.Params, "host")
	if routeWitness("10.2.3.4/32").String() != "10.2.3.4" || routeWitness(prefix6).String() != "fd12:2::1" {
		t.Fatal("wrong witness")
	}
	snap := M{"online": true, "backend_state": "Running", "prefs": M{"RouteAll": true}, "self": M{"ID": "self", "TailscaleIPs": []string{"100.64.0.1"}}, "peers": []M{{"ID": target, "Online": true, "TailscaleIPs": []string{"100.64.0.2", "fd7a:115c:a1e0::2"}, "PrimaryRoutes": []string{prefix, prefix6}}}}
	if !routePeerAdvertises(snap, target, prefix) || routePeerAdvertises(snap, target, "10.44.1.0/24") {
		t.Fatal("wrong route scope")
	}
	read := func(prefix, peer, want, dev, expected string) {
		t.Helper()
		called := false
		result := routeLookupEvidence(t.Context(), snap, target, peer, prefix, "opkgtun0", func(_ context.Context, a ...string) (string, error) {
			if called || strings.Join(a, " ") != want || want == "" {
				t.Fatalf("unexpected command %v", a)
			}
			called = true
			return "dev " + dev, nil
		})
		if result != expected || called != (want != "") {
			t.Fatal(result, called, expected)
		}
	}
	read(prefix, target, "ip -4 route get 10.44.0.1", "opkgtun0", "tunnel")
	read(prefix6, target, "ip -6 route get fd12:2::1", "br0", "other")
	read("10.44.1.0/24", target, "", "", "absent")
	gm(snap, "prefs")["RouteAll"] = false
	read(prefix, target, "", "", "disabled")
	gm(snap, "prefs")["RouteAll"] = true
	gm(snap, "prefs")["AdvertiseRoutes"] = []string{prefix, prefix6}
	read(prefix, "self", "ip -4 route get 10.44.0.1 from 100.64.0.2 iif opkgtun0", "opkgtun0", "hairpin")
	read(prefix6, "self", "ip -6 route get fd12:2::1 from fd7a:115c:a1e0::2 iif opkgtun0", "br1", "egress")
	snap["peers"] = append(nativeMaps(snap["peers"]), M{"ID": "peerB", "Online": true, "TailscaleIPs": []string{"100.64.0.3"}, "PrimaryRoutes": []string{"10.44.0.0/24"}})
	read(prefix, target, "", "", "overlap")
	evidence := routeEvidence{Path: "tunnel", Ping: topologyPing{State: "timeout"}}
	if data, e := decodeRouteEvidence(jsonBytes(evidence), snap, "peerB", target, prefix); e != nil || gs(data, "witness") != "10.44.0.1" {
		t.Fatal(data, e)
	}
	for _, v := range []routeEvidence{{"tunnel", topologyPing{State: "ok"}}, {"hairpin", topologyPing{State: "unknown"}}, {"bad", topologyPing{State: "timeout"}}} {
		if _, e := decodeRouteEvidence(jsonBytes(v), snap, "peerB", target, prefix); e == nil {
			t.Fatal(v)
		}
	}
	if _, e := decodeRouteEvidence(jsonBytes(evidence), snap, target, target, prefix); e == nil {
		t.Fatal("self-ping accepted")
	}
	svc := NewService(t.TempDir())
	for _, grant := range []fleetExtras{{}, {Topology: true}, {ActivePath: true}} {
		if result := svc.runFleetExtra(t.Context(), snap, target, cmd, grant); result.Error != "denied" {
			t.Fatal(result)
		}
	}
}

func TestSiteReasons(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&net.DNSError{IsNotFound: true}, "dns_missing"},
		{&net.OpError{Err: syscall.ENETUNREACH}, "unreachable"},
		{fmt.Errorf("private text: %w", syscall.ECONNREFUSED), "refused"},
		{context.DeadlineExceeded, "timeout"}, {syscall.EACCES, "policy"},
		{x509.CertificateInvalidError{Reason: x509.Expired}, "cert_time"},
		{x509.HostnameError{}, "cert_name"}, {x509.UnknownAuthorityError{}, "cert_authority"},
		{errors.New("private text"), ""},
	} {
		if actual := siteCause(tc.err); actual != tc.want {
			t.Fatal(tc.want, actual)
		}
	}
	for status, want := range map[int]string{200: "", 302: "redirect", 401: "auth", 403: "forbidden", 404: "missing_path", 405: "head_unsupported", 429: "rate_limit", 451: "legal", 502: "server"} {
		if siteHTTPResult(status) != want {
			t.Fatal(status)
		}
	}
	n := 0
	result := siteAttempts(t.Context(), "example.org", func(context.Context, string, string) ([]netip.Addr, error) {
		n++
		return nil, &net.DNSError{IsTemporary: n == 1, IsNotFound: n > 1, Err: "private text"}
	}, nil)
	if gs(result, "cause") != "dns_missing" || gs(result, "first_cause") != "dns_temporary" || strings.Contains(string(jsonBytes(result)), "private text") {
		t.Fatal(result)
	}
}
