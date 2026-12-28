package main

import (
	"context"
	"os"
	"path/filepath"
	"time"
)

// Only a target can create a ticket. It retains the private execution plan
// and its inverse in memory. An apply request contains just a one-use ID.
// The profile, source, permissions and revision are checked on both calls.
// Access is serialized by fleet.mu. The job and process locks are tried,
// never waited on while holding fleet.mu.
type fleetControlRuntime struct {
	ticket    *fleetTicket
	nextRetry time.Time
}
type fleetTicket struct {
	id, source, revision, action string
	expires                      time.Time
	record, undo                 M
}

func (s *Service) fleetControlSnapshot(snap M, owner, acl string) *fleetControlResponse {
	network := s.fleetNetworkView(snap)
	maintenance := s.fleetMaintenanceView(snap)
	pending, e := s.fleetPending(owner)
	if e != nil {
		return &fleetControlResponse{Error: fleetRollbackFailed}
	}
	if gs(network, "revision") == "" || gs(maintenance, "revision") == "" {
		return &fleetControlResponse{Error: fleetControlFailed}
	}
	rev := policyRevision(M{"realm": lanPeerRealm(snap), "owner": owner, "acl": acl, "network": network["revision"], "maintenance": maintenance["revision"]})
	return &fleetControlResponse{Revision: rev, Network: network, Maintenance: maintenance, Pending: pending}
}

func (s *Service) fleetControlBusy() bool {
	if s.fleetTrialActive() || s.awgPending() || s.updateActive() || s.checkReboot("fleet-control", false) != nil || fileExists(filepath.Join(s.state, "lan-access-pending.json")) {
		return true
	}
	if s.reboot != nil && s.reboot.ports != nil {
		p := s.reboot.ports
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.pending != nil {
			return true
		}
	}
	return false
}

func (s *Service) runFleetControl(ctx context.Context, snap M, q fleetRequest, acl fleetAccess) *fleetControlResponse {
	fail := func(msg string) *fleetControlResponse { return &fleetControlResponse{Error: msg} }
	if q.Control == nil || !q.valid() || acl.role(q.Source) != "admin" || acl.Realm != lanPeerRealm(snap) || q.Target != idOf(gm(snap, "self")) {
		return fail(fleetDenied)
	}
	if !s.jobs.lock.TryLock() {
		return fail(fleetBusy)
	}
	defer s.jobs.lock.Unlock()
	var response *fleetControlResponse
	err := withOpLock(s.state, func() error {
		// Reject a request left over after an identity, network or owner change.
		fresh, err := s.ts.snapshot(true)
		if err != nil || ctx.Err() != nil || !s.catalogOnline(fresh) || !lanServiceReady(fresh) || lanPeerRealm(fresh) != acl.Realm || idOf(gm(fresh, "self")) != q.Target || catalogPeer(fresh, q.Source) != catalogPeer(snap, q.Source) {
			return E(fleetStale, 409)
		}
		check, e := s.fleetAccess(fresh)
		if e != nil || check.revision() != acl.revision() || check.role(q.Source) != "admin" {
			return E(fleetDenied, 403)
		}
		c := q.Control
		if c.Step == "confirm" || c.Step == "undo" {
			if e = s.finishFleetTrial(fresh, q.Source, c.ID, c.Step == "confirm"); e != nil {
				return e
			}
			response = &fleetControlResponse{}
			return nil
		}
		if c.Step != "read" && s.fleetControlBusy() {
			return E(fleetTrialWait, 409)
		}
		view := s.fleetControlSnapshot(fresh, q.Source, acl.revision())
		if c.Step == "read" || view.Error != "" {
			if view.Error == "" && c.Step == "read" && ctx.Value(storeSourceKey{}) == true {
				if s.fleetControlBusy() {
					return E(fleetTrialWait, 409)
				}
				view.Portable = portableExtras(fresh)
				if !validPortableExtras(view.Portable) {
					return E(fleetBackupUnavailable, 409)
				}
			}
			if view.Error == "" && ctx.Value(fleetHistoryKey{}) == true {
				view.History = s.fleetChangePage(acl.Realm, q.Source)
			}
			response = view
			return nil
		}
		if ctx.Err() != nil {
			return E(fleetBusy, 409)
		}
		switch c.Step {
		case "plan":
			if c.Revision != view.Revision {
				return E(fleetStale, 409)
			}
			response, e = s.issueFleetTicket(ctx, fresh, q)
			return e
		case "apply":
			t := s.fleet.control.ticket
			if t == nil || t.id != c.ID || t.source != q.Source || !t.expires.After(time.Now()) || t.revision != view.Revision {
				return E(fleetStale, 409)
			}
			s.fleet.control.ticket = nil
			response, e = s.executeFleetTicket(fresh, t)
			return e
		}
		return E(fleetDenied, 403)
	})
	if err != nil {
		if e, ok := asError(err); ok && fleetControlError(e.Msg) {
			return fail(e.Msg)
		}
		return fail(fleetControlFailed)
	}
	if response == nil {
		return fail(fleetControlFailed)
	}
	return response
}

