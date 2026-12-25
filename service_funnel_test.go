package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

const funnelAttribute = "https://tailscale.com/cap/funnel-ports?ports=443,8443,9999-10001"

func TestServiceFunnelOnlyExplicitLoopbackListeners(t *testing.T) {
	record := func(ip [4]byte, state string) string {
		return fmt.Sprintf("  0: %08X:1F40 00000000:0000 %s\n", binary.NativeEndian.Uint32(ip[:]), state)
	}
	localhost := [4]byte{127, 0, 0, 1}
	other := record([4]byte{}, "0A") + record([4]byte{192, 168, 1, 1}, "0A") + record(localhost, "01")
	if funnelLoopbackListener(strings.NewReader(other), 8000) {
		t.Fatal("management or non-listening socket accepted")
	}
	if !funnelLoopbackListener(strings.NewReader(other+record(localhost, "0A")), 8000) {
		t.Fatal("missing loopback HTTP listener")
	}
}

func funnelSnapshot() M {
	return M{"self": M{"ID": "n-test", "DNSName": "router.example.ts.net.", "TailscaleIPs": []any{"100.64.10.5"}},
		"tailnet": M{"MagicDNSSuffix": "example.ts.net", "MagicDNSEnabled": true},
		"prefs":   M{"ControlURL": "https://controlplane.tailscale.com"}, "backend_state": "Running", "online": true,
		"cert_domains": []any{"router.example.ts.net"}}
}

type funnelDaemon struct {
	t             *testing.T
	cfg           M
	caps          M
	calls, writes int
	reject, noTag bool
}

func (d *funnelDaemon) api() *taildropAPI {
	return &taildropAPI{client: &http.Client{Transport: d}}
}
func (d *funnelDaemon) RoundTrip(req *http.Request) (*http.Response, error) {
	d.calls++
	status, h := http.StatusOK, http.Header{}
	var data any
	switch req.Method + " " + req.URL.RequestURI() {
	case "GET /localapi/v0/status?peers=false":
		data = M{"Self": M{"ID": "n-test", "DNSName": "router.example.ts.net.", "CapMap": d.caps}}
	case "GET /localapi/v0/serve-config":
		if !d.noTag {
			h.Set("ETag", policyRevision(d.cfg))
		}
		data = d.cfg
	case "POST /localapi/v0/serve-config":
		d.writes++
		if req.Header.Get("If-Match") != policyRevision(d.cfg) {
			d.t.Fatal("missing or stale If-Match header")
		}
		if d.reject {
			status = http.StatusPreconditionFailed
			break
		}
		var next M
		if e := json.NewDecoder(req.Body).Decode(&next); e != nil {
			d.t.Fatal(e)
		}
		d.cfg = next
	default:
		d.t.Fatalf("unexpected LocalAPI request %v", req.URL)
	}
	return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(bytes.NewReader(jsonBytes(data)))}, nil
}

func testFunnel(t *testing.T) (*Service, M, *funnelDaemon) {
	return NewService(t.TempDir()), funnelSnapshot(), &funnelDaemon{t: t, caps: M{"https": nil, "funnel": nil, funnelAttribute: nil}}
}
func funnelPublish(f funnelState) M {
	return M{"operation": "publish", "port": float64(443), "target_port": float64(8000), "revision": f.revision, "public": true}
}

func TestServiceFunnelRequiresConfirmedSupport(t *testing.T) {
	s, snap, d := testFunnel(t)
	gm(snap, "prefs")["ControlURL"] = "https://headscale.example.test"
	f := s.readFunnel(snap, d.api())
	if f.reason != "headscale" || d.calls != 0 || len(f.available) != 0 {
		t.Fatal(f.reason, d.calls)
	}
	if err := s.planServiceFunnel(funnelPublish(f), snap, M{}, M{}); err == nil {
		t.Fatal("Headscale accepted a plan")
	}
	snap = funnelSnapshot()
	d.noTag = true
	if f = s.readFunnel(snap, d.api()); f.reason != "client" {
		t.Fatal("missing ETag accepted")
	}
	d.noTag = false
	gm(snap, "tailnet")["MagicDNSEnabled"] = false
	if f = s.readFunnel(snap, d.api()); f.reason != "https" {
		t.Fatal("missing MagicDNS accepted")
	}
	snap = funnelSnapshot()
	delete(snap, "cert_domains")
	if f = s.readFunnel(snap, d.api()); f.reason != "https" {
		t.Fatal("missing certificate accepted")
	}
	snap = funnelSnapshot()
	for _, k := range []string{"https", "funnel", funnelAttribute} {
		delete(d.caps, k)
		if f = s.readFunnel(snap, d.api()); len(f.available) != 0 {
			t.Fatalf("missing %s accepted", k)
		}
		d.caps[k] = nil
	}
	for _, suffix := range []string{"-extra?ports=443", "?ports=443#fragment", "?ports=443&ports=10000", "?ports=8443"} {
		key := "https://tailscale.com/cap/funnel-ports" + suffix
		d.caps[key] = nil
		if funnelAllowed(d.caps, 443) {
			t.Fatalf("ambiguous %s accepted", key)
		}
		delete(d.caps, key)
	}
	if f = s.readFunnel(snap, d.api()); !netEqual(f.available, []int{443, 8443, 10000}) || d.writes != 0 {
		t.Fatal(f.view())
	}
}

