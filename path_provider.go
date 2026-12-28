package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

// Keenetic's interface-name is not necessarily the Linux device name.
// Join on the local IPv4 assigned on both sides, never the default gateway,
// a PPP peer or the highest-priority WAN. Keep only the display name.
func trafficProviders(raw string, interfaces M) map[string]string {
	return matchProviders(raw, interfaces, false)
}
func matchProviders(raw string, interfaces M, ids bool) map[string]string {
	devices := map[netip.Addr]string{}
	for line := range strings.Lines(raw) {
		f := strings.Fields(line)
		if len(f) < 4 || f[2] != "inet" {
			continue
		}
		dev, _, _ := strings.Cut(f[1], "@")
		local, _, _ := strings.Cut(f[3], "/")
		addr, err := netip.ParseAddr(local)
		if err != nil || !addr.Is4() || !addr.IsGlobalUnicast() {
			continue
		}
		if prev, exists := devices[addr]; !ifaceRE.MatchString(dev) || exists && prev != dev {
			dev = ""
		}
		devices[addr] = dev
	}
	names := map[string]string{}
	for id := range interfaces {
		row := gm(interfaces, id)
		addr, err := netip.ParseAddr(gs(row, "address"))
		dev := devices[addr]
		if err != nil || dev == "" {
			continue
		}
		yes := func(k string) bool { return gb(row, k) || gs(row, k) == "yes" }
		if _, seen := names[dev]; seen || !yes("global") || !yes("connected") {
			names[dev] = ""
			continue
		}
		name := routerClientLabel(gs(row, "description"))
		if name == "" {
			name = routerClientLabel(gs(row, "interface-name"))
		}
		if ids {
			name = id
		}
		names[dev] = name
	}
	return names
}

func readTrafficProviders(ctx context.Context) map[string]string {
	// This optional local lookup must not consume the time needed by the FIB.
	ctx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	raw, ok := trafficIP(ctx, "-4", "-o", "addr", "show")
	if !ok {
		return nil
	}
	return trafficProviders(raw, readUplinkStatus(ctx))
}
func readUplinkStatus(ctx context.Context) M {
	ctx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:79/rci/show/interface", nil)
	if err != nil {
		return nil
	}
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil
	}
	const limit = 2 << 20
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	var rows M
	if err != nil || len(b) > limit || json.Unmarshal(b, &rows) != nil {
		return nil
	}
	return rows
}
