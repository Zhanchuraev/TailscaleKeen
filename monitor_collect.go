package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// Only stable peer IDs and their network binding determine the probe targets.
// Never accept an address, host name or executable from an API request.
func (s *Service) monitorTargetPath() string { return filepath.Join(s.state, "monitor-target.json") }

func monitorPeer(snap M, target string) (M, string) {
	if target == "" || len(target) > 256 || idOf(gm(snap, "self")) == target {
		return nil, ""
	}
	for _, peer := range peersOf(snap) {
		if idOf(peer) != target {
			continue
		}
		for _, raw := range strList(peer["TailscaleIPs"]) {
			ip, err := netip.ParseAddr(raw)
			if err == nil && ip.Zone() == "" && ip.IsGlobalUnicast() && !ip.Is4In6() {
				return peer, ip.String()
			}
		}
	}
	return nil, ""
}

// Under historyMu. A change of profile must not reuse observations or select
// an unrelated node with an identical numeric Headscale ID.
func (s *Service) bindMonitor(realm string) *monitorHistory {
	h := &s.monitor.history
	if h.realm != realm {
		s.persistMonitor(h, true)
		*h = monitorHistory{realm: realm, generation: h.generation + 1}
		if realm != "" {
			cfg := readJSON(s.monitorTargetPath())
			if gs(cfg, "realm") == realm {
				h.selection = gs(cfg, "selection")
				if raw, ok := cfg["targets"]; ok {
					if ids, valid := monitorIDs(raw); valid && len(ids) > 0 {
						h.target, h.others = ids[0], ids[1:]
					}
				} else if id := gs(cfg, "target"); len(id) <= 256 {
					h.target = id
				}
			}
		}
		if realm != "" {
			s.openMonitorArchive(h, time.Now())
		}
	}
	return h
}

func (s *Service) setMonitorTarget(body M) (M, error) {
	target, legacy := body["target"].(string)
	ids, valid := monitorIDs(body["targets"])
	if legacy && len(body) == 2 && len(target) <= 256 {
		ids = []string{}
		if target != "" {
			ids = append(ids, target)
		}
	} else if legacy || len(body) != 3 || !valid || gs(body, "revision") == "" {
		return nil, E("Выберите до четырёх устройств из списка")
	}
	if gs(body, "epoch") == "" {
		return nil, E("Обновите список устройств")
	}
	if !s.profileGate.TryRLock() {
		return nil, E("Дождитесь смены профиля", 409)
	}
	defer s.profileGate.RUnlock()
	snap, err := s.ts.snapshot(false)
	if err != nil {
		return nil, err
	}
	realm := monitorRealm(snap)
	if realm == "" || monitorEpoch(snap) != gs(body, "epoch") {
		return nil, E("Сеть изменилась. Обновите список устройств.", 409)
	}
	for _, id := range ids {
		if peer, _ := monitorPeer(snap, id); peer == nil {
			return nil, E("Выберите известный узел сети", 409)
		}
	}
	m := &s.monitor
	m.historyMu.Lock()
	defer m.historyMu.Unlock()
	h := s.bindMonitor(realm)
	if (legacy && len(h.others) > 0) || (!legacy && gs(body, "revision") != h.targetRevision()) {
		return nil, E("Список уже изменён. Обновите страницу.", 409)
	}
	if !slices.Equal(h.monitoredIDs(), ids) {
		target = ""
		if len(ids) > 0 {
			target = ids[0]
		}
		selection := b64Token()
		if err := writeJSON(s.monitorTargetPath(), M{"target": target, "targets": ids, "realm": realm, "selection": selection}); err != nil {
			return nil, E("Не удалось сохранить выбор устройств", 500)
		}
		h.selection = selection
		h.setTargets(ids)
	}
	return M{"target": h.target, "targets": h.monitoredIDs(), "target_revision": h.targetRevision()}, nil
}

func (s *Service) monitorAlerts(snap M) []M {
	m := &s.monitor
	m.historyMu.Lock()
	defer m.historyMu.Unlock()
	if realm := monitorRealm(snap); realm == "" || realm != m.history.realm {
		return []M{}
	}
	a, _ := m.history.events.lists(time.Now())
	return a
}

func (s *Service) monitorAlertCount(snap M) int {
	extra := s.recoverySummary(snap).alerts()
	m := &s.monitor
	m.historyMu.Lock()
	defer m.historyMu.Unlock()
	if realm := monitorRealm(snap); realm == "" || realm != m.history.realm {
		return extra
	}
	return m.history.events.count() + extra
}