func TestServiceFunnelRequiresConsentAndLocalApplication(t *testing.T) {
	s, snap, d := testFunnel(t)
	if err := writeJSON(filepath.Join(s.state, "config.json"), M{"port": 5555}); err != nil {
		t.Fatal(err)
	}
	f := s.readFunnel(snap, d.api())
	for _, delta := range []M{
		{"revision": "stale"}, {"public": false}, {"public": "true"}, {"public": nil}, {"operation": "remove"}, {"port": 80},
		{"target_port": "8000"}, {"target_port": 8000.5}, {"target_port": 5555}, {"target_port": 8092}, {"target_port": 222},
		{"target_port": 8443}, {"target_port": 42588}, {"target_port": 9091}, {"target": "http://192.168.1.1"},
	} {
		p := funnelPublish(f)
		for k, v := range delta {
			p[k] = v
		}
		if _, _, err := s.funnelChange(p, f); err == nil {
			t.Fatalf("unsafe request %#v", delta)
		}
	}
	if d.writes != 0 {
		t.Fatal("planning performed a write")
	}
}

func TestServiceFunnelOnlyChangesOwnedPort(t *testing.T) {
	s, snap, d := testFunnel(t)
	d.cfg = serveTestWeb("router.example.ts.net")
	d.cfg["Foreground"] = M{"session": M{"TCP": M{"10000": M{"HTTP": true}}}}
	d.cfg["Services"] = M{"svc:demo": M{"TCP": M{"443": M{"HTTPS": true}}}}
	d.cfg["AllowFunnel"] = M{"router.example.ts.net:8443": true}
	before := jsonBytes(d.cfg)
	f := s.readFunnel(snap, d.api())
	if !netEqual(f.available, []int{443}) || f.foreign != 1 {
		t.Fatal(f.view())
	}
	p := funnelPublish(f)
	r, remove, e := s.funnelChange(p, f)
	if e != nil || remove || r.targetURL() != "http://127.0.0.1:8000" {
		t.Fatal(e)
	}
	if e = s.commitFunnel(d.api(), f, r, false); e != nil {
		t.Fatal(e)
	}
	f = s.readFunnel(snap, d.api())
	if len(f.owned) != 1 || f.owned[0].address() != "https://router.example.ts.net/" || !s.funnelTargetBusy(8000) {
		t.Fatal(f.view())
	}
	if _, _, e = s.funnelChange(p, f); e == nil {
		t.Fatal("stale plan accepted")
	}
	if strings.Contains(string(jsonBytes(f.view())), f.owned[0].Marker) {
		t.Fatal("ownership marker disclosed")
	}
	// Users must be able to revoke a link even after losing publication rights.
	delete(d.caps, "funnel")
	f = s.readFunnel(snap, d.api())
	p = M{"revision": f.revision, "operation": "remove", "port": 443}
	r, remove, e = s.funnelChange(p, f)
	if e != nil || !remove {
		t.Fatal("revocation blocked", e)
	}
	if e = s.commitFunnel(d.api(), f, r, true); e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(before, jsonBytes(d.cfg)) || d.writes != 2 || s.funnelTargetBusy(8000) {
		t.Fatal("Serve, Services, foreign Funnel or foreground changed")
	}
}

func TestServiceFunnelDoesNotClaimEditedOrRecreatedLinks(t *testing.T) {
	s, snap, d := testFunnel(t)
	f := s.readFunnel(snap, d.api())
	r, _, err := s.funnelChange(funnelPublish(f), f)
	if err != nil {
		t.Fatal(err)
	}
	d.reject = true
	if s.commitFunnel(d.api(), f, r, false) == nil || s.funnelTargetBusy(8000) {
		t.Fatal("ignored precondition failure")
	}
	d.reject = false
	if err = s.commitFunnel(d.api(), f, r, false); err != nil {
		t.Fatal(err)
	}
	f = s.readFunnel(snap, d.api())
	if len(f.owned) != 1 {
		t.Fatal(f.view())
	}
	handlers := gm(gm(gm(d.cfg, "Web"), r.key("Web")), "Handlers")
	handlers["/extra/"] = M{"Text": "foreign"}
	if g := s.readFunnel(snap, d.api()); len(g.owned) != 0 || g.foreign != 1 {
		t.Fatal("edited handler treated as owned")
	}
	delete(handlers, "/extra/")
	delete(handlers, "/.well-known/tsk-"+f.owned[0].Marker)
	g := s.readFunnel(snap, d.api())
	if len(g.owned) != 0 || g.foreign != 1 {
		t.Fatal("same target without marker treated as owned")
	}
	if _, _, e := s.funnelChange(M{"operation": "remove", "revision": g.revision, "port": 443}, g); e == nil {
		t.Fatal("foreign delete accepted")
	}
}
