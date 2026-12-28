package main

import (
	"strings"
	"testing"
)

func TestForwardingScope(t *testing.T) {
	c, e := readConfig(strings.NewReader(sample))
	if e != nil {
		t.Fatal(e)
	}
	f := filter(c.Profiles[0])
	if strings.Join(f[0], " ") != "iptables -P FORWARD DROP" || strings.Join(f[1], " ") != "iptables -A FORWARD -j DROP" {
		t.Fatal("initial forwarding open")
	}
	for _, cmd := range f {
		s := strings.Join(cmd, " ")
		if strings.HasSuffix(s, " ACCEPT") && !(strings.Contains(s, "-i lan0 -o tsk0 -s 192.168.10.20 ") || strings.Contains(s, "-i tsk0 -o lan0 -d 192.168.10.20 -m conntrack --ctstate ESTABLISHED,RELATED ")) {
			t.Fatal(s)
		}
		if strings.Contains(s, "MASQUERADE") && !strings.Contains(s, "-s 192.168.10.20 -o tsk0 ") {
			t.Fatal(s)
		}
	}
}
