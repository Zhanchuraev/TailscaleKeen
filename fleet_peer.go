package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// Only the existing Tailscale interface and the panel's HTTP endpoint are
// used. There is no port forward, shared admin session or configurable URL.
const (
	fleetPort     = 8092
	fleetProtocol = "TailscaleKeen/1"
	fleetEndpoint = "/api/fleet-peer"
	fleetMaxReply = 320 << 10
)

// Older peers decode replies strictly and expect X-Fleet-Features to
// equal "control" exactly. Negotiate temperature independently.
type fleetThermalKey struct{}
type fleetRecoveryKey struct{}
type fleetPerformanceKey struct{}
type fleetLANKey struct{}
type fleetHistoryKey struct{}

func (v *fleetReport) limitFeatures(ctx context.Context) {
	if ctx.Value(fleetPerformanceKey{}) != true {
		v.Performance = nil
	}
	if ctx.Value(fleetRecoveryKey{}) != true {
		v.Recovery = nil
	}
	if ctx.Value(fleetFeaturesKey{}) != true {
		v.Alerts = 0
	}
	if ctx.Value(fleetThermalKey{}) != true {
		v.Thermal = nil
	}
}

type fleetRequest struct {
	Protocol string               `json:"protocol"`
	Source   string               `json:"source"`
	Target   string               `json:"target"`
	Op       string               `json:"op"`
	Nonce    string               `json:"nonce"`
	Wake     string               `json:"wake,omitempty"`
	Install  *fleetCommand        `json:"install,omitempty"`
	Control  *fleetControlCommand `json:"control,omitempty"`
	Extra    *fleetExtraCommand   `json:"extra,omitempty"`
}
type fleetReply struct {
	Protocol   string                `json:"protocol"`
	ID         string                `json:"id"`
	Version    string                `json:"version"`
	Role       string                `json:"role"`
	Status     string                `json:"status"`
	Nonce      string                `json:"nonce"`
	Report     *fleetReport          `json:"report,omitempty"`
	Modified   bool                  `json:"modified,omitempty"`
	RetryAfter int                   `json:"retry_after,omitempty"`
	Control    *fleetControlResponse `json:"control,omitempty"`
	Extras     *fleetExtras          `json:"extras,omitempty"`
	Result     *fleetExtraResult     `json:"result,omitempty"`
}

func (q fleetRequest) valid() bool {
	if q.Protocol != fleetProtocol || !planIDRE.MatchString(q.Nonce) || !lanPeerID.MatchString(q.Source) || !lanPeerID.MatchString(q.Target) || q.Target == q.Source {
		return false
	}
	if q.Op == "extra" || q.Extra != nil {
		return q.Op == "extra" && q.Extra != nil && q.Extra.valid() && q.Control == nil && q.Install == nil && q.Wake == ""
	}
	if q.Op == "control" || q.Control != nil {
		return q.Op == "control" && q.Control != nil && q.Wake == "" && q.Install == nil && q.Control.valid()
	}
	switch q.Op {
	case "summary", "detail":
		return q.Wake == "" && q.Install == nil
	case "wake":
		return serviceScopeRE.MatchString(q.Wake) && q.Install == nil
	case "install", "install-status":
		return q.Wake == "" && q.Install != nil && q.Install.valid()
	}
	return false
}
func (v fleetReply) valid(q fleetRequest) bool {
	if !q.valid() || v.Protocol != fleetProtocol || v.ID != q.Target || v.Nonce != q.Nonce || !releaseVersionRE.MatchString(v.Version) {
		return false
	}
	if v.Extras != nil && v.Extras.hasPublicationRights() && v.Role != "admin" {
		return false
	}
	if v.Extras != nil && ((q.Op != "summary" && q.Op != "detail") || v.Status != "ready" || !v.Extras.valid()) {
		return false
	}
	if q.Extra != nil || v.Result != nil {
		return q.Extra != nil && v.Report == nil && v.Control == nil && !v.Modified && v.RetryAfter == 0 &&
			(v.Status == "locked" && v.Role == "none" && v.Result == nil || v.Status == "ready" && fleetRole(v.Role) && v.Result != nil && v.Result.valid())
	}
	if q.Control != nil {
		return v.Report == nil && !v.Modified && v.RetryAfter == 0 && (v.Status == "locked" && v.Role == "none" && v.Control == nil || v.Status == "ready" && v.Role == "admin" && v.Control != nil && v.Control.valid(*q.Control))
	}
	if v.Control != nil {
		return false
	}
	if v.Status == "waiting" {
		return q.Op == "install" && fleetCanUpdate(v.Role) && v.Report == nil && !v.Modified &&
			v.RetryAfter > 0 && v.RetryAfter <= fleetCooldown
	}
	if v.RetryAfter != 0 {
		return false
	}
	if v.Status == "locked" {
		return v.Report == nil && v.Role == "none" && !v.Modified
	}
	if !fleetRole(v.Role) || v.Modified && !fleetCanUpdate(v.Role) {
		return false
	}
	if q.Install != nil {
		return fleetCanUpdate(v.Role) && v.Report == nil && !v.Modified && fleetInstallStatus(v.Status)
	}
	if q.Op == "wake" {
		return v.Status == "sent" && fleetCanWake(v.Role) && v.Report == nil && !v.Modified
	}
	if v.Status != "ready" || v.Report == nil || !v.Report.valid(q.Op == "detail") {
		return false
	}
	if !fleetCanWake(v.Role) {
		for _, c := range v.Report.Clients {
			if c.Wake != "" {
				return false
			}
		}
	}
	return true
}

