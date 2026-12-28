package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

// Per-boot and per-network. No raw rule, host name, address or credential
// survives an observation. Missing data can never mean an empty table.
type ruleStamp struct {
	sum        [32]byte
	count      int
	components [5]int
}
type ruleScan map[string]ruleStamp
type ruleTimeline struct {
	mu          sync.Mutex
	realm       string
	last        ruleScan
	at          int64
	changes     []M
	diagnostics M
}

func (v ruleScan) capture(key, text string) {
	stamp := ruleStamp{sum: sha256.Sum256([]byte(text)), count: strings.Count(strings.TrimSuffix(text, "\n"), "\n") + 1}
	if !strings.HasPrefix(key, "rules") {
		for line := range strings.SplitSeq(text, "\n") {
			fields := strings.Fields(line)
			for i, tok := range fields {
				if i > 0 && (fields[i-1] == "-A" || fields[i-1] == "-j" || fields[i-1] == "-N" || fields[i-1] == "-g") {
					name := coexistComponent(tok)
					if strings.HasPrefix(tok, "TSK_") || strings.HasPrefix(tok, "ts-") || strings.HasPrefix(tok, "TSK-") {
						name = "tailscale"
					}
					if idx := slices.Index(ruleFamilies[:], name); idx >= 0 {
						stamp.components[idx]++
						break
					}
				}
			}
		}
	}
	v[key] = stamp
}

var ruleFamilies = [...]string{"xkeen", "hydraroute", "neofit", "zerotier", "tailscale"}

