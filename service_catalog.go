package main

import (
	"context"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	catalogPort    = 42589
	catalogStale   = "Обновите каталог и проверьте список разрешённых устройств."
	catalogFailed  = "Не удалось сохранить разрешения каталога."
	catalogDamaged = "Не удалось прочитать разрешения каталога. Доступ закрыт."
	catalogRefused = "Каталог недоступен. Проверьте разрешение на другом роутере и доступ по TCP 42589 внутри Tailscale."
	catalogNotice  = "Выбранные устройства смогут узнать названия, протоколы и порты сервисов. Права на подключение к ним не изменятся."
)

type serviceCatalog struct {
	mu         sync.Mutex
	listener   *catalogListener
	readCancel context.CancelFunc
	busy       atomic.Bool
	stopped    bool
}

type catalogListener struct {
	net.Listener
	ctx       context.Context
	cancel    context.CancelFunc
	realm, id string
	ip        netip.Addr
}

func (s *Service) catalogPath(realm string) string {
	return filepath.Join(s.state, "service-catalog-"+realm+".json")
}

func (s *Service) catalogReaders(snap M) ([]string, error) {
	return s.catalogReadersFor(lanPeerRealm(snap), idOf(gm(snap, "self")))
}
func (s *Service) catalogReadersFor(realm, self string) ([]string, error) {
	f, err := os.Open(s.catalogPath(realm))
	if os.IsNotExist(err) {
		return []string{}, nil
	}
	if err != nil {
		return nil, E(catalogDamaged, 409)
	}
	defer f.Close()
	var cfg struct {
		Realm   string   `json:"realm"`
		Readers []string `json:"readers"`
	}
	if !catalogDecode(f, 16<<10, &cfg) || cfg.Realm != realm || cfg.Readers == nil || len(cfg.Readers) > 64 {
		return nil, E(catalogDamaged, 409)
	}
	for i, id := range cfg.Readers {
		if !lanPeerID.MatchString(id) || id == self || (i > 0 && cfg.Readers[i-1] >= id) {
			return nil, E(catalogDamaged, 409)
		}
	}
	return cfg.Readers, nil
}

func catalogRevision(snap M, ids []string) string {
	return policyRevision(M{"catalog": lanPeerRealm(snap), "readers": ids})
}

func (s *Service) catalogOnline(snap M) bool {
	self := gm(snap, "self")
	return netTun.MatchString(s.tun) && !s.updateActive() && !s.awgPending() &&
		gs(snap, "backend_state") == "Running" && gb(snap, "online") && !gb(self, "Expired") &&
		lanPeerID.MatchString(idOf(self)) && gs(gm(snap, "prefs"), "ControlURL") != "" && listIP(self).IsValid()
}

func (l *catalogListener) matches(snap M) bool {
	return l != nil && l.ctx.Err() == nil && l.realm == lanPeerRealm(snap) &&
		l.id == idOf(gm(snap, "self")) && l.ip == listIP(gm(snap, "self"))
}

func (s *Service) serviceCatalogView() (M, error) {
	snap, e := s.ts.snapshot(true)
	if e != nil {
		return nil, e
	}
	ids, e := s.catalogReaders(snap)
	if e != nil {
		return nil, e
	}
	peers, _ := lanServicePeerRows(snap)
	s.catalog.mu.Lock()
	defer s.catalog.mu.Unlock()
	online := s.catalogOnline(snap)
	ready := online && lanServiceReady(snap)
	return M{"realm": lanPeerRealm(snap), "revision": catalogRevision(snap, ids), "peers": peers, "readers": ids,
		"online": online, "ready": ready, "listening": ready && len(ids) > 0 && s.catalog.listener.matches(snap)}, nil
}

func (s *Service) catalogChange(p, snap M) (before, after []string, adding bool, err error) {
	before, e := s.catalogReaders(snap)
	if e != nil {
		return nil, nil, false, e
	}
	ids, ok := netStrings(p["readers"])
	if !ok || len(p) != 2 || len(ids) > 64 || gs(p, "revision") != catalogRevision(snap, before) {
		return nil, nil, false, E(catalogStale, 409)
	}
	after = append([]string{}, ids...)
	slices.Sort(after)
	_, peers := lanServicePeerRows(snap)
	for i, id := range after {
		if i > 0 && after[i-1] == id {
			return nil, nil, false, E(catalogStale, 409)
		}
		if slices.Contains(before, id) {
			continue
		}
		if peers[id] == "" || !adding && (!s.catalogOnline(snap) || !lanServiceReady(snap)) {
			return nil, nil, false, E(catalogStale, 409)
		}
		adding = true
	}
	if slices.Equal(before, after) {
		return nil, nil, false, E(catalogStale, 409)
	}
	return before, after, adding, nil
}