func (s *Service) monitorHistoryView(period string) (M, error) {
	var span, step int64
	switch period {
	case "", "hour":
		period, span, step = "hour", 3600, 60
	case "day":
		span, step = 86400, 300
	case "week":
		span, step = 7*86400, 1800
	case "paths":
		return s.localPathHistory()
	case "paths-week":
		return s.localPathWindow(7)
	case "paths-month":
		return s.localPathWindow(30)
	default:
		return nil, E("Неизвестный период истории")
	}
	if !s.profileGate.TryRLock() {
		return nil, E("Дождитесь смены профиля", 409)
	}
	defer s.profileGate.RUnlock()
	snap, err := s.ts.snapshot(false)
	if err != nil {
		return nil, err
	}
	m := &s.monitor
	m.historyMu.Lock()
	h := s.bindMonitor(monitorRealm(snap))
	now := time.Now()
	v := h.view(now, period, span, step)
	v["memory_watch"] = h.memory.view(now.Unix())
	v["presence"] = h.presence.view(now.Unix())
	v["availability"] = h.presence.availability(now.Unix())
	v["archive"] = h.archive.view()
	m.historyMu.Unlock()
	v["epoch"] = monitorEpoch(snap)
	v["token_enabled"] = s.monitorTokenEnabled()
	return v, nil
}

func (s *Service) watchMonitor(ctx context.Context) {
	// Delay startup to let router startup and policy checks finish. One worker
	// owns the clock regardless of whether any browsers are open.
	tick := 0
	timer := time.NewTimer(8 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			timer.Reset(time.Minute)
			s.sampleMonitor(ctx)
			s.sampleRecovery(ctx)
			if tick%5 == 0 {
				s.sampleRuleHistory(ctx)
			}
			tick++
		}
	}
}

func monitorTSMP(snap M, target string) (float64, bool) {
	q := monitorPeerBatch(context.Background(), snap, []string{target})[0]
	if !q.Tried {
		return -1, false
	}
	return float64(q.RTT), true
}

func peerPathCode(path string) uint8 {
	for i, k := range monitorPaths {
		if path == k {
			return uint8(i + 1)
		}
	}
	return 0
}

func monitorActivePath(peer M) string {
	if gb(peer, "Online") && gb(peer, "Active") {
		switch {
		case gs(peer, "CurAddr") != "":
			return "direct"
		case gs(peer, "PeerRelay") != "":
			return "relay"
		case gs(peer, "Relay") != "":
			return "derp"
		}
	}
	return "unknown"
}

// One slot and one clock per group. No per-tab probes or separate CLI
// processes. Idle peers' configured home DERP region is not their active path.
func monitorPeerBatch(ctx context.Context, snap M, ids []string) (out [monitorMaxPeers]peerQuality) {
	if len(ids) == 0 || len(ids) > monitorMaxPeers || !gb(snap, "online") || gs(snap, "backend_state") != "Running" || ctx.Err() != nil {
		return
	}
	var ips [monitorMaxPeers]string
	anyOnline := false
	for i, id := range ids {
		peer, ip := monitorPeer(snap, id)
		if ip != "" && gb(peer, "Online") && !gb(peer, "Expired") {
			ips[i], out[i].Path, anyOnline = ip, peerPathCode(monitorActivePath(peer)), true
		}
	}
	if !anyOnline {
		return
	}
	select {
	case clientToolSlot <- struct{}{}:
		defer func() { <-clientToolSlot }()
	default:
		return
	}
	socket, err := awgSocket(idOf(gm(snap, "self")))
	if err != nil {
		return
	}
	var wg sync.WaitGroup
	for i, ip := range ips {
		if ip == "" {
			continue
		}
		wg.Add(1)
		go func(i int, ip string) {
			defer wg.Done()
			q := probePeerSocket(ctx, socket, ip, 5*time.Second)
			if q.Path == 0 {
				q.Path = out[i].Path
			}
			out[i] = q
		}(i, ip)
	}
	wg.Wait()
	return
}

func probeMonitorSocket(socket, ip string, timeout time.Duration) (float64, bool) {
	q := probePeerSocket(context.Background(), socket, ip, timeout)
	if !q.Tried {
		return -1, false
	}
	return float64(q.RTT), true
}

// Only count a reply timeout as loss, never cancellation or a broken LocalAPI.
func probePeerSocket(parent context.Context, socket, ip string, timeout time.Duration) peerQuality {
	dialer := net.Dialer{Timeout: time.Second}
	conn, err := dialer.DialContext(parent, "unix", socket)
	if err != nil {
		return peerQuality{}
	}
	defer conn.Close()
	tx := &http.Transport{DisableKeepAlives: true, DialContext: func(context.Context, string, string) (net.Conn, error) { return conn, nil }}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	q := url.Values{"type": {"TSMP"}, "ip": {ip}, "size": {"0"}}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://local-tailscaled.sock/localapi/v0/ping?"+q.Encode(), nil)
	if err != nil {
		return peerQuality{}
	}
	resp, err := tx.RoundTrip(req)
	if err != nil {
		if parent.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
			return peerQuality{RTT: -1, Tried: true}
		}
		return peerQuality{}
	}
	defer resp.Body.Close()
	var ping clientPong
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&ping) != nil {
		return peerQuality{}
	}
	summary := ping.summary(ip)
	if ms, ok := summary["ms"].(float64); ok {
		return peerQuality{RTT: float32(ms), Tried: true, Path: peerPathCode(gs(summary, "path"))}
	}
	return peerQuality{}
}

