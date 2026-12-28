package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// A grant belongs to one local profile and one stable Tailscale node. It
// never authorizes a LAN IP, an HTTP cookie or the global admin API.
const (
	fleetStale       = "Сеть или права изменились. Обновите список роутеров."
	fleetBusy        = "Проверка роутеров уже идёт. Повторите через несколько секунд."
	fleetOffline     = "Панель роутера недоступна через Tailscale."
	fleetDenied      = "Роутер не разрешил это действие. Проверьте права на нём."
	fleetDamaged     = "Не удалось прочитать права роутеров. Доступ закрыт."
	fleetSaveError   = "Не удалось подтвердить сохранение прав роутеров."
	fleetGrantNotice = "Разрешение действует для всего выбранного узла Tailscale. Он увидит нагрузку, настройки маршрутизации, адреса и имена клиентов. Пробуждение даёт право отправлять Wake-on-LAN."
	fleetGrantStop   = "Другие роутеры больше не смогут получать сведения, отправлять команды пробуждения и запускать обновления."
	fleetWakeNotice  = "Выбранный роутер отправит пакет Wake-on-LAN в свою сеть. Пробуждение зависит от настроек компьютера."
	fleetWakeUnknown = "Роутер не подтвердил отправку. Проверьте устройство перед повтором."
	fleetWakeSent    = "Роутер подтвердил отправку пакета. Обновите список клиентов через несколько секунд."
	fleetLimit       = 32
)

type fleetRuntime struct {
	speed        fleetSpeedGate
	files        *taildropAPI
	fileTransfer fleetTransfer
	replica      fleetReplicaRun
	control      fleetControlRuntime
	queue        fleetQueue
	installMu    sync.Mutex
	mu           sync.Mutex
	summary      fleetReadGroup
	serving      atomic.Int32
	lastWake     time.Time
}
type fleetGrant struct {
	ID     string      `json:"id"`
	Role   string      `json:"role"`
	Extras fleetExtras `json:"extras,omitzero"`
}
type fleetAccess struct {
	Realm  string       `json:"realm"`
	Grants []fleetGrant `json:"grants"`
}

func (c fleetAccess) valid(self string) bool {
	if !serviceScopeRE.MatchString(c.Realm) || c.Grants == nil || len(c.Grants) > fleetLimit {
		return false
	}
	for i, g := range c.Grants {
		if (g.Extras.Packages || g.Extras.hasPublicationRights()) && g.Role != "admin" {
			return false
		}
		if !lanPeerID.MatchString(g.ID) || g.ID == self || !fleetRole(g.Role) || !g.Extras.valid() || (g.Extras.Probe || g.Extras.Topology) && g.Role != "admin" || i > 0 && c.Grants[i-1].ID >= g.ID {
			return false
		}
	}
	return true
}
func (c fleetAccess) role(id string) string {
	for _, g := range c.Grants {
		if id == g.ID {
			return g.Role
		}
	}
	return "none"
}
func (c fleetAccess) revision() string { return policyRevision(M{"fleet": c}) }
func (s *Service) fleetPath(realm string) string {
	return filepath.Join(s.state, "fleet-access-"+realm+".json")
}
func (s *Service) fleetAccess(snap M) (fleetAccess, error) {
	realm := lanPeerRealm(snap)
	var cfg fleetAccess
	path := s.fleetPath(realm)
	fi, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return fleetAccess{realm, []fleetGrant{}}, nil
	}
	if e != nil || !fi.Mode().IsRegular() || fi.Size() > 16<<10 || fi.Mode().Perm()&0077 != 0 {
		return cfg, E(fleetDamaged, 409)
	}
	f, e := os.Open(path)
	if e != nil {
		return cfg, E(fleetDamaged, 409)
	}
	defer f.Close()
	if !catalogDecode(f, 16<<10, &cfg) || cfg.Realm != realm || !cfg.valid(idOf(gm(snap, "self"))) {
		return fleetAccess{}, E(fleetDamaged, 409)
	}
	return cfg, nil
}

