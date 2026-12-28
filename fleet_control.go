package main

import (
	"context"
	"net/netip"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	fleetAdminNotice    = "Администратор сможет менять маршруты, доступ устройств и Exit Node, смотреть диагностику, создавать и восстанавливать копии настроек, перезапускать службы и устанавливать обновления. Разрешение получит весь выбранный узел Tailscale."
	fleetTrialWait      = "На роутере идёт проверка удалённых изменений. Подтвердите их или дождитесь возврата настроек."
	fleetControlCheck   = "Проверьте выбранный роутер и изменения. Действие выполнится только на нём."
	fleetControlTrial   = "После применения подтвердите связь в течение двух минут. Без подтверждения роутер вернёт прежние настройки."
	fleetControlUnknown = "Роутер не подтвердил результат. Обновите карточку и проверьте состояние перед повтором."
	fleetControlFailed  = "Роутер не смог выполнить действие. Проверьте его состояние и журнал."
	fleetRollbackFailed = "Возврат настроек не завершён. Проверьте сеть и состояние на самом роутере."
	fleetControlTimeout = 80 * time.Second
	fleetControlMax     = 64 << 10
)

type fleetFeaturesKey struct{}

type fleetControlCommand struct {
	Step     string `json:"step"`
	Action   string `json:"action,omitempty"`
	Revision string `json:"revision,omitempty"`
	Values   M      `json:"values,omitempty"`
	ID       string `json:"id,omitempty"`
}

type fleetControlResponse struct {
	Portable    M                 `json:"portable,omitempty"`
	History     *fleetChangePage  `json:"history,omitempty"`
	Error       string            `json:"error,omitempty"`
	Revision    string            `json:"revision,omitempty"`
	Network     M                 `json:"network,omitempty"`
	Maintenance M                 `json:"maintenance,omitempty"`
	Ticket      string            `json:"ticket,omitempty"`
	Trial       bool              `json:"trial,omitempty"`
	Changes     []M               `json:"changes,omitempty"`
	Pending     *fleetTrialStatus `json:"pending,omitempty"`
}

func fleetNetworkAction(a string) bool {
	switch a {
	case "site", "routes", "device", "list", "settings", "devices", "policy", "group", "revert":
		return true
	}
	return false
}
func fleetKnownAction(a string) bool {
	switch a {
	case "backup", "restore", "restart-client", "restart-panel":
		return true
	}
	return fleetNetworkAction(a)
}
func (c fleetControlCommand) valid() bool {
	if c.Step == "plan" {
		return c.ID == "" && fleetKnownAction(c.Action) && serviceScopeRE.MatchString(c.Revision) && len(c.Values) <= 16 && len(jsonBytes(c.Values)) < fleetControlMax-1024
	}
	if c.Action != "" || c.Revision != "" || c.Values != nil {
		return false
	}
	switch c.Step {
	case "read":
		return c.ID == ""
	case "apply", "confirm", "undo":
		return planIDRE.MatchString(c.ID)
	}
	return false
}

func fleetChangesSafe(rows []M) bool {
	if len(rows) < 1 || len(rows) > 64 {
		return false
	}
	for _, r := range rows {
		if len(r) != 3 || strings.TrimSpace(gs(r, "name")) == "" {
			return false
		}
		for _, field := range []string{"name", "before", "after"} {
			v, ok := r[field].(string)
			if !ok || len(v) > 1024 || !utf8.ValidString(v) || strings.IndexFunc(v, unicode.IsControl) >= 0 {
				return false
			}
		}
	}
	return true
}
func fleetControlError(msg string) bool {
	switch msg {
	case fleetSiteReady, fleetSiteBlocked, fleetStale, fleetBusy, fleetTrialWait, fleetRollbackFailed, fleetControlFailed, fleetDenied,
		fleetBackupWait, fleetBackupUnavailable, fleetRestartWait, fleetNetInvalid, fleetNetUnchanged, fleetNetExit, fleetNetRoutes:
		return true
	}
	return false
}

