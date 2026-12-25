package main

import (
	"bytes"
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	fleetUpdateNotice   = "Весь выбранный узел Tailscale сможет просматривать данные и запускать обновления панели и официального клиента без подтверждения на этом роутере. Обновление клиента временно прервёт VPN."
	fleetRunNotice      = "Роутеры обновятся по очереди с проверкой связи. Этот роутер обновляется последним. Если проверка не пройдёт, очередь остановится."
	fleetClientNotice   = "Обновление официального клиента временно прервёт VPN. Устройства обновятся по очереди, этот роутер последним. При ошибке очередь остановится."
	fleetAutoNotice     = "В выбранные дни установка новых стабильных версий начнётся автоматически. Время указано в UTC. При обновлении клиента VPN временно отключится."
	fleetAutoStop       = "Новые установки по расписанию будут отключены."
	fleetAutoRemove     = "Сохранённые дни, время и список роутеров будут удалены."
	fleetVersionChanged = "Версия релиза изменилась. Проверьте обновления ещё раз."
	fleetNoTargets      = "На выбранных роутерах уже установлена актуальная или более новая версия."
)

func fleetDecode(src, dst any) bool {
	return catalogDecode(bytes.NewReader(jsonBytes(src)), 16<<10, dst)
}
func (s *Service) fleetUpdatesView() (M, error) {
	if !s.profileGate.TryRLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.profileGate.RUnlock()
	snap, e := s.ts.snapshot(false)
	if e != nil {
		return nil, e
	}
	if idOf(gm(snap, "self")) == "" || gs(gm(snap, "prefs"), "ControlURL") == "" {
		return nil, E(fleetOffline, 409)
	}
	return s.fleetQueueView(lanPeerRealm(snap))
}

func (s *Service) fleetQueueVersion(realm, kind string) (string, error) {
	if !s.profileGate.TryRLock() {
		return "", E(fleetBusy, 409)
	}
	defer s.profileGate.RUnlock()
	snap, e := s.ts.snapshot(true)
	if e != nil || !s.catalogOnline(snap) || realm != lanPeerRealm(snap) {
		return "", E(fleetStale, 409)
	}
	info, e := s.fleetLatest(kind)
	if e != nil {
		return "", e
	}
	version := gs(info, "latest")
	if !releaseVersionRE.MatchString(version) {
		return "", E(fleetVersionChanged, 409)
	}
	return version, nil
}
func (s *Service) fleetCheck(p M) (M, error) {
	kind, realm := gs(p, "kind"), gs(p, "realm")
	if len(p) != 2 || kind != "panel" && kind != "client" {
		return nil, E(fleetStale, 409)
	}
	latest, e := s.fleetQueueVersion(realm, kind)
	if e != nil {
		return nil, e
	}
	return M{"realm": realm, "kind": kind, "latest": latest}, nil
}
func fleetRowVersion(row M, kind string) (string, bool) {
	v := gs(row, "version")
	if kind == "client" {
		switch r := row["report"].(type) {
		case *fleetReport:
			if r == nil {
				return "", false
			}
			v = r.ClientVersion
		case fleetReport:
			v = r.ClientVersion
		default:
			return "", false
		}
	}
	return v, releaseVersionRE.MatchString(v)
}
func fleetLastSelf(ids []string, self string) []string {
	out := slices.Clone(ids)
	if i := slices.Index(out, self); i >= 0 {
		copy(out[i:], out[i+1:])
		out[len(out)-1] = self
	}
	return out
}

type fleetSelection struct {
	Kind    string   `json:"kind"`
	Version string   `json:"version"`
	IDs     []string `json:"ids"`
	Realm   string   `json:"realm"`
}

