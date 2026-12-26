package main

import (
	"context"
	"encoding/json"
	"math"
	"net/netip"
	"time"
)

// Full status can exceed the normal 128 KiB metric output on large networks.
// The same bounded 1 MiB capture used for route tables aborts on overflow.
func diagnosticCommand(parent context.Context, timeout time.Duration, bin string, args ...string) []byte {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	out, ok := coexistCommand(ctx, bin, args...)
	if !ok {
		return nil
	}
	return []byte(out)
}

// Read just the fields needed to compare the live profile to the dashboard.
// Keep the request deadline and avoid holding the shared dashboard cache lock.
func diagnosticNetwork(ctx context.Context, bin, epoch, id string, run probeCommand) (M, M, error) {
	var st struct {
		Self                  M
		BackendState, Version string
		Peer                  map[string]M
	}
	var prefs M
	stale := E("Обновите список устройств", 409)
	if epoch == "" || json.Unmarshal(run(ctx, 2500*time.Millisecond, bin, "status", "--json"), &st) != nil ||
		json.Unmarshal(run(ctx, 2500*time.Millisecond, bin, "debug", "prefs"), &prefs) != nil || prefs == nil || idOf(st.Self) == "" ||
		st.BackendState != "Running" || !gb(st.Self, "Online") || gb(st.Self, "Expired") {
		return nil, nil, stale
	}
	snap := M{"self": st.Self, "backend_state": st.BackendState, "version": st.Version, "online": true, "prefs": prefs}
	if monitorEpoch(snap) != epoch {
		return nil, nil, stale
	}
	if id == "" {
		return st.Self, nil, nil
	}
	if idOf(st.Self) == id {
		return nil, nil, stale
	}
	var match M
	for _, p := range st.Peer {
		if idOf(p) != id {
			continue
		}
		if match != nil || !gb(p, "Online") || gb(p, "Expired") {
			return nil, nil, stale
		}
		match = p
	}
	if match == nil {
		return nil, nil, stale
	}
	return st.Self, match, nil
}

func diagnosticIP(m M) netip.Addr {
	for _, s := range strList(m["TailscaleIPs"]) {
		if ip, err := netip.ParseAddr(s); err == nil && ip.Is4() && netip.MustParsePrefix("100.64.0.0/10").Contains(ip) && ip.String() != "100.100.100.100" {
			return ip
		}
	}
	return netip.Addr{}
}

func (s *Service) pathDiagnostics(parent context.Context, body M) (M, error) {
	kind, id, epoch := gs(body, "kind"), gs(body, "id"), gs(body, "epoch")
	if epoch == "" || len(epoch) > 64 || !((kind == "path" && len(body) == 3 && id != "" && len(id) <= 256) || (kind == "dns" && len(body) == 2)) {
		return nil, E("invalid_request")
	}
	if !s.profileGate.TryRLock() {
		return nil, E("Дождитесь смены профиля", 409)
	}
	defer s.profileGate.RUnlock()
	select {
	case clientToolSlot <- struct{}{}:
		defer func() { <-clientToolSlot }()
	default:
		return nil, E("Роутер занят. Повторите запрос.", 503)
	}
	ctx, cancel := context.WithTimeout(parent, 32*time.Second)
	defer cancel()
	self, p, err := diagnosticNetwork(ctx, s.ts.bin, epoch, id, diagnosticCommand)
	if err != nil {
		return nil, err
	}
	out := M{"epoch": epoch, "kind": kind}
	if kind == "dns" {
		out["dns"] = diagnosticDNS(ctx)
	} else {
		src, ip := diagnosticIP(self), diagnosticIP(p)
		if !src.IsValid() || !ip.IsValid() || ip == src {
			return nil, E("Выберите известный узел сети", 409)
		}
		out["id"] = id
		out["before"] = monitorActivePath(p)
		_, start := readPerformance(time.Now(), true)
		if socket, e := awgSocket(idOf(self)); e == nil {
			q := probePeerSocket(ctx, socket, ip.String(), 1800*time.Millisecond)
			if q.Tried && q.RTT >= 0 {
				out["tsmp_ms"] = q.RTT
			}
		}
		sub, stop := context.WithTimeout(ctx, 17*time.Second)
		out["icmp"] = diagnosticEcho(sub, s.tun, src, ip)
		stop()
		perf, end := readPerformance(time.Now(), true)
		perf.cpuDeltas(start, end)
		if perf.CPU >= 0 {
			out["cpu"] = float64(perf.CPU) / 100
		}
		if perf.ClientCPU >= 0 {
			out["client_cpu"] = float64(perf.ClientCPU) / 100
		}
	}
	current, node, e := diagnosticNetwork(ctx, s.ts.bin, epoch, id, diagnosticCommand)
	if e != nil {
		return nil, e
	}
	if ctx.Err() != nil || diagnosticIP(current) != diagnosticIP(self) || diagnosticIP(node) != diagnosticIP(p) {
		return nil, E("Обновите список устройств", 409)
	}
	if id != "" {
		out["after"] = monitorActivePath(node)
	}
	out["at"] = time.Now().Unix()
	return out, nil
}