func (s *Service) issueFleetTicket(ctx context.Context, snap M, q fleetRequest) (*fleetControlResponse, error) {
	c := q.Control
	p := M{"action": c.Action, "values": c.Values}
	if c.Values == nil {
		p["values"] = M{}
	}
	var rec, undo M
	var changes []M
	var err error
	if c.Action == "revert" {
		rec, undo, changes, err = s.fleetRevertPlan(snap, q.Source, c.Values)
	} else if fleetNetworkAction(c.Action) {
		rec, undo, changes, err = s.fleetNetworkPlan(snap, p)
	} else {
		rec, undo, changes, err = s.fleetMaintenancePlan(snap, p)
	}
	if err != nil {
		return nil, err
	}
	trial := fleetNetworkAction(c.Action) || c.Action == "restore"
	if fleetNetworkAction(c.Action) && undo != nil {
		undo["history_changes"] = changes
		if c.Action == "revert" {
			undo["reverted"] = true
		}
	}
	if ctx.Err() != nil || len(rec) == 0 || trial != (len(undo) > 0) || !fleetChangesSafe(changes) || len(jsonBytes(undo)) > fleetUndoLimit || len(jsonBytes(rec)) > fleetUndoLimit {
		return nil, E(fleetControlFailed, 409)
	}
	t := &fleetTicket{randHex(16), q.Source, c.Revision, c.Action, time.Now().Add(180 * time.Second), rec, undo}
	s.fleet.control.ticket = t
	return &fleetControlResponse{Ticket: t.id, Trial: trial, Changes: changes}, nil
}

func (s *Service) executeFleetTicket(snap M, t *fleetTicket) (*fleetControlResponse, error) {
	if s.fleetControlBusy() {
		return nil, E(fleetTrialWait, 409)
	}
	realm := lanPeerRealm(snap)
	details := M{"source": t.source, "action": t.action, "realm": realm}
	var trial *fleetTrial
	if t.undo != nil {
		trial = &fleetTrial{ID: t.id, Owner: t.source, Realm: realm, Action: t.action, Undo: t.undo}
		// Keep the trial readable by older panels. The inverse remains an
		// ordinary network action with the same crash-recovery semantics.
		if t.action == "revert" || t.action == "group" || t.action == "site" {
			trial.Action = gs(t.undo, "kind")
		}
		// A crash before successful completion has no grace period.
		if err := s.beginFleetTrial(trial); err != nil {
			return nil, err
		}
	}
	defer s.ts.invalidate()
	var err error
	if fleetNetworkAction(t.action) {
		err = s.fleetNetworkApply(t.record)
	} else {
		t.record["source"], t.record["realm"] = t.source, realm
		err = s.fleetMaintenanceApply(t.record)
	}
	result := &fleetControlResponse{}
	if trial != nil {
		if err == nil {
			trial.Until = time.Now().Unix() + fleetTrialSeconds
			err = s.saveFleetTrial(trial)
		}
		if err != nil {
			if e := s.restoreFleetTrial(trial); e != nil {
				return nil, e
			}
		} else {
			result.Pending = trial.status(t.source, time.Now())
		}
	}
	if err != nil {
		s.event("fleet_control_failed", details)
		return nil, err
	}
	s.event("fleet_control_apply", details)
	return result, nil
}

// The journal is private to the target, never returned as part of a view,
// exported as a backup, or accepted in a request.
const fleetUndoLimit = 8 << 20
const fleetTrialSeconds = 120

type fleetTrial struct {
	ID     string `json:"id"`
	Realm  string `json:"realm"`
	Owner  string `json:"owner"`
	Action string `json:"action"`
	Until  int64  `json:"until"`
	Failed bool   `json:"failed"`
	Undo   M      `json:"undo"`
}
type fleetTrialStatus struct {
	ID      string `json:"id"`
	Owner   bool   `json:"owner"`
	Action  string `json:"action"`
	Seconds int64  `json:"seconds"`
	Failed  bool   `json:"failed"`
}

func (v fleetTrialStatus) valid() bool {
	return (fleetNetworkAction(v.Action) || v.Action == "restore") && (v.Owner && planIDRE.MatchString(v.ID) || !v.Owner && v.ID == "") && v.Seconds >= 0 && v.Seconds <= fleetTrialSeconds
}
func (t *fleetTrial) status(owner string, now time.Time) *fleetTrialStatus {
	seconds := t.Until - now.Unix()
	if seconds < 0 || seconds > fleetTrialSeconds {
		seconds = 0
	}
	p := &fleetTrialStatus{Owner: owner == t.Owner, Seconds: seconds, Action: t.Action, Failed: t.Failed}
	if p.Owner {
		p.ID = t.ID
	}
	return p
}
func (s *Service) fleetTrialPath() string {
	return filepath.Join(s.state, "fleet-pending.private.json")
}
func (s *Service) fleetTrialActive() bool {
	_, err := os.Lstat(s.fleetTrialPath())
	return !os.IsNotExist(err)
}

