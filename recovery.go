package main

import (
	"bytes"
	"context"
	"encoding/json"

	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// All new checks and actions are opt-in. The binding uses the controller
// and stable local node, independent of temporary route and link changes.
type recoveryPrefs struct {
	Client    bool `json:"client"`
	Routes    bool `json:"routes"`
	DNS       bool `json:"dns"`
	Thermal   bool `json:"thermal"`
	Threshold int  `json:"threshold"`
}

func (c recoveryPrefs) enabled() bool { return c.Client || c.Routes || c.DNS || c.Thermal }
func (c recoveryPrefs) valid() bool   { return c.Threshold >= 50 && c.Threshold <= 110 }

type recoverySettings struct {
	Realm    string        `json:"realm"`
	Revision string        `json:"revision"`
	Config   recoveryPrefs `json:"config"`
}

const recoveryStale = "Настройки восстановления или сеть изменились. Обновите страницу."
const recoveryBusy = "Дождитесь завершения операции на роутере."
const recoveryDamaged = "Не удалось проверить настройки восстановления. Автоматика приостановлена."

type recoverySignal struct {
	State       string `json:"state"`
	Consecutive int    `json:"consecutive"`
	Alert       bool   `json:"alert"`
}
type recoverySummary struct {
	Enabled bool           `json:"enabled"`
	At      int64          `json:"at"`
	Client  recoverySignal `json:"client"`
	Routes  recoverySignal `json:"routes"`
	DNS     recoverySignal `json:"dns"`
	Thermal recoverySignal `json:"thermal"`
	Next    int64          `json:"next"`
	Action  string         `json:"action"`
}

func (v recoverySummary) alerts() int {
	n := 0
	for _, signal := range []recoverySignal{v.Client, v.Routes, v.DNS, v.Thermal} {
		if signal.Alert {
			n++
		}
	}
	return n
}
func (v recoverySummary) valid() bool {
	if v.At < 0 || v.Next < 0 || v.At > 253402300799 || v.Next > 253402300799 {
		return false
	}
	switch v.Action {
	case "", "busy", "limited", "client", "routes", "failed", "blocked":
	default:
		return false
	}
	for _, signal := range []recoverySignal{v.Client, v.Routes, v.DNS, v.Thermal} {
		if signal.Consecutive < 0 || signal.Consecutive > 3 {
			return false
		}
		switch signal.State {
		case "", "ok", "unavailable", "off", "offline", "stalled", "missing", "conflict", "dns", "literal", "hot":
		default:
			return false
		}
	}
	return true
}

type recoveryRuntime struct {
	mu                       sync.Mutex
	changing                 atomic.Bool
	realm, revision, routeID string
	status                   recoverySummary
}

func (s *Service) recoveryChanging() bool { return s.recovery.changing.Load() }
func (s *Service) recoverySummary(snap M) recoverySummary {
	r := &s.recovery
	r.mu.Lock()
	defer r.mu.Unlock()
	if realm := monitorRealm(snap); realm == "" || realm != r.realm {
		return recoverySummary{}
	}
	return r.status
}

func (s *Service) recoveryPath(realm string) string {
	return filepath.Join(s.state, "recovery-"+realm+".json")
}

func decodeRecoveryConfig(m M) (recoveryPrefs, bool) {
	var c recoveryPrefs
	if len(m) != 5 {
		return c, false
	}
	for _, key := range []string{"client", "routes", "dns", "thermal", "threshold"} {
		if m[key] == nil {
			return c, false
		}
	}
	ok := catalogDecode(bytes.NewReader(jsonBytes(m)), 1024, &c) && c.valid()
	return c, ok
}
func (s *Service) readRecovery(realm string) (recoverySettings, error) {
	var cfg recoverySettings
	if !serviceScopeRE.MatchString(realm) {
		return cfg, E(recoveryStale, 409)
	}
	path := s.recoveryPath(realm)
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return recoverySettings{Realm: realm, Revision: policyRevision(M{"empty": realm}), Config: recoveryPrefs{Threshold: 85}}, nil
	}
	raw, err := readInitFile(path, 4096)
	var doc M
	if err != nil || !catalogDecode(bytes.NewReader(raw), 4096, &doc) || len(doc) != 3 || gs(doc, "realm") != realm || !serviceScopeRE.MatchString(gs(doc, "revision")) {
		return cfg, E(recoveryDamaged, 409)
	}
	c, ok := decodeRecoveryConfig(gm(doc, "config"))
	if !ok {
		return cfg, E(recoveryDamaged, 409)
	}
	return recoverySettings{realm, gs(doc, "revision"), c}, nil
}

