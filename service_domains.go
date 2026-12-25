package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	domainBad     = "Проверьте домены и порты. Укажите до 64 уникальных доменов и разные порты прокси и приложения."
	domainBusy    = "Порт занят или зарезервирован. Выберите свободный порт от 1024 до 65535."
	domainChanged = "Профиль или правила доменов изменились. Обновите список."
	domainCorrupt = "Не удалось прочитать правила доменов. Проверьте файл настроек текущего профиля."
	domainWrite   = "Не удалось сохранить правила доменов."
	domainNginx   = "Не удалось запустить отдельный nginx из Entware. Выберите встроенный прокси или проверьте установку nginx."
	domainPreview = "Прокси принимает HTTP только на 127.0.0.1. Проверьте существующие перенаправления на этот порт. DNS и правила Serve не изменятся."
)

type serviceDomainRule struct {
	Domain     string `json:"domain"`
	TargetPort int    `json:"target_port"`
	Enabled    bool   `json:"enabled"`
}
type serviceDomainConfig struct {
	Realm  string              `json:"realm"`
	Engine string              `json:"engine"`
	Port   int                 `json:"port"`
	Rules  []serviceDomainRule `json:"rules"`
}

func (c serviceDomainConfig) revision() string { return policyRevision(M{"domains": c}) }
func (c serviceDomainConfig) enabled() bool {
	return slices.ContainsFunc(c.Rules, func(r serviceDomainRule) bool { return r.Enabled })
}
func (c serviceDomainConfig) uses(port int) bool {
	return c.Port == port || slices.ContainsFunc(c.Rules, func(r serviceDomainRule) bool { return r.TargetPort == port && r.Enabled })
}
func domainAddress(port int) string { return "127.0.0.1:" + strconv.Itoa(port) }

func domainPortValid(port int) bool {
	switch port {
	case 1900, 5353, 41641, 42588, 42589:
		return false
	}
	return port >= 1024 && port <= 65535 && !lanServiceManagementPort(port, 0)
}

// Offer a free local port without opening a socket on a read-only page.
// The kernel makes the definitive reservation during apply.
func (s *Service) suggestedDomainPort(c serviceDomainConfig) int {
	busy := localTCPListeners()
	busy[s.lanServicePort()] = true
	for _, r := range c.Rules {
		busy[r.TargetPort] = true
	}
	for port := 18081; port < 19081; port++ {
		if !busy[port] && !s.shares.reserves(port) && !s.funnelTargetBusy(port) {
			return port
		}
	}
	return 0
}

func localTCPListeners() map[int]bool {
	busy := map[int]bool{}
	for _, table := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		f, err := os.Open(table)
		if err != nil {
			continue
		}
		rows := bufio.NewScanner(f)
		for rows.Scan() {
			fields := strings.Fields(rows.Text())
			if len(fields) < 4 || fields[3] != "0A" {
				continue
			}
			_, p, _ := strings.Cut(fields[1], ":")
			if n, err := strconv.ParseUint(p, 16, 16); err == nil {
				busy[int(n)] = true
			}
		}
		_ = f.Close()
	}
	return busy
}

func (c serviceDomainConfig) validate() error {
	if c.Engine != "builtin" && c.Engine != "nginx" || c.Rules == nil || len(c.Rules) > 64 {
		return E(domainBad)
	}
	if !domainPortValid(c.Port) {
		return E(domainBusy)
	}
	seen := map[string]bool{}
	for _, r := range c.Rules {
		name := r.Domain
		dot := strings.LastIndexByte(name, '.')
		if dot <= 0 || strings.Trim(name[dot+1:], "0123456789-") == "" || clientDomain(name) != name || serveName(name) != name ||
			name == "metadata.google.internal" || name == "metadata.goog" || strings.HasSuffix(name, ".localhost") || seen[name] || r.TargetPort == c.Port {
			return E(domainBad)
		}
		if !domainPortValid(r.TargetPort) {
			return E(domainBusy)
		}
		seen[name] = true
	}
	return nil
}