func (h *ruleTimeline) record(realm string, at int64, scan ruleScan, diagnostics ...M) {
	if realm == "" || len(scan) == 0 {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if realm != h.realm {
		h.realm = realm
		h.last = ruleScan{}
		h.changes = nil
		h.at = 0
	}
	if at < h.at {
		return
	}
	keys := make([]string, 0, len(scan))
	for k := range scan {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		cur := scan[k]
		if old, ok := h.last[k]; ok && old != cur {
			ev := M{"at": at, "table": k, "from": old.count, "to": cur.count}
			components := map[string]int{}
			for i, name := range ruleFamilies {
				if delta := cur.components[i] - old.components[i]; delta != 0 {
					components[name] = delta
				}
			}
			if len(components) > 0 {
				ev["components"] = components
			}
			h.changes = append(h.changes, ev)
		}
		h.last[k] = cur
	}
	if len(h.changes) > 64 {
		h.changes = slices.Clone(h.changes[len(h.changes)-64:])
	}
	h.diagnostics = nil
	if len(diagnostics) > 0 {
		h.diagnostics = diagnostics[0]
	}
	h.at = at
}

func (h *ruleTimeline) view(realm string) M {
	h.mu.Lock()
	defer h.mu.Unlock()
	if realm == "" || h.realm != realm {
		return M{"at": 0, "tables": 0, "events": []M{}}
	}
	v := M{"at": h.at, "tables": len(h.last), "events": append([]M{}, h.changes...)}
	if h.diagnostics != nil {
		v["check"] = h.diagnostics
	}
	return v
}

// Reuse the read-only compatibility scanner. The periodic pass is independent of
// the number of open browsers and runs only on a real Entware installation.
func (s *Service) sampleRuleHistory(ctx context.Context) {
	if s.state != liveState || s.ts == nil || !s.profileGate.TryRLock() {
		return
	}
	defer s.profileGate.RUnlock()
	snap, err := s.ts.snapshot(false)
	if err != nil || monitorRealm(snap) == "" || !gb(snap, "online") {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	s.scanRuleState(ctx, nil, monitorRealm(snap))
}

// Temperature and load use a single pass over bounded samples. A missing
// reading is a gap, never a zero temperature. Loss is for the monitor target.
func (h *monitorHistory) insightView(now int64, period string) M {
	span, n := int64(3600), 60
	switch period {
	case "day":
		span, n = 86400, 48
	case "week":
		span, n = 604800, 56
	}
	step := span / int64(n)
	points := make([]any, n)
	var peak, latest int32 = -1000, -1000
	var sum int64
	var total, hot, busy, tight, attempts, answers, samples int
	var latency float64
	for i := 1; i <= len(h.points); i++ {
		p := &h.points[(h.next+monitorCapacity-i)%monitorCapacity]
		age := now - p.at
		if age >= span {
			break
		}
		if age < 0 {
			continue
		}
		if age < 300 && !p.invalid && p.attempted {
			attempts++
			if p.latency >= 0 {
				answers++
				latency += p.latency
			}
		}
		r := p.resources
		if r == nil {
			continue
		}
		if age < 300 {
			samples++
			if r.CPU >= 9000 {
				busy++
			}
			if r.RAM >= 9000 {
				tight++
			}
			if r.Temp >= 850 {
				hot++
			}
		}
		if r.Temp == -1000 {
			continue
		}
		if latest == -1000 {
			latest = r.Temp
		}
		peak = max(peak, r.Temp)
		total++
		sum += int64(r.Temp)
		ix := n - 1 - int(age/step)
		if old, ok := points[ix].(int32); !ok || r.Temp > old {
			points[ix] = r.Temp
		}
	}
	hints := []string{}
	if hot > 0 {
		hints = append(hints, "heat")
	}
	if busy >= 2 {
		hints = append(hints, "cpu")
	}
	if tight >= 2 {
		hints = append(hints, "ram")
	}
	if attempts >= 3 && answers < attempts {
		hints = append(hints, "loss")
	}
	if answers >= 2 && latency/float64(answers) >= 150 {
		hints = append(hints, "delay")
	}
	v := M{"trend": h.heatTrend(now), "points": points, "step": step, "start": now - span, "samples": samples, "attempts": attempts, "answers": answers, "hints": hints}
	if total > 0 {
		v["peak"] = peak
		v["latest"] = latest
		v["mean"] = sum / int64(total)
	}
	return v
}

func (s *Service) networkInsights(ctx context.Context, q M) (M, error) {
	period := gs(q, "period")
	if period != "hour" && period != "day" && period != "week" || len(q) != 2 && len(q) != 3 {
		return nil, E("invalid_request")
	}
	host := ""
	if len(q) == 3 {
		host = siteDomain(gs(q, "site"))
		if host == "" || proxyWebName(host) != host || len(host) > 253 || host != strings.ToLower(strings.TrimSpace(gs(q, "site"))) {
			return nil, E("invalid_destination")
		}
	}
	if s.ts == nil || !s.profileGate.TryRLock() {
		return nil, E("changed", 409)
	}
	snap, err := s.ts.snapshot(false)
	s.profileGate.RUnlock()
	if err != nil || monitorRealm(snap) == "" || gs(q, "epoch") != monitorEpoch(snap) {
		return nil, E("changed", 409)
	}
	realm := monitorRealm(snap)
	v := M{"epoch": gs(q, "epoch"), "period": period}
	if host != "" {
		v["test"] = diagnoseSite(ctx, host, snap, s.tun)
	}
	if !s.profileGate.TryRLock() {
		return nil, E("changed", 409)
	}
	defer s.profileGate.RUnlock()
	after, err := s.ts.snapshot(false)
	if err != nil || monitorRealm(after) != realm || monitorEpoch(after) != gs(q, "epoch") {
		return nil, E("changed", 409)
	}
	v["rules"] = s.ruleHistory.view(realm)
	s.monitor.historyMu.Lock()
	defer s.monitor.historyMu.Unlock()
	h := &s.monitor.history
	if h.realm != realm {
		h = &monitorHistory{}
	}
	now := time.Now().Unix()
	resources := h.insightView(now, period)
	v["daily"] = h.daily.view(now)
	v["resources"] = resources
	v["continuity"] = h.links.view(resources["start"].(int64), now)
	v["archive"] = h.archive.view()
	v["outages"] = h.insightGaps(resources["start"].(int64), now)
	v["disconnects"] = h.disconnects.view(resources["start"].(int64), now)
	if h.archive.EventID != "" {
		v["older_disconnects"] = h.disconnects.view(now-eventDays*86400+1, resources["start"].(int64)-1)
	}
	return v, nil
}

func siteAddress(ips []netip.Addr) netip.Addr {
	var pick netip.Addr
	for _, v := range ips {
		v = v.Unmap()
		if !proxyPublicWebIP(v) {
			return netip.Addr{}
		}
		if !pick.IsValid() || v.Is4() && !pick.Is4() {
			pick = v
		}
	}
	return pick
}

// Only the requested DNS name, port 443 and HEAD /. Pin a validated public
// address, disable proxies and redirects, send no cookie and discard headers.
func siteHandshake(parent context.Context, host string, lookup trafficResolver) M {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	return siteAttempts(ctx, host, lookup, siteAttempt)
}

func diagnoseSite(ctx context.Context, host string, snap M, tun string) M {
	v := siteHandshake(ctx, host, net.DefaultResolver.LookupNetIP)
	if dev := gs(v, "route"); dev != "" {
		if dev == tun || dev == "tailscale0" {
			describePrimary(v, snap)
		} else if n := readTrafficProviders(ctx)[dev]; n != "" {
			v["provider"] = n
		}
	}
	return v
}

func describePrimary(v, snap M) {
	ip, e := netip.ParseAddr(gs(v, "ip"))
	if e != nil {
		return
	}
	bits := -1
	owner := ""
	for _, peer := range nativeMaps(snap["peers"]) {
		if !gb(peer, "Online") || gb(peer, "Expired") {
			continue
		}
		for _, raw := range strList(peer["PrimaryRoutes"]) {
			p, e := netip.ParsePrefix(raw)
			if e != nil || !p.Contains(ip) || p.Bits() < bits {
				continue
			}
			if p.Bits() == bits && owner != idOf(peer) {
				owner = ""
				delete(v, "primary")
				v["ambiguous"] = true
				continue
			}
			bits = p.Bits()
			owner = idOf(peer)
			v["primary"] = gs(peer, "HostName")
			v["prefix"] = p.Masked().String()
			delete(v, "ambiguous")
		}
	}
}

// Only pre-request failures may be repeated. Pin the second TCP connection
// to the same validated DNS set and keep the original deadline.
func siteAttempts(ctx context.Context, host string, lookup trafficResolver, probe func(context.Context, string, netip.Addr, M)) M {
	var ips []netip.Addr
	var dnsMS int64
	first, firstCause := "", ""
	for i := 1; ; i++ {
		v := M{"stage": "dns", "attempts": i}
		if first != "" {
			v["first_stage"] = first
			if firstCause != "" {
				v["first_cause"] = firstCause
			}
		}
		if len(ips) == 0 {
			start := time.Now()
			dns, stop := context.WithTimeout(ctx, 2400*time.Millisecond)
			found, err := lookup(dns, "ip", host+".")
			stop()
			dnsMS += time.Since(start).Milliseconds()
			v["dns_ms"] = dnsMS
			if err != nil {
				noteSiteError(v, err)
				var dn *net.DNSError
				if i == 1 && ctx.Err() == nil && errors.As(err, &dn) && (dn.IsTimeout || dn.IsTemporary) && !dn.IsNotFound {
					first = "dns"
					firstCause = gs(v, "cause")
					continue
				}
				return v
			}
			if len(found) == 0 {
				v["cause"] = "dns_empty"
				return v
			}
			ips = found
		}
		v["dns_ms"] = dnsMS
		if len(ips) > 64 {
			v["cause"] = "dns_limit"
			v["stage"] = "restricted"
			return v
		}
		addr := siteAddress(ips)
		if !addr.IsValid() {
			v["cause"] = "dns_private"
			v["stage"] = "restricted"
			return v
		}
		if i > 1 && first != "dns" {
			for _, ip := range ips {
				if ip = ip.Unmap(); ip != addr && ip.Is4() == addr.Is4() {
					addr = ip
					break
				}
			}
		}
		run := ctx
		if i == 1 {
			sub, cancel := context.WithTimeout(ctx, 4400*time.Millisecond)
			run = sub
			probe(run, host, addr, v)
			cancel()
		} else {
			probe(run, host, addr, v)
		}
		if i == 2 || ctx.Err() != nil || !gb(v, "retry") {
			delete(v, "retry")
			return v
		}
		first = gs(v, "stage")
		firstCause = gs(v, "cause")
	}
}
func siteAttempt(ctx context.Context, host string, addr netip.Addr, v M) {
	requestSite(ctx, host, addr, v, false)
}
func requestSite(ctx context.Context, host string, addr netip.Addr, v M, sample bool) {
	start := time.Now()
	v["ip"] = addr.String()
	rt := lookupTraffic(func(args ...string) (string, bool) { return trafficIP(ctx, args...) }, routerClient{}, addr)
	if rt.dev != "" {
		v["route"] = rt.dev
	}
	v["stage"] = "restricted"
	start = time.Now()
	ioGate := sharedProxyIO{interfaces: net.InterfaceAddrs, dial: func(c context.Context, network, target string) (net.Conn, error) {
		v["stage"] = "tcp"
		conn, err := (&net.Dialer{Timeout: 4 * time.Second}).DialContext(c, network, target)
		if err != nil {
			noteSiteError(v, err)
		}
		return conn, err
	}}
	conn, err := ioGate.open(ctx, addr.String(), 443)
	v["tcp_ms"] = time.Since(start).Milliseconds()
	if err != nil {
		if gs(v, "stage") == "tcp" {
			v["retry"] = true
		}
		return
	}
	defer conn.Close()
	release := context.AfterFunc(ctx, func() { conn.Close() })
	defer release()
	if until, ok := ctx.Deadline(); ok {
		conn.SetDeadline(until)
	}
	if a, ok := conn.LocalAddr().(*net.TCPAddr); ok {
		if list, e := net.Interfaces(); e == nil {
			for _, d := range list {
				addrs, _ := d.Addrs()
				for _, raw := range addrs {
					if n, ok := raw.(*net.IPNet); ok && n.IP.Equal(a.IP) {
						v["source_dev"] = d.Name
					}
				}
			}
		}
	}
	v["stage"] = "tls"
	start = time.Now()
	client := tls.Client(conn, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	err = client.HandshakeContext(ctx)
	v["tls_ms"] = time.Since(start).Milliseconds()
	if err != nil {
		noteSiteError(v, err)
		var cert *tls.CertificateVerificationError
		var op *net.OpError
		if errors.As(err, &cert) {
			v["certificate_error"] = true
		} else if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, context.DeadlineExceeded) || errors.As(err, &op) {
			v["retry"] = true
		}
		return
	}
	v["stage"] = "http"
	method := http.MethodHead
	if sample {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://"+host+"/", nil)
	if err != nil {
		return
	}
	req.Close = true
	if sample {
		req.Header.Set("Accept-Encoding", "identity")
		req.Header.Set("Range", "bytes=0-131071")
	}
	start = time.Now()
	if err = req.Write(client); err != nil {
		noteSiteError(v, err)
		return
	}
	reader := &io.LimitedReader{R: client, N: 16384}
	resp, err := http.ReadResponse(bufio.NewReader(reader), req)
	v["reply_ms"] = time.Since(start).Milliseconds()
	if err != nil {
		noteSiteError(v, err)
		return
	}
	if sample {
		// Close the socket before Body.Close to prevent an unbounded drain.
		reader.N += routeSampleBytes
		if resp.StatusCode == 200 || resp.StatusCode == 206 {
			v["bps"] = bodySample(resp.Body, start)
		}
		conn.Close()
	}
	resp.Body.Close()
	if !sample {
		if code := siteHTTPResult(resp.StatusCode); code != "" {
			v["cause"] = code
		}
	}
	v["status"] = resp.StatusCode
	v["stage"] = "done"
	return
}