func (s *Service) planServiceCatalog(p, snap, record, preview M) error {
	before, after, _, e := s.catalogChange(p, snap)
	if e != nil {
		return e
	}
	_, peers := lanServicePeerRows(snap)
	names := func(ids []string) string {
		names := []string{}
		for _, id := range ids {
			label := peers[id]
			if label == "" {
				label = id
			}
			names = append(names, label)
		}
		return strings.Join(names, ", ")
	}
	preview["changes"] = []M{{"name": "Чтение каталога", "before": names(before), "after": names(after)}}
	preview["message"] = catalogNotice
	if len(after) == 0 {
		preview["message"] = "Роутер закроет доступ к каталогу. Правила сервисов сохранятся."
	}
	return nil
}

// Serialize changes with startup and profile switches. Bind before granting
// new permissions. A port conflict must never prevent a revocation.
func (s *Service) applyServiceCatalog(record M) (any, error) {
	c := &s.catalog
	c.mu.Lock()
	defer c.mu.Unlock()
	snap, e := s.ts.snapshot(true)
	if e != nil {
		return nil, e
	}
	if c.stopped || gs(record, "realm") != lanPeerRealm(snap) {
		return nil, E(catalogStale, 409)
	}
	_, ids, adding, e := s.catalogChange(gm(record, "params"), snap)
	if e != nil {
		return nil, e
	}
	if adding {
		if _, _, e = s.catalogSources(snap); e != nil {
			return nil, e
		}
		if e = s.openCatalog(snap); e != nil {
			return nil, e
		}
	}
	realm := lanPeerRealm(snap)
	if len(ids) == 0 {
		e = os.Remove(s.catalogPath(realm))
		if os.IsNotExist(e) {
			e = nil
		}
		c.close()
	} else {
		e = writeJSON(s.catalogPath(realm), M{"realm": realm, "readers": ids})
	}
	saved, verify := s.catalogReaders(snap)
	if e != nil || verify != nil || !slices.Equal(saved, ids) {
		c.close()
		return nil, E(catalogFailed, 500)
	}
	return M{"ok": true, "revision": catalogRevision(snap, ids)}, nil
}

func (s *Service) catalogSources(snap M) (*serveState, lanServiceConfig, error) {
	cfg, e := s.lanServiceRead(snap)
	if e != nil {
		return nil, cfg, e
	}
	st, e := s.serveState(snap)
	if e != nil {
		return nil, cfg, e
	}
	if !st.enabled {
		return nil, cfg, E(serveUnavailable, 409)
	}
	if s.lanServicePort() == catalogPort || st.locked[servePortID{"", catalogPort}] != "" ||
		slices.ContainsFunc(st.rules, func(r serveRule) bool { return r.Service == "" && r.Port == catalogPort }) ||
		slices.ContainsFunc(cfg.Rules, func(r lanServiceRule) bool { return r.Enabled && r.Port == catalogPort }) {
		return nil, cfg, E(lanServiceBusy, 409)
	}
	return st, cfg, nil
}

// The following listener operations run under catalog.mu.
func (c *serviceCatalog) close() {
	if l := c.listener; l != nil {
		l.cancel()
		l.Close()
		c.listener = nil
	}
}

func (s *Service) pauseServiceCatalog() func() {
	c := &s.catalog
	c.mu.Lock()
	c.close()
	if c.readCancel != nil {
		c.readCancel()
	}
	return func() { s.ts.invalidate(); c.mu.Unlock() }
}

func (s *Service) openCatalog(snap M) error {
	c := &s.catalog
	if c.listener.matches(snap) {
		return nil
	}
	c.close()
	if c.stopped || !s.catalogOnline(snap) || !lanServiceReady(snap) {
		return E(catalogStale, 409)
	}
	ip := listIP(gm(snap, "self"))
	address := netip.AddrPortFrom(ip, catalogPort).String()
	lc := net.ListenConfig{Control: listSocket(s.tun)}
	ln, e := lc.Listen(context.Background(), "tcp4", address)
	if e != nil {
		return E(lanServiceBusy, 409)
	}
	if ln.Addr().String() != address {
		ln.Close()
		return E(lanServiceBusy, 409)
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.listener = &catalogListener{ln, ctx, cancel, lanPeerRealm(snap), idOf(gm(snap, "self")), ip}
	go s.serveCatalog(c.listener)
	return nil
}

func (s *Service) syncCatalog() {
	c := &s.catalog
	c.mu.Lock()
	defer c.mu.Unlock()
	if files, _ := filepath.Glob(filepath.Join(s.state, "service-catalog-*.json")); len(files) == 0 || c.stopped {
		c.close()
		return
	}
	snap, e := s.ts.snapshot(false)
	if e != nil || !s.catalogOnline(snap) || !lanServiceReady(snap) {
		c.close()
		return
	}
	if ids, e := s.catalogReaders(snap); e != nil || len(ids) == 0 {
		c.close()
		return
	}
	if c.listener.matches(snap) {
		return
	}
	c.close()
	if _, _, e = s.catalogSources(snap); e == nil {
		_ = s.openCatalog(snap)
	}
}

func (s *Service) watchServiceCatalog(ctx context.Context) {
	t := time.NewTicker(12 * time.Second)
	defer t.Stop()
	for ctx.Err() == nil {
		s.syncCatalog()
		select {
		case <-t.C:
		case <-ctx.Done():
		}
	}
	resume := s.pauseServiceCatalog()
	s.catalog.stopped = true
	resume()
}
