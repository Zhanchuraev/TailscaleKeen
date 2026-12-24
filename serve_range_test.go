package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const serveProxyHelp = "--bg, --bg=false\n --set-path value --http value --https value --tcp value --tls-terminated-tcp value --service value --proxy-protocol value drain advertise"

func TestServeProxyProtocol(t *testing.T) {
	snap := serveTestSnapshot()
	cfg := M{"TCP": M{"9000": M{"TCPForward": "localhost:7000", "ProxyProtocol": float64(1)}}}
	st := parseServeState(cfg, snap, serveProxyHelp)
	row := st.rules[0]
	if !row.Editable || row.ProxyProtocol != 1 || !gb(st.view(), "proxy_protocol_supported") {
		t.Fatal(st.view())
	}
	req := M{"operation": "update", "revision": st.revision, "protocol": "tcp", "port": 9000, "target": "localhost:7000", "proxy_protocol": float64(2)}
	c, err := st.change(req)
	if err != nil || strings.Join(c.args, " ") != "serve --bg --tcp=9000 --proxy-protocol=2 tcp://localhost:7000" ||
		c.before == c.after || c.confirmed(st) {
		t.Fatal(c, err)
	}
	newCfg := M{"TCP": M{"9000": M{"TCPForward": "localhost:7000", "ProxyProtocol": 2}}}
	if !c.confirmed(parseServeState(newCfg, snap, serveProxyHelp)) {
		t.Fatal("missing confirmation")
	}
	req["proxy_protocol"] = 0
	c, err = st.change(req)
	if err != nil || c.rule.ProxyProtocol != 0 || strings.Contains(strings.Join(c.args, " "), "proxy-protocol") || c.confirmed(st) {
		t.Fatal(c, err)
	}
	delete(req, "proxy_protocol")
	req["target"] = "7001"
	c, err = st.change(req)
	if err != nil || c.rule.ProxyProtocol != 1 || !contains(c.args, "--proxy-protocol=1") {
		t.Fatal(c, err)
	}
	for _, bad := range []any{nil, "1", true, -1, 1.5, 3, []any{1}, M{}} {
		req["proxy_protocol"] = bad
		if _, err = st.change(req); err == nil {
			t.Fatalf("accepted version %#v", bad)
		}
	}
	legacy := parseServeState(cfg, snap, serveTestHelp+" --proxy-protocol-test value")
	if legacy.rules[0].Editable || gb(legacy.view(), "proxy_protocol_supported") {
		t.Fatal(legacy.view())
	}
	req = M{"operation": "add", "protocol": "tcp", "port": 9001, "target": "7001", "revision": legacy.revision, "proxy_protocol": 1}
	if _, err = legacy.change(req); err == nil || err.Error() != serveNoProxy {
		t.Fatal(err)
	}
	req["revision"] = st.revision
	for _, protocol := range []string{"http", "https"} {
		req["protocol"] = protocol
		if _, err = st.change(req); err == nil {
			t.Fatal(protocol)
		}
	}
	req["operation"], req["protocol"], req["port"] = "remove", "tcp", 9000
	delete(req, "target")
	if _, err = st.change(req); err == nil {
		t.Fatal("accepted PROXY for off")
	}
	for _, bad := range []any{3, "2", 1.5, nil} {
		gm(gm(cfg, "TCP"), "9000")["ProxyProtocol"] = bad
		if parseServeState(cfg, snap, serveProxyHelp).rules[0].Editable {
			t.Fatal(bad)
		}
	}
}