// Ports.begin checks the same journal while holding the same mutex.
func (s *Service) beginFleetTrial(t *fleetTrial) error {
	if s.reboot != nil && s.reboot.ports != nil {
		p := s.reboot.ports
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.pending != nil || time.Now().Before(p.rebootUntil) {
			return E(fleetBusy, 409)
		}
	}
	return s.saveFleetTrial(t)
}
func (s *Service) saveFleetTrial(t *fleetTrial) error {
	path := s.fleetTrialPath()
	if err := writeJSON(path, t); err != nil {
		return err
	}
	got, e := s.readFleetTrial()
	if e != nil || got == nil || got.ID != t.ID || got.Until != t.Until {
		return E(fleetRollbackFailed, 500)
	}
	return nil
}
func (s *Service) readFleetTrial() (*fleetTrial, error) {
	path := s.fleetTrialPath()
	fi, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return nil, nil
	}
	invalid := E(fleetRollbackFailed, 409)
	if e != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0077 != 0 || fi.Size() > 2*fleetUndoLimit {
		return nil, invalid
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, invalid
	}
	defer f.Close()
	var t fleetTrial
	if !catalogDecode(f, 2*fleetUndoLimit, &t) || !planIDRE.MatchString(t.ID) || !lanPeerID.MatchString(t.Owner) || !serviceScopeRE.MatchString(t.Realm) || len(t.Undo) == 0 || !t.status(t.Owner, time.Now()).valid() {
		return nil, invalid
	}
	return &t, nil
}
func (s *Service) fleetPending(owner string) (*fleetTrialStatus, error) {
	t, e := s.readFleetTrial()
	if e != nil || t == nil {
		return nil, e
	}
	return t.status(owner, time.Now()), nil
}
func (s *Service) finishFleetTrial(snap M, owner, id string, confirm bool) error {
	t, e := s.readFleetTrial()
	if e != nil {
		return e
	}
	if t == nil || t.Owner != owner || t.ID != id || t.Realm != lanPeerRealm(snap) {
		return E(fleetStale, 409)
	}
	if !confirm {
		return s.restoreFleetTrial(t)
	}
	if t.Failed || t.status(owner, time.Now()).Seconds == 0 {
		return E(fleetStale, 409)
	}
	if e = os.Remove(s.fleetTrialPath()); e != nil {
		return E(fleetControlFailed, 500)
	}
	s.event("fleet_control_confirm", M{"source": owner, "realm": t.Realm, "action": t.Action})
	// Recording history must never turn a completed confirmation into an
	// ambiguous retry. The private watchdog journal is already cleared.
	if err := s.rememberFleetChange(t, time.Now()); err != nil {
		s.event("fleet_history_failed", M{"source": owner, "realm": t.Realm, "action": t.Action})
	}
	return nil
}

func (s *Service) restoreFleetTrial(t *fleetTrial) error {
	defer s.ts.invalidate()
	err := s.fleetNetworkRestore(t.Undo)
	if err == nil {
		err = os.Remove(s.fleetTrialPath())
	}
	details := M{"source": t.Owner, "action": t.Action, "realm": t.Realm}
	if err != nil {
		if !t.Failed {
			t.Failed = true
			t.Until = 0
			_ = s.saveFleetTrial(t)
			s.event("fleet_control_failed", details)
		}
		s.fleet.control.nextRetry = time.Now().Add(30 * time.Second)
		return E(fleetRollbackFailed, 500)
	}
	s.fleet.control.nextRetry = time.Time{}
	s.event("fleet_control_rollback", details)
	return nil
}

func (s *Service) recoverFleetTrial(now time.Time) {
	if !s.fleetTrialActive() || !s.jobs.lock.TryLock() {
		return
	}
	defer s.jobs.lock.Unlock()
	if !s.profileGate.TryRLock() {
		return
	}
	defer s.profileGate.RUnlock()
	if !s.fleet.mu.TryLock() {
		return
	}
	defer s.fleet.mu.Unlock()
	if now.Before(s.fleet.control.nextRetry) {
		return
	}
	_ = withOpLock(s.state, func() error {
		t, err := s.readFleetTrial()
		if t == nil || err != nil {
			return err
		}
		if !t.Failed && t.status(t.Owner, now).Seconds > 0 {
			return nil
		}
		return s.restoreFleetTrial(t)
	})
}
func (s *Service) watchFleetTrials(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	s.recoverFleetTrial(time.Now())
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			s.recoverFleetTrial(now)
		}
	}
}