func (s *Service) fleetChange(p, snap M) (fleetAccess, fleetAccess, error) {
	old, e := s.fleetAccess(snap)
	if e != nil {
		return old, old, e
	}
	fail := E(fleetStale, 409)
	next := fleetAccess{Realm: old.Realm}
	if len(p) != 2 || gs(p, "revision") != old.revision() || !catalogDecode(bytes.NewReader(jsonBytes(p["grants"])), 16<<10, &next.Grants) {
		return old, old, fail
	}
	slices.SortFunc(next.Grants, func(a, b fleetGrant) int { return strings.Compare(a.ID, b.ID) })
	if !next.valid(idOf(gm(snap, "self"))) || slices.Equal(old.Grants, next.Grants) {
		return old, old, fail
	}
	_, known := lanServicePeerRows(snap)
	for _, g := range next.Grants {
		// Preserve the ability to revoke offline, expired and absent peers.
		prior := old.role(g.ID)
		if old.extras(g.ID).covers(g.Extras) && (prior == g.Role || prior == "admin" || prior == "manage" && g.Role != "admin" || prior != "none" && g.Role == "view") {
			continue
		}
		if !s.catalogOnline(snap) || !lanServiceReady(snap) || known[g.ID] == "" {
			return old, old, fail
		}
	}
	return old, next, nil
}

func (s *Service) planFleetAccess(p, snap, preview M) error {
	old, next, e := s.fleetChange(p, snap)
	if e != nil {
		return e
	}
	_, known := lanServicePeerRows(snap)
	changes := []M{}
	roles := map[string]string{"admin": "Администратор роутера", "none": "Нет доступа", "view": "Просмотр", "wake": "Просмотр и пробуждение", "update": "Просмотр и обновления", "manage": "Просмотр, пробуждение и обновления"}
	addedAdmin := false
	addedUpdate := false
	seen := map[string]bool{}
	for _, g := range append(slices.Clone(old.Grants), next.Grants...) {
		before, after := old.role(g.ID), next.role(g.ID)
		first, last := old.extras(g.ID), next.extras(g.ID)
		if seen[g.ID] || before == after && first == last {
			continue
		}
		seen[g.ID] = true
		name := known[g.ID]
		if name == "" {
			name = g.ID
		}
		changes = append(changes, M{"name": name, "before": roles[before] + first.label(), "after": roles[after] + last.label()})
		addedAdmin = addedAdmin || after == "admin"
		addedUpdate = addedUpdate || fleetCanUpdate(after) && !fleetCanUpdate(before)
	}
	preview["changes"] = changes
	preview["message"] = fleetGrantNotice
	if addedUpdate {
		preview["message"] = fleetUpdateNotice
	}
	if addedAdmin {
		preview["message"] = fleetAdminNotice
	}
	if len(next.Grants) == 0 {
		preview["message"] = fleetGrantStop
	}
	return nil
}

func (s *Service) applyFleetAccess(record M) (any, error) {
	s.fleet.mu.Lock()
	defer s.fleet.mu.Unlock()
	snap, e := s.ts.snapshot(true)
	if e != nil || gs(record, "realm") != lanPeerRealm(snap) || s.updateActive() {
		return nil, E(fleetStale, 409)
	}
	_, next, e := s.fleetChange(gm(record, "params"), snap)
	if e != nil {
		return nil, e
	}
	path := s.fleetPath(next.Realm)
	if len(next.Grants) == 0 {
		e = os.Remove(path)
	} else {
		e = writeJSON(path, next)
	}
	// Revoking and re-granting access must not revive an old plan.
	s.fleet.control.ticket = nil
	saved, err := s.fleetAccess(snap)
	if e != nil || err != nil || saved.revision() != next.revision() {
		return nil, E(fleetSaveError, 500)
	}
	return M{"ok": true, "revision": next.revision()}, nil
}
