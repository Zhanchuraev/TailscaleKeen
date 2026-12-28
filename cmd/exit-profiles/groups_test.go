package main

import (
	"strings"
	"testing"
)

func TestGroupForwardingAndBackup(t *testing.T) {
	text := strings.Replace(sample, `"client":`, `"backup":"100.64.0.6","members":["192.168.10.29"],"client":`, 1)
	c, e := readConfig(strings.NewReader(text))
	if e != nil {
		t.Fatal(e)
	}
	p := c.Profiles[0]
	if p.alternate(p.Exit).String() != "100.64.0.6" || p.alternate(p.Backup) != p.Exit {
		t.Fatal("wrong fallback")
	}
	n := 0
	for _, cmd := range filter(p) {
		s := strings.Join(cmd, " ")
		if strings.Contains(s, "192.168.10.29 ") {
			n++
		}
		if strings.Contains(s, "192.168.10.21 ") {
			t.Fatal("crossed groups")
		}
	}
	if n != 3 {
		t.Fatal("group admission, return traffic or NAT missing")
	}
	for _, bad := range []string{"192.168.10.20", "192.168.10.21", "192.168.10.241", "192.168.20.8"} {
		if _, e := readConfig(strings.NewReader(strings.Replace(text, "192.168.10.29", bad, 1))); e == nil {
			t.Fatal("bad member", bad)
		}
	}
	if _, e := readConfig(strings.NewReader(strings.Replace(text, "100.64.0.6", "100.64.0.2", 1))); e == nil {
		t.Fatal("redundant fallback")
	}
}
