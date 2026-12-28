//go:build linux

package main

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

const choiceTestPrefix = "192.168.201.0/24"
const choiceTestIP = "192.168.201.9"

func TestPathChoiceRestrictions(t *testing.T) {
	for _, raw := range []string{"0.0.0.0/0", "1.1.1.1/32", "100.64.0.1/32", "192.168.0.0/15", "10.0.1.1/24", "fc00::/64", "10.0.0.0/24 dev lo"} {
		if choicePrefix(raw) || len(choiceSelector(raw, "ts")) > 0 {
			t.Fatal(raw)
		}
	}
	for _, raw := range []string{"192.168.201.0", "192.168.201.255", "192.168.202.14", "127.0.0.1", "-Ilo", "::1"} {
		if choiceTarget(choiceTestPrefix, raw) {
			t.Fatal(raw)
		}
	}
	for _, a := range []struct{ ts, zt, want string }{
		{"10.0.0.0/24 dev opkgtun0", "10.0.0.0/24 dev zt0", ""},
		{"10.0.0.0/24 dev opkgtun0", "10.0.0.0/25 dev zt0", "narrow"},
		{"10.0.0.0/25 dev opkgtun0", "10.0.0.0/24 dev zt0", "narrow"},
		{"10.0.0.0/24 dev opkgtun0", "10.0.0.0/24 dev zt0\n10.0.0.0/16 dev br1", "local"},
		{"10.0.0.0/24 dev opkgtun0", "10.0.0.0/24 dev zt0\n10.0.0.0/25 dev eth0", "ambiguous"},
		{"10.0.0.0/24 dev opkgtun0", "10.0.0.0/24 dev zt0\n10.0.0.0/24 dev zt1", "ambiguous"},
		{"10.0.0.0/24 dev opkgtun0", "10.0.0.0/24 dev zt0 linkdown", "ambiguous"},
		{"2001:db8::/64 dev opkgtun0", "2001:db8::/64 dev zt0", "scope"},
	} {
		v := &choiceScan{eligible: map[string]string{}, tun: "opkgtun0"}
		v.collect(a.ts, a.zt, strings.Contains(a.ts, ":"))
		if a.want == "narrow" {
			if len(v.rows) != 1 || v.rows[0].Reason != "" || v.rows[0].Scope != "10.0.0.0/25" || len(v.eligible) > 0 || len(v.nested) != 1 {
				t.Fatal(v.rows)
			}
			continue
		}
		if len(v.rows) != 1 || v.rows[0].Reason != a.want || (len(v.eligible) > 0) != (a.want == "") {
			t.Fatalf("%v: %v", a, v.rows)
		}
	}
}
func TestPathChoiceLifecycle(t *testing.T) {
	t.Run("ipv4", func(t *testing.T) { checkChoiceLifecycle(t, choiceTestPrefix, choiceTestIP, "-4", "ping", "23") })
	t.Run("ipv6", func(t *testing.T) { checkChoiceLifecycle(t, "fd12:cafe:1::/64", "fd12:cafe:1::9", "-6", "ping6", "63") })
}

