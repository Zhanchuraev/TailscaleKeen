package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

const (
	fleetBackupWait        = "Новая копия уже создана. Подождите минуту перед повтором."
	fleetBackupUnavailable = "Проверьте резервные копии на самом роутере."
	fleetRestartWait       = "Служба занята или уже перезапускалась. Проверьте состояние через минуту."
)

func (s *Service) fleetBackupAllowed() error {
	path := filepath.Join(s.state, "backups")
	fi, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || !fi.IsDir() {
		return E(fleetBackupUnavailable, 409)
	}
	index := s.backupIndex()
	// No silent pruning or unlimited creation of files on a router's flash.
	if len(index) >= 256 {
		return E(fleetBackupUnavailable, 409)
	}
	if len(index) > 0 && time.Since(index[0].mod) < time.Minute {
		return E(fleetBackupWait, 409)
	}
	return nil
}

func (s *Service) fleetMaintenancePlan(snap, p M) (M, M, []M, error) {
	bad := E(fleetStale, 409)
	action := gs(p, "action")
	values := gm(p, "values")
	if len(p) != 2 || values == nil || action != "restore" && len(values) != 0 {
		return nil, nil, nil, bad
	}
	rec := M{"action": action, "guard": policyRevision(gm(snap, "prefs"))}
	change := M{"before": "—"}
	switch action {
	case "backup":
		if err := s.fleetBackupAllowed(); err != nil {
			return nil, nil, nil, err
		}
		change["name"], change["after"] = "Настройки Tailscale", "Сохранить копию на роутере"
	case "restore":
		id := gs(values, "backup")
		if len(values) != 1 || !backupIDRE.MatchString(id) {
			return nil, nil, nil, bad
		}
		_, prefs := s.fleetBackupRows(snap)
		flags := gm(prefs, id)
		if len(flags) == 0 {
			return nil, nil, nil, bad
		}
		plan, undo, changes, err := s.fleetNetworkPlan(snap, M{"action": "settings", "values": flags})
		if err != nil {
			return nil, nil, nil, err
		}
		rec["network"], rec["backup"], rec["flags"] = plan, id, policyRevision(flags)
		return rec, undo, changes, nil
	case "restart-panel", "restart-client":
		if !s.fleetRestartAvailable() {
			return nil, nil, nil, E(fleetRestartWait, 409)
		}
		change["name"], change["after"] = "TailscaleKeen", "Перезапустить панель"
		if action == "restart-client" {
			change["name"], change["after"] = "Tailscale", "Перезапустить клиент с кратким перерывом связи"
		}
	default:
		return nil, nil, nil, bad
	}
	return rec, nil, []M{change}, nil
}

// Called only for a consumed plan under the operation lock. The network
// watchdog handles restore exactly like an explicit settings edit.
func (s *Service) fleetMaintenanceApply(record M) error {
	source, realm, action := gs(record, "source"), gs(record, "realm"), gs(record, "action")
	fresh, err := s.ts.snapshot(true)
	if err != nil || !lanPeerID.MatchString(source) || lanPeerRealm(fresh) != realm ||
		policyRevision(gm(fresh, "prefs")) != gs(record, "guard") || !s.catalogOnline(fresh) || !lanServiceReady(fresh) {
		return E(fleetStale, 409)
	}
	switch action {
	case "backup":
		if err := s.fleetBackupAllowed(); err != nil {
			return err
		}
		b, err := s.backupSettings()
		if err != nil {
			return E(fleetBackupUnavailable, 500)
		}
		saved, err := s.getBackup(gs(b, "id"))
		if err != nil || policyRevision(saved) != policyRevision(b) || gs(saved, "server") != gs(gm(fresh, "prefs"), "ControlURL") {
			return E(fleetBackupUnavailable, 500)
		}
		s.event("backup_created", M{"realm": realm})
		return nil
	case "restore":
		_, backups := s.fleetBackupRows(fresh)
		flags := gm(backups, gs(record, "backup"))
		if len(flags) == 0 || policyRevision(flags) != gs(record, "flags") {
			return E(fleetStale, 409)
		}
		if e := s.fleetNetworkApply(gm(record, "network")); e != nil {
			return e
		}
		s.event("fleet_restore", M{"realm": realm})
		return nil
	case "restart-panel", "restart-client":
		if !s.fleetRestartAvailable() {
			return E(fleetRestartWait, 409)
		}
		if err := writeJSON(s.fleetRestartStamp(), M{"at": time.Now().Unix()}); err != nil {
			return E(fleetRestartWait, 409)
		}
		// Give the peer handler time to flush the accepted response. Never
		// interpret a dropped connection as a request to repeat the operation.
		guard := gs(record, "guard")
		time.AfterFunc(2*time.Second, func() {
			if err := s.fleetRestart(action, realm, source, guard); err != nil {
				s.event("fleet_restart_failed", M{"realm": realm})
			}
		})
		return nil
	}
	return E(fleetStale, 409)
}