func (s *Service) sampleMonitor(ctx context.Context) {
	if !s.profileGate.TryRLock() {
		return
	}
	defer s.profileGate.RUnlock()
	m := &s.monitor
	snap, err := s.ts.snapshot(false)
	if ctx.Err() != nil {
		return
	}
	at := time.Now()
	resources, ticks := readPerformance(at, s.state == liveState)
	panel := int64(-1)
	if s.state == liveState {
		panel = panelRSS()
	}
	realm := monitorRealm(snap)
	if err != nil || realm == "" {
		m.historyMu.Lock()
		h := &m.history
		if err == nil && (gs(snap, "backend_state") == "NeedsLogin" || gs(snap, "backend_state") == "NeedsMachineAuth") {
			s.bindMonitor("")
		} else if h.realm != "" {
			resources.cpuDeltas(h.baseline, ticks)
			h.baseline = ticks
			h.add(at, monitorPoint{resources: &resources, latency: -1, invalid: true}, monitorCounts(nil, nil))
			h.observeDiagnostics(at, nil, ticks, panel, resources)
			s.persistMonitor(h, false)
			h.events.observe(at, nil, nil)
		}
		m.historyMu.Unlock()
		return
	}
	m.historyMu.Lock()
	h := s.bindMonitor(realm)
	ids, generation := h.monitoredIDs(), h.generation
	m.historyMu.Unlock()
	// Collect a fresh baseline once per minute even if the UI just read the
	// passive cache, so physical counters always use the actual sample interval.
	iface := s.metrics(snap)
	if !gb(snap, "online") || gs(snap, "backend_state") != "Running" {
		iface = nil
	}
	metrics := s.monitorMetrics()
	if ctx.Err() != nil {
		return
	}
	routing := s.monitorRoutes(snap)
	s.sampleSubnetHA(ctx, at, snap, routing)
	p := monitorPoint{up: gb(snap, "online") && gs(snap, "backend_state") == "Running", latency: -1}
	for _, peer := range peersOf(snap) {
		p.total++
		if gb(peer, "Online") {
			p.online++
		}
	}
	for _, row := range nativeMaps(routing["routes"]) {
		if gs(row, "source") == "peer" && gb(row, "primary") && gb(row, "online") {
			p.routes++
		}
	}
	if !gb(routing, "complete") {
		p.routes = -1
	}
	mtu := "unknown"
	if link, e := net.InterfaceByName(s.tun); e == nil && link.MTU > 0 {
		mtu = "ok"
		if link.MTU < 1280 {
			mtu = "warn"
		}
	}
	if ctx.Err() != nil {
		return
	}
	p.peerSamples = monitorPeerBatch(ctx, snap, ids)
	p.primaryQuality()
	var lan []routerClient
	var lanOK bool
	var uplinks M
	var wan map[string]providerSample
	if s.state == liveState {
		lan, lanOK = monitorHotspot(ctx)
		uplinks = readUplinkStatus(ctx)
		wan = sampleWAN(ctx, uplinks)
	}
	traffic := s.sampleListTraffic(ctx, snap)
	m.historyMu.Lock()
	defer m.historyMu.Unlock()
	if h.realm != realm || ctx.Err() != nil {
		return
	}
	if generation != h.generation {
		p.peerSamples = [monitorMaxPeers]peerQuality{}
		p.latency, p.attempted = -1, false
	}
	resources.cpuDeltas(h.baseline, ticks)
	h.baseline = ticks
	p.resources = &resources
	h.add(at, p, monitorCounts(iface, metrics))
	h.links.record(at.Unix(), snap, uplinks)
	h.observeDiagnostics(at, snap, ticks, panel, resources)
	h.links.recordRates(at.Unix(), wan, resources, &h.events)
	h.devices.sample(at.Unix(), realm, snap, lan, lanOK)
	h.lists.add(at.Unix(), traffic)
	s.persistMonitor(h, false)
	h.events.observe(at, snap, routing)
	h.events.probeLoss(at, snap, h.monitoredIDs(), p.peerSamples)
	h.events.checks(at, M{"mtu_state": mtu})
}
