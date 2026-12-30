package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tailscalekeen/internal/pathreport"
)

func TestAgentOnlyPairedReports(t *testing.T) {
	pub, key, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	f := filepath.Join(t.TempDir(), "agents")
	trust := M{"control": "https://control.test", "reader": "home", "agents": []M{{"source": "a", "key": hex.EncodeToString(pub), "targets": []string{"b", "home"}}}}
	if e = os.WriteFile(f, jsonBytes(trust), 0600); e != nil {
		t.Fatal(e)
	}
	peer := func(id, ip string) M { return M{"ID": id, "Online": true, "TailscaleIPs": []string{ip}} }
	snap := M{"online": true, "backend_state": "Running", "monitor_epoch": "ok", "self": peer("home", "100.64.0.1"), "prefs": M{"ControlURL": "https://control.test"}, "peers": []M{peer("a", "100.64.0.2"), peer("b", "100.64.0.3"), peer("c", "100.64.0.4")}}
	v := pathreport.Sample{Source: "a", SourceIP: "100.64.0.2", Target: "b", TargetIP: "100.64.0.3", At: 123456, Path: "derp", Micros: 10500}
	check := func(s pathreport.Sample, ok bool) {
		t.Helper()
		r, e := pathreport.Sign(key, s)
		if e != nil {
			t.Fatal(e)
		}
		raw := string(jsonBytes(r))
		got, e := checkPathAgent(f, snap, "ok", raw, 123456)
		if ok != (e == nil) || ok && got != s {
			t.Fatalf("expected %v got %+v %v", ok, got, e)
		}
		if _, e = checkPathAgent(f, snap, "stale", raw, 123456); e == nil {
			t.Fatal("changed epoch")
		}
		if _, e = checkPathAgent(f, snap, "ok", strings.Replace(raw, "derp", "direct", 1), 123456); e == nil {
			t.Fatal("tamper")
		}
	}
	check(v, true)
	s := v
	s.Target = "home"
	s.TargetIP = "100.64.0.1"
	check(s, true)
	s = v
	s.Target = "c"
	s.TargetIP = "100.64.0.4"
	check(s, false)
	s = v
	s.TargetIP = "100.64.0.4"
	check(s, false)
	s = v
	s.At -= 901
	check(s, false)
	s = v
	s.At += 31
	check(s, false)
	if os.Chmod(f, 0644) != nil {
		t.Fatal("chmod")
	}
	check(v, false)
}
