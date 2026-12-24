package main

import (
	"bytes"
	"context"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestServiceCatalogConsent(t *testing.T) {
	s := NewService(t.TempDir())
	snap := lanTestSnapshot()
	realm := lanPeerRealm(snap)
	s.syncCatalog()
	if s.catalog.listener != nil {
		t.Fatal("opened listener by default")
	}
	before, e := s.catalogReaders(snap)
	if e != nil || len(before) > 0 {
		t.Fatal("unexpected default readers", e)
	}
	rev := catalogRevision(snap, before)
	for _, p := range []M{
		{"revision": rev, "readers": []string{"expired"}},
		{"revision": rev, "readers": []string{"123"}},
		{"revision": rev, "readers": []string{"foreign"}},
		{"revision": rev, "readers": []string{"node9", "node9"}},
		{"revision": rev, "readers": []any{true}},
		{"revision": rev, "readers": []string{"node9"}, "ip": "100.65.0.18"},
		{"revision": "wrong", "readers": []string{"node9"}},
	} {
		if e = s.planServiceCatalog(p, snap, M{}, M{}); e == nil {
			t.Fatal("accepted invalid consent", p)
		}
	}
	p := M{"revision": rev, "readers": []string{"nodeZ", "node9"}}
	preview := M{}
	if e = s.planServiceCatalog(p, snap, M{}, preview); e != nil || preview["message"] != catalogNotice || fileExists(s.catalogPath(realm)) {
		t.Fatal("invalid preview", e)
	}
	if e = writeJSON(s.catalogPath(realm), M{"realm": realm, "readers": []string{"node9"}}); e != nil {
		t.Fatal(e)
	}
	if e = s.planServiceCatalog(p, snap, M{}, M{}); e == nil {
		t.Fatal("stale revision")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l := &catalogListener{ctx: ctx, realm: realm, id: "123", ip: listIP(gm(snap, "self"))}
	ip := netip.MustParseAddr("100.65.0.18")
	if !s.catalogAllowed(l, snap, "node9", ip) || s.catalogAllowed(l, snap, "nodeZ", ip) || s.catalogAllowed(l, snap, "node9", ip.Next()) {
		t.Fatal("WhoIs and address must both match")
	}
	other := lanTestSnapshot()
	gm(other, "prefs")["ControlURL"] = "https://other.test"
	if ids, e := s.catalogReaders(other); e != nil || len(ids) != 0 || s.catalogAllowed(l, other, "node9", ip) {
		t.Fatal("identity leak")
	}
	snap["peers"] = append(nativeMaps(snap["peers"]), M{"ID": "another", "TailscaleIPs": []string{ip.String()}})
	if s.catalogAllowed(l, snap, "node9", ip) {
		t.Fatal("ambiguous source")
	}
	snap["peers"] = []M{}
	gm(snap, "prefs")["ShieldsUp"] = true
	if e = s.planServiceCatalog(M{"revision": catalogRevision(snap, []string{"node9"}), "readers": []any{}}, snap, M{}, M{}); e != nil {
		t.Fatal("cannot revoke removed peer", e)
	}
	if e = writeJSON(s.catalogPath(realm), M{"realm": realm, "readers": []string{"node9"}, "extra": true}); e != nil {
		t.Fatal(e)
	}
	if _, e = s.catalogReaders(snap); e == nil {
		t.Fatal("malformed permissions accepted")
	}
}

func TestServiceCatalogProjection(t *testing.T) {
	s := NewService(t.TempDir())
	snap := lanTestSnapshot()
	cfg := serveTestWeb("router.example.test")
	cfg["Services"] = M{"svc:web": serveTestWeb("web.example.test"), "svc:hidden": serveTestWeb("hidden.example.test")}
	st := parseServeState(cfg, snap, serveTestHelp)
	rule := relayTestRule()
	lan := lanServiceConfig{Realm: lanPeerRealm(snap), Rules: []lanServiceRule{rule}}
	rows := s.catalogEntries(snap, "node9", st, lan)
	if !slices.Equal(rows, []catalogEntry{{"router", "", "http", 80}, {"service", "svc:web", "http", 80}}) {
		t.Fatal("leaked an inactive service, unapproved VIP or path", rows)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	live := &lanServiceListener{realm: lan.Realm, tun: s.tun, ip: "100.65.0.17", rule: rule, ctx: ctx}
	s.lanRelay.ports = map[int]*lanServiceListener{rule.Port: live}
	rows = s.catalogEntries(snap, "node9", st, lan)
	if len(rows) != 3 || rows[2].Name != rule.Name || rows[2].Port != rule.Port {
		t.Fatal(rows)
	}
	for _, value := range []string{rule.MAC, rule.IP, "node9", "127.0.0.1", "/files/", "8000", "8001", "target_port", "localhost"} {
		if strings.Contains(string(jsonBytes(rows)), value) {
			t.Fatal("private field leaked", value)
		}
	}
	cfg["AllowFunnel"] = M{"router.example.test:80": true}
	gm(snap, "prefs")["AdvertiseServices"] = []string{}
	st = parseServeState(cfg, snap, serveTestHelp)
	lan.Rules[0].Peers = []string{"nodeZ"}
	if rows = s.catalogEntries(snap, "node9", st, lan); len(rows) > 0 {
		t.Fatal("leaked Funnel, drained VIP or ungranted relay", rows)
	}
	lan.Rules[0] = rule
	for _, name := range []string{"NAS 192.168.10.8", "02:11:22:33:44:55", "tskey-fake", "/secret", "<svg>"} {
		lan.Rules[0].Name = name
		rows = s.catalogEntries(snap, "node9", st, lan)
		if len(rows) != 1 || rows[0].Name != "LAN" {
			t.Fatal("unsafe display name", rows)
		}
	}
	cancel()
	if rows = s.catalogEntries(snap, "node9", st, lan); len(rows) > 0 {
		t.Fatal("closed listener leaked")
	}
}

func TestServiceCatalogResponse(t *testing.T) {
	snap := lanTestSnapshot()
	nativeMaps(snap["peers"])[0]["DNSName"] = "edge.example.test."
	good := catalogEntry{"lan", "Мой NAS", "https", 8443}
	reply := catalogReply{1, "node9", []catalogEntry{good, {"service", "svc:web", "http", 80}}}
	view, e := reply.view(snap, "node9")
	if e != nil {
		t.Fatal(e)
	}
	services := view["services"].([]M)
	if services[0]["address"] != "https://edge.example.test:8443" || services[1]["address"] != "http://web.example.test" {
		t.Fatal(view)
	}
	for _, bad := range []catalogReply{
		{1, "bad", []catalogEntry{}}, {1, "node9", nil}, {2, "node9", []catalogEntry{}}, {1, "node9", []catalogEntry{good, good}},
		{1, "node9", []catalogEntry{{"lan", "bad", "https", catalogPort}}},
		{1, "node9", []catalogEntry{{"service", "example.org", "http", 80}}},
		{1, "node9", []catalogEntry{{"lan", "NAS", "file", 1234}}},
		{1, "node9", []catalogEntry{{"router", "https://example.org", "tcp", 1234}}},
	} {
		if _, e = bad.view(snap, "node9"); e == nil {
			t.Fatal("accepted unsafe response", bad)
		}
	}
	for _, input := range []string{`{"version":1,"target":"node9","url":"https://example.test"}`, `{}{}`, strings.Repeat(" ", 513) + "{}"} {
		if catalogDecode(strings.NewReader(input), 512, &catalogRequest{}) {
			t.Fatal("bad frame accepted")
		}
	}
}

func TestServiceCatalogTCP(t *testing.T) {
	s := NewService(t.TempDir())
	s.ts.bin = filepath.Join(s.state, "tailscale")
	script := `#!/bin/sh
case "$*" in
 'status --json') echo '{"BackendState":"Running","Self":{"ID":"123","DNSName":"router.example.test.","Online":true,"TailscaleIPs":["100.65.0.17"]},"Peer":{"p":{"ID":"node9","Online":true,"TailscaleIPs":["100.65.0.18"]}}}' ;;
 'debug prefs') echo '{"ControlURL":"https://controller.example.test"}' ;;
 'serve --help') echo '` + serveTestHelp + `' ;;
 'serve status --json') echo '{"TCP":{"8888":{"TCPForward":"127.0.0.1:8090"}}}' ;;
 *) exit 1 ;;
esac
`
	if e := os.WriteFile(s.ts.bin, []byte(script), 0700); e != nil {
		t.Fatal(e)
	}
	snap := lanTestSnapshot()
	realm := lanPeerRealm(snap)
	if e := writeJSON(s.catalogPath(realm), M{"realm": realm, "readers": []string{"node9"}}); e != nil {
		t.Fatal(e)
	}
	ln := relayTestLoopback(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l := &catalogListener{Listener: ln, ctx: ctx, cancel: cancel, realm: realm, id: "123", ip: listIP(gm(snap, "self"))}
	s.catalog.listener = l
	query := func(target, who string) bool {
		client, e := net.DialTCP("tcp4", nil, ln.Addr().(*net.TCPAddr))
		if e != nil {
			t.Fatal(e)
		}
		defer client.Close()
		peer, e := ln.AcceptTCP()
		if e != nil {
			t.Fatal(e)
		}
		defer peer.Close()
		done := make(chan struct{})
		go func() {
			defer close(done)
			s.answerCatalog(l, &relayTestPeer{peer, &net.TCPAddr{IP: net.IPv4(100, 65, 0, 18), Port: 50000}}, func(context.Context, string) string { return who })
		}()
		client.SetDeadline(time.Now().Add(6 * time.Second))
		if _, e = client.Write(jsonBytes(catalogRequest{1, target})); e != nil {
			t.Fatal(e)
		}
		client.CloseWrite()
		var reply catalogReply
		ok := catalogDecode(client, catalogMaxReply, &reply)
		<-done
		if ok && !bytes.Equal(jsonBytes(reply), jsonBytes(catalogReply{1, "123", []catalogEntry{{"router", "", "tcp", 8888}}})) {
			t.Fatal(reply)
		}
		return ok
	}
	if !query("123", "node9") || query("wrong", "node9") || query("123", "unknown") {
		t.Fatal("bad transport authorization")
	}
	p := M{"readers": []string{}, "revision": catalogRevision(snap, []string{"node9"})}
	if _, e := s.applyServiceCatalog(M{"realm": realm, "params": p}); e != nil || ctx.Err() == nil || fileExists(s.catalogPath(realm)) {
		t.Fatal("revocation failed", e)
	}
}