func fleetPortOf(s *Service) int {
	p := s.lanServicePort()
	if p < 1 || p > 65535 {
		return fleetPort
	}
	return p
}
func fleetSource(r *http.Request) (remote, local netip.AddrPort, ok bool) {
	a, yes := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	b, e := netip.ParseAddrPort(r.RemoteAddr)
	if !yes || a == nil || e != nil || b.Port() == 0 {
		return
	}
	remote = netip.AddrPortFrom(b.Addr().Unmap(), b.Port())
	l := a.AddrPort()
	local = netip.AddrPortFrom(l.Addr().Unmap(), l.Port())
	ok = lanServiceTunnelIP(remote.Addr()) && lanServiceTunnelIP(local.Addr()) && remote.Addr() != local.Addr() && r.Host == local.String()
	return
}
func (s *Service) fleetVerified(snap M, q fleetRequest, remote, local netip.AddrPort) bool {
	return s.catalogOnline(snap) && lanServiceReady(snap) && idOf(gm(snap, "self")) == q.Target && listIP(gm(snap, "self")) == local.Addr() && catalogPeer(snap, q.Source) == remote.Addr()
}

func (a *App) serveFleetPeer(r *http.Request) reply {
	no := jsonReply(404, M{})
	if a.stopping.Load() || r.Method != "POST" || r.ContentLength <= 0 || r.ContentLength > fleetControlMax || r.URL.RawQuery != "" || r.URL.IsAbs() || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("X-TailscaleKeen") != fleetProtocol {
		return no
	}
	for _, k := range []string{"Origin", "Sec-Fetch-Site", "Cookie", "Authorization", "X-Forwarded-For", "Forwarded", "X-Real-IP"} {
		if len(r.Header.Values(k)) > 0 {
			return no
		}
	}
	remote, local, ok := fleetSource(r)
	if !ok || int(local.Port()) != fleetPortOf(a.svc) {
		return no
	}
	var q fleetRequest
	if !catalogDecode(r.Body, fleetControlMax, &q) || !q.valid() || q.Control == nil && q.Extra == nil && r.ContentLength > 1024 {
		return no
	}
	if auth, e := a.acc.read(); e != nil || gs(auth, "password_hash") == "" {
		return no
	}
	ctx := r.Context()
	if r.Header.Get("X-Fleet-Portable") == "1" {
		ctx = context.WithValue(ctx, storeSourceKey{}, true)
	}
	if r.Header.Get("X-Fleet-History") == "1" {
		ctx = context.WithValue(ctx, fleetHistoryKey{}, true)
	}
	if r.Header.Get("X-Fleet-LAN") == "1" {
		ctx = context.WithValue(ctx, fleetLANKey{}, true)
	}
	if r.Header.Get("X-Fleet-Performance") == "1" {
		ctx = context.WithValue(ctx, fleetPerformanceKey{}, true)
	}
	if r.Header.Get("X-Fleet-Recovery") == "1" {
		ctx = context.WithValue(ctx, fleetRecoveryKey{}, true)
	}
	if r.Header.Get("X-Fleet-Extras") == "1" {
		ctx = context.WithValue(ctx, fleetExtrasKey{}, true)
	}
	if r.Header.Get("X-Fleet-Publications") == "1" {
		ctx = context.WithValue(ctx, fleetPublicationKey{}, true)
	}
	if r.Header.Get("X-Fleet-Active-Path") == "1" {
		ctx = context.WithValue(ctx, fleetActivePathKey{}, true)
	}
	if r.Header.Get("X-Fleet-Topology") == "1" {
		ctx = context.WithValue(ctx, fleetTopologyKey{}, true)
	}
	if r.Header.Get("X-Fleet-Features") == "control" {
		ctx = context.WithValue(ctx, fleetFeaturesKey{}, true)
	}
	if r.Header.Get("X-Fleet-Packages") == "1" {
		ctx = context.WithValue(ctx, fleetPackagesKey{}, true)
	}
	if r.Header.Get("X-Fleet-Thermal") == "1" {
		ctx = context.WithValue(ctx, fleetThermalKey{}, true)
	}
	return a.svc.answerFleet(ctx, q, remote, local, listCaller)
}