func checkChoiceLifecycle(t *testing.T, prefix, host, family, ping, limit string) {
	s := NewService(t.TempDir())
	live := ""
	hostUp, routeUp := true, true
	control := "https://test"
	s.pathChoice.snapshot = func() (M, error) {
		return M{"backend_state": "Running", "online": true, "prefs": M{"ControlURL": control, "RouteAll": true}, "self": M{"ID": "self"}}, nil
	}
	s.pathChoice.run = func(ctx context.Context, args ...string) (string, error) {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		switch strings.Join(args, " ") {
		case "ip " + family + " route show table main":
			if routeUp {
				return prefix + " dev zt0\n", nil
			}
			return "", nil
		case "ip " + family + " route show table 52":
			return prefix + " dev opkgtun0\n", nil
		case "ip -6 route show table 52", "ip -6 route show table main", "ip -4 route show table 52", "ip -4 route show table main":
			return "", nil
		case "ip " + family + " rule show":
			return "0: from all lookup local\n" + live, nil
		case "ip -4 rule show":
			return "0: from all lookup local\n", nil
		case "ip " + family + " route get " + host:
			if strings.Contains(live, "lookup 52") {
				return host + " dev opkgtun0", nil
			}
			return host + " dev zt0", nil
		case ping + " -n -c 1 -W 1 " + host:
			if hostUp {
				return "", nil
			}
			return "", fmt.Errorf("offline")
		}
		for _, mode := range []string{"ts", "zt"} {
			for _, op := range []string{"add", "del"} {
				expected := append([]string{"ip", family, "rule", op}, choiceSelector(prefix, mode)...)
				if strings.Join(args, " ") != strings.Join(expected, " ") {
					continue
				}
				rule := "6: from all to " + prefix + " fwmark 0 iif lo lookup " + nativeWord(args, "lookup") + " suppress_prefixlength " + limit + "\n"
				if op == "add" && live == "" {
					live = rule
					return "", nil
				}
				if op == "del" && live == rule {
					live = ""
					return "", nil
				}
			}
		}
		t.Fatalf("unexpected command %v with %q", args, live)
		return "", nil
	}
	r := httptest.NewRequest("POST", "/api/path-choice", nil)
	r.Header.Set("X-CSRF-Token", "test")
	call := func(body M, success bool) M {
		t.Helper()
		v, e := s.pathChoiceRequest(r, body)
		if (e == nil) != success {
			t.Fatalf("%v -> %v, %v", body, v, e)
		}
		return v
	}
	view := func() M { return call(M{"action": "view"}, true) }
	preview := func(mode string) M {
		return call(M{"action": "preview", "prefix": prefix, "mode": mode, "target": host, "revision": view()["revision"]}, true)
	}
	trial := func(mode string) M {
		ticket := preview(mode)["ticket"]
		call(M{"action": "try", "ticket": ticket}, true)
		call(M{"action": "try", "ticket": ticket}, false)
		return gm(view(), "trial")
	}
	poll := func() {
		t.Helper()
		s.pathChoice.nextCheck = time.Time{}
		if e := s.pollPathChoices(false); e != nil {
			t.Fatal(e)
		}
	}
	ticket := preview("ts")["ticket"]
	if _, e := os.Stat(s.choiceFile()); !os.IsNotExist(e) || live != "" {
		t.Fatal("preview mutated state")
	}
	live = "6: from all lookup 101\n"
	call(M{"action": "try", "ticket": ticket}, false)
	if v := view(); family == "-4" && gs(v, "blocked") != "path_busy" || family == "-6" && v["rows"].([]choiceRow)[0].Reason != "path_reserved" {
		t.Fatal("ignored owner")
	}
	live = ""
	x := trial("ts")
	if !strings.Contains(live, "lookup 52") {
		t.Fatal(live)
	}
	r.Header.Set("X-CSRF-Token", "other")
	call(M{"action": "confirm", "id": x["id"]}, false)
	r.Header.Set("X-CSRF-Token", "test")
	call(M{"action": "confirm", "id": x["id"]}, true)
	prior := live
	if view()["saved"] != 1 {
		t.Fatal("no saved priority")
	}
	for _, cause := range []string{"timeout", "lost", "restart", "cancel", "auto"} {
		mode := "zt"
		if cause == "auto" {
			mode = "auto"
		}
		x = trial(mode)
		if live == prior {
			t.Fatal("no trial", cause)
		}
		switch cause {
		case "timeout":
			s.pathChoice.started = time.Now().Add(-time.Minute)
		case "lost":
			hostUp = false
		case "restart":
			s.pathChoice.trial = ""
		default:
			call(M{"action": "cancel", "id": x["id"]}, true)
		}
		poll()
		hostUp = true
		if live != prior || view()["trial"] != nil {
			t.Fatal("rollback failed", cause, live)
		}
	}
	control = "https://other"
	poll()
	if live != "" || gs(view(), "blocked") != "path_realm" {
		t.Fatal("profile mismatch")
	}
	control = "https://test"
	poll()
	if live != prior {
		t.Fatal("preference not restored")
	}
	if err := s.pollPathChoices(true); err != nil || live != "" {
		t.Fatal("shutdown", err)
	}
	s.pathChoice.stopping = false
	routeUp = false
	poll()
	call(M{"action": "forget", "prefix": prefix, "revision": view()["revision"]}, true)
	if view()["saved"] != 0 {
		t.Fatal("inactive preference retained")
	}
}

func TestPathChoiceReservedDestinations(t *testing.T) {
	for _, tc := range []struct {
		line              string
		foreign, excluded bool
	}{
		{"from all to 192.168.201.8 lookup 1515", false, true},
		{"from all to 192.168.0.0/16 lookup 1515", false, true},
		{"from all to 192.168.201.0/24 lookup 123", false, true},
		{"from all to 192.168.200.0/24 lookup 123", false, false},
		{"from all to 192.168.202.2 lookup 1515", false, false},
		{"from all to 0.0.0.0/0 lookup 1515", true, false},
		{"from all lookup 1515", true, false},
		{"not from all to 192.168.200.8 lookup 1515", true, false},
		{"from all to bad lookup 1515", true, false},
		{"from all to 192.168.200.8 blackhole", true, false},
	} {
		l := choiceRules("6: " + tc.line + "\n")
		v := &choiceScan{eligible: map[string]string{choiceTestPrefix: "zt0"}, rows: []choiceRow{{TS: choiceTestPrefix, ZT: choiceTestPrefix, Device: "zt0"}}}
		l.excludeReserved(v)
		if l.occupied(nil) != tc.foreign || (len(v.eligible) == 0) != tc.excluded || (v.rows[0].Reason == "path_reserved") != tc.excluded || len(l.entries) != 0 {
			t.Error(tc)
		}
	}
}
