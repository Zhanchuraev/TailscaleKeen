package main

import (
	"context"
	"encoding/json"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func lanTestSnapshot() M {
	snap := serveTestSnapshot()
	snap["online"] = true
	gm(snap, "self")["TailscaleIPs"] = []string{"100.65.0.17"}
	snap["peers"] = []M{
		{"ID": "node9", "HostName": "Phone", "Online": true, "TailscaleIPs": []string{"100.65.0.18"}},
		{"ID": "nodeZ", "HostName": "Laptop", "TailscaleIPs": []string{"100.65.0.19"}},
		{"ID": "expired", "Expired": true, "TailscaleIPs": []string{"100.65.0.20"}},
		{"ID": "foreign", "TailscaleIPs": []string{"192.168.10.8"}},
	}
	return snap
}
func lanTestCreate(c lanServiceConfig) M {
	return M{"operation": "save", "id": "", "revision": c.revision(), "name": "NAS", "domain": "Photos.Home.Test.", "port": float64(9443), "protocol": "https", "target_port": float64(5001), "ip": "192.168.10.8", "mac": "02:11:22:33:44:55", "peers": []any{"nodeZ", "node9"}, "enabled": false}
}
func TestLANServiceEditor(t *testing.T) {
	snap := lanTestSnapshot()
	c := lanServiceConfig{Realm: lanPeerRealm(snap), Rules: []lanServiceRule{}}
	p := lanTestCreate(c)
	next, b, a, e := c.change(p, randHex(16))
	if e != nil || len(next.Rules) != 1 || b.ID != "" || a.ID == "" || a.Peers[0] != "node9" || a.address(snap) != "https://photos.home.test:9443" || a.Enabled || len(c.Rules) != 0 {
		t.Fatal("save", e)
	}
	if _, _, _, e = next.change(p, randHex(16)); e == nil {
		t.Fatal("stale revision accepted")
	}
	on, _, _, e := next.change(M{"operation": "toggle", "id": a.ID, "revision": next.revision(), "enabled": true}, "")
	if e != nil || !on.Rules[0].Enabled || next.Rules[0].Enabled {
		t.Fatal("toggle", e)
	}
	p["revision"] = on.revision()
	p["enabled"] = true
	if _, _, _, e = on.change(p, randHex(16)); e == nil {
		t.Fatal("duplicate enabled port")
	}
	p["id"] = a.ID
	p["port"] = float64(9001)
	p["domain"] = ""
	p["protocol"] = "tcp"
	edited, _, after, e := on.change(p, randHex(16))
	if e != nil || after.address(snap) != "router.example.test:9001" || after.ID != a.ID || len(edited.Rules) != 1 {
		t.Fatal("edit", e)
	}
	empty, _, _, e := edited.change(M{"operation": "remove", "id": a.ID, "revision": edited.revision()}, "")
	if e != nil || len(empty.Rules) != 0 || len(edited.Rules) != 1 {
		t.Fatal("remove", e)
	}
}
func TestLANServiceBadInput(t *testing.T) {
	c := lanServiceConfig{Realm: "test", Rules: []lanServiceRule{}}
	for _, bad := range []M{
		{"name": "\t "}, {"name": "x\ny"}, {"name": strings.Repeat("x", 65)}, {"domain": "bad.host:123"},
		{"domain": "bad..test"}, {"domain": "https://name.test/"}, {"domain": "1.2.3.4"}, {"domain": "foo@test"},
		{"ip": "localhost"}, {"ip": "100.64.0.11"}, {"ip": "127.0.0.1"}, {"ip": "::1"}, {"ip": "169.254.169.254"}, {"ip": "8.8.8.8"},
		{"protocol": "udp"}, {"enabled": "yes"}, {"mac": "ff:ff:ff:ff:ff:ff"}, {"port": 65536}, {"port": -1}, {"target_port": 0}, {"target_port": 1.5},
		{"peers": []string{}}, {"peers": []string{"bad id"}}, {"peers": []string{"a", "a"}}, {"peers": []any{nil}},
		{"extra": "ignored"}, {"id": "unknown"}, {"operation": "command"},
	} {
		p := lanTestCreate(c)
		maps.Copy(p, bad)
		if _, _, _, err := c.change(p, randHex(16)); err == nil {
			t.Fatalf("invalid input accepted: %v", bad)
		}
	}
}
func TestLANServiceOwnershipAndDNS(t *testing.T) {
	s := NewService(t.TempDir())
	snap := lanTestSnapshot()
	cfg := lanServiceConfig{Realm: lanPeerRealm(snap), Rules: []lanServiceRule{relayTestRule()}}
	path := s.lanServicePath(cfg.Realm)
	if err := writeJSON(path, cfg); err != nil {
		t.Fatal(err)
	}
	st := parseServeState(serveTestWeb("router.example.test"), snap, serveTestHelp)
	if !lanServiceReserved(80, 9898, st) || !lanServiceReserved(9898, 9898, st) || !lanServiceReserved(42587, 9898, st) || lanServiceReserved(8443, 9898, st) {
		t.Fatal("port conflict detection")
	}
	change := serveChange{op: "add", rule: serveRule{Port: 8443}}
	if s.checkServeAgainstLAN(snap, change) == nil {
		t.Fatal("native Serve may clobber LAN port")
	}
	change.rule.Service = "svc:web"
	if s.checkServeAgainstLAN(snap, change) != nil {
		t.Fatal("different VIP")
	}
	other := lanTestSnapshot()
	gm(other, "prefs")["ControlURL"] = "https://another.test"
	if got, e := s.lanServiceRead(other); e != nil || len(got.Rules) != 0 || got.revision() == cfg.revision() {
		t.Fatal("realm leak", e)
	}
	if e := os.WriteFile(path, append(jsonBytes(cfg), []byte("{}")...), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := s.lanServiceRead(snap); e == nil {
		t.Fatal("corrupt setting was ignored")
	}
	a, b := netip.MustParseAddr("100.65.0.17"), netip.MustParseAddr("100.65.0.18")
	if lanServiceDNS([]netip.Addr{a}, a) != "match" || lanServiceDNS([]netip.Addr{a, b}, a) != "mismatch" || lanServiceDNS(nil, a) != "unknown" {
		t.Fatal("ambiguous DNS")
	}
}
func TestLANServicePermissionsAndRevocation(t *testing.T) {
	s := NewService(t.TempDir())
	snap := lanTestSnapshot()
	s.ts = &Tailscale{bin: filepath.Join(s.state, "no-daemon"), cache: snap, cached: time.Now()}
	rows, _ := lanServicePeerRows(snap)
	if len(rows) != 2 {
		t.Fatal("unexpected peers", rows)
	}
	cfg := lanServiceConfig{Realm: lanPeerRealm(snap), Rules: []lanServiceRule{relayTestRule()}}
	path := s.lanServicePath(cfg.Realm)
	writeTestJSON(t, path, M{"realm": cfg.Realm, "rules": cfg.Rules})
	r := cfg.Rules[0]
	if !s.lanServiceAllowed(cfg.Realm, r, "node9", "100.65.0.18") || s.lanServiceAllowed(cfg.Realm, r, "node9", "100.65.0.19") ||
		s.lanServiceAllowed("another", r, "node9", "100.65.0.18") || s.lanServiceAllowed(cfg.Realm, r, "nodeZ", "100.65.0.19") {
		t.Fatal("peer matching")
	}
	p := M{"operation": "toggle", "id": r.ID, "enabled": false, "revision": cfg.revision()}
	if err := s.planLANService(p, snap, M{}, M{}); err != nil {
		t.Fatal("stopping offline target", err)
	}
	cfg.Rules[0].Enabled = false
	if err := writeJSON(path, cfg); err != nil {
		t.Fatal(err)
	}
	if s.lanServiceAllowed(cfg.Realm, r, "node9", "100.65.0.18") {
		t.Fatal("previous grant remained valid")
	}
	if _, err := s.checkLANService(context.Background(), M{"id": r.ID, "revision": cfg.revision(), "ip": "8.8.8.8"}); err == nil || err.Error() != lanServiceBad {
		t.Fatal("diagnostics accepted a custom destination", err)
	}
}
func TestLANServiceOffByDefault(t *testing.T) {
	s := NewService(t.TempDir())
	s.ts = nil // no CLI required at all without a rule file
	if e := s.syncLANServices(); e != nil || len(s.lanRelay.ports) > 0 {
		t.Fatal("unexpected listener", e)
	}
	a := testPanel(t)
	for method, path := range map[string]string{"GET": "/api/lan-services", "POST": "/api/lan-service-check"} {
		w := panelRequest(a, method, path, M{}, nil, "")
		if w.Code != 401 && w.Code != 403 {
			t.Fatalf("unauthenticated %s %d", path, w.Code)
		}
	}
	b, _ := json.Marshal(lanServiceRow{lanServiceRule: relayTestRule(), Active: true, Address: "host:80"})
	var m M
	if json.Unmarshal(b, &m) != nil || gs(m, "mac") == "" || !gb(m, "active") || len(gl(m, "peers")) != 2 {
		t.Fatal("UI schema")
	}
}
