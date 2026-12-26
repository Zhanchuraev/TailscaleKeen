package main

import (
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The exit list belongs to one login and one control server. Never resolve a
// saved choice by hostname or by its last IP. A spent attempt survives restart.
const (
	exitChanged    = "Выход или настройки резерва изменились. Обновите страницу."
	exitFirst      = "Сначала выберите доступный внешний Exit Node."
	exitOther      = "Выберите другой доступный резервный узел."
	exitStoreError = "Не удалось сохранить настройки резервного выхода."
	exitFailures   = 3
)

type exitMonitor struct {
	mu                                       sync.Mutex
	busy                                     sync.Mutex
	wake                                     chan struct{}
	pendingID, pendingRealm, pendingRevision string
	last                                     exitSample
	ranking                                  smartExitRanking
}
type exitSample struct {
	id, realm, rev, result, state string
	at                            int64
	failures                      int
	recovered                     int
	recoveryAt                    int64
}

func (s *Service) exitPath() string { return filepath.Join(s.state, "exit-failover.json") }
func exitSelected(snap M) string    { return gs(gm(snap, "prefs"), "ExitNodeID") }

// Ambiguous, unapproved and self references cannot be used even if an IP
// from an earlier network has been reassigned.
func exitPeer(snap M, id string) M {
	if id == "" || id == idOf(gm(snap, "self")) {
		return nil
	}
	var match M
	for _, p := range peersOf(snap) {
		if idOf(p) != id {
			continue
		}
		if match != nil || !gb(p, "ExitNodeOption") || gb(p, "Expired") {
			return nil
		}
		match = p
	}
	return match
}

func exitReady(snap M) bool {
	p := gm(snap, "prefs")
	if gs(snap, "backend_state") != "Running" || !gb(snap, "online") || gb(gm(snap, "self"), "Expired") ||
		idOf(gm(snap, "self")) == "" || gs(p, "ControlURL") == "" || gs(p, "ExitNodeExpression") != "" || gb(snap, "exit_advertised") {
		return false
	}
	for _, prefix := range strList(p["AdvertiseRoutes"]) {
		if prefix == "0.0.0.0/0" || prefix == "::/0" {
			return false
		}
	}
	id := exitSelected(snap)
	peer := exitPeer(snap, id)
	status := gm(snap, "exit_status")
	if status != nil {
		online, known := status["Online"].(bool)
		if !known || idOf(status) != id {
			return false
		}
		// In 1.106.6 a Headscale map delta can update Peer.Online before
		// ExitNodeStatus.Online. Accept the stale offline bit only for the
		// same selected peer and its unambiguous host address. Internet
		// probes and trial confirmation are still required.
		if online != gb(peer, "Online") {
			ip := exitAddress(peer, snap)
			if online || ip == "" || !contains(strList(status["TailscaleIPs"]), ip+"/32") {
				return false
			}
		}
	}
	_, onlineKnown := peer["Online"].(bool)
	_, lanKnown := p["ExitNodeAllowLANAccess"].(bool)
	return onlineKnown && lanKnown && gb(peer, "ExitNode")
}

func (s *Service) exitProfile() string {
	profiles, err := s.listProfiles()
	if err == nil {
		return selectedID(profiles)
	}
	return ""
}

func exitMatches(c, snap M) bool {
	if !gb(c, "enabled") || gs(c, "realm") != lanPeerRealm(snap) || !exitReady(snap) {
		return false
	}
	id := exitExpected(c)
	return id != "" && id == exitSelected(snap)
}

func (s *Service) exitInfo(snap M) M {
	m := &s.exit
	m.mu.Lock()
	defer m.mu.Unlock()
	c := readJSON(s.exitPath())
	rev := policyRevision(c)
	id := exitSelected(snap)
	v := M{"enabled": gb(c, "enabled"), "primary": "", "backup": "", "selected": id, "revision": rev, "state": "off", "checked_at": int64(0), "checked_id": "", "result": "", "failures": 0}
	last := m.last
	current := last.rev == rev && last.realm == lanPeerRealm(snap) && last.id == id
	if current {
		v["checked_id"], v["checked_at"], v["result"], v["failures"] = id, last.at, last.result, last.failures
		v["return_successes"] = last.recovered
	}
	if gb(c, "enabled") {
		v["state"] = "paused"
		if gs(c, "realm") == lanPeerRealm(snap) {
			v["primary"], v["backup"] = c["primary"], c["backup"]
			v["backups"], v["auto_return"] = exitBackups(c), gb(c, "auto_return")
			if gb(c, "smart") {
				v["smart"] = true
				v["quality"] = m.ranking.rows(c, snap, time.Now())
			}
			v["active"] = exitExpected(c)
			v["retry_after"] = gs(c, "retry_after")
			if exitMatches(c, snap) {
				v["state"] = "primary"
				if gs(c, "trial_from") != "" {
					v["state"] = "returning"
					if gb(c, "smart") {
						v["state"] = "testing"
					}
				} else if len(exitRecent(c, time.Now())) >= exitHourlyLimit {
					v["state"] = "limited"
				} else if gb(c, "attempted") {
					v["state"] = "backup"
					if gb(c, "auto_return") && !exitReturnAllowed(c, time.Now()) {
						v["state"] = "return_failed"
					}
				} else if exitNext(c, snap) == "" {
					v["state"] = "unavailable"
				}
			} else if (gb(c, "attempted") || gs(c, "trial_from") != "") && id != exitExpected(c) {
				v["state"] = "switch_error"
			}
		}
	}
	if current && last.state != "" {
		v["state"] = last.state
	}
	return v
}

func (s *Service) saveExit(c M) error {
	s.exit.mu.Lock()
	defer s.exit.mu.Unlock()
	c["generation"] = randHex(12)
	if err := writeJSON(s.exitPath(), c); err != nil {
		return E(exitStoreError, 500)
	}
	s.exit.last = exitSample{}
	s.exit.ranking = smartExitRanking{}
	s.exit.pendingID, s.exit.pendingRealm = "", ""
	return nil
}

// Called under the operation lock before an explicit change of network or exit.
func (s *Service) cancelExit() error {
	if gb(readJSON(s.exitPath()), "enabled") {
		return s.saveExit(M{"enabled": false})
	}
	s.exit.mu.Lock()
	s.exit.last = exitSample{}
	s.exit.ranking = smartExitRanking{}
	s.exit.pendingID, s.exit.pendingRealm = "", ""
	s.exit.mu.Unlock()
	return nil
}

func (s *Service) exitChoice(params, snap M) (M, error) {
	c := readJSON(s.exitPath())
	enabled, ok := params["enabled"].(bool)
	if !ok || gs(params, "revision") != policyRevision(c) {
		return nil, E(exitChanged, 409)
	}
	if !enabled && len(params) == 2 {
		return M{"enabled": false}, nil
	}
	id := gs(params, "primary")
	if !enabled || id != exitSelected(snap) || !exitReady(snap) || !gb(exitPeer(snap, id), "Online") {
		return nil, E(exitFirst, 409)
	}
	backups, auto, valid := exitRequestList(params)
	if !valid {
		return nil, E(exitOther, 409)
	}
	for _, backup := range backups {
		if !exitCandidate(snap, backup) {
			return nil, E(exitOther, 409)
		}
		if err := s.checkLANSettings(M{"exit_node": backup, "allow_lan": gb(gm(snap, "prefs"), "ExitNodeAllowLANAccess")}, snap); err != nil {
			return nil, err
		}
	}
	profile := s.exitProfile()
	if profile == "" {
		return nil, E(profileUnreadable, 409)
	}
	next := M{"enabled": true, "realm": lanPeerRealm(snap), "profile": profile, "primary": id, "backup": backups[0]}
	if len(backups) > 1 || auto {
		next["backups"], next["auto_return"] = backups, auto
	}
	if gb(params, "smart") {
		next["smart"] = true
		next["backups"] = backups
	}
	return next, nil
}

func exitAddress(peer, snap M) string {
	for _, ip := range strList(peer["TailscaleIPs"]) {
		addr, e := netip.ParseAddr(ip)
		if e != nil || !addr.Is4() || !addr.IsGlobalUnicast() || addr.String() != ip {
			continue
		}
		if contains(strList(gm(snap, "self")["TailscaleIPs"]), ip) {
			return ""
		}
		for _, p := range peersOf(snap) {
			if idOf(p) != idOf(peer) && contains(strList(p["TailscaleIPs"]), ip) {
				return ""
			}
		}
		return ip
	}
	return ""
}

func (s *Service) planExit(params, snap, record, preview M) error {
	c, err := s.exitChoice(params, snap)
	if err != nil {
		return err
	}
	record["pair_revision"] = policyRevision(c)
	before, after := "Выкл.", "Выкл."
	name := func(id string) string {
		if n := gs(exitPeer(snap, id), "HostName"); n != "" {
			return n
		}
		return id
	}
	label := func(config M) string {
		var nodes []string
		for _, id := range exitBackups(config) {
			n := name(id)
			if ip := exitAddress(exitPeer(snap, id), snap); ip != "" {
				n += " · " + ip
			}
			nodes = append(nodes, n)
		}
		return strings.Join(nodes, " → ")
	}
	old := readJSON(s.exitPath())
	if gb(old, "enabled") {
		before = label(old)
	}
	preview["message"] = "Текущий выход останется выбранным."
	if gb(c, "enabled") {
		after = label(c)
		preview["message"] = "После трёх неудачных проверок роутер перейдёт на резервный узел. Вернуться на основной можно вручную."
		if gb(c, "auto_return") {
			preview["message"] = "После трёх сбоев роутер выберет доступный резерв по порядку. После пяти успешных проверок на резерве при доступном основном узле роутер попробует вернуться и проверит интернет. При неудаче он попытается восстановить прежний выход."
		}
	}
	preview["changes"] = []M{{"name": "Резервный выход", "before": before, "after": after}}
	if gb(c, "auto_return") || gb(old, "auto_return") {
		preview["changes"] = append(preview["changes"].([]M), M{"name": "Автовозврат на основной узел", "before": gb(old, "auto_return"), "after": gb(c, "auto_return")})
	}
	if gb(c, "smart") || gb(old, "smart") {
		preview["changes"] = append(preview["changes"].([]M), M{"name": "Умный выбор выхода", "before": gb(old, "smart"), "after": gb(c, "smart")})
		if gb(c, "smart") {
			preview["message"] = "Раз в минуту роутер сравнит задержки и потери на выбранных узлах. Смена выхода затронет всех, кто его использует. Роутер проверит интернет через новый выход и при неудаче попробует вернуть прежний."
		}
	}
	return nil
}

func (s *Service) applyExit(record M) (M, error) {
	var snap M
	var err error
	params := gm(record, "params")
	if gb(params, "enabled") {
		snap, err = s.ts.snapshot(true)
		if err != nil {
			return nil, err
		}
	}
	c, err := s.exitChoice(params, snap)
	if err != nil {
		return nil, err
	}
	if policyRevision(c) != gs(record, "pair_revision") {
		return nil, E(exitChanged, 409)
	}
	if err = s.saveExit(c); err != nil {
		return nil, err
	}
	if gb(c, "enabled") {
		s.requestExitCheck(snap)
	}
	return M{"enabled": gb(c, "enabled")}, nil
}

func (s *Service) requestExitCheck(snap M) {
	m := &s.exit
	m.mu.Lock()
	m.pendingID, m.pendingRealm = exitSelected(snap), lanPeerRealm(snap)
	m.pendingRevision = policyRevision(readJSON(s.exitPath()))
	m.mu.Unlock()
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// One worker for the web process. With no pair there is no periodic work.
// The one-shot check uses the exact choice that triggered it.
func (s *Service) watchExit(ctx context.Context) {
	m := &s.exit
	next := 5 * time.Second
	for {
		var tick <-chan time.Time
		if gb(readJSON(s.exitPath()), "enabled") {
			tick = time.After(next)
		}
		var id, realm, rev string
		select {
		case <-ctx.Done():
			return
		case <-m.wake:
			m.mu.Lock()
			id, realm, rev = m.pendingID, m.pendingRealm, m.pendingRevision
			m.pendingID, m.pendingRealm = "", ""
			m.mu.Unlock()
			if id == "" {
				continue
			}
			s.checkSelectedExit(ctx, id, realm, rev, s.probeExitInternet, 1500*time.Millisecond, 3*time.Second, 6*time.Second)
		case <-tick:
			_, _ = s.sampleExit(ctx, "", "", true, s.probeExitInternet)
		}
		next = time.Minute
	}
}

// A set can complete before the peer map reflects the new selection. Retry
// only the readiness read, never the network probe or the mutation. Stop on
// any later selection, policy change, account change or shutdown.
func (s *Service) checkSelectedExit(ctx context.Context, id, realm, rev string, probe func(context.Context) string, delays ...time.Duration) {
	for _, delay := range delays {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		if ctx.Err() != nil || rev != policyRevision(readJSON(s.exitPath())) {
			return
		}
		started := false
		_, err := s.sampleExit(ctx, id, realm, true, func(ctx context.Context) string {
			started = true
			return probe(ctx)
		})
		if started || err == nil || errMsg(err) == exitChanged {
			return
		}
	}
}

func (s *Service) exitCheck(ctx context.Context, p M) (M, error) {
	id := gs(p, "id")
	if len(p) != 1 || id == "" {
		return nil, E(exitFirst, 409)
	}
	return s.sampleExit(ctx, id, "", false, s.probeExitInternet)
}

func (s *Service) sampleExit(ctx context.Context, id, realm string, auto bool, probe func(context.Context) string) (M, error) {
	return s.sampleExitWith(ctx, id, realm, auto, probe, probeSmartExits)
}

func (s *Service) sampleExitWith(ctx context.Context, id, realm string, auto bool, probe func(context.Context) string, measure func(context.Context, M, M) map[string]peerQuality) (M, error) {
	m := &s.exit
	if !m.busy.TryLock() {
		return nil, E("Проверка уже выполняется.", 409)
	}
	defer m.busy.Unlock()
	c := readJSON(s.exitPath())
	rev := policyRevision(c)
	if auto && !gb(c, "enabled") && id == "" {
		return nil, nil
	}
	snap, err := s.ts.snapshot(true)
	if err != nil {
		return nil, err
	}
	if id != "" && (id != exitSelected(snap) || realm != "" && realm != lanPeerRealm(snap)) {
		return nil, E(exitChanged, 409)
	}
	if !exitReady(snap) || auto && gb(c, "enabled") && !exitMatches(c, snap) {
		return nil, E(exitFirst, 409)
	}
	smart := auto && gb(c, "enabled") && gb(c, "smart")
	if smart && (len(smartExitIDs(c)) == 0 || gs(c, "profile") == "" || s.exitProfile() != gs(c, "profile")) {
		return nil, E(exitChanged, 409)
	}
	id, realm = exitSelected(snap), lanPeerRealm(snap)
	obs := exitSample{id: id, realm: realm, rev: rev, state: "checking"}
	m.mu.Lock()
	last := m.last
	m.last = obs
	m.mu.Unlock()
	result := probe(ctx)
	var samples map[string]peerQuality
	if smart && gs(c, "trial_from") == "" && ctx.Err() == nil && rev == policyRevision(readJSON(s.exitPath())) {
		samples = measure(ctx, c, snap)
	}
	after, err := s.ts.snapshot(true)
	if ctx.Err() != nil || err != nil || rev != policyRevision(readJSON(s.exitPath())) || !exitReady(after) ||
		smart && s.exitProfile() != gs(c, "profile") ||
		lanPeerRealm(after) != realm || exitSelected(after) != id || policyRevision(gm(snap, "prefs")) != policyRevision(gm(after, "prefs")) {
		m.mu.Lock()
		if m.last == obs {
			m.last = exitSample{}
		}
		m.mu.Unlock()
		return nil, E(exitChanged, 409)
	}
	if result != "ok" && !gb(exitPeer(snap, id), "Online") && !gb(exitPeer(after, id), "Online") {
		result = "offline"
	}
	obs.at, obs.result, obs.state = time.Now().Unix(), result, ""
	if exitMatches(c, after) && (result == "failed" || result == "offline") {
		if last.id == id && last.realm == realm && last.rev == rev && obs.at-last.at < 150 && obs.at >= last.at {
			obs.failures = last.failures
		}
		if auto {
			obs.failures = min(exitFailures, obs.failures+1)
		}
	}
	if auto && exitCandidate(snap, gs(c, "primary")) {
		obs.recovered = exitRecoveryCount(c, after, last, obs)
		if obs.recovered > 0 {
			obs.recoveryAt = obs.at
		}
	}
	m.mu.Lock()
	m.last = obs
	choice := ""
	if smart && gs(c, "trial_from") == "" {
		choice = m.ranking.measure(c, snap, after, obs, samples)
	}
	m.mu.Unlock()
	if auto && gb(c, "enabled") {
		if !smart && gb(c, "attempted") && last.at == 0 {
			checkEvent := "exit_backup_unconfirmed"
			if result == "ok" {
				checkEvent = "exit_backup_ok"
			}
			s.event(checkEvent, M{"realm": monitorRealm(after)})
		}
		switch {
		case gs(c, "trial_from") != "":
			if result == "ok" && gb(exitPeer(after, id), "Online") {
				s.changeExit(ctx, c, after, "confirm", "")
			} else if smart && !exitCandidate(after, gs(c, "trial_from")) {
				if obs.failures >= exitFailures {
					s.changeExit(ctx, c, after, "abandon", "")
				}
			} else {
				s.changeExit(ctx, c, after, "rollback", gs(c, "trial_from"))
			}
		case smart:
			if choice != "" {
				s.changeExit(ctx, c, after, "smart", choice)
			}
		case obs.failures >= exitFailures:
			if target := exitNext(c, after); target != "" {
				s.changeExit(ctx, c, after, "reserve", target)
			}
		case obs.recovered >= exitRecoverySamples:
			s.changeExit(ctx, c, after, "return", gs(c, "primary"))
		}
	}
	return s.exitInfo(after), nil
}

func (s *Service) backupArgs(c, snap M) ([]string, error) {
	return s.exitSwitchArgs(c, snap, exitNext(c, snap))
}

func (s *Service) exitSwitchArgs(c, snap M, b string) ([]string, error) {
	if !exitMatches(c, snap) || b == "" || b == exitSelected(snap) || gs(c, "profile") == "" || gs(c, "profile") != s.exitProfile() {
		return nil, E(exitChanged, 409)
	}
	peer := exitPeer(snap, b)
	ip := exitAddress(peer, snap)
	if ip == "" || !gb(peer, "Online") || gb(peer, "ExitNode") {
		return nil, E(exitOther, 409)
	}
	lan := gb(gm(snap, "prefs"), "ExitNodeAllowLANAccess")
	fields := M{"exit_node": b, "allow_lan": lan}
	if err := s.checkLANSettings(fields, snap); err != nil {
		return nil, err
	}
	args, _, err := setArgs(fields, snap)
	if err != nil || len(args) != 1 || args[0] != "--exit-node="+ip {
		return nil, E(exitChanged, 409)
	}
	return []string{"set", args[0], "--exit-node-allow-lan-access=" + boolStr(lan)}, nil
}

// Never hold the global job lock during an internet check. Each transition
// is a direct A -> B. Never clear the selected exit or touch WAN settings.
func (s *Service) changeExit(ctx context.Context, c, before M, mode, target string) {
	if !s.jobs.lock.TryLock() {
		return
	}
	defer s.jobs.lock.Unlock()
	if !s.profileGate.TryLock() {
		return
	}
	defer s.profileGate.Unlock()
	err := withOpLock(s.state, func() error {
		if ctx.Err() != nil || s.recoveryChanging() || s.fleetTrialActive() || s.updateActive() || s.awgPending() || s.checkReboot("exit_failover", false) != nil {
			return E(exitChanged, 409)
		}
		_, pending := os.Lstat(filepath.Join(s.state, "lan-access-pending.json"))
		lan, e := netState(filepath.Join(s.state, "lan-access.json"))
		if !os.IsNotExist(pending) || e != nil || policyRevision(c) != policyRevision(readJSON(s.exitPath())) {
			return E(exitChanged, 409)
		}
		if gs(c, "profile") == "" || gs(c, "profile") != s.exitProfile() {
			return E(exitChanged, 409)
		}
		now := time.Now()
		recordOnly := mode == "confirm" || mode == "abandon"
		if mode != "rollback" && !recordOnly && len(exitRecent(c, now)) >= exitHourlyLimit {
			return nil
		}
		if !recordOnly && lan != nil && gs(lan, "mode") != "off" {
			if _, e = networkOp(s, "lan-recover", M{}); e != nil {
				return e
			}
		}
		cur, e := s.ts.snapshot(true)
		if e != nil || !exitMatches(c, cur) || policyRevision(gm(before, "prefs")) != policyRevision(gm(cur, "prefs")) ||
			!gb(exitPeer(before, exitSelected(before)), "Online") && gb(exitPeer(cur, exitSelected(cur)), "Online") {
			return E(exitChanged, 409)
		}
		realm := monitorRealm(cur)
		smart := gb(c, "smart")
		switch mode {
		case "abandon":
			// The prior exit is gone and the trial has failed three checks.
			// Keep the route in place while learning the remaining candidates.
			if !smart || gs(c, "trial_from") == "" || exitCandidate(cur, gs(c, "trial_from")) {
				return E(exitChanged, 409)
			}
			excludeFailedSmartExit(c, now)
			if e = s.saveExit(c); e != nil {
				return e
			}
			s.event("exit_smart_failed", M{"realm": realm})
			return nil
		case "confirm":
			if gs(c, "trial_from") == "" || !smart && exitSelected(cur) != gs(c, "primary") || !gb(exitPeer(cur, exitSelected(cur)), "Online") {
				return E(exitChanged, 409)
			}
			delete(c, "trial_from")
			delete(c, "visited")
			delete(c, "retry_after")
			if e = s.saveExit(c); e != nil {
				return e
			}
			if smart {
				s.event("exit_smart_confirmed", M{"realm": realm})
			} else {
				s.event("exit_return_selected", M{"realm": realm})
			}
			s.exit.mu.Lock()
			s.exit.last = exitSample{id: exitSelected(cur), realm: lanPeerRealm(cur), rev: policyRevision(c), at: now.Unix(), result: "ok"}
			s.exit.mu.Unlock()
			return nil
		case "rollback":
			allowed := exitBackups(c)
			if smart {
				allowed = smartExitIDs(c)
			}
			if target != gs(c, "trial_from") || !contains(allowed, target) {
				return E(exitChanged, 409)
			}
		case "smart":
			s.exit.mu.Lock()
			valid := s.exit.ranking.canSwitch(c, cur, target, now)
			s.exit.mu.Unlock()
			if !valid {
				return E(exitChanged, 409)
			}
		case "return":
			if !exitReturnAllowed(c, now) || !gb(exitPeer(cur, exitSelected(cur)), "Online") || target != gs(c, "primary") {
				return E(exitChanged, 409)
			}
		case "reserve":
			if smart || gs(c, "trial_from") != "" || target != exitNext(c, cur) {
				return E(exitChanged, 409)
			}
		default:
			return E(exitChanged, 409)
		}
		args, e := s.exitSwitchArgs(c, cur, target)
		if e != nil {
			return e
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Write the attempt marker first. A timeout, lost response or restart
		// must never replay a command that might have succeeded.
		exitRecordSwitch(c, target, mode, now)
		if e = s.saveExit(c); e != nil {
			return e
		}
		attempt := "exit_failover_attempt"
		switch mode {
		case "smart":
			attempt = "exit_smart_trial"
		case "return":
			attempt = "exit_return_trial"
		case "rollback":
			attempt = "exit_return_failed"
			if smart {
				attempt = "exit_smart_failed"
			}
		}
		s.event(attempt, M{"realm": realm})
		if len(exitRecent(c, now)) == exitHourlyLimit {
			s.event("exit_failover_limited", M{"realm": realm})
		}
		s.exit.mu.Lock()
		s.exit.last = exitSample{id: exitSelected(cur), realm: lanPeerRealm(cur), rev: policyRevision(c), state: "switching"}
		s.exit.mu.Unlock()
		_, cmdErr := s.ts.run(15*time.Second, true, args...)
		s.ts.invalidate()
		after, e := s.ts.snapshot(true)
		s.exit.mu.Lock()
		s.exit.last = exitSample{}
		s.exit.mu.Unlock()
		if e != nil || lanPeerRealm(after) != gs(c, "realm") || exitSelected(after) != target || s.exitProfile() != gs(c, "profile") ||
			gm(after, "prefs")["ExitNodeAllowLANAccess"] != gm(cur, "prefs")["ExitNodeAllowLANAccess"] {
			return E(exitChanged, 409)
		}
		if mode == "reserve" {
			s.event("exit_failover_selected", M{"realm": realm, "reconciled": cmdErr != nil})
		}
		if mode == "rollback" {
			if smart {
				s.event("exit_smart_rollback", M{"realm": realm})
			} else {
				s.event("exit_return_rollback", M{"realm": realm})
			}
		}
		s.requestExitCheck(after)
		return nil
	})
	if err != nil {
		s.exit.mu.Lock()
		s.exit.last.state = "switch_error"
		s.exit.mu.Unlock()
		s.event("exit_failover_blocked", M{"realm": monitorRealm(before)})
	}
}
