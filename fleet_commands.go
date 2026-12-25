package main

import (
	"context"
	"net/netip"
	"path/filepath"
	"time"
)

func fleetCanUpdate(role string) bool { return role == "update" || role == "manage" }
func fleetCanWake(role string) bool   { return role == "wake" || role == "manage" }
func fleetRole(role string) bool      { return role == "view" || fleetCanWake(role) || fleetCanUpdate(role) }

type fleetCommand struct {
	Kind        string `json:"kind"`
	Version     string `json:"version"`
	Transaction string `json:"transaction"`
	Issued      int64  `json:"issued"`
}

func (c fleetCommand) valid() bool {
	return (c.Kind == "panel" || c.Kind == "client") && releaseVersionRE.MatchString(c.Version) && jobIDRE.MatchString(c.Transaction) && c.Issued > 0
}
func fleetInstallStatus(status string) bool {
	switch status {
	case "running", "done", "failed", "rolled_back", "denied", "current", "interrupted":
		return true
	}
	return false
}

type fleetExecution struct {
	Command  fleetCommand `json:"command"`
	Realm    string       `json:"realm"`
	Owner    string       `json:"owner"`
	Job      string       `json:"job"`
	Started  int64        `json:"started"`
	Rollback bool         `json:"rollback"`
}

func (s *Service) fleetExecutionPath() string { return filepath.Join(s.state, "fleet-install.json") }
func (s *Service) fleetLast() fleetExecution {
	var v fleetExecution
	if !fleetDecode(readJSON(s.fleetExecutionPath()), &v) || !v.Command.valid() || !jobIDRE.MatchString(v.Job) || !serviceScopeRE.MatchString(v.Realm) || !lanPeerID.MatchString(v.Owner) {
		return fleetExecution{}
	}
	return v
}

// The caller selects neither a file nor a job ID. Only the last installation
// can be queried, and only by the same controller in the same profile.
func (s *Service) fleetProgress(v fleetExecution) string {
	if v.Command.Kind == "panel" {
		rec := s.updateRecord()
		if gs(rec, "id") == v.Job && gs(rec, "version") == v.Command.Version {
			switch gs(rec, "state") {
			case "done":
				if Version == v.Command.Version {
					return "done"
				}
				return "failed"
			case "rolled_back":
				return "rolled_back"
			case "error":
				return "failed"
			case "installing", "prepared", "checking":
				return "running"
			}
		}
	}
	if v.Rollback {
		return "rolled_back"
	}
	j, e := s.jobs.get(v.Job)
	if e != nil {
		return "failed"
	}
	switch gs(j, "state") {
	case "running":
		return "running"
	case "done":
		if v.Command.Kind == "client" && gb(gm(j, "result"), "changed") {
			return "done"
		}
	case "interrupted":
		return "interrupted"
	}
	return "failed"
}
func (s *Service) fleetRecoveredLocal(realm, id, kind, version string, started int64) string {
	v := s.fleetLast()
	if v.Owner != id || v.Realm != realm || v.Command.Kind != kind || v.Command.Version != version || v.Started < started {
		return "interrupted"
	}
	return s.fleetProgress(v)
}

func fleetInstalled(snap M, kind string) string {
	if kind == "panel" {
		return Version
	}
	return versionOf(gs(snap, "version"))
}

