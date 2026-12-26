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
	"time"
)

// Only the selected stable peer ID and its network binding are persisted.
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
		*h = monitorHistory{realm: realm, generation: h.generation + 1}
		if realm != "" {
			cfg := readJSON(s.monitorTargetPath())
			if gs(cfg, "realm") == realm {
				h.target = gs(cfg, "target")
			}
		}
	}
	return h
}

func (s *Service) setMonitorTarget(body M) (M, error) {
	target, ok := body["target"].(string)
	if !ok || len(body) != 2 || gs(body, "epoch") == "" || len(target) > 256 {
		return nil, E("Выберите устройство из списка")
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
	if peer, _ := monitorPeer(snap, target); target != "" && peer == nil {
		return nil, E("Выберите известный узел сети", 409)
	}
	m := &s.monitor
	m.historyMu.Lock()
	defer m.historyMu.Unlock()
	h := s.bindMonitor(realm)
	if h.target != target {
		if err := writeJSON(s.monitorTargetPath(), M{"target": target, "realm": realm}); err != nil {
			return nil, E("Не удалось сохранить выбор устройства", 500)
		}
		h.setTarget(target)
	}
	return M{"target": target}, nil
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
	v := h.view(time.Now(), period, span, step)
	m.historyMu.Unlock()
	v["epoch"] = monitorEpoch(snap)
	v["token_enabled"] = s.monitorTokenEnabled()
	return v, nil
}

func (s *Service) watchMonitor(ctx context.Context) {
	// Delay startup to let router startup and policy checks finish. One worker
	// owns the clock regardless of whether any browsers are open.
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
		}
	}
}

func monitorTSMP(snap M, target string) (float64, bool) {
	peer, ip := monitorPeer(snap, target)
	if ip == "" || !gb(peer, "Online") || gb(peer, "Expired") || !gb(snap, "online") || gs(snap, "backend_state") != "Running" {
		return -1, false
	}
	select {
	case clientToolSlot <- struct{}{}:
		defer func() { <-clientToolSlot }()
	default:
		return -1, false
	}
	socket, err := awgSocket(idOf(gm(snap, "self")))
	if err != nil {
		return -1, false
	}
	return probeMonitorSocket(socket, ip, 5*time.Second)
}

// Separate a timeout waiting for TSMP from a missing LocalAPI socket,
// unsupported operation, malformed reply or daemon error.
func probeMonitorSocket(socket, ip string, timeout time.Duration) (float64, bool) {
	conn, err := net.DialTimeout("unix", socket, time.Second)
	if err != nil {
		return -1, false
	}
	defer conn.Close()
	tx := &http.Transport{DisableKeepAlives: true, DialContext: func(context.Context, string, string) (net.Conn, error) { return conn, nil }}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	q := url.Values{"type": {"TSMP"}, "ip": {ip}, "size": {"0"}}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://local-tailscaled.sock/localapi/v0/ping?"+q.Encode(), nil)
	if err != nil {
		return -1, false
	}
	resp, err := tx.RoundTrip(req)
	if err != nil {
		return -1, errors.Is(err, context.DeadlineExceeded)
	}
	defer resp.Body.Close()
	var ping clientPong
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&ping) != nil {
		return -1, false
	}
	if ms, ok := ping.summary(ip)["ms"].(float64); ok {
		return ms, true
	}
	// A broken LocalAPI or a mismatched reply is not a lost probe.
	return -1, false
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
	realm := monitorRealm(snap)
	if err != nil || realm == "" {
		m.historyMu.Lock()
		h := &m.history
		if err == nil && (gs(snap, "backend_state") == "NeedsLogin" || gs(snap, "backend_state") == "NeedsMachineAuth") {
			s.bindMonitor("")
		} else if h.realm != "" {
			h.add(at, monitorPoint{latency: -1, invalid: true}, monitorCounts(nil, nil))
			h.events.observe(at, nil, nil)
		}
		m.historyMu.Unlock()
		return
	}
	m.historyMu.Lock()
	h := s.bindMonitor(realm)
	target, generation := h.target, h.generation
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
	if target != "" {
		p.latency, p.attempted = monitorTSMP(snap, target)
	}
	m.historyMu.Lock()
	defer m.historyMu.Unlock()
	if h.realm != realm || ctx.Err() != nil {
		return
	}
	if generation != h.generation {
		p.latency, p.attempted = -1, false
	}
	h.add(at, p, monitorCounts(iface, metrics))
	h.events.observe(at, snap, routing)
	h.events.checks(at, M{"mtu_state": mtu})
}
