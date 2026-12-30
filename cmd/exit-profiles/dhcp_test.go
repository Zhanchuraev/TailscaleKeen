package main

import (
	"strings"
	"testing"
)

func TestDHCPGroups(t *testing.T) {
	c, e := readConfig(strings.NewReader(`{"interface":"eth0","lan":"192.168.10.0/24","router":"192.168.10.1","profiles":[{"client":"192.168.10.20","members":["192.168.10.21"],"gateway":"192.168.10.240","exit":"100.80.0.1"},{"client":"192.168.10.22","gateway":"192.168.10.241","exit":"100.80.0.2"}]}`))
	if e != nil {
		t.Fatal(e)
	}
	text := "192.168.10.20 02:00:00:00:00:01\n192.168.10.21 02:00:00:00:00:02\n192.168.10.22 02:00:00:00:00:03"
	s, e := dhcpConfig(c, strings.NewReader(text))
	if e != nil || strings.Count(s, "set:tsk-c0a80af0") != 2 || !strings.Contains(s, "dhcp-option=tag:tsk-c0a80af1,option:router,192.168.10.241\n") {
		t.Fatal(s, e)
	}
	for _, bad := range []string{"", text + "\n" + text, text + "\n192.168.10.23 02:00:00:00:00:04", strings.Replace(text, "02:00", "03:00", 1), strings.Replace(text, ":02\n", ":01\n", 1), text + ",other"} {
		if _, e = dhcpConfig(c, strings.NewReader(bad)); e == nil {
			t.Fatal("accepted invalid mapping")
		}
	}
}