// Called after both Tailscale identity checks and a fresh grant lookup.
// Local operations are subject to the same version, backup and health guards.
func (s *Service) fleetReceive(snap M, q fleetRequest) string {
	if !q.valid() || q.Install == nil || q.Target != idOf(gm(snap, "self")) {
		return "denied"
	}
	return s.fleetSubmit(snap, q.Source, *q.Install, q.Op == "install-status")
}
func (s *Service) fleetSubmit(snap M, owner string, c fleetCommand, poll bool) string {
	s.fleet.installMu.Lock()
	defer s.fleet.installMu.Unlock()
	realm := lanPeerRealm(snap)
	last := s.fleetLast()
	if last.Command == c && last.Owner == owner && last.Realm == realm {
		return s.fleetProgress(last)
	}
	if poll || !c.valid() || !lanPeerID.MatchString(owner) || !s.catalogOnline(snap) {
		return "denied"
	}
	now := time.Now().Unix()
	// An install is one-shot. Even delayed requests cannot supersede a newer
	// transaction. Status polls never initiate or retry an installation.
	if c.Issued < now-60 || c.Issued > now+60 || last.Started > 0 && (last.Started > now-125 || last.Command.Transaction == c.Transaction || s.fleetProgress(last) == "running") {
		return "denied"
	}
	installed := fleetInstalled(snap, c.Kind)
	if !releaseVersionRE.MatchString(installed) || c.Kind == "client" && currentAWG(s) != "" {
		return "denied"
	}
	if !newer(c.Version, installed) {
		return "current"
	}
	v := fleetExecution{Command: c, Owner: owner, Realm: realm, Job: randHex(12), Started: now}
	if e := writeJSON(s.fleetExecutionPath(), v); e != nil {
		return "failed"
	}
	panelVersion := ""
	if c.Kind == "panel" {
		panelVersion = c.Version
	}
	_, e := s.jobs.startTracked("Обновление через «Мои роутеры»", v.Job, panelVersion, func(log func(string)) (any, error) {
		if !s.profileGate.TryRLock() {
			return nil, E(fleetBusy, 409)
		}
		defer s.profileGate.RUnlock()
		defer s.ts.invalidate()
		fresh, e := s.ts.snapshot(true)
		if e != nil || !s.catalogOnline(fresh) || lanPeerRealm(fresh) != realm || s.updateActive() {
			return nil, E(fleetStale, 409)
		}
		if owner != idOf(gm(fresh, "self")) {
			acl, e := s.fleetAccess(fresh)
			if e != nil || !fleetCanUpdate(acl.role(owner)) || !lanServiceReady(fresh) || !catalogPeer(fresh, owner).IsValid() {
				return nil, E(fleetDenied, 409)
			}
		}
		s.event("fleet_install", M{"source": owner, "kind": c.Kind, "version": c.Version})
		result, e := s.fleetInstall(c.Kind, c.Version, v.Job, realm, owner)
		if fleetRolledBack(e) {
			s.fleet.installMu.Lock()
			if s.fleetLast().Job == v.Job {
				v.Rollback = true
				_ = writeJSON(s.fleetExecutionPath(), v)
			}
			s.fleet.installMu.Unlock()
		}
		return result, e
	})
	if e != nil {
		return "failed"
	}
	return "running"
}

func (s *Service) fleetQueuePeer(ctx context.Context, realm, id, kind, version string) string {
	if !s.profileGate.TryRLock() {
		return "failed"
	}
	defer s.profileGate.RUnlock()
	snap, e := s.ts.snapshot(true)
	if e != nil || !s.catalogOnline(snap) || lanPeerRealm(snap) != realm || ctx.Err() != nil {
		return "offline"
	}
	local := idOf(gm(snap, "self")) == id
	ip := catalogPeer(snap, id)
	if !local && (!lanServiceReady(snap) || !ip.IsValid()) {
		return "offline"
	}
	c := fleetCommand{Kind: kind, Version: version, Transaction: randHex(12), Issued: time.Now().Unix()}
	if !c.valid() {
		return "failed"
	}
	if !local {
		row := M{"id": id, "online": true}
		s.fleetRead(ctx, snap, row, fleetSummary(snap), false)
		if gs(row, "status") == "" {
			return "offline"
		}
		if !gb(row, "updates") || kind == "client" && !gb(row, "official") {
			return "denied"
		}
		if current, ok := fleetRowVersion(row, kind); !ok {
			return "failed"
		} else if !newer(version, current) {
			return "current"
		}
	}
	call := func(poll bool) string {
		if ctx.Err() != nil {
			return "interrupted"
		}
		if local {
			return s.fleetSubmit(snap, id, c, poll)
		}
		fresh, e := s.ts.snapshot(true)
		if e != nil || lanPeerRealm(fresh) != realm || !s.catalogOnline(fresh) || !lanServiceReady(fresh) || catalogPeer(fresh, id) != ip {
			return "offline"
		}
		return s.fleetSend(ctx, fresh, id, ip, c, poll)
	}
	return fleetAwait(ctx, call)
}
func (s *Service) fleetSend(ctx context.Context, snap M, id string, ip netip.Addr, c fleetCommand, poll bool) string {
	op := "install"
	if poll {
		op = "install-status"
	}
	q := fleetRequestFor(snap, id, op, "")
	q.Install = &c
	child, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	v, e := fleetHTTP(child, snap, s.tun, ip, fleetPort, q)
	if e != nil {
		return "offline"
	}
	if v.Status == "locked" {
		return "denied"
	}
	if (v.Status == "done" || v.Status == "current") && c.Kind == "panel" && newer(c.Version, v.Version) {
		return "failed"
	}
	return v.Status
}

func fleetAwait(ctx context.Context, call func(bool) string) string {
	return fleetPoll(ctx, call, 5*time.Second)
}

func fleetPoll(ctx context.Context, call func(bool) string, interval time.Duration) string {
	deadline := time.NewTimer(25 * time.Minute)
	defer deadline.Stop()
	for poll := false; ; poll = true {
		if ctx.Err() != nil {
			return "interrupted"
		}
		status := call(poll)
		if status != "running" && status != "offline" {
			return status
		}
		// A lost reply can mean the new binary has already started. From this
		// point on we ask only for the matching receipt, never a second install.
		select {
		case <-ctx.Done():
			return "interrupted"
		case <-deadline.C:
			return "interrupted"
		case <-time.After(interval):
		}
	}
}
