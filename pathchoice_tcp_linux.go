package main

import (
	"context"
	"net"
	"net/netip"
	"syscall"
	"time"
)

// Never fall back to an unbound socket, a DNS lookup or a proxy.
func choiceTCP(ctx context.Context, target, dev string, port uint16) bool {
	ip, err := netip.ParseAddr(target)
	if err != nil || !ip.IsPrivate() || ip.Zone() != "" || ip.Is4In6() || port == 0 || len(dev) > 15 || !netTun.MatchString(dev) && !lanZT.MatchString(dev) {
		return false
	}
	d := net.Dialer{Timeout: time.Second, Control: func(_, _ string, raw syscall.RawConn) error {
		var sockErr error
		if e := raw.Control(func(fd uintptr) {
			sockErr = syscall.SetsockoptString(int(fd), syscall.SOL_SOCKET, syscall.SO_BINDTODEVICE, dev)
		}); e != nil {
			return e
		}
		return sockErr
	}}
	c, e := d.DialContext(ctx, "tcp", netip.AddrPortFrom(ip, port).String())
	if e != nil {
		return false
	}
	c.Close()
	return true
}
