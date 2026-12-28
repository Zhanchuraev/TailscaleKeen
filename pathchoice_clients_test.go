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

func TestPathChoiceClientLifecycle(t *testing.T) {
	const parent = "192.168.0.0/16"
	for _, tc := range []struct{ name, ts, zt string }{
		{"exact", choiceTestPrefix, choiceTestPrefix},
		{"ts_parent", parent, choiceTestPrefix},
		{"zt_parent", choiceTestPrefix, parent},
	} {
		t.Run(tc.name, func(t *testing.T) { checkChoiceClient(t, tc.ts, tc.zt) })
	}
}
func checkChoiceClient(t *testing.T, ts, zt string) {
	s := NewService(t.TempDir())
	const ip = "192.168.10.8"
	const mac = "02:00:00:00:00:08"
	const row = ip + " " + mac
	c := M{"mode": "selected", "bridges": []string{"br0"}, "device_bridges": M{row: "br0"}, "devices": []string{row}, "grants": M{row: []string{ts}}, "subnets": []string{ts}, "limits": M{row: M{"protocol": "tcp", "ports": "443"}}}
	writeTestJSON(t, s.state+"/lan-access.json", c)
	key := choiceKey(choiceTestPrefix, ip, "br0")
	var live, filter string
	tsOK, ztOK := true, true
	s.pathChoice.snapshot = func() (M, error) {
		return M{"backend_state": "Running", "online": true, "prefs": M{"ControlURL": "https://test", "RouteAll": true}, "self": M{"ID": "self"}}, nil
	}
	s.pathChoice.applyFilter = func(body string, check bool) error {
		if !check {
			filter = body
		}
		return nil
	}
	s.pathChoice.run = func(ctx context.Context, a ...string) (string, error) {
		cmd := strings.Join(a, " ")
		switch cmd {
		case "ip -4 route show table main":
			return zt + " dev zt0", nil
		case "ip -4 route show table 52":
			return ts + " dev opkgtun0", nil
		case "ip -6 route show table main", "ip -6 route show table 52":
			return "", nil
		case "ip -4 rule show":
			return "0: from all lookup local\n" + live, nil
		case "ip -4 route get " + choiceTestIP + " from " + ip + " iif br0":
			if strings.Contains(live, "lookup main") {
				return "dev zt0", nil
			}
			return "dev opkgtun0", nil
		case "ping -n -c 1 -W 1 -I opkgtun0 " + choiceTestIP, "ping -n -c 1 -W 1 -I zt0 " + choiceTestIP:
			if a[7] == "zt0" && ztOK || a[7] == "opkgtun0" && tsOK {
				return "", nil
			}
			return "", fmt.Errorf("offline")
		}
		for _, mode := range []string{"ts", "zt"} {
			width := "23"
			if mode == "ts" && ts != choiceTestPrefix || mode == "zt" && zt != choiceTestPrefix {
				mode += "/16"
				width = "15"
			}
			for _, op := range []string{"add", "del"} {
				expected := append([]string{"ip", "-4", "rule", op}, choiceSelector(key, mode)...)
				if cmd != strings.Join(expected, " ") {
					continue
				}
				rule := "6: from " + ip + " to " + choiceTestPrefix + " iif br0 fwmark 0 lookup " + nativeWord(a, "lookup") + " suppress_prefixlength " + width + "\n"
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
		t.Errorf("unknown command %q", cmd)
		return "", fmt.Errorf("unexpected")
	}
	req := httptest.NewRequest("POST", "/api/path-choice", nil)
	req.Header.Set("X-CSRF-Token", "test")
	call := func(m M, ok bool) M {
		t.Helper()
		v, e := s.pathChoiceRequest(req, m)
		if (e == nil) != ok {
			t.Fatalf("%v got %v / %v", m, v, e)
		}
		return v
	}
	view := func() M { return call(M{"action": "view"}, true) }
	preview := func(mode, k string, ok bool) M {
		return call(M{"action": "preview_lan", "clients": []string{k}, "mode": mode, "prefix": choiceTestPrefix, "target": choiceTestIP, "failover": true, "revision": view()["revision"]}, ok)
	}
	poll := func() {
		t.Helper()
		s.pathChoice.nextCheck = time.Time{}
		if e := s.pollPathChoices(false); e != nil {
			t.Fatal(e)
		}
	}
	preview("ts", choiceKey(choiceTestPrefix, "192.168.10.9", "br0"), false)
	ztOK = false
	preview("ts", key, false)
	ztOK = true
	first := preview("ts", key, true)
	if _, e := os.Stat(s.choiceFile()); !os.IsNotExist(e) || live != "" || filter != "" {
		t.Fatal("preview mutated state")
	}
	call(M{"action": "try", "ticket": first["ticket"]}, true)
	call(M{"action": "confirm", "id": gm(view(), "trial")["id"]}, true)
	if !strings.Contains(live, "lookup 52") {
		t.Fatal(live)
	}
	tsOK = false
	poll()
	if !strings.Contains(live, "lookup 52") {
		t.Fatal("flapped on one lost ping")
	}
	ztOK = false
	poll()
	if !strings.Contains(live, "lookup 52") {
		t.Fatal("switched to a dead backup")
	}
	ztOK = true
	poll()
	if !strings.Contains(live, "lookup main") || !strings.Contains(filter, "-o zt0 -s "+ip+" -d "+choiceTestPrefix) || !strings.Contains(filter, "--mac-source "+mac) || !strings.Contains(filter, "--dport 443") || !strings.Contains(filter, "-j RETURN") {
		t.Fatal(live, filter)
	}
	tsOK = true
	poll()
	poll()
	if !strings.Contains(live, "lookup 52") || strings.Contains(filter, "-o zt0") {
		t.Fatal("failed to restore primary", live, filter)
	}
	second := preview("zt", key, true)
	call(M{"action": "try", "ticket": second["ticket"]}, true)
	if !strings.Contains(live, "lookup main") {
		t.Fatal(live)
	}
	s.pathChoice.started = time.Now().Add(-time.Minute)
	poll()
	if !strings.Contains(live, "lookup 52") || strings.Contains(filter, "-o zt0") {
		t.Fatal("failed to restore trial", live, filter)
	}
	c["device_modes"] = M{row: "deny"}
	writeTestJSON(t, s.state+"/lan-access.json", c)
	poll()
	if live != "" || gs(gm(view(), "inactive"), key) != "ts" {
		t.Fatal("revoked client was retained", live)
	}
}
func TestPathChoiceUntrustedLANSelector(t *testing.T) {
	for _, key := range []string{choiceTestPrefix + "|all|br0", choiceTestPrefix + "|192.168.1.1|lo", choiceTestPrefix + "|192.168.1.1|br+", choiceTestPrefix + "|192.168.1.1|br1|extra"} {
		if choiceSelector(key, "zt") != nil {
			t.Fatal(key)
		}
	}
	l := choiceRules("6: from 192.168.1.0/24 to " + choiceTestPrefix + " iif br0 fwmark 0 lookup main suppress_prefixlength 23")
	if !l.foreign || len(l.entries) != 0 {
		t.Fatal(l)
	}
}
