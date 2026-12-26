//go:build linux

package main

import (
	"context"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

// Run only via exec as PID 1 inside an empty network namespace. The normal
// package test suite neither needs CAP_NET_ADMIN nor touches the host RPDB.
func TestPathChoiceKernel(t *testing.T) {
	if os.Getenv("TSK_CHOICE_NETNS") != "1" {
		t.Skip("requires disposable test namespace")
	}
	if os.Geteuid() != 0 || os.Getpid() != 1 || os.Getenv("TMPDIR") != "/run" {
		t.Fatal("requires isolated PID 1, root and TMPDIR=/run")
	}
	links, e := net.Interfaces()
	if e != nil || len(links) != 1 || links[0].Name != "lo" {
		t.Fatal("not an empty namespace")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	run := func(command string) string {
		t.Helper()
		text, e := choiceExec(ctx, strings.Fields(command)...)
		if e != nil {
			t.Fatal(command, e)
		}
		return text
	}
	const dst = "192.168.201.0/24"
	const target = "192.168.201.9"
	for i, n := range []string{"opkgtun0", "zt0"} {
		run("ip link add " + n + " type dummy")
		run("ip link set " + n + " up")
		run("ip addr add " + []string{"192.0.2.1/32", "192.0.2.2/32"}[i] + " dev " + n)
	}
	run("ip route add " + dst + " dev zt0 table main")
	run("ip route add " + dst + " dev opkgtun0 table 52")
	run("ip -4 rule add pref 6 to 192.168.211.5 lookup 1515")
	start := run("ip -4 rule show")
	v := &choiceScan{eligible: map[string]string{}, realm: "fixture", tun: "opkgtun0"}
	v.collect(run("ip -4 route show table 52"), run("ip -4 route show table main"), false)
	if v.eligible[dst] != "zt0" {
		t.Fatal("missing route", v.rows)
	}
	s := NewService(t.TempDir())
	cfg := &choiceState{Saved: map[string]choicePreference{}, Owned: map[string]string{}, Realm: v.realm}
	for _, mode := range []string{"ts", "zt", "ts", "auto"} {
		if mode == "auto" {
			delete(cfg.Saved, dst)
		} else {
			cfg.Saved[dst] = choicePreference{mode, "zt0"}
		}
		if err := s.reconcileChoices(ctx, cfg, v); err != nil {
			t.Fatalf("%s: %v; %s", mode, err, run("ip -4 rule show"))
		}
		expected := "zt0"
		if mode == "ts" {
			expected = "opkgtun0"
		}
		if got := choiceDevice(ctx, choiceExec, target); got != expected {
			t.Fatalf("%s: path %s, expected %s", mode, got, expected)
		}
		if !strings.Contains(run("ip -4 route get "+target+" mark 123"), "dev zt0") {
			t.Fatal("marked traffic redirected")
		}
		t.Log(mode, expected)
	}
	if start != run("ip -4 rule show") {
		t.Fatal("rule left behind")
	}
}