// Reserve both the listener and its destinations during panel port trials.
// The inverse check runs in Ports.begin while it holds its own lock.
func (s *Service) serviceDomainPortBusy(port int) bool {
	// Publish reserved before clearing staged. Read in the opposite order
	// so a port trial cannot miss both during a handover.
	next, c := s.domains.staged.Load(), s.domains.reserved.Load()
	return c != nil && c.uses(port) || next != nil && next.uses(port)
}
func (s *Service) validateServiceDomains(c serviceDomainConfig) error {
	if err := c.validate(); err != nil {
		return err
	}
	busy := func(port int) bool {
		return port == c.Port || slices.ContainsFunc(c.Rules, func(r serviceDomainRule) bool { return r.TargetPort == port })
	}
	if busy(s.lanServicePort()) || c.enabled() && (s.shares.reserves(c.Port) || s.funnelTargetBusy(c.Port)) {
		return E(domainBusy, 409)
	}
	if s.reboot != nil && s.reboot.ports != nil {
		ports := s.reboot.ports
		ports.mu.Lock()
		defer ports.mu.Unlock()
		for p := range ports.servers {
			if busy(p) {
				return E(domainBusy, 409)
			}
		}
	}
	return nil
}

func (s *Service) serviceDomainPath(realm string) string {
	return filepath.Join(s.state, "service-domains-"+realm+".json")
}

// Decode only the exact rule schema. Reject null flags, aliases such as
// "Enabled", and any additional fields, even in disabled rules.
func decodeServiceDomains(raw []byte, realm string) (serviceDomainConfig, error) {
	var c serviceDomainConfig
	var fields M
	if json.Unmarshal(raw, &fields) != nil || json.Unmarshal(raw, &c) != nil || len(fields) != 4 || gs(fields, "realm") != realm ||
		gs(fields, "engine") != c.Engine || fields["port"] == nil {
		return c, E(domainBad)
	}
	rows, ok := fields["rules"].([]any)
	if !ok || len(rows) != len(c.Rules) {
		return c, E(domainBad)
	}
	for i, v := range rows {
		m, _ := v.(M)
		if len(m) != 3 || m["domain"] != c.Rules[i].Domain || m["target_port"] != float64(c.Rules[i].TargetPort) || m["enabled"] != c.Rules[i].Enabled {
			return c, E(domainBad)
		}
	}
	return c, c.validate()
}

func (s *Service) serviceDomainRead(snap M) (serviceDomainConfig, error) {
	realm := lanPeerRealm(snap)
	c := serviceDomainConfig{Realm: realm, Engine: "builtin", Port: 18081, Rules: []serviceDomainRule{}}
	f, err := os.Open(s.serviceDomainPath(realm))
	if os.IsNotExist(err) {
		return c, nil
	}
	if err != nil {
		return c, E(domainCorrupt, 409)
	}
	defer f.Close()
	const max = 64 << 10
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil || len(b) > max {
		return c, E(domainCorrupt, 409)
	}
	disk, err := decodeServiceDomains(b, realm)
	if err != nil {
		return c, E(domainCorrupt, 409)
	}
	return disk, nil
}

func (s *Service) serviceDomainView() (M, error) {
	snap, err := s.ts.snapshot(true)
	if err != nil {
		return nil, err
	}
	c, err := s.serviceDomainRead(snap)
	if err != nil {
		return nil, err
	}
	ip := ""
	if a := listIP(gm(snap, "self")); a.IsValid() {
		ip = a.String()
	}
	s.domains.mu.Lock()
	active := s.domains.current.matches(c)
	s.domains.mu.Unlock()
	return M{"revision": c.revision(), "engine": c.Engine, "port": c.Port, "rules": c.Rules, "ip": ip, "free_port": s.suggestedDomainPort(c),
		"nginx": domainNginxBinary() != "", "ready": lanServiceReady(snap), "active": active}, nil
}

