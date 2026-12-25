package main

import (
	"context"
	"net"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func lanServiceReady(snap M) bool {
	self, prefs := gm(snap, "self"), gm(snap, "prefs")
	return gs(snap, "backend_state") == "Running" && gb(snap, "online") && !gb(self, "Expired") &&
		!gb(prefs, "ShieldsUp") && gs(prefs, "ControlURL") != "" && idOf(self) != "" && listIP(self).IsValid()
}
func lanServicePeerRows(snap M) ([]M, map[string]string) {
	rows := []M{}
	labels := map[string]string{}
	self := idOf(gm(snap, "self"))
	peers := nativeMaps(snap["peers"])
	count := map[string]int{}
	for _, p := range peers {
		count[idOf(p)]++
	}
	for _, p := range peers {
		id, ip := idOf(p), listIP(p)
		if !lanPeerID.MatchString(id) || id == self || count[id] != 1 || !ip.IsValid() || gb(p, "Expired") {
			continue
		}
		name := routerClientLabel(gs(p, "HostName"))
		if name == "" {
			name = ip.String()
		}
		labels[id] = name + " (" + ip.String() + ")"
		rows = append(rows, M{"id": id, "ip": ip.String(), "name": name, "online": gb(p, "Online")})
	}
	return rows, labels
}
func (s *Service) pauseLANServices() func() {
	r := &s.lanRelay
	r.syncMu.Lock()
	r.mu.Lock()
	r.clear()
	r.mu.Unlock()
	return func() {
		s.ts.invalidate()
		r.syncMu.Unlock()
	}
}

func (s *Service) lanServicePort() int {
	n, _ := readJSON(filepath.Join(s.state, "config.json"))["port"].(float64)
	return int(n)
}
func lanServiceManagementPort(port, panel int) bool {
	switch port {
	case 22, 53, 222, 5252, 8092, 42587, 42588, 42589:
		return true
	}
	return port == panel
}

func lanServiceReserved(port, panel int, st *serveState) bool {
	if lanServiceManagementPort(port, panel) || st == nil || !st.enabled || st.locked[servePortID{"", port}] != "" {
		return true
	}
	return slices.ContainsFunc(st.rules, func(x serveRule) bool { return x.Port == port && x.Service == "" })
}
func (s *Service) lanServiceView() (M, error) {
	snap, e := s.ts.snapshot(true)
	if e != nil {
		return nil, e
	}
	cfg, e := s.lanServiceRead(snap)
	if e != nil {
		return nil, e
	}
	peers, labels := lanServicePeerRows(snap)
	warnings := []string{}
	if !lanServiceReady(snap) {
		warnings = append(warnings, lanServiceBlocked)
	}
	clients, e := s.lanServiceClients()
	if e != nil {
		warnings = append(warnings, routerClientsUnavailable)
	}
	choices := []M{}
	for _, c := range clients {
		choices = append(choices, M{"name": c.Name, "ip": c.IP, "mac": c.MAC, "online": c.Online, "segment": c.Segment})
	}
	rules := []lanServiceRow{}
	for _, r := range cfg.Rules {
		row := lanServiceRow{lanServiceRule: r, Address: r.address(snap), Active: s.lanServiceActive(cfg.Realm, r)}
		switch {
		case !lanServiceClientOK(clients, r.IP, r.MAC):
			row.Issue = lanServiceMissing
		case slices.ContainsFunc(r.Peers, func(id string) bool { return labels[id] == "" }):
			row.Issue = lanServicePeers
		case r.Enabled && !row.Active:
			row.Issue = lanServiceStopped
		}
		rules = append(rules, row)
	}
	self := gm(snap, "self")
	ip := ""
	if a := listIP(self); a.IsValid() {
		ip = a.String()
	}
	return M{"revision": cfg.revision(), "ip": ip, "dns_name": serveName(gs(self, "DNSName")), "clients": choices, "peers": peers, "rules": rules, "warnings": warnings}, nil
}

type lanServiceRow struct {
	lanServiceRule
	Active  bool   `json:"active"`
	Address string `json:"address"`
	Issue   string `json:"issue"`
}

func (s *Service) validateLANService(snap M, r lanServiceRule) error {
	if !lanServiceReady(snap) {
		return E(lanServiceBlocked, 409)
	}
	_, known := lanServicePeerRows(snap)
	for _, id := range r.Peers {
		if known[id] == "" {
			return E(lanServicePeers, 409)
		}
	}
	clients, e := s.lanServiceClients()
	if e != nil {
		return e
	}
	if !lanServiceClientOK(clients, r.IP, r.MAC) {
		return E(lanServiceMissing, 409)
	}
	if lanServiceManagementPort(r.Port, s.lanServicePort()) {
		return E(lanServiceBusy, 409)
	}
	if r.Enabled {
		if e := s.sharePortBusy(snap, r.Port); e != nil {
			return e
		}
		st, e := s.serveState(snap)
		if e != nil {
			return e
		}
		if !st.enabled {
			return E(serveUnavailable, 409)
		}
		if lanServiceReserved(r.Port, s.lanServicePort(), st) {
			return E(lanServiceBusy, 409)
		}
	}
	return nil
}

func (s *Service) lanServiceChange(p, snap M, newID string) (lanServiceConfig, lanServiceConfig, lanServiceRule, lanServiceRule, error) {
	old, e := s.lanServiceRead(snap)
	if e != nil {
		return old, old, lanServiceRule{}, lanServiceRule{}, e
	}
	next, before, after, e := old.change(p, newID)
	// An offline device or a removed peer must not prevent revocation.
	if e == nil && (after.Enabled || gs(p, "operation") == "save") {
		e = s.validateLANService(snap, after)
	}
	return old, next, before, after, e
}
func (s *Service) planLANService(p, snap, record, preview M) error {
	id := randHex(16)
	_, _, before, after, e := s.lanServiceChange(p, snap, id)
	if e != nil {
		return e
	}
	record["lan_service_id"] = id
	_, known := lanServicePeerRows(snap)
	names := func(ids []string) string {
		names := []string{}
		for _, id := range ids {
			label := known[id]
			if label == "" {
				label = id
			}
			names = append(names, label)
		}
		return strings.Join(names, ", ")
	}
	preview["changes"] = []M{{"name": "Сервис устройства LAN", "before": before.summary(snap), "after": after.summary(snap)},
		{"name": "Разрешённые устройства", "before": names(before.Peers), "after": names(after.Peers)},
		{"name": "Включено", "before": before.Enabled, "after": after.Enabled}}
	preview["message"] = "Публикация действует только внутри Tailscale. Устройство LAN увидит адрес роутера. Проверяйте права доступа в самом приложении."
	if !after.Enabled {
		preview["message"] = "Этот порт не будет принимать подключения через панель. Остальные сервисы сохранятся."
	}
	return nil
}
func (s *Service) applyLANService(record M) (any, error) {
	s.lanServiceMu.Lock()
	defer s.lanServiceMu.Unlock()
	snap, e := s.ts.snapshot(true)
	if e != nil {
		return nil, e
	}
	if gs(record, "realm") != lanPeerRealm(snap) {
		return nil, E(lanServiceChanged, 409)
	}
	old, next, _, after, e := s.lanServiceChange(gm(record, "params"), snap, gs(record, "lan_service_id"))
	if e != nil {
		return nil, e
	}
	path := s.lanServicePath(next.Realm)
	if e = s.backupLANServices(old); e != nil {
		return nil, e
	}
	if e = writeJSON(path, next); e != nil {
		return nil, E("Не удалось сохранить правила устройств LAN.", 500)
	}
	// Reconcile now; the UI needs to know whether the kernel actually accepted
	// the binding. Never undo a revocation on account of a different failed port.
	e = s.syncLANServices()
	if after.Enabled && !s.lanServiceActive(next.Realm, after) {
		if err := writeJSON(path, old); err != nil {
			return nil, E("Не удалось восстановить правила устройств LAN. Проверьте конфигурацию.", 500)
		}
		_ = s.syncLANServices()
		if e != nil {
			return nil, e
		}
		return nil, E(lanServiceStopped, 409)
	}
	return M{"ok": true, "revision": next.revision()}, nil
}

// The default installation does not query any CLI or LAN inventory for
// background publishing. Profiles without rules do not open sockets.
func (s *Service) lanServiceTargets() (string, string, []lanServiceRule, error) {
	if files, _ := filepath.Glob(filepath.Join(s.state, "lan-services-*.json")); len(files) == 0 || s.updateActive() {
		return "", "", nil, nil
	}
	snap, e := s.ts.snapshot(false)
	if e != nil || !lanServiceReady(snap) {
		return "", "", nil, e
	}
	c, e := s.lanServiceRead(snap)
	if e != nil || !slices.ContainsFunc(c.Rules, func(r lanServiceRule) bool { return r.Enabled }) {
		return "", "", nil, e
	}
	clients, e := s.lanServiceClients()
	if e != nil {
		return "", "", nil, e
	}
	st, e := s.serveState(snap)
	if e != nil {
		return "", "", nil, e
	}
	port := s.lanServicePort()
	_, known := lanServicePeerRows(snap)
	rules := []lanServiceRule{}
	for _, r := range c.Rules {
		if !r.Enabled || lanServiceReserved(r.Port, port, st) || !lanServiceClientOK(clients, r.IP, r.MAC) {
			continue
		}
		r.Peers = slices.DeleteFunc(slices.Clone(r.Peers), func(id string) bool { return known[id] == "" })
		if len(r.Peers) > 0 {
			rules = append(rules, r)
		}
	}
	return c.Realm, listIP(gm(snap, "self")).String(), rules, nil
}

// Called after LocalAPI WhoIs identified the actual incoming connection.
// Check the current grant again, independently of the listener snapshot.
func (s *Service) lanServiceAllowed(realm string, rule lanServiceRule, peerID, peerIP string) bool {
	snap, e := s.ts.snapshot(false)
	if e != nil || !lanServiceReady(snap) || lanPeerRealm(snap) != realm || s.updateActive() {
		return false
	}
	if ip := listPeer(snap, peerID); !ip.IsValid() || ip.String() != peerIP {
		return false
	}
	c, e := s.lanServiceRead(snap)
	if e != nil {
		return false
	}
	i := c.index(rule.ID)
	if i < 0 {
		return false
	}
	r := c.Rules[i]
	return r.Enabled && r.Port == rule.Port && r.MAC == rule.MAC && r.IP == rule.IP && r.TargetPort == rule.TargetPort && slices.Contains(r.Peers, peerID)
}

func lanServiceDNS(v []netip.Addr, self netip.Addr) string {
	if len(v) == 0 || !self.IsValid() {
		return "unknown"
	}
	for _, ip := range v {
		if ip != self {
			return "mismatch"
		}
	}
	return "match"
}

// No user-supplied host, scheme or port in the diagnostic endpoint. Connect
// only to the pinned target of a reviewed rule and send no application bytes.
func (s *Service) checkLANService(ctx context.Context, p M) (M, error) {
	select {
	case s.lanChecks <- struct{}{}:
		defer func() { <-s.lanChecks }()
	default:
		return nil, E("Роутер занят. Повторите запрос.", 503)
	}
	if len(p) != 2 || !planIDRE.MatchString(gs(p, "id")) {
		return nil, E(lanServiceBad)
	}
	snap, e := s.ts.snapshot(true)
	if e != nil {
		return nil, e
	}
	c, e := s.lanServiceRead(snap)
	if e != nil {
		return nil, e
	}
	i := c.index(gs(p, "id"))
	if i < 0 || c.revision() != gs(p, "revision") {
		return nil, E(lanServiceChanged, 409)
	}
	r := c.Rules[i]
	check, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	start := time.Now()
	conn, err := s.lanServiceDial(check, r.IP, r.MAC, r.TargetPort)
	elapsed := time.Since(start).Milliseconds()
	if conn != nil {
		conn.Close()
	}
	dns := "none"
	if r.Domain != "" {
		lookup, stop := context.WithTimeout(ctx, 3*time.Second)
		defer stop()
		ips, _ := net.DefaultResolver.LookupNetIP(lookup, "ip4", r.Domain+".")
		dns = lanServiceDNS(ips, listIP(gm(snap, "self")))
	}
	return M{"reachable": err == nil, "active": s.lanServiceActive(c.Realm, r), "latency_ms": elapsed, "dns": dns}, nil
}