func (s *Service) answerFleet(parent context.Context, q fleetRequest, remote, local netip.AddrPort, who func(context.Context, string) string) reply {
	no := jsonReply(404, M{})
	if !q.valid() || !s.profileGate.TryRLock() {
		return no
	}
	defer s.profileGate.RUnlock()
	defer s.fleet.serving.Add(-1)
	if s.fleet.serving.Add(1) > 3 {
		return no
	}
	budget := 12 * time.Second
	if q.Control != nil {
		budget = fleetControlTimeout
	}
	if q.Extra != nil {
		budget = q.Extra.timeout()
	}
	ctx, cancel := context.WithTimeout(parent, budget)
	defer cancel()
	if who(ctx, remote.String()) != q.Source || ctx.Err() != nil {
		return no
	}
	snap, e := s.ts.snapshot(false)
	if e != nil || !s.fleetVerified(snap, q, remote, local) || ctx.Err() != nil {
		return no
	}
	realm := lanPeerRealm(snap)
	response := fleetReply{Protocol: fleetProtocol, ID: q.Target, Version: Version, Nonce: q.Nonce, Status: "locked", Role: "none"}
	locked := jsonReply(200, response)
	acl, e := s.fleetAccess(snap)
	role := acl.role(q.Source)
	if e != nil || role == "none" || q.Control != nil && role != "admin" || q.Op == "wake" && !fleetCanWake(role) || q.Install != nil && !fleetCanUpdate(role) {
		return locked
	}
	if q.Extra != nil && !acl.extras(q.Source).allows(q.Extra.Kind, role) {
		return locked
	}
	if q.Op != "wake" && q.Install == nil && q.Control == nil && q.Extra == nil {
		v, e := s.fleetReport(snap, q.Op == "detail")
		if e != nil {
			return no
		}
		if !fleetCanWake(role) {
			for i := range v.Clients {
				v.Clients[i].Wake = ""
			}
		}
		v.limitFeatures(ctx)
		response.Report = &v
		response.Modified = fleetCanUpdate(role) && currentAWG(s) != ""
	}
	// Check the identity, current profile and grants again after any slow
	// inventory work. Serialize the final send with local revocations.
	if ctx.Err() != nil || who(ctx, remote.String()) != q.Source {
		return no
	}
	after, e := s.ts.snapshot(true)
	if e != nil || lanPeerRealm(after) != realm || !s.fleetVerified(after, q, remote, local) {
		return no
	}
	if !s.fleet.mu.TryLock() {
		return jsonReply(429, M{})
	}
	defer s.fleet.mu.Unlock()
	fresh, e := s.fleetAccess(after)
	if e != nil || fresh.role(q.Source) != role || ctx.Err() != nil {
		return locked
	}
	response.Role = role
	response.Status = "ready"
	rights := fresh.extras(q.Source)
	if response.Report != nil && ctx.Value(fleetExtrasKey{}) == true {
		// 8.1 and earlier strictly decode the extras object.
		if ctx.Value(fleetTopologyKey{}) != true {
			rights.Topology = false
		}
		if !rights.Topology || ctx.Value(fleetActivePathKey{}) != true {
			rights.ActivePath = false
		}
		if ctx.Value(fleetPackagesKey{}) != true {
			rights.Packages = false
		}
		if ctx.Value(fleetPublicationKey{}) != true {
			rights.Requests, rights.LinkOptions, rights.Replicas, rights.Funnel = false, false, false, false
		}
		response.Extras = &rights
	}
	if q.Extra != nil {
		if !rights.allows(q.Extra.Kind, role) || s.updateActive() {
			return locked
		}
		response.Result = s.runFleetExtra(ctx, after, q.Source, *q.Extra, rights)
		rp := jsonReply(200, response)
		if len(rp.body) > fleetMaxReply {
			return no
		}
		return rp
	}
	if q.Control != nil {
		response.Control = s.runFleetControl(ctx, after, q, fresh)
		// Old readers enforce a closed schema. Keep their network view and
		// represent an advanced pending LAN change as a device trial.
		if ctx.Value(fleetLANKey{}) != true {
			delete(response.Control.Network, "access")
			if p := response.Control.Pending; p != nil && (p.Action == "devices" || p.Action == "policy") {
				p.Action = "device"
			}
		}
		rp := jsonReply(200, response)
		if len(rp.body) > fleetMaxReply {
			return no
		}
		return rp
	}
	if q.Install != nil {
		response.Status, response.RetryAfter = s.fleetReceive(after, q)
		return jsonReply(200, response)
	}
	if q.Op == "wake" {
		if time.Since(s.fleet.lastWake) < 5*time.Second {
			return jsonReply(429, M{})
		}
		s.fleet.lastWake = time.Now()
		if _, e = s.wake().apply(M{"target": q.Wake}); e != nil {
			return jsonReply(409, M{})
		}
		s.event("fleet_wake", M{"source": q.Source, "realm": monitorRealm(after)})
		response.Status = "sent"
	}
	rp := jsonReply(200, response)
	if len(rp.body) > fleetMaxReply {
		return no
	}
	return rp
}

