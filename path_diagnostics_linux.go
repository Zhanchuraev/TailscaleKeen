package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"syscall"
	"time"
)

// The caller approves the specific peer or subnet target before probing.
// If raw ICMP, binding, or DF is not supported there is no WAN fallback.
func withDiagnosticSocket(ctx context.Context, tun string, src, dst netip.Addr, run func(int, diagnosticPing) M) M {
	unavailable := M{"state": "unsupported"}
	if !netTun.MatchString(tun) || !src.Is4() || !dst.Is4() {
		return unavailable
	}
	nic, err := net.InterfaceByName(tun)
	if err != nil || nic.MTU < 64 || nic.Flags&net.FlagUp == 0 {
		return unavailable
	}
	unavailable["mtu"] = nic.MTU
	lc := net.ListenConfig{Control: func(network, address string, c syscall.RawConn) error {
		if e := listSocket(tun)(network, address, c); e != nil {
			return e
		}
		var opt error
		if e := c.Control(func(fd uintptr) {
			opt = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_MTU_DISCOVER, syscall.IP_PMTUDISC_DO)
		}); e != nil {
			return e
		}
		return opt
	}}
	conn, err := lc.ListenPacket(ctx, "ip4:icmp", src.String())
	if err != nil {
		return unavailable
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	target := &net.IPAddr{IP: net.IP(dst.AsSlice())}
	packet := make([]byte, min(nic.MTU, 9000)-20)
	_, _ = rand.Read(packet)
	recv := make([]byte, len(packet)+60)
	var seq uint16
	ping := func(size int) diagnosticReply {
		failure := diagnosticReply{state: "error"}
		if ctx.Err() != nil || size < 64 || size > len(packet)+20 {
			return failure
		}
		// The full IPv4 packet includes the 20-byte IP header added by Linux.
		seq++
		req := packet[:size-20]
		req[0], req[1], req[2], req[3] = 8, 0, 0, 0
		binary.BigEndian.PutUint16(req[6:], seq)
		binary.BigEndian.PutUint16(req[2:], diagnosticChecksum(req))
		start := time.Now()
		if conn.SetDeadline(start.Add(850*time.Millisecond)) != nil {
			return failure
		}
		if n, e := conn.WriteTo(req, target); e != nil || n != len(req) {
			if errors.Is(e, syscall.EMSGSIZE) {
				return diagnosticReply{state: "too_large"}
			}
			return failure
		}
		for n := 0; n < 128; n++ {
			got, peer, e := conn.ReadFrom(recv)
			if e != nil {
				var ne net.Error
				if errors.As(e, &ne) && ne.Timeout() && ctx.Err() == nil {
					return diagnosticReply{state: "timeout"}
				}
				return failure
			}
			if ip, ok := peer.(*net.IPAddr); ok && ip.IP.Equal(target.IP) && diagnosticMatch(req, recv[:got]) {
				return diagnosticReply{state: "echo", rtt: time.Since(start)}
			}
		}
		return failure
	}
	return run(nic.MTU, ping)
}

func diagnosticMatch(req, reply []byte) bool {
	return len(reply) == len(req) && len(reply) >= 8 && reply[0] == 0 && reply[1] == 0 && bytes.Equal(reply[4:], req[4:]) && diagnosticChecksum(reply) == 0
}

func diagnosticChecksum(packet []byte) uint16 {
	var sum uint32
	for len(packet) >= 2 {
		sum += uint32(binary.BigEndian.Uint16(packet))
		packet = packet[2:]
	}
	if len(packet) > 0 {
		sum += uint32(packet[0]) << 8
	}
	for sum>>16 != 0 {
		sum = sum&0xffff + sum>>16
	}
	return ^uint16(sum)
}