func (v fleetControlResponse) valid(c fleetControlCommand) bool {
	if v.Portable != nil && (c.Step != "read" || v.Error != "" || !validPortableExtras(v.Portable)) {
		return false
	}
	if v.History != nil && (c.Step != "read" || v.Error != "" || !v.History.valid()) {
		return false
	}
	if v.Pending != nil && !v.Pending.valid() {
		return false
	}
	view := v.Network != nil || v.Maintenance != nil || v.Revision != ""
	plan := v.Ticket != "" || v.Trial || v.Changes != nil
	if v.Error != "" {
		if view || plan || v.Pending != nil {
			return false
		}
		return fleetControlError(v.Error)
	}
	switch c.Step {
	case "read":
		return !plan && serviceScopeRE.MatchString(v.Revision) && fleetNetworkValid(v.Network) && fleetMaintenanceValid(v.Maintenance)
	case "plan":
		return !view && v.Pending == nil && planIDRE.MatchString(v.Ticket) && v.Trial == (fleetNetworkAction(c.Action) || c.Action == "restore") && fleetChangesSafe(v.Changes)
	case "apply":
		return !view && !plan && (v.Pending == nil || v.Pending.Owner && v.Pending.ID == c.ID)
	case "confirm", "undo":
		return !view && !plan && v.Pending == nil
	}
	return false
}

func (s *Service) fleetRemote(ctx context.Context, snap M, id string, cmd fleetControlCommand) (*fleetControlResponse, error) {
	peer := catalogPeer(snap, id)
	if !s.catalogOnline(snap) || !lanServiceReady(snap) || !lanServiceTunnelIP(peer) || id == idOf(gm(snap, "self")) || !cmd.valid() {
		return nil, E(fleetStale, 409)
	}
	q := fleetRequestFor(snap, id, "control", "")
	q.Control = &cmd
	ctx, cancel := context.WithTimeout(ctx, fleetControlTimeout+5*time.Second)
	defer cancel()
	resp, err := fleetHTTP(ctx, snap, s.tun, peer, fleetPort, q)
	if err != nil {
		if cmd.Step == "apply" || cmd.Step == "confirm" || cmd.Step == "undo" {
			return nil, E(fleetControlUnknown, 502)
		}
		return nil, err
	}
	if resp.Status == "locked" || resp.Control == nil {
		return nil, E(fleetDenied, 403)
	}
	if msg := resp.Control.Error; msg != "" {
		return nil, E(msg, 409)
	}
	after, err := s.ts.snapshot(true)
	if err != nil || lanPeerRealm(after) != lanPeerRealm(snap) || catalogPeer(after, id) != peer || !s.catalogOnline(after) {
		return nil, E(fleetControlUnknown, 409)
	}
	return resp.Control, nil
}

// Browser endpoints always run behind the normal session and CSRF checks.
// The caller chooses a stable peer ID. No host, port or raw command crosses this API.
func (s *Service) fleetControlView(ctx context.Context, p M) (M, error) {
	return retryFleetView(ctx, func() (M, error) { return s.fleetViewOnce(ctx, p) })
}

// Never retry a write, a changed identity or a permission error. Drop all
// locks during the backoff. Each read validates the realm and peer again.
func retryFleetView(ctx context.Context, read func() (M, error)) (M, error) {
	for _, delay := range []time.Duration{0, 240 * time.Millisecond, 650 * time.Millisecond} {
		if delay > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(delay):
			}
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		v, err := read()
		if err == nil || err.Error() != fleetBusy {
			return v, err
		}
	}
	return nil, E(fleetBusy, 409)
}

func (s *Service) fleetViewOnce(ctx context.Context, p M) (M, error) {
	if len(p) != 2 || !lanPeerID.MatchString(gs(p, "source")) {
		return nil, E(fleetStale, 409)
	}
	if !s.profileGate.TryRLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.profileGate.RUnlock()
	snap, e := s.ts.snapshot(true)
	if e != nil || lanPeerRealm(snap) != gs(p, "realm") {
		return nil, E(fleetStale, 409)
	}
	id := gs(p, "source")
	var v *fleetControlResponse
	if id == idOf(gm(snap, "self")) {
		v = s.fleetControlSnapshot(snap, id, "")
		v.History = s.fleetChangePage(lanPeerRealm(snap), id)
	} else {
		v, e = s.fleetRemote(ctx, snap, id, fleetControlCommand{Step: "read"})
		if e != nil {
			return nil, e
		}
	}
	if v.Error != "" {
		return nil, E(v.Error, 409)
	}
	result := M{"source": id, "revision": v.Revision, "network": v.Network, "maintenance": v.Maintenance, "pending": v.Pending}
	if ctx.Value(storeSourceKey{}) == true && v.Portable != nil {
		result["portable"] = v.Portable
	}
	if v.History != nil {
		result["history"] = v.History
	}
	return result, nil
}

