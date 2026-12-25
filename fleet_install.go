package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"path/filepath"
	"time"
)

// The coordinator can plan a stock client update for a different device,
// even if the coordinator itself runs an alternative transport.
func (s *Service) fleetLatest(kind string) (M, error) {
	switch kind {
	case "panel":
		return panelReleaseInfo()
	case "client":
		return officialReleaseInfo(s)
	}
	return nil, E(fleetStale, 409)
}

type fleetRollbackError struct{ error }

func (e fleetRollbackError) Unwrap() error { return e.error }
func fleetRolledBack(err error) bool {
	var rb fleetRollbackError
	return errors.As(err, &rb)
}

// The job owns the operation lock and the current profile. Never accept an
// asset path, executable, destination URL or extra client flags from a peer.
func (s *Service) fleetInstall(kind, version, transaction, realm, controllerID string) (M, error) {
	if e := s.checkReboot("fleet-run", false); e != nil {
		return nil, e
	}
	if (kind != "panel" && kind != "client") || !releaseVersionRE.MatchString(version) || !jobIDRE.MatchString(transaction) ||
		!serviceScopeRE.MatchString(realm) || !lanPeerID.MatchString(controllerID) || s.state != liveState || s.ts.bin != "/opt/bin/tailscale" ||
		s.updateActive() || s.awgPending() {
		return nil, E(fleetStale, 409)
	}
	snap, e := s.ts.snapshot(true)
	if e != nil || lanPeerRealm(snap) != realm {
		return nil, E(fleetStale, 409)
	}
	if kind == "client" && (currentAWG(s) != "" || awgCLIHint(s.ts.bin)) {
		return nil, E(awgChannelError, 409)
	}
	pin := fleetPin{Controller: policyRevision(M{"id": controllerID}), Target: version}
	pin.Identity = pin.fingerprint(s.tun, snap)
	if !pin.matches(s.tun, snap, fleetReachable) {
		return nil, E(fleetOffline, 409)
	}
	if kind == "panel" {
		if !newer(version, Version) {
			return nil, E(fleetStale, 409)
		}
		return schedulePanelPinned(s, M{"version": version, "transaction": transaction}, &pin)
	}
	return installClientPairPinned(s, false, false, nil, &pin)
}

// Only hashes are persisted across a panel restart. No peer URL, auth token,
// network name, router IP, preference data or machine key enters the receipt.
type fleetPin struct {
	Controller string `json:"controller"`
	Identity   string `json:"identity"`
	Target     string `json:"target"`
}

func (p fleetPin) valid() bool {
	return serviceScopeRE.MatchString(p.Controller) && serviceScopeRE.MatchString(p.Identity) && releaseVersionRE.MatchString(p.Target)
}

func (p fleetPin) clientRelease(info M) bool {
	current := gs(info, "current")
	return p.valid() && p.Target == gs(info, "latest") && newer(p.Target, current) && gb(info, "available") &&
		current == gs(info, "daemon_running") && current == gs(info, "daemon_file")
}

func (p fleetPin) fingerprint(tun string, snap M) string {
	self := gm(snap, "self")
	return policyRevision(M{"realm": lanPeerRealm(snap), "addresses": self["TailscaleIPs"], "prefs": gm(snap, "prefs"), "tun": tun})
}

func (p fleetPin) matches(tun string, snap M, probe func(string, M, string, netip.Addr) bool) bool {
	if !p.valid() || !netTun.MatchString(tun) || !lanServiceReady(snap) || p.fingerprint(tun, snap) != p.Identity {
		return false
	}
	if p.Controller == policyRevision(M{"id": idOf(gm(snap, "self"))}) {
		return true
	}
	for _, peer := range peersOf(snap) {
		id := idOf(peer)
		if policyRevision(M{"id": id}) != p.Controller {
			continue
		}
		ip := catalogPeer(snap, id)
		return lanServiceTunnelIP(ip) && probe(tun, snap, id, ip)
	}
	return false
}

// Use the Tailscale IPv4 assigned to the original controller and its public
// session endpoint. RoundTrip sends no browser credentials and never redirects.
func fleetReachable(tun string, snap M, id string, ip netip.Addr) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	addr := netip.AddrPortFrom(ip, fleetPort).String()
	if listCaller(ctx, addr) != id {
		return false
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/api/session", nil)
	if e != nil {
		return false
	}
	tr := &http.Transport{DialContext: listDialer(tun, snap), DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 8192}
	defer tr.CloseIdleConnections()
	resp, e := tr.RoundTrip(req)
	if e != nil {
		return false
	}
	defer resp.Body.Close()
	var status M
	return resp.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(resp.Body, 8<<10)).Decode(&status) == nil &&
		status["configured"] == true && status["authenticated"] == false && releaseVersionRE.MatchString(gs(status, "version")) && listCaller(ctx, addr) == id
}

// Keep an ordinary, restorable settings backup in addition to the rollback
// files maintained separately by the panel and client installers.
func (p fleetPin) backup(s *Service) error {
	snap, e := s.ts.snapshot(true)
	if e != nil || !p.matches(s.tun, snap, fleetReachable) {
		return E(fleetOffline, 409)
	}
	b, e := s.backupSettings()
	if e != nil {
		return e
	}
	id := gs(b, "id")
	if !backupIDRE.MatchString(id) || policyRevision(readJSON(filepath.Join(s.state, "backups", id+".json"))) != policyRevision(b) {
		return E("Update backup verification failed", 500)
	}
	return nil
}

func (p fleetPin) verify(s *Service, network clientNetworkGuard, restoredVersion string) error {
	until := time.Now().Add(35 * time.Second)
	for {
		snap, e := s.ts.snapshot(true)
		if e == nil && p.matches(s.tun, snap, fleetReachable) && (restoredVersion == "" || gs(snap, "version") == restoredVersion) {
			return network.verify(s, snap)
		}
		if !time.Now().Before(until) {
			return E(fleetOffline, 502)
		}
		time.Sleep(2 * time.Second)
	}
}

// An older local updater has no pin. If present, the detached worker must
// check it before stopping the running panel and again before committing.
func fleetWorkerPin(rec M) (*fleetPin, error) {
	raw, ok := rec["fleet_guard"]
	if !ok {
		return nil, nil
	}
	var pin fleetPin
	if json.Unmarshal(jsonBytes(raw), &pin) != nil || !pin.valid() || pin.Target != Version || gs(rec, "version") != pin.Target || !newer(pin.Target, gs(rec, "from_version")) {
		return nil, E(fleetStale, 409)
	}
	return &pin, nil
}

func prepareFleetPanel(state, previous string, configured bool, rec M) (func() error, error) {
	pin, err := fleetWorkerPin(rec)
	if err != nil || pin == nil {
		return nil, err
	}
	if !configured || previous != gs(rec, "from_version") {
		return nil, E(fleetStale, 409)
	}
	live := NewService(state)
	before, err := live.ts.snapshot(true)
	if err != nil || !pin.matches(live.tun, before, fleetReachable) {
		return nil, E(fleetOffline, 409)
	}
	network := captureClientNetwork(live, before)
	return func() error { return pin.verify(NewService(state), network, gs(before, "version")) }, nil
}