func fleetSettings(p M) (fleetSchedule, error) {
	cfg := fleetSchedule{}
	m := gm(p, "schedule")
	_, ok := m["enabled"].(bool)
	if len(p) != 3 || !ok || !serviceScopeRE.MatchString(gs(p, "revision")) || !fleetDecode(m, &cfg) || !cfg.valid() || !cfg.Enabled && len(m) != 1 || cfg.Enabled && len(m) != 5 {
		return fleetSchedule{}, E(fleetStale, 409)
	}
	if !cfg.Enabled {
		return emptyFleetSchedule(), nil
	}
	return cfg, nil
}
func fleetSelected(p M) (fleetSelection, error) {
	var c fleetSelection
	if len(p) != 4 || !fleetDecode(p, &c) || !fleetQueueTargets(c.Kind, c.IDs) || !releaseVersionRE.MatchString(c.Version) || !serviceScopeRE.MatchString(c.Realm) {
		return c, E(fleetStale, 409)
	}
	return c, nil
}
func (s *Service) fleetReview(snap M, kind, version string, ids []string) ([]M, error) {
	if !s.catalogOnline(snap) || !lanServiceReady(snap) {
		return nil, E(fleetOffline, 409)
	}
	self := idOf(gm(snap, "self"))
	_, labels := lanServicePeerRows(snap)
	local := fleetSummary(snap)
	rows := make([]M, len(ids))
	for i, id := range ids {
		if id == self {
			rows[i] = M{"updates": true, "official": kind != "client" || currentAWG(s) == "", "version": Version, "report": local}
			labels[id] = routerClientLabel(gs(gm(snap, "self"), "HostName")) + " (" + listIP(gm(snap, "self")).String() + ")"
		} else {
			if fleetPortOf(s) != fleetPort || !catalogPeer(snap, id).IsValid() {
				return nil, E(fleetOffline, 409)
			}
			rows[i] = M{"id": id, "online": true}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	n := min(4, len(ids))
	for i := range n {
		wg.Go(func() {
			for j := i; j < len(ids); j += n {
				if ids[j] != self {
					s.fleetRead(ctx, snap, rows[j], local, false)
				}
			}
		})
	}
	wg.Wait()
	changes := []M{}
	needed := version == ""
	for i, row := range rows {
		current, ok := fleetRowVersion(row, kind)
		if !ok || !gb(row, "updates") || kind == "client" && !gb(row, "official") {
			return nil, E(fleetDenied, 409)
		}
		after := version
		if version == "" {
			after = "По расписанию"
		} else if newer(version, current) {
			needed = true
		} else {
			after = current
		}
		changes = append(changes, M{"name": labels[ids[i]], "before": current, "after": after})
	}
	if !needed {
		return nil, E(fleetNoTargets, 409)
	}
	return changes, nil
}

func (s *Service) planFleetUpdates(action string, p, snap, record, preview M) error {
	realm := lanPeerRealm(snap)
	self := idOf(gm(snap, "self"))
	if realm != gs(p, "realm") || !lanPeerID.MatchString(self) {
		return E(fleetStale, 409)
	}
	v, e := s.fleetQueueView(realm)
	if e != nil {
		return e
	}
	if gb(v, "busy") {
		return E(fleetQueueBusy, 409)
	}
	kind, version := "", ""
	var ids []string
	var schedule fleetSchedule
	if action == "fleet-schedule" {
		schedule, e = fleetSettings(p)
		if e != nil || gs(p, "revision") != gs(v, "revision") {
			return E(fleetStale, 409)
		}
		if !schedule.Enabled {
			if gb(v, "paused") && v["schedule"].(fleetSchedule).Kind != "" {
				preview["message"] = fleetAutoRemove
				preview["changes"] = []M{{"name": "Расписание обновлений", "before": "На паузе", "after": "Удалено"}}
				return nil
			}
			preview["message"] = fleetAutoStop
			preview["changes"] = []M{{"name": "Расписание обновлений", "before": "Включено", "after": "Выключено"}}
			return nil
		}
		kind, ids = schedule.Kind, schedule.IDs
		preview["message"] = fleetAutoNotice
	} else {
		c, e := fleetSelected(p)
		if e != nil {
			return e
		}
		kind, version, ids = c.Kind, c.Version, c.IDs
		latest, e := s.fleetQueueVersion(realm, kind)
		if e != nil {
			return e
		}
		if latest != version {
			return E(fleetVersionChanged, 409)
		}
		preview["message"] = fleetRunNotice
		if kind == "client" {
			preview["message"] = fleetClientNotice
		}
	}
	changes, e := s.fleetReview(snap, kind, version, fleetLastSelf(ids, self))
	if e != nil {
		return e
	}
	name := "TailscaleKeen"
	if kind == "client" {
		name = "Tailscale"
	}
	if schedule.Enabled {
		days := []string{}
		for _, day := range schedule.Days {
			days = append(days, strconv.Itoa(day))
		}
		changes = append(changes, M{"name": name, "before": "Дни недели с понедельника", "after": strings.Join(days, ", ") + " · " + schedule.Time + " UTC"})
	} else {
		changes = append(changes, M{"name": name, "before": "Версия", "after": version})
	}
	preview["changes"] = changes
	record["fleet_hash"] = policyRevision(M{"selection": p})
	return nil
}
func (s *Service) applyFleetUpdates(r M) (any, error) {
	p := gm(r, "params")
	realm := gs(p, "realm")
	snap, e := s.ts.snapshot(true)
	if e != nil || realm != gs(r, "realm") || realm != lanPeerRealm(snap) || s.updateActive() {
		return nil, E(fleetStale, 409)
	}
	self := idOf(gm(snap, "self"))
	if gs(r, "action") == "fleet-schedule" {
		cfg, e := fleetSettings(p)
		if e != nil {
			return nil, e
		}
		if cfg.Enabled {
			if gs(r, "fleet_hash") != policyRevision(M{"selection": p}) {
				return nil, E(fleetStale, 409)
			}
			cfg.IDs = fleetLastSelf(cfg.IDs, self)
			if _, e = s.fleetReview(snap, cfg.Kind, "", cfg.IDs); e != nil {
				return nil, e
			}
		}
		if e = s.fleetSetSchedule(realm, gs(p, "revision"), cfg); e != nil {
			return nil, e
		}
		return M{"ok": true}, nil
	}
	c, e := fleetSelected(p)
	if e != nil || gs(r, "fleet_hash") != policyRevision(M{"selection": p}) {
		return nil, E(fleetStale, 409)
	}
	if e = s.fleetStartQueue(realm, c.Kind, c.Version, fleetLastSelf(c.IDs, self)); e != nil {
		return nil, e
	}
	return M{"ok": true, "message": "Задание добавлено в очередь. Следите за результатом в разделе «Мои роутеры»."}, nil
}
