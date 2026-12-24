package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"
)

// Only the socket metadata is simulated. Both ends of every real TCP
// conversation use ephemeral loopback ports, with no Tailscale daemon.
type relayTestListener struct {
	*net.TCPListener
	addr net.Addr
}

func (l *relayTestListener) Addr() net.Addr { return l.addr }
func (l *relayTestListener) Accept() (net.Conn, error) {
	c, err := l.AcceptTCP()
	if err != nil {
		return nil, err
	}
	return &relayTestPeer{c, &net.TCPAddr{IP: net.IPv4(100, 64, 0, 9), Port: 50123}}, nil
}

type relayTestPeer struct {
	*net.TCPConn
	addr net.Addr
}

func (c *relayTestPeer) RemoteAddr() net.Addr { return c.addr }

func relayTestLoopback(t *testing.T) *net.TCPListener {
	t.Helper()
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return ln
}

func relayTestRule() lanServiceRule {
	return lanServiceRule{ID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Name: "Device", Enabled: true, MAC: "02:11:22:33:44:55", IP: "192.168.10.8",
		Protocol: "https", Port: 8443, TargetPort: 443, Peers: []string{"node9", "nodeZ"}}
}

func relayTestClosed(t *testing.T, c net.Conn) {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	var b [1]byte
	_, err := c.Read(b[:])
	if e, ok := err.(net.Error); err == nil || ok && e.Timeout() {
		t.Fatalf("stream remained open: %v", err)
	}
}

func TestLANServiceTunnelGuards(t *testing.T) {
	r := &lanServiceRelay{}
	defer r.shutdown()
	transport := lanServiceIO{listen: func(context.Context, string, string) (net.Listener, error) {
		t.Fatal("attempted unsafe bind")
		return nil, net.ErrClosed
	}}
	for _, v := range [][2]string{{"br0", "100.64.0.1"}, {"", "100.64.0.1"}, {"opkgtun0", ""},
		{"opkgtun0", "0.0.0.0"}, {"opkgtun0", "127.0.0.1"}, {"opkgtun0", "100.100.100.100"},
		{"opkgtun0", "::ffff:100.64.0.1"}, {"opkgtun0", "192.168.10.1"}, {"opkgtun0", "localhost"}} {
		if err := r.apply(v[0], "realm", v[1], []lanServiceRule{relayTestRule()}, transport); err == nil {
			t.Fatalf("accepted %v", v)
		}
	}
	for _, change := range []func(*lanServiceRule){
		func(r *lanServiceRule) { r.IP = "127.0.0.1" }, func(r *lanServiceRule) { r.IP = "10.0.0.1.example" },
		func(r *lanServiceRule) { r.IP = "203.0.113.8" }, func(r *lanServiceRule) { r.Port = 0 },
		func(r *lanServiceRule) { r.TargetPort = 65536 }, func(r *lanServiceRule) { r.Enabled = false },
		func(r *lanServiceRule) { r.Peers = nil }, func(r *lanServiceRule) { r.MAC = "02-11-22-33-44-55" },
	} {
		rule := relayTestRule()
		change(&rule)
		if err := r.apply("opkgtun0", "realm", "100.64.0.1", []lanServiceRule{rule}, transport); err == nil {
			t.Fatalf("accepted %+v", rule)
		}
	}
}

func TestLANServiceRefusesUnverifiedPeers(t *testing.T) {
	l := &lanServiceListener{ctx: t.Context(), ip: "100.64.0.1", realm: "realm", rule: relayTestRule()}
	for _, test := range []struct {
		ip, id        string
		calls, checks int
	}{
		{"192.168.1.1", "node9", 0, 0}, {"100.64.0.1", "node9", 0, 0},
		{"100.64.0.9", "", 1, 0}, {"100.64.0.9", "unlisted", 1, 0}, {"100.64.0.9", "node9", 1, 1},
	} {
		calls, checks := 0, 0
		l.forward(&relayTestPeer{nil, &net.TCPAddr{IP: net.ParseIP(test.ip), Port: 50123}}, lanServiceIO{
			caller:  func(context.Context, string) string { calls++; return test.id },
			allowed: func(string, lanServiceRule, string, string) bool { checks++; return false },
			dial: func(context.Context, string, string, int) (net.Conn, error) {
				t.Fatal("attempted unauthorized dial")
				return nil, net.ErrClosed
			},
		})
		if calls != test.calls || checks != test.checks {
			t.Fatalf("unexpected checks for %+v: %d, %d", test, calls, checks)
		}
	}
}

