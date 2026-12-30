package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
)

// A separate MAC binding file never becomes part of a shared profile plan.
func dhcpConfig(c config, r io.Reader) (string, error) {
	pairs := map[netip.Addr]string{}
	used := map[string]bool{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		v := strings.Fields(sc.Text())
		if len(v) == 0 || strings.HasPrefix(v[0], "#") {
			continue
		}
		if len(v) != 2 {
			return "", fmt.Errorf("each client needs IPv4 and MAC")
		}
		ip, e := netip.ParseAddr(v[0])
		mac, m := net.ParseMAC(v[1])
		if e != nil || !ip.Is4() || pairs[ip] != "" || m != nil || len(mac) != 6 || mac[0]&1 != 0 || mac.String() == "00:00:00:00:00:00" || used[mac.String()] {
			return "", fmt.Errorf("invalid or duplicate IPv4/MAC binding")
		}
		pairs[ip] = mac.String()
		used[mac.String()] = true
	}
	if e := sc.Err(); e != nil {
		return "", e
	}
	var s strings.Builder
	s.WriteString("# TailscaleKeen exit-profiles v1\n")
	for _, p := range c.Profiles {
		for _, ip := range p.clients() {
			if pairs[ip] == "" {
				return "", fmt.Errorf("missing MAC for %s", ip)
			}
			fmt.Fprintf(&s, "dhcp-host=%s,set:%s,%s\n", pairs[ip], p.name(), ip)
			delete(pairs, ip)
		}
		fmt.Fprintf(&s, "dhcp-option=tag:%s,option:router,%s\n", p.name(), p.Gateway)
	}
	if len(pairs) != 0 {
		return "", fmt.Errorf("unknown client in binding file")
	}
	return s.String(), nil
}
