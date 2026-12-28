package main

import (
	"context"
	"time"
)

// This branch is reachable only from the authenticated panel. The wire
// protocol still rejects source == target. The outer job already holds
// jobs.lock and the process lock at apply, never acquire them recursively.
func (s *Service) fleetLocalControl(id, realm, addr string, cmd fleetControlCommand) (*fleetControlResponse, error) {
	if !cmd.valid() || cmd.Step != "apply" && (cmd.Step != "plan" || !fleetNetworkAction(cmd.Action)) {
		return nil, E(fleetDenied, 403)
	}
	if !s.fleet.mu.TryLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.fleet.mu.Unlock()
	snap, err := s.ts.snapshot(true)
	if err != nil || !s.catalogOnline(snap) || lanPeerRealm(snap) != realm || idOf(gm(snap, "self")) != id || listIP(gm(snap, "self")).String() != addr {
		return nil, E(fleetStale, 409)
	}
	if s.fleetControlBusy() {
		return nil, E(fleetTrialWait, 409)
	}
	v := s.fleetControlSnapshot(snap, id, "")
	if v.Error != "" {
		return nil, E(v.Error, 409)
	}
	if cmd.Step == "plan" {
		if v.Revision != cmd.Revision {
			return nil, E(fleetStale, 409)
		}
		return s.issueFleetTicket(context.Background(), snap, fleetRequest{Source: id, Control: &cmd})
	}
	t := s.fleet.control.ticket
	if t == nil || t.source != id || t.id != cmd.ID || !t.expires.After(time.Now()) || t.revision != v.Revision || !fleetNetworkAction(t.action) || t.undo == nil {
		return nil, E(fleetStale, 409)
	}
	s.fleet.control.ticket = nil
	return s.executeFleetTicket(snap, t)
}

func (s *Service) fleetLocalDecision(ctx context.Context, p M, owner string) error {
	if !s.jobs.lock.TryLock() {
		return E(fleetBusy, 409)
	}
	defer s.jobs.lock.Unlock()
	if !s.fleet.mu.TryLock() {
		return E(fleetBusy, 409)
	}
	defer s.fleet.mu.Unlock()
	return withOpLock(s.state, func() error {
		snap, err := s.ts.snapshot(true)
		confirm := gs(p, "decision") == "confirm"
		if err != nil || ctx.Err() != nil || idOf(gm(snap, "self")) != owner || lanPeerRealm(snap) != gs(p, "realm") || confirm && !s.catalogOnline(snap) {
			return E(fleetStale, 409)
		}
		return s.finishFleetTrial(snap, owner, gs(p, "id"), confirm)
	})
}