// Both metadata and throughput probes must target the exact current peer
// on the tunnel. Never forward a browser URL, cookie or redirect.
func fleetTransport(snap M, tun string, peer netip.Addr, port int, q fleetRequest) (*http.Transport, string, error) {
	fail := E(fleetOffline, 502)
	host := net.JoinHostPort(peer.String(), strconv.Itoa(port))
	if !q.valid() || !netTun.MatchString(tun) || !lanServiceTunnelIP(peer) || catalogPeer(snap, q.Target) != peer || port != fleetPort {
		return nil, "", fail
	}
	dial := listDialer(tun, snap)
	transport := &http.Transport{DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 8192,
		DialContext: func(c context.Context, network, addr string) (net.Conn, error) {
			if addr != host || listCaller(c, host) != q.Target {
				return nil, fail
			}
			conn, e := dial(c, "tcp4", host)
			if e != nil {
				return nil, fail
			}
			if conn.RemoteAddr().String() != host {
				conn.Close()
				return nil, fail
			}
			return conn, nil
		}}
	return transport, host, nil
}

func fleetHTTP(ctx context.Context, snap M, tun string, peer netip.Addr, port int, q fleetRequest) (fleetReply, error) {
	var result fleetReply
	fail := E(fleetOffline, 502)
	transport, host, e := fleetTransport(snap, tun, peer, port, q)
	if e != nil {
		return result, e
	}
	defer transport.CloseIdleConnections()
	req, e := http.NewRequestWithContext(ctx, "POST", "http://"+host+fleetEndpoint, bytes.NewReader(jsonBytes(q)))
	if e != nil {
		return result, fail
	}
	req.Header.Set("X-TailscaleKeen", fleetProtocol)
	req.Header.Set("X-Fleet-Features", "control")
	if ctx.Value(storeSourceKey{}) == true && q.Control != nil && q.Control.Step == "read" {
		req.Header.Set("X-Fleet-Portable", "1")
	}
	req.Header.Set("X-Fleet-Thermal", "1")
	req.Header.Set("X-Fleet-Recovery", "1")
	req.Header.Set("X-Fleet-Performance", "1")
	req.Header.Set("X-Fleet-Extras", "1")
	req.Header.Set("X-Fleet-Packages", "1")
	req.Header.Set("X-Fleet-Topology", "1")
	req.Header.Set("X-Fleet-Active-Path", "1")
	req.Header.Set("X-Fleet-Publications", "1")
	req.Header.Set("X-Fleet-LAN", "1")
	req.Header.Set("X-Fleet-History", "1")
	req.Header.Set("Content-Type", "application/json")
	// RoundTrip never follows redirects and never retries this POST.
	resp, e := transport.RoundTrip(req)
	if e != nil {
		return result, fail
	}
	defer resp.Body.Close()
	if q.Op == "summary" && (resp.StatusCode == 401 || resp.StatusCode == 404) {
		// The legacy UI can still be opened directly, but must never receive
		// a management operation. Only recognize an actual TailscaleKeen page.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
		page, _ := http.NewRequestWithContext(ctx, "GET", "http://"+host+"/", nil)
		legacy, err := transport.RoundTrip(page)
		if err == nil {
			defer legacy.Body.Close()
			b, err := io.ReadAll(io.LimitReader(legacy.Body, 4096))
			if err == nil && legacy.StatusCode == 200 && strings.Contains(string(b), "<title>TailscaleKeen") && strings.Contains(string(b), "/static/app.js") {
				return fleetReply{ID: q.Target, Status: "legacy", Role: "none"}, nil
			}
		}
		return result, fail
	}
	if resp.StatusCode != 200 || !catalogDecode(resp.Body, fleetMaxReply, &result) || !result.valid(q) || ctx.Err() != nil || listCaller(ctx, host) != q.Target {
		return fleetReply{}, fail
	}
	return result, nil
}
