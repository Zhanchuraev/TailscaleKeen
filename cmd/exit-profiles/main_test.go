package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sample = `{"interface":"enp2s0","lan":"192.168.10.0/24","server":"https://control.example","router":"192.168.10.1","profiles":[{"client":"192.168.10.20","gateway":"192.168.10.240","exit":"100.64.0.2"},{"client":"192.168.10.21","gateway":"192.168.10.241","exit":"100.64.0.3"}]}`

func TestPlan(t *testing.T) {
	c, e := readConfig(strings.NewReader(sample))
	if e != nil {
		t.Fatal(e)
	}
	if len(c.Profiles) != 2 || c.Profiles[0].name() == c.Profiles[1].name() {
		t.Fatal("shared namespace")
	}
	for _, tc := range [][2]string{{"enp2s0", "-foo"}, {"enp2s0", "eth0;bad"}, {"192.168.10.0/24", "192.168.10.1/24"}, {"192.168.10.21", "192.168.10.20"}, {"192.168.10.21", "192.168.10.241"}, {"192.168.10.241", "192.168.10.255"}, {"192.168.10.241", "192.168.10.1"}, {"192.168.10.240", "192.168.11.240"}, {"100.64.0.2", "1.1.1.1"}, {"https://control.example", "https://u:s@control.example"}, {"https://control.example", "http://control.example"}, {"https://control.example", "https://control.example/api/key"}, {"interface", "token"}} {
		if _, e := readConfig(strings.NewReader(strings.Replace(sample, tc[0], tc[1], 1))); e == nil {
			t.Errorf("accepted %v", tc)
		}
	}
	f := filepath.Join(t.TempDir(), "plan.json")
	if e := os.WriteFile(f, []byte(sample), 0600); e != nil {
		t.Fatal(e)
	}
	if execute([]string{"check", f}) != nil || execute([]string{"run", f}) == nil || execute([]string{"run", f, "192.168.10.9"}) == nil {
		t.Fatal("explicit selection required")
	}
}

func TestGatewayPreflightUsesValidatedPlan(t *testing.T) {
	f := filepath.Join(t.TempDir(), "plan.json")
	if e := os.WriteFile(f, []byte(strings.Replace(sample, "enp2s0", "lo", 1)), 0600); e != nil {
		t.Fatal(e)
	}
	if e := execute([]string{"preflight", f}); e == nil || !strings.Contains(e.Error(), "wired LAN interface") {
		t.Fatal(e)
	}
	if e := execute([]string{"preflight", f, "192.168.10.240"}); e == nil || !strings.Contains(e.Error(), "usage:") {
		t.Fatal(e)
	}
}

func TestAllGatewaysPreflight(t *testing.T) {
	c, err := readConfig(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	c.Profiles = append(c.Profiles[:1], c.Profiles[0])
	calls := 0
	err = checkPlan(c, func(c config, p profile) error {
		calls++
		if calls == 2 {
			return os.ErrExist
		}
		return nil
	})
	if calls != 2 || err == nil || !strings.Contains(err.Error(), c.Profiles[1].Gateway.String()) {
		t.Fatal(calls, err)
	}
}