func (s *Service) serviceDomainChange(p, snap M) (old, next serviceDomainConfig, err error) {
	if idOf(gm(snap, "self")) == "" || gs(gm(snap, "prefs"), "ControlURL") == "" {
		err = E(lanServiceBlocked, 409)
		return
	}
	old, err = s.serviceDomainRead(snap)
	if err != nil {
		return
	}
	if gs(p, "revision") != old.revision() {
		err = E(domainChanged, 409)
		return
	}
	if len(p) != 4 || gs(p, "engine") == "" || p["port"] == nil || p["rules"] == nil {
		err = E(domainBad)
		return
	}
	next, err = decodeServiceDomains(jsonBytes(M{"realm": old.Realm, "engine": p["engine"], "port": p["port"], "rules": p["rules"]}), old.Realm)
	if err != nil {
		return
	}
	if err = s.validateServiceDomains(next); err != nil {
		return
	}
	if next.enabled() {
		if !lanServiceReady(snap) {
			err = E(lanServiceBlocked, 409)
			return
		}
		if next.Engine == "nginx" && domainNginxBinary() == "" {
			err = E(domainNginx, 409)
			return
		}
	}
	return
}

func (s *Service) planServiceDomains(p, snap, record, preview M) error {
	old, next, err := s.serviceDomainChange(p, snap)
	if err != nil {
		return err
	}
	changes := []M{}
	if old.Port != next.Port || old.Engine != next.Engine || old.enabled() != next.enabled() {
		text := func(c serviceDomainConfig) string {
			status := "○"
			if c.enabled() {
				status = "●"
			}
			return fmt.Sprintf("%s %s · %s", status, c.Engine, domainAddress(c.Port))
		}
		changes = append(changes, M{"name": "HTTP", "before": text(old), "after": text(next)})
	}
	summary := func(c serviceDomainConfig, domain string) string {
		for _, r := range c.Rules {
			if r.Domain == domain {
				status := "○"
				if r.Enabled {
					status = "●"
				}
				return status + " http://" + domainAddress(r.TargetPort)
			}
		}
		return "—"
	}
	seen := map[string]bool{}
	for _, r := range slices.Concat(old.Rules, next.Rules) {
		before, after := summary(old, r.Domain), summary(next, r.Domain)
		if before != after && !seen[r.Domain] {
			changes = append(changes, M{"name": r.Domain, "before": before, "after": after})
		}
		seen[r.Domain] = true
	}
	if len(changes) == 0 {
		return E("Настройки доменов не изменились.")
	}
	record["domain_revision"] = next.revision()
	preview["changes"], preview["message"] = changes, domainPreview
	return nil
}

func (s *Service) applyServiceDomains(record M) (any, error) {
	d := &s.domains
	d.mu.Lock()
	defer d.mu.Unlock()
	snap, err := s.ts.snapshot(true)
	if err != nil {
		return nil, err
	}
	if gs(record, "realm") != lanPeerRealm(snap) || d.closed {
		return nil, E(domainChanged, 409)
	}
	old, next, err := s.serviceDomainChange(gm(record, "params"), snap)
	if err != nil {
		return nil, err
	}
	if gs(record, "domain_revision") != next.revision() {
		return nil, E(domainChanged, 409)
	}
	if err = s.backupServiceDomains(snap, old); err != nil {
		return nil, err
	}
	if err = s.replaceServiceDomains(next, func() error {
		// An external profile switch or file edit may coincide with a slow
		// nginx configuration test. Recheck before committing either engine.
		check, e := s.ts.snapshot(true)
		if e != nil || lanPeerRealm(check) != next.Realm || next.enabled() && !lanServiceReady(check) {
			return E(domainChanged, 409)
		}
		before, e := s.serviceDomainRead(check)
		if e != nil || before.revision() != old.revision() {
			return E(domainChanged, 409)
		}
		path := s.serviceDomainPath(next.Realm)
		if err := writeJSON(path, next); err != nil {
			return E(domainWrite, 500)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	after, err := s.serviceDomainRead(snap)
	if err != nil || after.revision() != next.revision() {
		d.stop()
		return nil, E(domainChanged, 409)
	}
	return M{"ok": true, "revision": after.revision(), "active": d.current.matches(after)}, nil
}
