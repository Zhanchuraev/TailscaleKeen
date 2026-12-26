package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

const diagnosticMarker = "tsk-probe.test."

// A service name or an ad server returning NXDOMAIN is not attribution.
// Test only the router's loopback DNS endpoint. A distinctive test rewrite
// can be added manually in AdGuard Home. No rule is ever created here.
func diagnosticDNS(ctx context.Context) M {
	active := false
	for _, s := range strings.Fields(string(probeExec(ctx, time.Second, "pidof", "AdGuardHome"))) {
		if n, err := strconv.Atoi(s); err == nil && n > 1 {
			active = true
			break
		}
	}
	return M{"process": active, "control": diagnosticQuery(ctx, "example.org."), "advert": diagnosticQuery(ctx, "doubleclick.net."), "marker": diagnosticQuery(ctx, diagnosticMarker)}
}

func diagnosticQuery(ctx context.Context, name string) string {
	var rnd [2]byte
	_, _ = rand.Read(rnd[:])
	id := binary.BigEndian.Uint16(rnd[:])
	q := dnsmessage.Question{Name: dnsmessage.MustNewName(name), Class: dnsmessage.ClassINET, Type: dnsmessage.TypeA}
	msg := dnsmessage.Message{Header: dnsmessage.Header{ID: id, RecursionDesired: true}, Questions: []dnsmessage.Question{q}}
	packet, err := msg.Pack()
	if err != nil {
		return "error"
	}
	d := net.Dialer{Timeout: time.Second}
	c, err := d.DialContext(ctx, "udp4", "127.0.0.1:53")
	if err != nil {
		return "error"
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if c.SetDeadline(time.Now().Add(1700*time.Millisecond)) != nil {
		return "error"
	}
	if n, e := c.Write(packet); e != nil || n != len(packet) {
		return "error"
	}
	var buf [4096]byte
	n, e := c.Read(buf[:])
	if e != nil {
		var ne net.Error
		if errors.As(e, &ne) && ne.Timeout() {
			return "timeout"
		}
		return "error"
	}
	var result dnsmessage.Message
	if result.Unpack(buf[:n]) != nil {
		return "invalid"
	}
	return diagnosticAnswer(&result, id, q)
}

func diagnosticAnswer(m *dnsmessage.Message, id uint16, q dnsmessage.Question) string {
	if m.ID != id || !m.Response || m.OpCode != 0 || m.Truncated || len(m.Questions) != 1 || m.Questions[0] != q {
		return "invalid"
	}
	switch m.RCode {
	case dnsmessage.RCodeNameError:
		return "nxdomain"
	case dnsmessage.RCodeServerFailure:
		return "servfail"
	case dnsmessage.RCodeRefused:
		return "refused"
	case dnsmessage.RCodeSuccess:
	default:
		return "error"
	}
	state := "empty"
	for _, rr := range m.Answers {
		if rr.Header.Class != dnsmessage.ClassINET || !strings.EqualFold(rr.Header.Name.String(), q.Name.String()) {
			continue
		}
		addr, ok := rr.Body.(*dnsmessage.AResource)
		if !ok {
			continue
		}
		ip := netip.AddrFrom4(addr.A)
		next := "other"
		switch {
		case q.Name.String() == diagnosticMarker && ip.String() == "192.0.2.123":
			next = "matched"
		case ip.IsUnspecified() || ip.IsLoopback():
			next = "sink"
		case proxyPublicWebIP(ip):
			next = "public"
		}
		if state != "empty" && state != next {
			return "mixed"
		}
		state = next
	}
	return state
}
