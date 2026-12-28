package main

import (
	"bufio"
	"context"
	"io"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
)

// Only inspect the original tuple for this authorised lookup. Do not retain
// source ports, translated endpoints, marks or other clients' flows.
func observeTraffic(ctx context.Context, r io.Reader, q trafficQuery, ips []netip.Addr, paths []M) {
	if len(paths) != len(ips) || q.source == "router" {
		return
	}
	limited := &io.LimitedReader{R: r, N: 4 << 20}
	scanner := bufio.NewScanner(limited)
	totals, replies := make([]int, len(paths)), make([]int, len(paths))
	src, port := "src="+q.source, "dport="+strconv.Itoa(q.port)
	partial := false
	for n := 0; scanner.Scan(); n++ {
		if n >= 16384 || ctx.Err() != nil {
			partial = true
			break
		}
		line := scanner.Text()
		if !strings.Contains(line, src) {
			continue
		}
		f := strings.Fields(line)
		i := slices.Index(f, src)
		if i < 3 || len(f) <= i+3 || f[i+3] != port || !slices.Contains(f[:i], q.protocol) {
			continue
		}
		if slices.ContainsFunc(f[:i], func(t string) bool { return strings.HasPrefix(t, "src=") }) {
			continue
		}
		ip, e := netip.ParseAddr(strings.TrimPrefix(f[i+1], "dst="))
		if e != nil {
			continue
		}
		j := slices.Index(ips, ip)
		if j < 0 {
			continue
		}
		totals[j]++
		if !slices.Contains(f, "[UNREPLIED]") && slices.ContainsFunc(f[i+4:], func(t string) bool { return strings.HasPrefix(t, "src=") }) {
			replies[j]++
		}
	}
	partial = partial || scanner.Err() != nil || limited.N <= 0
	for i, p := range paths {
		p["observed"] = M{"connections": totals[i], "replies": replies[i], "partial": partial}
	}
}

func readObservedTraffic(ctx context.Context, q trafficQuery, ips []netip.Addr, paths []M) {
	for _, name := range []string{"/proc/net/nf_conntrack", "/proc/net/ip_conntrack"} {
		f, e := os.Open(name)
		if e != nil {
			continue
		}
		observeTraffic(ctx, f, q, ips, paths)
		f.Close()
		return
	}
}
