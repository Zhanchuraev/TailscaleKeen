package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"net"
	"net/netip"
	"syscall"
	"time"
)

// All probes use the Tailscale address of this router and a socket bound
// to its tunnel. Never retry through the ordinary default route.
func haSource(self M, ipv6 bool) netip.Addr {
	if !ipv6 {
		return diagnosticIP(self)
	}
	ula := netip.MustParsePrefix("fd7a:115c:a1e0::/48")
	for _, raw := range strList(self["TailscaleIPs"]) {
		if ip, err := netip.ParseAddr(raw); err == nil && ip.Zone() == "" && ula.Contains(ip) {
			return ip
		}
	}
	return netip.Addr{}
}

func haTCP(ctx context.Context, tun string, src, dst netip.Addr, port uint16) string {
	network := "tcp4"
	if dst.Is6() {
		network = "tcp6"
	}
	d := net.Dialer{Timeout: time.Second, LocalAddr: &net.TCPAddr{IP: src.AsSlice()}, Control: listSocket(tun)}
	conn, err := d.DialContext(ctx, network, netip.AddrPortFrom(dst, port).String())
	if err == nil {
		conn.Close()
		return "connected"
	}
	return haNetworkError(ctx, err)
}

func haNetworkError(ctx context.Context, err error) string {
	if ctx.Err() != nil {
		return "skipped"
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return "refused"
	}
	var e net.Error
	if errors.As(err, &e) && e.Timeout() {
		return "timeout"
	}
	return "error"
}

func haReply6(packet, request []byte, remote net.Addr, dst netip.Addr) bool {
	peer, ok := remote.(*net.IPAddr)
	return ok && peer.IP.Equal(dst.AsSlice()) && len(packet) == len(request) && len(packet) >= 8 &&
		packet[0] == 129 && packet[1] == 0 && bytes.Equal(request[4:], packet[4:])
}

// Linux IPPROTO_ICMPV6 raw sockets calculate the ICMPv6 checksum and
// present the payload without the IPv6 header.
func haEcho6(ctx context.Context, tun string, src, dst netip.Addr) string {
	cfg := net.ListenConfig{Control: listSocket(tun)}
	c, err := cfg.ListenPacket(ctx, "ip6:ipv6-icmp", src.String())
	if err != nil {
		return "unsupported"
	}
	defer c.Close()
	deadline := time.Now().Add(time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if c.SetDeadline(deadline) != nil {
		return "error"
	}
	var request [24]byte
	request[0] = 128
	if _, err = rand.Read(request[4:]); err != nil {
		return "error"
	}
	if ctx.Err() != nil {
		return "skipped"
	}
	if _, err = c.WriteTo(request[:], &net.IPAddr{IP: dst.AsSlice()}); err != nil {
		return haNetworkError(ctx, err)
	}
	var packet [128]byte
	for i := 0; i < 128; i++ {
		n, addr, err := c.ReadFrom(packet[:])
		if err != nil {
			return haNetworkError(ctx, err)
		}
		if haReply6(packet[:n], request[:], addr, dst) {
			return "echo"
		}
	}
	return "error"
}

func haOutcome(result string) (ok, known bool) {
	switch result {
	case "echo", "connected":
		return true, true
	case "refused", "timeout":
		return false, true
	}
	return false, false
}

type haPeriod struct {
	Since     int64 `json:"since,omitempty"`
	Recovered int64 `json:"recovered,omitempty"`
}

func (p *haPeriod) observe(at int64, healthy bool) {
	if healthy {
		if p.Since > 0 && p.Recovered == 0 {
			p.Recovered = at
		}
	} else if p.Since == 0 || p.Recovered > 0 {
		*p = haPeriod{Since: at}
	}
}

type haWatch struct {
	Observed int64    `json:"observed"`
	From     string   `json:"from,omitempty"`
	To       string   `json:"to,omitempty"`
	Switched int64    `json:"switched,omitempty"`
	Checked  int64    `json:"checked,omitempty"`
	Result   string   `json:"result,omitempty"`
	Route    haPeriod `json:"route"`
	Service  haPeriod `json:"service"`
	owner    string
}

// Manual checks may confirm a switch. Only periodic probes are used
// to measure outage duration. Unknown states never count as recovery.
func (a *subnetHARuntime) recordHA(at int64, v subnetHAStatus, probe string, manual bool) {
	w := a.watches[v.Prefix]
	if w == nil || at < w.Observed || at-w.Observed > 100 {
		w = &haWatch{}
		a.watches[v.Prefix] = w
	}
	if !manual {
		w.Observed = at
	}
	if v.State == "unavailable" || v.State == "offline" || v.State == "disabled" {
		if w.Route.Recovered == 0 {
			w.Route = haPeriod{}
		}
		if w.Service.Recovered == 0 {
			w.Service = haPeriod{}
		}
		return
	}
	if !manual {
		w.Route.observe(at, v.ready())
	}
	if !v.ready() {
		return
	}
	if w.owner != "" && w.owner != v.Active {
		w.From, w.To, w.Switched, w.Checked, w.Result = w.owner, v.Active, at, 0, ""
	}
	w.owner = v.Active
	if probe != "" && w.Switched > 0 && w.Checked == 0 && w.To == v.Active {
		w.Checked, w.Result = at, probe
	}
	if ok, known := haOutcome(probe); known && v.Auto && !manual {
		w.Service.observe(at, ok)
	}
}