func TestServeRangeBoundariesAndOverlaps(t *testing.T) {
	s := &Service{state: t.TempDir()}
	snap := serveTestSnapshot()
	cfg := serveTestWeb("router.example.test")
	cfg["AllowFunnel"] = M{"router.example.test:405": true}
	cfg["Foreground"] = M{"tmp": M{"TCP": M{"505": M{"TCPForward": "localhost:600"}}}}
	st := parseServeState(cfg, snap, serveProxyHelp)
	req := M{"operation": "add", "protocol": "https", "port": float64(65528), "port_end": float64(65535), "path": "/app/", "target": "https://[::1]:65528/local/", "revision": st.revision}
	changes, err := s.serveChanges(st, snap, req)
	if err != nil || len(changes) != serveRangeLimit || changes[7].rule.Target != "https://[::1]:65535/local/" || changes[7].rule.Path != "/app/" || req["port"] != float64(65528) {
		t.Fatal(changes, req, err)
	}
	for _, bad := range []any{"65535", 65529.5, 65528, 2, 65536, true, nil} {
		req["port_end"] = bad
		if _, err = s.serveChanges(st, snap, req); err == nil {
			t.Fatal(bad)
		}
	}
	req["protocol"], req["path"], req["target"] = "tcp", "", "65535"
	req["port"], req["port_end"] = 100, 101
	if _, err = s.serveChanges(st, snap, req); err == nil {
		t.Fatal("local target overflows")
	}
	req["target"] = "8080"
	lan := lanServiceConfig{Realm: lanPeerRealm(snap), Rules: []lanServiceRule{relayTestRule()}}
	if err := writeJSON(s.lanServicePath(lan.Realm), lan); err != nil {
		t.Fatal(err)
	}
	req["port"], req["port_end"] = 8442, 8444
	if _, err = s.serveChanges(st, snap, req); err == nil || err.Error() != lanServiceBusy {
		t.Fatal("range missed LAN listener", err)
	}
	for _, test := range [][2]int{{101, 109}, {79, 81}, {404, 406}, {504, 506}, {42586, 42590}} {
		req["port"], req["port_end"] = test[0], test[1]
		if _, err = s.serveChanges(st, snap, req); err == nil {
			t.Fatalf("accepted range %v", test)
		}
	}
	req["operation"] = "update"
	if _, err = s.serveChanges(st, snap, req); err == nil {
		t.Fatal("accepted range update")
	}
	req["operation"], req["service"], req["protocol"], req["proxy_protocol"] = "add", "svc:app", "tls-terminated-tcp", 2
	changes, err = s.serveChanges(st, snap, req)
	if err != nil || len(changes) != 5 || strings.Join(changes[2].args, " ") != "serve --bg --service=svc:app --tls-terminated-tcp=42588 --proxy-protocol=2 tcp://127.0.0.1:8082" {
		t.Fatal(changes, err)
	}
}

func TestServeRangeWebRevision(t *testing.T) {
	snap := serveTestSnapshot()
	before := M{"Services": M{"svc:web": serveTestWeb("web.example.test")}}
	st := parseServeState(before, snap, serveProxyHelp)
	req := M{"operation": "add", "service": "svc:web", "protocol": "http", "port": 80, "path": "/new/", "target": "http://localhost:8100/x/", "revision": st.revision}
	c, err := st.change(req)
	if err != nil {
		t.Fatal(err)
	}
	want := st.addedRevision(c.rule)
	if parseServeState(before, snap, serveProxyHelp).revision != st.revision {
		t.Fatal("preview mutated existing rule")
	}
	handlers := gm(gm(gm(gm(gm(before, "Services"), "svc:web"), "Web"), "web.example.test:80"), "Handlers")
	handlers["/new/"] = M{"Proxy": "http://localhost:8100/x/"}
	after := parseServeState(before, snap, serveProxyHelp)
	if !c.confirmed(after) || want != after.revision {
		t.Fatal(after.view())
	}
	delete(handlers, "/files/")
	if parseServeState(before, snap, serveProxyHelp).revision == want {
		t.Fatal("lost unrelated path")
	}
}