type diagnosticReply struct {
	state string // echo, timeout, too_large or error
	rtt   time.Duration
}

type diagnosticPing func(size int) diagnosticReply

func diagnosticSingle(ctx context.Context, tun string, src, dst netip.Addr) M {
	return withDiagnosticSocket(ctx, tun, src, dst, func(_ int, ping diagnosticPing) M {
		q := ping(64)
		switch q.state {
		case "echo":
			return M{"state": "echo", "ms": float64(q.rtt) / float64(time.Millisecond)}
		case "timeout":
			return M{"state": "timeout"}
		default:
			return M{"state": "error"}
		}
	})
}

func diagnosticEcho(ctx context.Context, tun string, src, dst netip.Addr) M {
	return withDiagnosticSocket(ctx, tun, src, dst, func(mtu int, ping diagnosticPing) M {
		return diagnosticSeries(ctx, mtu, ping, 160*time.Millisecond)
	})
}

func diagnosticSeries(ctx context.Context, mtu int, ping diagnosticPing, interval time.Duration) M {
	limit := min(mtu, 9000)
	out := M{"state": "error", "mtu": mtu, "limit": limit}
	if limit < 64 {
		return out
	}
	sent, received := 0, 0
	var total, jitter, prev time.Duration
	for i := 0; i < 8; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				out["state"] = "partial"
				return out
			case <-time.After(interval):
			}
		}
		q := ping(64)
		if q.state != "echo" && q.state != "timeout" {
			return out
		}
		sent++
		if q.state == "echo" {
			if received > 0 {
				jitter += max(q.rtt-prev, prev-q.rtt)
			}
			prev = q.rtt
			total += q.rtt
			received++
		}
		out["sent"], out["received"] = sent, received
	}
	if received == 0 {
		out["state"] = "silent"
		return out
	}
	out["mean_ms"] = math.Round(float64(total)/1e5/float64(received)) / 10
	if received > 1 {
		out["variation_ms"] = math.Round(float64(jitter)/1e5/float64(received-1)) / 10
	}
	// Bound the search. Only acknowledged sizes count as evidence. Never
	// infer a hard upper bound from missing echoes or a filtered ICMP error.
	lo, hi := 64, limit
	out["confirmed"] = lo
	var checks []M
	for i := 0; lo < hi && i < 14; i++ {
		n := (lo + hi + 1) / 2
		if i == 0 {
			n = hi
		}
		q := ping(n)
		if q.state == "timeout" && ctx.Err() == nil {
			q = ping(n)
		}
		if ctx.Err() != nil || q.state == "error" {
			out["state"] = "partial"
			return out
		}
		checks = append(checks, M{"size": n, "state": q.state})
		out["checks"] = checks
		switch q.state {
		case "echo":
			lo = n
			out["confirmed"] = lo
		case "timeout", "too_large":
			hi = n - 1
		default:
			return out
		}
	}
	out["state"] = "ok"
	return out
}
