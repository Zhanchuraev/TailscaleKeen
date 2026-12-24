//go:build linux

package main

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// Only NDMC and peer identity are simulated. The listeners, ingress and
// egress socket controls, neighbor discovery and TCP traffic use Linux.
func TestLANRelayPacketNamespace(t *testing.T) {
	role := os.Getenv("TSK_RELAY_ROLE")
	if os.Getenv("TSK_PACKET_NAMESPACE") != "1" || role == "" {
		t.Skip("requires tests/lan-netns.sh")
	}
	const state = "/run/tailscalekeen-test"
	if _, err := os.Stat(state + "/.packet-namespace"); err != nil {
		t.Fatal("missing private namespace marker")
	}
	switch role {
	case "device":
		ln, err := net.Listen("tcp4", "192.168.10.8:443")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		if err := os.WriteFile(state+"/relay.ready", nil, 0600); err != nil {
			t.Fatal(err)
		}
		ln.(*net.TCPListener).SetDeadline(time.Now().Add(20 * time.Second))
		c, err := ln.Accept()
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		if ip, _, _ := net.SplitHostPort(c.RemoteAddr().String()); ip != "192.168.10.1" {
			t.Fatalf("unexpected LAN source %q", ip)
		}
		c.SetDeadline(time.Now().Add(5 * time.Second))
		var request [4]byte
		if _, err := io.ReadFull(c, request[:]); err != nil || string(request[:]) != "ping" {
			t.Fatalf("request %q: %v", request, err)
		}
		if _, err := io.WriteString(c, "pong"); err != nil {
			t.Fatal(err)
		}
		return
	case "peer":
		// Both calls must complete the TCP handshake. A failure to reach
		// the listener cannot count as a successful denial.
		for _, ip := range []string{"100.64.0.10", "100.64.0.9"} {
			d := net.Dialer{Timeout: 3 * time.Second, LocalAddr: &net.TCPAddr{IP: net.ParseIP(ip)}}
			c, err := d.DialContext(t.Context(), "tcp4", "100.64.0.1:8443")
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			c.SetDeadline(time.Now().Add(5 * time.Second))
			var reply [4]byte
			if ip == "100.64.0.10" {
				if n, err := c.Read(reply[:]); n != 0 || !(errors.Is(err, io.EOF) || errors.Is(err, syscall.ECONNRESET)) {
					t.Fatalf("unlisted peer was not disconnected: %d bytes, %v", n, err)
				}
				continue
			}
			if _, err := io.WriteString(c, "ping"); err != nil {
				t.Fatal(err)
			}
			if _, err := io.ReadFull(c, reply[:]); err != nil || string(reply[:]) != "pong" {
				t.Fatalf("reply %q: %v", reply, err)
			}
		}
		return
	case "router":
	default:
		t.Fatal("unknown namespace role")
	}

	dir := t.TempDir()
	const ndmc = "#!/bin/sh\nprintf '%s\\n' 'host:' '    mac: 02:11:22:33:44:55' '    ip: 192.168.10.8' '    interface:' '        id: Bridge2' '    active: yes'\n"
	if err := os.WriteFile(filepath.Join(dir, "ndmc"), []byte(ndmc), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	s := &Service{tun: "opkgtun0"}
	defer s.lanRelay.shutdown()
	rule := relayTestRule()
	rows, err := s.lanServiceClients()
	if err != nil || !lanServiceClientOK(rows, rule.IP, rule.MAC) {
		t.Fatalf("LAN inventory %v: %v", rows, err)
	}
	var dials, denied atomic.Int32
	lc := net.ListenConfig{Control: listSocket(s.tun)}
	transport := lanServiceIO{
		listen: lc.Listen,
		caller: func(_ context.Context, addr string) string {
			ip, _, _ := net.SplitHostPort(addr)
			switch ip {
			case "100.64.0.9":
				return "node9"
			case "100.64.0.10":
				denied.Add(1)
				return "node10"
			}
			return ""
		},
		allowed: func(string, lanServiceRule, string, string) bool { return true },
		dial: func(ctx context.Context, ip, mac string, port int) (net.Conn, error) {
			dials.Add(1)
			return s.lanServiceDial(ctx, ip, mac, port)
		},
	}
	if err := s.lanRelay.apply(s.tun, "realm", "100.64.0.1", []lanServiceRule{rule}, transport); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ip", "netns", "exec", "remote", "env", "TSK_RELAY_ROLE=peer", exe, "-test.run=^TestLANRelayPacketNamespace$")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("peer test: %v\n%s", err, out)
	}
	if dials.Load() != 1 || denied.Load() != 1 {
		t.Fatalf("expected one LAN connection and one denied peer, got %d and %d", dials.Load(), denied.Load())
	}
	n, err := currentLANServiceNetwork()
	if err != nil || !n.matches(rows[0], true) {
		t.Fatalf("missing kernel ARP confirmation: %v", err)
	}
	rows[0].MAC = "02:11:22:33:44:56"
	if n.matches(rows[0], false) {
		t.Fatal("accepted a different MAC for the live IP")
	}
}