func (s *Service) fleetDecision(ctx context.Context, p M) (M, error) {
	step := gs(p, "decision")
	if len(p) != 4 || (step != "confirm" && step != "undo") || !planIDRE.MatchString(gs(p, "id")) {
		return nil, E(fleetStale, 409)
	}
	if !s.profileGate.TryRLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.profileGate.RUnlock()
	snap, e := s.ts.snapshot(true)
	if e != nil || lanPeerRealm(snap) != gs(p, "realm") {
		return nil, E(fleetStale, 409)
	}
	id := gs(p, "source")
	if !lanPeerID.MatchString(id) {
		return nil, E(fleetStale, 409)
	}
	if id == idOf(gm(snap, "self")) {
		e = s.fleetLocalDecision(ctx, p, id)
	} else {
		_, e = s.fleetRemote(ctx, snap, id, fleetControlCommand{Step: step, ID: gs(p, "id")})
	}
	if e != nil {
		return nil, e
	}
	return M{"ok": true}, nil
}

func (s *Service) planFleetControl(p, snap, record, preview M) error {
	id := gs(p, "source")
	if len(p) != 5 || gm(p, "values") == nil || lanPeerRealm(snap) != gs(p, "realm") || !lanPeerID.MatchString(id) {
		return E(fleetStale, 409)
	}
	cmd := fleetControlCommand{Step: "plan", Action: gs(p, "action"), Values: gm(p, "values"), Revision: gs(p, "revision")}
	if !cmd.valid() {
		return E(fleetNetInvalid)
	}
	var e error
	if cmd.Action == "policy" {
		cmd.Values, e = s.fleetCopyPolicy(snap, p)
		if e != nil {
			return e
		}
		record["fleet_policy"] = policyRevision(cmd.Values)
	}
	_, known := lanServicePeerRows(snap)
	addr := catalogPeer(snap, id).String()
	name := known[id]
	var v *fleetControlResponse
	if id == idOf(gm(snap, "self")) {
		addr, name = listIP(gm(snap, "self")).String(), "Этот роутер"
		record["fleet_local"] = true
		v, e = s.fleetLocalControl(id, gs(p, "realm"), addr, cmd)
	} else {
		v, e = s.fleetRemote(context.Background(), snap, id, cmd)
	}
	if e != nil {
		return e
	}
	record["fleet_peer"], record["fleet_ticket"], record["fleet_trial"] = addr, v.Ticket, v.Trial
	preview["changes"] = append([]M{{"name": "Роутер", "before": name, "after": addr}}, v.Changes...)
	preview["message"] = fleetControlCheck
	if v.Trial {
		preview["message"] = fleetControlTrial
	}
	return nil
}

func (s *Service) applyFleetControl(record M) (any, error) {
	if !s.profileGate.TryRLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.profileGate.RUnlock()
	snap, e := s.ts.snapshot(true)
	id := gs(gm(record, "params"), "source")
	ip, e2 := netip.ParseAddr(gs(record, "fleet_peer"))
	if e != nil || e2 != nil || lanPeerRealm(snap) != gs(record, "realm") {
		return nil, E(fleetStale, 409)
	}
	if gs(gm(record, "params"), "action") == "policy" {
		values, err := s.fleetCopyPolicy(snap, gm(record, "params"))
		if err != nil || policyRevision(values) != gs(record, "fleet_policy") {
			return nil, E(fleetStale, 409)
		}
	}
	cmd := fleetControlCommand{Step: "apply", ID: gs(record, "fleet_ticket")}
	var v *fleetControlResponse
	if gb(record, "fleet_local") {
		v, e = s.fleetLocalControl(id, gs(record, "realm"), ip.String(), cmd)
	} else if catalogPeer(snap, id) == ip {
		v, e = s.fleetRemote(context.Background(), snap, id, cmd)
	} else {
		return nil, E(fleetStale, 409)
	}
	if e != nil {
		return nil, e
	}
	msg := "Роутер принял команду. Обновите данные для проверки."
	if gb(record, "fleet_trial") != (v.Pending != nil) {
		return nil, E(fleetControlUnknown, 409)
	}
	if v.Pending != nil {
		msg = fleetControlTrial
	}
	return M{"ok": true, "message": msg, "pending": v.Pending}, nil
}
