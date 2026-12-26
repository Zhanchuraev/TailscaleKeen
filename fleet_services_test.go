package main

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFleetServicesEndpoints(t *testing.T) {
	s := NewService(t.TempDir())
	snap := serveTestSnapshot()
	parse := func(raw M) *serveState {
		st := parseServeState(raw, snap, serveTestHelp)
		s.fleetServeState(st)
		return st
	}
	st := parse(nil)
	rule := M{"operation": "add", "revision": st.revision, "protocol": "http", "port": float64(80), "path": "/", "target": "8000"}
	check := func(extras M, want bool) {
		t.Helper()
		req := maps.Clone(rule)
		req["revision"] = st.revision
		maps.Copy(req, extras)
		c, e := s.fleetServeChange(st, snap, req)
		if (e == nil) != want || want && (len(c.args) == 0 || c.args[0] != "serve") {
			t.Fatalf("%v: %v / %v", req, e, c.args)
		}
	}
	check(nil, true)
	check(M{"service": "svc:news"}, true)
	check(M{"protocol": "tcp", "path": "", "port": 5000}, true)
	for _, p := range []M{
		{"revision": "stale"}, {"port": 8092}, {"target": "22"}, {"target": "8092"}, {"target": "18200"},
		{"target": "127.0.0.1:8000"}, {"target": "http://192.168.1.1:8000"}, {"target": "--bg"},
		{"port_end": 81}, {"service": "--help"}, {"operation": "reset"}, {"args": "reset"}, {"funnel": true},
	} {
		check(p, false)
	}
	web := serveTestWeb("router.example.test")
	handlers := gm(gm(gm(web, "Web"), "router.example.test:80"), "Handlers")
	gm(handlers, "/files/")["Proxy"] = "http://127.0.0.1:8001"
	st = parse(web)
	check(M{"operation": "remove", "target": ""}, true)
	check(M{"operation": "update", "target": "8002"}, true)
	web["AllowFunnel"] = M{"router.example.test:80": true}
	st = parse(web)
	check(M{"operation": "remove", "target": ""}, false)
	check(M{"path": "/other/"}, false)
	delete(web, "AllowFunnel")
	gm(handlers, "/files/")["Proxy"] = "http://127.0.0.1:8092"
	st = parse(web)
	if len(st.rules) != 2 {
		t.Fatal(st.rules)
	}
	for _, r := range st.rules {
		if r.Editable || r.Target != "" {
			t.Fatal("administrative endpoint leaked", r)
		}
	}
	check(M{"operation": "remove", "target": ""}, false)
	st = parse(M{"Services": M{"svc:web": web}})
	if _, err := s.fleetServeChange(st, snap, M{"operation": "drain", "revision": st.revision, "service": "svc:web"}); err == nil {
		t.Fatal("protected service allowed")
	}
}

// No real daemon, service, network or socket. The fake CLI accepts exactly
// one new endpoint and its removal; an extra command fails the test.
func TestFleetServicesReview(t *testing.T) {
	dir := t.TempDir()
	s := NewService(dir)
	s.ts = &Tailscale{bin: filepath.Join(dir, "tailscale")}
	save := func(name, value string) {
		t.Helper()
		if e := os.WriteFile(filepath.Join(dir, name), []byte(value), 0700); e != nil {
			t.Fatal(e)
		}
	}
	save("tailscale", `#!/bin/sh
set -eu
cd "$(dirname "$0")"
case "$*" in
 'status --json') echo '{"Self":{"ID":"123","DNSName":"router.example.test.","Tags":["tag:server"]},"CurrentTailnet":{"MagicDNSSuffix":"example.test"},"CertDomains":["router.example.test"],"BackendState":"Running"}' ;;
 'debug prefs') echo '{"ControlURL":"https://controller.example.test"}' ;;
 'serve --help') echo '`+serveTestHelp+`' >&2 ;;
 'serve status --json') cat config ;;
 'serve --bg --http=80 --set-path=/ http://127.0.0.1:8000')
  echo add >> writes
  echo '{"TCP":{"80":{"HTTP":true}},"Web":{"router.example.test:80":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:8000"}}}}}' > config ;;
 'serve --bg --http=80 --set-path=/ off') echo remove >> writes; echo null > config ;;
 *) echo unexpected >> writes; exit 1 ;;
esac
`)
	save("config", "null")
	realm := lanPeerRealm(serveTestSnapshot())
	ctx := context.WithValue(t.Context(), fleetServicesSource{}, [2]string{realm, "node9"})
	call := func(p M) M {
		t.Helper()
		result, e := s.fleetServicesAction(ctx, p)
		if e != nil {
			t.Fatal(p, e)
		}
		return result.(M)
	}
	reject := func(c context.Context, p M) {
		t.Helper()
		if _, e := s.fleetServicesAction(c, p); e == nil {
			t.Fatal("unexpected success", p)
		}
	}
	reject(t.Context(), M{"action": "list"})
	reject(ctx, M{"action": "funnel"})
	reject(ctx, M{"action": "list", "command": "serve reset"})
	plan := func(op string) M {
		t.Helper()
		info := call(M{"action": "list"})
		if !gb(info, "supported") || !gb(info, "custom_controller") {
			t.Fatal(info)
		}
		request := M{"revision": info["revision"], "operation": op, "protocol": "http", "port": 80, "path": "/"}
		if op == "add" {
			request["target"] = "8000"
		}
		review := call(M{"action": "plan", "rule": request})
		if gs(review, "name") == "" || len(gs(review, "ticket")) != 32 {
			t.Fatal(review)
		}
		return M{"action": "apply", "ticket": review["ticket"], "confirm": true}
	}
	apply := plan("add")
	reject(context.WithValue(ctx, fleetServicesSource{}, [2]string{realm, "node8"}), apply)
	other := context.WithValue(ctx, fleetServicesSource{}, [2]string{strings.Repeat("a", 64), "node9"})
	reject(other, M{"action": "list"})
	reject(other, apply)
	reject(ctx, M{"action": "apply", "ticket": apply["ticket"]})
	reject(ctx, M{"action": "apply", "ticket": apply["ticket"], "confirm": true, "rule": M{}})
	save("config", `{"AllowFunnel":{"router.example.test:80":true}}`)
	reject(ctx, apply)
	save("config", "null")
	reject(ctx, apply)
	if _, e := os.Stat(filepath.Join(dir, "writes")); !os.IsNotExist(e) {
		t.Fatal("write without confirmation", e)
	}
	apply = plan("add")
	call(apply)
	reject(ctx, apply)
	call(plan("remove"))
	if b, e := os.ReadFile(filepath.Join(dir, "writes")); e != nil || strings.TrimSpace(string(b)) != "add\nremove" {
		t.Fatal(string(b), e)
	}
	copies, e := s.serviceBackupView()
	if e != nil || len(copies["copies"].([]archiveEntry)) != 1 {
		t.Fatal(copies, e)
	}
}
