package main

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

const lanServiceARPRow = "192.168.10.65 0x1 0x2 02:aa:00:00:00:0A * br2\n"

func lanServiceInventoryFixture() (lanServiceNetwork, routerClient) {
	br := wakeTestBridge("br2", 4, "192.168.10.66/26")
	n := lanServiceNetwork{
		bridges: map[string]wakeBridge{"br2": br},
		local:   map[string]bool{"192.168.10.67": true, br.iface.HardwareAddr.String(): true},
		arp:     lanServiceARP(lanServiceARPRow),
	}
	return n, routerClient{IP: "192.168.10.65", MAC: "02:aa:00:00:00:0a", Bridge: "br2", Online: true}
}

func TestLANServiceInventory(t *testing.T) {
	n, row := lanServiceInventoryFixture()
	rows := n.clients([]routerClient{row})
	if len(rows) != 1 || !lanServiceClientOK(rows, row.IP, row.MAC) || !n.matches(row, true) {
		t.Fatal("expected a direct, active host")
	}
	if lanServiceClientOK(rows, "192.168.10.68", row.MAC) || lanServiceClientOK(rows, row.IP, "02:aa:00:00:00:0b") {
		t.Fatal("matched one field only")
	}
	n.arp = nil
	for _, ip := range []string{
		"", "localhost", "127.0.0.1", "::ffff:192.168.10.65", "fc00::1", "100.64.0.1", "169.254.0.1",
		"224.0.0.1", "255.255.255.255", "8.8.8.8", "192.168.10.64", "192.168.10.127",
		"192.168.10.66", "192.168.10.67", "192.168.10.128", "10.1.1.2",
	} {
		bad := row
		bad.IP = ip
		if n.matches(bad, false) {
			t.Errorf("unsafe destination %q", ip)
		}
	}
	for _, mac := range []string{"", "00:00:00:00:00:00", "01:00:00:00:00:01", n.bridges["br2"].iface.HardwareAddr.String()} {
		bad := row
		bad.MAC = mac
		if n.matches(bad, false) {
			t.Errorf("invalid or local MAC %q", mac)
		}
	}
	for _, bridge := range []string{"", "br0", "opkgtun0", "ppp0", "eth0"} {
		bad := row
		bad.Bridge = bridge
		if n.matches(bad, false) {
			t.Errorf("wrong bridge %q", bridge)
		}
	}
	n.bridges["br3"] = wakeTestBridge("br3", 5, "192.168.10.1/24")
	if n.matches(row, false) {
		t.Fatal("ambiguous LAN segment")
	}
	delete(n.bridges, "br3")
	br := n.bridges["br2"]
	br.iface.Flags &^= net.FlagUp
	n.bridges["br2"] = br
	if n.matches(row, false) {
		t.Fatal("bridge down")
	}
}

func TestLANServiceInventoryRejectsAmbiguousIdentity(t *testing.T) {
	n, row := lanServiceInventoryFixture()
	offline := row
	offline.Online = false
	anotherIP, anotherMAC := row, row
	anotherIP.IP = "192.168.10.68"
	anotherMAC.MAC = "02:aa:00:00:00:0b"
	for _, rows := range [][]routerClient{
		{offline}, {row, row}, {offline, row}, {row, anotherIP}, {anotherMAC, row},
	} {
		if len(n.clients(rows)) != 0 || lanServiceClientOK(rows, row.IP, row.MAC) {
			t.Errorf("accepted ambiguous or offline identity %+v", rows)
		}
	}
	for _, conflict := range []string{
		lanServiceARPRow + lanServiceARPRow,
		strings.ReplaceAll(lanServiceARPRow, "br2", "br3"),
		strings.ReplaceAll(lanServiceARPRow, "0x2", "0x8"),
		strings.ReplaceAll(lanServiceARPRow, "0A", "0b"),
		strings.ReplaceAll(lanServiceARPRow, ".65 ", ".68 "),
	} {
		n.arp = lanServiceARP(conflict)
		if n.matches(row, false) {
			t.Errorf("accepted conflicting ARP entry %q", conflict)
		}
	}
}

func TestLANServiceDialRechecksARPBeforeExposingConnection(t *testing.T) {
	for _, tc := range []struct {
		name, before, after string
		dial, accept        bool
	}{
		{"cold", "", lanServiceARPRow, true, true},
		{"static", lanServiceARPRow, strings.ReplaceAll(lanServiceARPRow, "0x2", "0x6"), true, true},
		{"missing", "", "", true, false},
		{"incomplete", "", strings.ReplaceAll(lanServiceARPRow, "0x2", "0x0"), true, false},
		{"reassigned", lanServiceARPRow, strings.ReplaceAll(lanServiceARPRow, "0A", "0b"), true, false},
		{"conflict", strings.ReplaceAll(lanServiceARPRow, "0A", "0b"), lanServiceARPRow, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n, row := lanServiceInventoryFixture()
			n.arp = lanServiceARP(tc.before)
			client, server := net.Pipe()
			defer client.Close()
			defer server.Close()
			called := false
			got, err := dialLANServiceClient(t.Context(), row, 8080,
				func() (lanServiceNetwork, error) { return n, nil },
				func(_ context.Context, bridge, target string) (net.Conn, error) {
					if bridge != row.Bridge || target != "192.168.10.65:8080" {
						t.Fatalf("wrong destination %q %q", bridge, target)
					}
					called = true
					n.arp = lanServiceARP(tc.after)
					return client, nil
				})
			if called != tc.dial || (got != nil) != tc.accept || (err == nil) != tc.accept {
				t.Fatalf("dialed=%t conn=%v err=%v", called, got, err)
			}
			if called && !tc.accept {
				server.SetReadDeadline(time.Now().Add(time.Second))
				if _, err := server.Read(make([]byte, 1)); err != io.EOF {
					t.Fatalf("unverified connection not closed cleanly: %v", err)
				}
			}
		})
	}
}

func TestLANServiceInventoryExpiry(t *testing.T) {
	var cache lanServiceInventory
	_, row := lanServiceInventoryFixture()
	count := 0
	fetch := func() ([]routerClient, error) {
		count++
		if count > 1 {
			return nil, errors.New("offline")
		}
		return []routerClient{row}, nil
	}
	for range 2 {
		if rows, err := cache.hotspot(t.Context(), fetch); err != nil || len(rows) != 1 {
			t.Fatal("missing cached record", err)
		}
	}
	cache.read.at = time.Now().Add(-6 * time.Second)
	if rows, err := cache.hotspot(t.Context(), fetch); err == nil || len(rows) != 0 || count != 2 {
		t.Fatal("reused expired DHCP data after failed refresh")
	}
}

func TestLANServiceInventoryCanceledWaiter(t *testing.T) {
	var cache lanServiceInventory
	started, release := make(chan struct{}), make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := cache.hotspot(ctx, func() ([]routerClient, error) {
			close(started)
			<-release
			return []routerClient{{Name: "client"}}, nil
		})
		done <- err
	}()
	<-started
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("waiter did not honor cancellation: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Error("waiter blocked on hotspot query")
	}
	close(release)
	rows, err := cache.hotspot(t.Context(), func() ([]routerClient, error) {
		return nil, errors.New("unexpected second hotspot query")
	})
	if err != nil || len(rows) != 1 || rows[0].Name != "client" {
		t.Fatal("cancellation lost the shared hotspot read", err)
	}
}
