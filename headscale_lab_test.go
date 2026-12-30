//go:build linux && headscale_lab

package main

// Invoked only inside the disposable namespaces created by tests/headscale-lab.sh.
import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestIsolatedHeadscale(t *testing.T) {
	step := os.Getenv("TSK_LAB_STAGE")
	wd, _ := os.Getwd()
	if step == "" || wd != "/run/task" {
		t.Skip("isolated network required")
	}
	if _, err := os.Stat("/run/task/hs.sock"); err != nil {
		t.Fatal(err)
	}
	s := NewService("/run/task/panel-" + step)
	s.ts.bin = "/usr/bin/tailscale"
	s.tun = "opkgtun0"
	snap, err := s.ts.snapshot(true)
	if err != nil || gs(gm(snap, "prefs"), "ControlURL") != "https://coord.lab.test:8443" || len(peersOf(snap)) != 3 {
		t.Fatal("unexpected lab network")
	}
	switch step {
	case "start", "traffic", "stop":
		view, e := s.peerRelayView()
		if e != nil || !gb(view, "supported") {
			t.Fatal("relay view", e)
		}
		if step == "traffic" {
			b := gm(view, "traffic")["bytes"]
			if !gb(view, "active") || view["sessions"] != 1 || b == nil || b == uint64(0) {
				t.Fatalf("bad session stats %v %v", view["sessions"], b)
			}
			t.Log("session bytes", b, "counters", view["metrics"])
			return
		}
		req := M{"action": "inspect", "epoch": view["epoch"], "revision": view["revision"]}
		check, e := s.peerRelayApply(req)
		if e != nil {
			t.Fatal(e)
		}
		ids := strList(check["allowed"])
		if len(ids) != 3 {
			t.Fatal("effective grants", len(ids))
		}
		req["action"] = "apply"
		req["confirm"] = true
		req["port"] = 44000
		req["ids"] = ids
		if step == "stop" {
			req["ids"] = []string{}
			req["port"] = relayOff
		}
		out, e := s.peerRelayApply(req)
		if e != nil || gb(out, "active") != (step == "start") {
			t.Fatal("relay change", e)
		}
		t.Log("verified relay", step)
	case "switch", "rollback":
		deadline := time.Now().Add(7 * time.Second)
		for !exitReady(snap) || !gb(exitPeer(snap, exitSelected(snap)), "Online") {
			if time.Now().After(deadline) {
				t.Fatalf("initial exit not ready %v", snap["exit_status"])
			}
			time.Sleep(200 * time.Millisecond)
			snap, err = s.ts.snapshot(true)
			if err != nil {
				t.Fatal(err)
			}
		}
		primary := exitSelected(snap)
		backup := ""
		for _, p := range peersOf(snap) {
			if idOf(p) != primary && gb(p, "ExitNodeOption") {
				backup = idOf(p)
			}
		}
		cfg, e := s.exitChoice(M{"enabled": true, "smart": true, "primary": primary, "backups": []any{backup}, "auto_return": false, "revision": policyRevision(readJSON(s.exitPath()))}, snap)
		if e != nil || primary == "" || backup == "" {
			t.Fatal("setup", e)
		}
		if e = writeJSON(s.exitPath(), cfg); e != nil {
			t.Fatal(e)
		}
		// The test HTTP service is reachable only through the two lab exits.
		// Shorten the one-minute gaps. Measure every TSMP and HTTP probe on the wire.
		client := http.Client{Timeout: 1200 * time.Millisecond, Transport: &http.Transport{DisableKeepAlives: true}}
		probe := func(ctx context.Context) string {
			req, _ := http.NewRequestWithContext(ctx, "GET", "http://198.51.100.77:8888/", nil)
			resp, e := client.Do(req)
			if e != nil {
				return "failed"
			}
			defer resp.Body.Close()
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 50))
			if strings.TrimSpace(string(b)) == "172.24.4.2" && resp.StatusCode == 200 {
				return "ok"
			}
			return "failed"
		}
		for i := 0; i < 4; i++ {
			if i > 0 {
				time.Sleep(350 * time.Millisecond)
			}
			s.exit.mu.Lock()
			s.exit.ranking.at = s.exit.ranking.at.Add(-time.Minute)
			for id, v := range s.exit.ranking.windows {
				v.at = v.at.Add(-time.Minute)
				s.exit.ranking.windows[id] = v
			}
			s.exit.mu.Unlock()
			_, e := s.sampleExit(t.Context(), "", "", true, probe)
			if e != nil {
				a, _ := s.ts.snapshot(true)
				c := readJSON(s.exitPath())
				t.Fatalf("sample %d: %v ready=%t expected=%q selected=%q realmOK=%t status=%v", i+1, e, exitReady(a), exitExpected(c), exitSelected(a), gs(c, "realm") == lanPeerRealm(a), a["exit_status"])
			}
			now, e := s.ts.snapshot(true)
			if e != nil {
				t.Fatal(e)
			}
			want := primary
			if i >= 2 && (step == "switch" || i == 2) {
				want = backup
			}
			if exitSelected(now) != want {
				t.Fatalf("sample %d, original=%t wantOriginal=%t", i+1, exitSelected(now) == primary, want == primary)
			}
			// A freshly selected exit can still be offline in ExitNodeStatus
			// until the local backend has finished connecting to the peer.
			deadline := time.Now().Add(5 * time.Second)
			for !exitReady(now) || !gb(exitPeer(now, want), "Online") {
				if time.Now().After(deadline) {
					t.Fatalf("exit not ready after sample %d: %v peer=%v", i+1, now["exit_status"], pick(exitPeer(now, want), []string{"ID", "Online", "ExitNode", "ExitNodeOption"}))
				}

				time.Sleep(300 * time.Millisecond)
				now, e = s.ts.snapshot(true)
				if e != nil || exitSelected(now) != want {
					t.Fatal("exit changed while waiting", e)
				}
			}
		}
		if gs(readJSON(s.exitPath()), "trial_from") != "" {
			t.Fatal("unconfirmed")
		}
		t.Log("verified", step, "after 3 consecutive failures")
	case "ha-before", "ha-after":
		var first, second string
		for _, p := range peersOf(snap) {
			switch diagnosticIP(p).String() {
			case "100.64.0.3":
				first = idOf(p)
			case "100.64.0.4":
				second = idOf(p)
			}
		}
		r := subnetHARule{"10.96.5.0/24", first, second, "10.96.5.9", true, 0}
		v := r.inspect(snap, s.monitorRoutes(snap))
		if v.State != map[string]string{"ha-before": "primary", "ha-after": "backup"}[step] {
			t.Fatal("owner", v.State, v.Issues)
		}
		if got := s.monitor.ha.probe(t.Context(), s, snap, v); got != "echo" {
			t.Fatal("LAN echo", got)
		}
		t.Log("verified LAN via", v.State)
	default:
		t.Fatal("unknown lab step")
	}
}