func TestLANServiceRelayTCP(t *testing.T) {
	s := &Service{}
	r := &s.lanRelay
	target := relayTestLoopback(t)
	defer r.shutdown()
	rule := relayTestRule()
	var front *net.TCPListener
	transport := lanServiceIO{
		listen: func(_ context.Context, network, addr string) (net.Listener, error) {
			if network != "tcp4" || addr != "100.64.0.1:8443" {
				t.Fatalf("bind %s %s", network, addr)
			}
			front = relayTestLoopback(t)
			return &relayTestListener{front, &net.TCPAddr{IP: net.IPv4(100, 64, 0, 1), Port: 8443}}, nil
		},
		caller: func(_ context.Context, remote string) string {
			if remote != "100.64.0.9:50123" {
				return ""
			}
			return "node9"
		},
		allowed: func(realm string, grant lanServiceRule, id, ip string) bool {
			return realm == "realm" && grant.ID == relayTestRule().ID && id == "node9" && ip == "100.64.0.9"
		},
		dial: func(ctx context.Context, ip, mac string, port int) (net.Conn, error) {
			if ip != "192.168.10.8" || mac != "02:11:22:33:44:55" || port != 443 {
				return nil, net.ErrClosed
			}
			return (&net.Dialer{}).DialContext(ctx, "tcp4", target.Addr().String())
		},
	}
	apply := func(realm string, rules ...lanServiceRule) {
		t.Helper()
		if err := r.apply("opkgtun0", realm, "100.64.0.1", rules, transport); err != nil {
			t.Fatal(err)
		}
	}
	connect := func() (*net.TCPConn, *net.TCPConn) {
		t.Helper()
		client, err := net.DialTimeout("tcp4", front.Addr().String(), 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { client.Close() })
		target.SetDeadline(time.Now().Add(2 * time.Second))
		server, err := target.AcceptTCP()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { server.Close() })
		for _, c := range []net.Conn{server, client} {
			c.SetDeadline(time.Now().Add(2 * time.Second))
		}
		return client.(*net.TCPConn), server
	}
	apply("realm", rule)
	if !s.lanServiceActive("realm", rule) || s.lanServiceActive("other", rule) {
		t.Fatal("wrong listener status")
	}
	client, server := connect()
	apply("realm", rule) // Polling an unchanged grant must preserve the stream.
	for _, step := range []struct {
		src, dst *net.TCPConn
		data     string
	}{
		{client, server, "GET / HTTP/1.1\r\nHost: device.test\r\n\r\n\x16\x03\x03\x00\x02\x00\xff"},
		{server, client, "\x00\x01\xffreply"},
	} {
		if _, err := io.WriteString(step.src, step.data); err != nil {
			t.Fatal(err)
		}
		if err := step.src.CloseWrite(); err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(step.dst)
		if err != nil || string(b) != step.data {
			t.Fatalf("modified data: %q, %v", b, err)
		}
	}
	for _, change := range []string{"peer expired", "profile changed", "disabled", "shutdown"} {
		apply("realm", rule)
		client, server = connect()
		previous := front
		switch change {
		case "peer expired":
			rule.Peers = rule.Peers[1:]
			apply("realm", rule)
		case "profile changed":
			apply("other", rule)
		case "disabled":
			apply("realm")
		case "shutdown":
			r.shutdown()
		}
		relayTestClosed(t, client)
		relayTestClosed(t, server)
		previous.SetDeadline(time.Now().Add(time.Second))
		if _, err := previous.AcceptTCP(); !errors.Is(err, net.ErrClosed) {
			t.Fatalf("%s left listener open: %v", change, err)
		}
		if change == "peer expired" {
			rule = relayTestRule()
		}
	}
	if s.lanServiceActive("realm", rule) || !errors.Is(r.apply("opkgtun0", "realm", "100.64.0.1", []lanServiceRule{rule}, transport), context.Canceled) {
		t.Fatal("listener resurrected after shutdown")
	}
}

func TestLANServiceIndependentPorts(t *testing.T) {
	s := &Service{}
	r := &s.lanRelay
	defer r.shutdown()
	first, busy, last := relayTestRule(), relayTestRule(), relayTestRule()
	busy.ID, busy.Port = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", 8444
	last.ID, last.Port = "cccccccccccccccccccccccccccccccc", 8445
	rules := []lanServiceRule{first, busy, last}
	blocked := true
	attempts := map[int]int{}
	transport := lanServiceIO{
		listen: func(_ context.Context, _, addr string) (net.Listener, error) {
			ap, err := netip.ParseAddrPort(addr)
			if err != nil {
				t.Fatal(err)
			}
			a := net.TCPAddrFromAddrPort(ap)
			attempts[a.Port]++
			if a.Port == busy.Port && blocked {
				return nil, errors.New("port busy")
			}
			return &relayTestListener{relayTestLoopback(t), a}, nil
		},
	}
	for range 2 {
		err := r.apply("opkgtun0", "realm", "100.64.0.1", rules, transport)
		if err == nil || !s.lanServiceActive("realm", first) || s.lanServiceActive("realm", busy) || !s.lanServiceActive("realm", last) {
			t.Fatal("one collision disrupted independent services or went unreported")
		}
	}
	blocked = false
	if err := r.apply("opkgtun0", "realm", "100.64.0.1", rules, transport); err != nil || !s.lanServiceActive("realm", busy) {
		t.Fatal("released port was not retried")
	}
	if attempts[first.Port] != 1 || attempts[last.Port] != 1 || attempts[busy.Port] != 3 {
		t.Fatalf("unexpected rebind attempts: %v", attempts)
	}
}

func TestLANServiceIdleTimeout(t *testing.T) {
	c, a := net.Pipe()
	b, d := net.Pipe()
	defer c.Close()
	defer d.Close()
	done := make(chan struct{})
	go func() { defer close(done); lanServicePipe(a, b, 25*time.Millisecond) }()
	relayTestClosed(t, c)
	relayTestClosed(t, d)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("copy goroutines still running")
	}
}