func (s *Service) recoveryView(p M) (any, error) {
	if p != nil {
		if !s.profileGate.TryLock() {
			return nil, E(recoveryBusy, 409)
		}
		defer s.profileGate.Unlock()
		if !s.jobs.lock.TryLock() {
			return nil, E(recoveryBusy, 409)
		}
		defer s.jobs.lock.Unlock()
	} else {
		if !s.profileGate.TryRLock() {
			return nil, E(recoveryBusy, 409)
		}
		defer s.profileGate.RUnlock()
	}
	snap, err := s.ts.snapshot(p != nil)
	realm := monitorRealm(snap)
	if err != nil || realm == "" || gs(gm(snap, "prefs"), "ControlURL") == "" {
		return nil, E(recoveryStale, 409)
	}
	cfg, err := s.readRecovery(realm)
	if err != nil {
		return nil, err
	}
	if p != nil {
		proposed, ok := decodeRecoveryConfig(gm(p, "config"))
		if !ok || len(p) != 4 || p["confirm"] != true || gs(p, "epoch") != monitorEpoch(snap) || gs(p, "revision") != cfg.Revision {
			return nil, E(recoveryStale, 409)
		}
		if proposed != cfg.Config {
			if s.fleetControlBusy() {
				return nil, E(recoveryBusy, 409)
			}
			err = withOpLock(s.state, func() error {
				latest, e := s.readRecovery(realm)
				if e != nil || latest != cfg {
					return E(recoveryStale, 409)
				}
				if (proposed.Client && !cfg.Config.Client || proposed.Routes && !cfg.Config.Routes) && (!s.catalogOnline(snap) || !gb(gm(snap, "prefs"), "WantRunning")) {
					return E(recoveryStale, 409)
				}
				cfg.Config = proposed
				cfg.Revision = randHex(32)
				if writeJSON(s.recoveryPath(realm), cfg) != nil {
					return E(recoveryDamaged, 500)
				}
				check, e := s.readRecovery(realm)
				if e != nil || check != cfg {
					return E(recoveryDamaged, 500)
				}
				s.resetRecovery(cfg)
				s.event("recovery_settings", M{"realm": realm})
				return nil
			})
			if err != nil {
				return nil, err
			}
		}
	}
	status := s.recoverySummary(snap)
	status.Enabled = cfg.Config.enabled()
	return M{"config": cfg.Config, "revision": cfg.Revision, "epoch": monitorEpoch(snap), "status": status,
		"thermal": routerThermal("/sys/class/thermal"), "events": s.journalRowsMatching(realm, recoveryLogName)}, nil
}

func (s *Service) resetRecovery(cfg recoverySettings) {
	s.clearRecoveryClient()
	r := &s.recovery
	r.mu.Lock()
	defer r.mu.Unlock()
	r.realm, r.revision, r.routeID = cfg.Realm, cfg.Revision, ""
	r.status = recoverySummary{Enabled: cfg.Config.enabled()}
}

// Resolve only the controller's configured host using the router resolver.
// No alternate DNS provider and no change to DNS or routing on failure.
func recoveryDNS(parent context.Context, raw string, lookup func(context.Context, string, string) ([]netip.Addr, error)) string {
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return "unavailable"
	}
	host := strings.TrimSuffix(u.Hostname(), ".")
	if host == "" {
		return "unavailable"
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return "literal"
	}
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	addrs, e := lookup(ctx, "ip", host)
	if parent.Err() != nil {
		return "unavailable"
	}
	if e == nil {
		for _, a := range addrs {
			if a.IsValid() && !a.IsUnspecified() {
				return "ok"
			}
		}
	}
	return "dns"
}

func recoveryTemperature(sample *thermalSample, limit int, active bool) string {
	if !sample.valid() || *sample.MilliC < -40000 || *sample.MilliC > 160000 {
		return "unavailable"
	}
	if active {
		limit -= 3
	}
	if *sample.MilliC >= int64(limit)*1000 {
		return "hot"
	}
	return "ok"
}

func recoveryObserve(prev recoverySignal, state string, consecutive bool) recoverySignal {
	next := recoverySignal{State: state}
	switch state {
	case "stalled", "missing", "dns", "hot", "conflict":
		next.Consecutive = 1
		if consecutive && prev.State == state {
			next.Consecutive = min(3, prev.Consecutive+1)
		}
		next.Alert = next.Consecutive >= 2 || prev.Alert && prev.State == state
	}
	return next
}

// Persist attempt timestamps before invoking anything. Restarting the panel,
// changing profiles or toggling a checkbox must not reset the shared budget.
func (s *Service) reserveRecovery(now int64) (int64, error) {
	return s.recoveryBudget(now, true)
}
func (s *Service) recoveryBudget(now int64, reserve bool) (int64, error) {
	path := filepath.Join(s.state, "recovery-budget.json")
	var stamps []int64
	if _, e := os.Lstat(path); !os.IsNotExist(e) {
		raw, e := readInitFile(path, 128)
		if e != nil || json.Unmarshal(raw, &stamps) != nil || len(stamps) < 1 || len(stamps) > 2 || stamps[0] <= 0 || len(stamps) == 2 && stamps[1] <= stamps[0] || len(stamps) == 2 && stamps[1]-stamps[0] < 900 {
			return 0, E(recoveryDamaged, 409)
		}
	}
	if now < 1 || now > 253402300799-3600 {
		return 0, E(recoveryDamaged, 409)
	}
	next := int64(0)
	if n := len(stamps); n > 0 {
		next = stamps[n-1] + 900
		if n == 2 {
			next = max(next, stamps[0]+3600)
		}
		if next < 0 || next > 253402300799 || stamps[n-1] > now {
			return 0, E(recoveryDamaged, 409)
		}
		if now < next {
			return next, nil
		}
		stamps = stamps[n-1:]
	}
	if !reserve {
		return 0, nil
	}
	if err := writeJSON(path, append(stamps, now)); err != nil {
		return 0, E(recoveryDamaged, 500)
	}
	return 0, nil
}