func (s *Service) fleetRestartStamp() string {
	return filepath.Join(s.state, "fleet-restart.json")
}

func (s *Service) fleetRestartAvailable() bool {
	if s.state != liveState || s.ts.bin != "/opt/bin/tailscale" || s.reboot == nil || s.reboot.ports == nil ||
		s.checkReboot("fleet-maintenance", false) != nil || s.awgPending() || s.updateActive() || s.fleetTrialActive() {
		return false
	}
	if fi, e := os.Lstat(s.fleetRestartStamp()); !os.IsNotExist(e) && (e != nil || !fi.Mode().IsRegular() || time.Since(fi.ModTime()) < time.Minute) {
		return false
	}
	return true
}

// Share the port/reboot reservation with the native reboot and update guards.
// The service restart never invokes the router reboot command.
func (s *Service) reserveFleetRestart() (func(), error) {
	q := &s.fleet.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.active != "" || s.reboot == nil || s.reboot.ports == nil {
		return nil, E(fleetRestartWait, 409)
	}
	p := s.reboot.ports
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pending != nil || time.Now().Before(p.rebootUntil) || (p.app != nil && p.app.stopping.Load()) {
		return nil, E(fleetRestartWait, 409)
	}
	until := time.Now().Add(4 * time.Minute)
	p.rebootUntil = until
	return func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.rebootUntil == until {
			p.rebootUntil = time.Time{}
		}
	}, nil
}

func (s *Service) fleetRestart(action, realm, source, guard string) error {
	wait := E(fleetRestartWait, 409)
	if action != "restart-panel" && action != "restart-client" || s.state != liveState || s.ts.bin != "/opt/bin/tailscale" || !s.jobs.lock.TryLock() {
		return wait
	}
	defer s.jobs.lock.Unlock()
	return withOpLock(s.state, func() error {
		// A running transfer or profile change must finish first.
		if !s.profileGate.TryLock() {
			return wait
		}
		defer s.profileGate.Unlock()
		if !s.fleet.mu.TryLock() {
			return wait
		}
		defer s.fleet.mu.Unlock()
		snap, e := s.ts.snapshot(true)
		if e != nil || !s.catalogOnline(snap) || !lanServiceReady(snap) || lanPeerRealm(snap) != realm ||
			policyRevision(gm(snap, "prefs")) != guard || s.fleetTrialActive() || s.dropSaving.Load() ||
			!lanServiceTunnelIP(catalogPeer(snap, source)) || fileExists(filepath.Join(s.state, "lan-access-pending.json")) {
			return wait
		}
		acl, e := s.fleetAccess(snap)
		if e != nil || acl.role(source) != "admin" {
			return E(fleetDenied, 409)
		}
		release, e := s.reserveFleetRestart()
		if e != nil {
			return e
		}
		if action == "restart-client" {
			defer release()
			defer s.ts.invalidate()
			_, e = s.executePlan(M{"action": "restart", "params": M{}}, func(string) {})
			if e == nil {
				s.event("fleet_restart_client", M{"realm": realm})
			}
			return e
		}
		// The panel cannot wait for the worker that stops it. Use the same
		// PID, argv and executable identity checks as the S98 service.
		service := routerAt(s, "/").initService(false)
		pid, e := service.pid()
		if e != nil || pid != os.Getpid() {
			release()
			return wait
		}
		if state, e := service.process(pid); e != nil || state != serviceCurrent {
			release()
			return wait
		}
		cmd := exec.Command(service.exe, "panel-service", "restart")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if e = cmd.Start(); e != nil {
			release()
			return e
		}
		s.event("fleet_restart_panel", M{"realm": realm})
		go func() {
			if cmd.Wait() != nil {
				s.event("fleet_restart_failed", M{"realm": realm})
			}
			release()
		}()
		return nil
	})
}