func TestServeRangeCLICheckpoints(t *testing.T) {
	// This stand-in only changes files in a temporary directory. A failed
	// second add may also simulate another administrator changing the first.
	const initial = `{"TCP":{"80":{"TCPForward":"localhost:8000"}}}`
	const router = `{"TCP":{"80":{"TCPForward":"localhost:8000"},"9010":{"TCPForward":"127.0.0.1:7010","ProxyProtocol":2}}}`
	const script = `#!/bin/sh
set -eu
cd "$(dirname "$0")"
case "$*" in
  'status --json') echo '{"Self":{"ID":"123","DNSName":"router.example.test.","Tags":["tag:server"]},"CurrentTailnet":{"MagicDNSSuffix":"example.test"},"BackendState":"Running"}'; exit 0 ;;
  'debug prefs') cat prefs; exit 0 ;;
  'serve --help') echo '` + serveProxyHelp + `' >&2; exit 0 ;;
  'serve status --json') cat config; exit 0 ;;
esac
echo "$*" >> writes
case "$*" in
  'serve --bg --tcp=9010 --proxy-protocol=2 tcp://127.0.0.1:7010')
    echo '` + router + `' > config ;;
  'serve --bg --tcp=9011 --proxy-protocol=2 tcp://127.0.0.1:7011')
    case "$(cat mode)" in
      success) echo '{"TCP":{"80":{"TCPForward":"localhost:8000"},"9010":{"TCPForward":"127.0.0.1:7010","ProxyProtocol":2},"9011":{"TCPForward":"127.0.0.1:7011","ProxyProtocol":2}}}' > config ;;
      race) echo '{"TCP":{"80":{"TCPForward":"localhost:8000"},"9010":{"TCPForward":"localhost:8030"}}}' > config; exit 1 ;;
      *) exit 1 ;;
    esac ;;
  'serve --bg --service=svc:app --tcp=9010 --proxy-protocol=2 tcp://127.0.0.1:7010')
    echo '{"AdvertiseServices":["svc:app"]}' > prefs
    echo '{"TCP":{"80":{"TCPForward":"localhost:8000"}},"Services":{"svc:app":{"TCP":{"9010":{"TCPForward":"127.0.0.1:7010","ProxyProtocol":2}}}}}' > config ;;
  'serve --bg --service=svc:app --tcp=9011 --proxy-protocol=2 tcp://127.0.0.1:7011') exit 1 ;;
  'serve drain svc:app') echo '{}' > prefs ;;
  'serve --bg --service=svc:app --tcp=9010 off'|'serve --bg --tcp=9010 off') echo '` + initial + `' > config ;;
  *) echo unexpected >> writes; exit 1 ;;
esac
`
	for _, mode := range []string{"success", "fail", "race", "named", "no-backup"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			save := func(name, contents string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0700); err != nil {
					t.Fatal(err)
				}
			}
			save("tailscale", script)
			save("mode", mode)
			save("config", initial)
			save("prefs", "{}")
			save("writes", "")
			if mode == "no-backup" {
				save("service-copies", "blocked")
			}
			s := &Service{state: dir, ts: &Tailscale{bin: filepath.Join(dir, "tailscale")}}
			snap, before, err := s.readServe()
			if err != nil {
				t.Fatal(err)
			}
			req := M{"operation": "add", "protocol": "tcp", "port": 9010, "port_end": 9011, "proxy_protocol": 2, "target": "7010", "revision": before.revision}
			if mode == "named" {
				req["service"] = "svc:app"
			}
			record, preview := M{"params": req}, M{}
			if err = s.planServe(req, snap, record, preview); err != nil {
				t.Fatal(err)
			}
			if len(preview["commands"].([][]string)) != 2 || len(preview["changes"].([]M)) != 2 {
				t.Fatal(preview)
			}
			_, applyErr := s.applyServe(record, func(string) {})
			_, after, err := s.readServe()
			if err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(filepath.Join(dir, "writes"))
			writes := string(raw)
			if err != nil || strings.Contains(writes, "unexpected") || (applyErr == nil) != (mode == "success") {
				t.Fatal(writes, err, applyErr)
			}
			switch mode {
			case "no-backup":
				if writes != "" || before.revision != after.revision {
					t.Fatal(writes)
				}
				return
			case "success":
				if len(after.rules) != 3 || strings.Count(writes, "\n") != 2 {
					t.Fatal(writes, after.view())
				}
			case "race":
				if applyErr.Error() != serveRangePartial || strings.Contains(writes, "off") || after.rules[1].Target != "tcp://localhost:8030" {
					t.Fatal(writes, applyErr, after.view())
				}
			default:
				if before.revision != after.revision || !strings.Contains(writes, "--tcp=9010 off") || strings.Contains(writes, "drain") != (mode == "named") {
					t.Fatal(writes, applyErr, after.view())
				}
			}
			copies, err := s.serviceCopies(lanPeerRealm(snap))
			if err != nil || len(copies) != 1 || copies[0].Count != 1 {
				t.Fatal(err, copies)
			}
		})
	}
}
