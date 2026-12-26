package main

import (
	"context"
	"crypto/rand"
	"io"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"time"
)

// A single non-retriable HTTP exchange on the normal peer port. No files,
// third-party speed servers, browser-supplied URLs or adjustable payload sizes.
const (
	fleetSpeedEndpoint = "/api/fleet-speed-peer"
	fleetSpeedSize     = 4 << 20
	fleetSpeedTimeout  = 20 * time.Second
	fleetSpeedPause    = time.Minute
	fleetSpeedType     = "application/octet-stream"
	fleetSpeedWait     = "Замер выполняется или ещё не прошла минута после предыдущего запуска."
)

// Incoming and outgoing tests share a slot. No slot is reserved by an
// incoming request until the peer identity and current admin grant match.
type fleetSpeedGate struct {
	mu     sync.Mutex
	busy   bool
	last   time.Time
	recent [16]string
}

func (g *fleetSpeedGate) start(now time.Time, nonce string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.busy || now.Sub(g.last) < fleetSpeedPause || nonce == "" || slices.Contains(g.recent[:], nonce) {
		return false
	}
	copy(g.recent[1:], g.recent[:])
	g.recent[0] = nonce
	g.last, g.busy = now, true
	return true
}
func (g *fleetSpeedGate) stop() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.busy = false
}

// The amount of traffic is fixed; a fresh random block avoids compressible
// runs of zeroes without spending router CPU on random data per packet.
type fleetSpeedBlock [32 << 10]byte

func (b *fleetSpeedBlock) Read(p []byte) (int, error) { return copy(p, b[:]), nil }
func fleetSpeedData() io.Reader {
	var b fleetSpeedBlock
	rand.Read(b[:])
	return io.LimitReader(&b, fleetSpeedSize)
}

func speedPeerRequest(r *http.Request) (fleetRequest, bool) {
	h := r.Header
	q := fleetRequest{Protocol: h.Get("X-TailscaleKeen"), Source: h.Get("X-Fleet-From"), Target: h.Get("X-Fleet-To"), Nonce: h.Get("X-Fleet-Nonce"), Op: "summary"}
	if !q.valid() || r.Method != http.MethodPost || r.ContentLength != fleetSpeedSize || r.URL.IsAbs() || r.URL.RawPath != "" || r.URL.RawQuery != "" || r.URL.ForceQuery ||
		h.Get("Content-Type") != fleetSpeedType || len(r.TransferEncoding) != 0 || h.Get("Expect") != "100-continue" {
		return q, false
	}
	for _, k := range []string{"Origin", "Sec-Fetch-Site", "Cookie", "Authorization", "X-Forwarded-For", "Forwarded", "X-Real-IP", "Content-Encoding", "Range"} {
		if len(h.Values(k)) != 0 {
			return q, false
		}
	}
	for _, k := range []string{"X-TailscaleKeen", "X-Fleet-From", "X-Fleet-To", "X-Fleet-Nonce", "Expect", "Content-Type"} {
		if len(h.Values(k)) != 1 {
			return q, false
		}
	}
	return q, true
}

func (s *Service) speedAdmin(ctx context.Context, q fleetRequest, remote, local netip.AddrPort, who func(context.Context, string) string) string {
	if ctx.Err() != nil || who(ctx, remote.String()) != q.Source || ctx.Err() != nil {
		return ""
	}
	snap, err := s.ts.snapshot(true)
	if err != nil || !s.fleetVerified(snap, q, remote, local) || ctx.Err() != nil || s.fleetControlBusy() || !s.fleet.mu.TryLock() {
		return ""
	}
	defer s.fleet.mu.Unlock()
	acl, err := s.fleetAccess(snap)
	if err != nil || acl.role(q.Source) != "admin" {
		return ""
	}
	return acl.Realm
}

func (a *App) serveFleetSpeed(w http.ResponseWriter, r *http.Request, who func(context.Context, string) string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "close")
	deny := func() { w.WriteHeader(http.StatusNotFound) }
	q, ok := speedPeerRequest(r)
	if !ok || a.stopping.Load() {
		deny()
		return
	}
	s := a.svc
	remote, local, ok := fleetSource(r)
	if !ok || int(local.Port()) != fleetPort || fleetPortOf(s) != fleetPort || !s.profileGate.TryRLock() {
		deny()
		return
	}
	defer s.profileGate.RUnlock()
	defer s.fleet.serving.Add(-1)
	if s.fleet.serving.Add(1) > 3 {
		deny()
		return
	}
	if auth, e := a.acc.read(); e != nil || gs(auth, "password_hash") == "" {
		deny()
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), fleetSpeedTimeout)
	defer cancel()
	deadline, _ := ctx.Deadline()
	ctrl := http.NewResponseController(w)
	if ctrl.SetReadDeadline(deadline) != nil || ctrl.SetWriteDeadline(deadline) != nil {
		deny()
		return
	}
	realm := s.speedAdmin(ctx, q, remote, local, who)
	if realm == "" {
		deny()
		return
	}
	if !s.fleet.speed.start(time.Now(), q.Nonce) {
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	defer s.fleet.speed.stop()
	// Reading the request permits 100 Continue only after authorization.
	start := time.Now()
	n, err := io.Copy(io.Discard, io.LimitReader(r.Body, fleetSpeedSize+1))
	elapsed := time.Since(start)
	if err != nil || n != fleetSpeedSize || elapsed <= 0 || ctx.Err() != nil || a.stopping.Load() ||
		s.speedAdmin(ctx, q, remote, local, who) != realm || ctx.Err() != nil {
		deny()
		return
	}
	w.Header().Set("Content-Type", fleetSpeedType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(fleetSpeedSize))
	w.Header().Set("X-Fleet-Nonce", q.Nonce)
	w.Header().Set("X-Fleet-From", q.Target)
	w.Header().Set("X-Fleet-To", q.Source)
	w.Header().Set("X-Fleet-Upload-US", strconv.FormatInt(max(1, elapsed.Microseconds()), 10))
	// A short write is detected at the caller via the fixed Content-Length.
	_, _ = io.Copy(w, fleetSpeedData())
}

func fleetSpeedResult(ctx context.Context, q fleetRequest, resp *http.Response) (M, error) {
	fail := E(fleetOffline, 502)
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, E(fleetSpeedWait, 429)
	}
	if resp.StatusCode != http.StatusOK || resp.ContentLength != fleetSpeedSize || len(resp.TransferEncoding) > 0 ||
		resp.Header.Get("Content-Type") != fleetSpeedType || resp.Header.Get("Content-Encoding") != "" ||
		resp.Header.Get("X-Fleet-From") != q.Target || resp.Header.Get("X-Fleet-To") != q.Source || resp.Header.Get("X-Fleet-Nonce") != q.Nonce {
		return nil, fail
	}
	for _, k := range []string{"X-Fleet-From", "X-Fleet-To", "X-Fleet-Nonce", "X-Fleet-Upload-US", "Content-Type"} {
		if len(resp.Header.Values(k)) != 1 {
			return nil, fail
		}
	}
	us, e := strconv.ParseInt(resp.Header.Get("X-Fleet-Upload-US"), 10, 64)
	if e != nil || us < 1 || us > fleetSpeedTimeout.Microseconds() {
		return nil, fail
	}
	start := time.Now()
	n, e := io.Copy(io.Discard, io.LimitReader(resp.Body, fleetSpeedSize+1))
	down := time.Since(start)
	if e != nil || n != fleetSpeedSize || down <= 0 || down > fleetSpeedTimeout || ctx.Err() != nil {
		return nil, fail
	}
	return M{"bytes": n, "upload_us": us, "download_us": max(1, down.Microseconds())}, nil
}

func (s *Service) speedExchange(ctx context.Context, snap M, addr netip.Addr, q fleetRequest) (M, error) {
	fail := E(fleetOffline, 502)
	transport, host, e := fleetTransport(snap, s.tun, addr, fleetPort, q)
	if e != nil {
		return nil, e
	}
	transport.ExpectContinueTimeout = fleetSpeedTimeout
	defer transport.CloseIdleConnections()
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+host+fleetSpeedEndpoint, fleetSpeedData())
	if e != nil {
		return nil, fail
	}
	req.ContentLength = fleetSpeedSize
	req.Header.Set("Expect", "100-continue")
	req.Header.Set("Content-Type", fleetSpeedType)
	req.Header.Set("X-TailscaleKeen", fleetProtocol)
	req.Header.Set("X-Fleet-From", q.Source)
	req.Header.Set("X-Fleet-To", q.Target)
	req.Header.Set("X-Fleet-Nonce", q.Nonce)
	resp, e := transport.RoundTrip(req)
	if e != nil {
		return nil, fail
	}
	defer resp.Body.Close()
	result, e := fleetSpeedResult(ctx, q, resp)
	if e != nil {
		return nil, e
	}
	if ctx.Err() != nil || listCaller(ctx, host) != q.Target {
		return nil, fail
	}
	return result, nil
}

func fleetSpeedPath(snap M, id string) string {
	p, _ := monitorPeer(snap, id)
	return monitorActivePath(p)
}

func (s *Service) fleetSpeedReady(snap M, realm, id string) netip.Addr {
	if !s.catalogOnline(snap) || !lanServiceReady(snap) || lanPeerRealm(snap) != realm || fleetPortOf(s) != fleetPort || s.fleetControlBusy() {
		return netip.Addr{}
	}
	acl, e := s.fleetAccess(snap)
	if e != nil {
		return netip.Addr{}
	}
	peers, _ := fleetCandidates(snap, acl)
	for _, p := range peers {
		if gs(p, "id") == id && gb(p, "online") {
			return catalogPeer(snap, id)
		}
	}
	return netip.Addr{}
}

func (s *Service) fleetSpeed(parent context.Context, p M) (M, error) {
	id, realm := gs(p, "source"), gs(p, "realm")
	if len(p) != 3 || p["confirm"] != true || !lanPeerID.MatchString(id) || !serviceScopeRE.MatchString(realm) {
		return nil, E(fleetStale, 409)
	}
	if !s.profileGate.TryRLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.profileGate.RUnlock()
	ctx, cancel := context.WithTimeout(parent, fleetSpeedTimeout)
	defer cancel()
	snap, e := s.ts.snapshot(true)
	addr := s.fleetSpeedReady(snap, realm, id)
	if e != nil || !addr.IsValid() || ctx.Err() != nil {
		return nil, E(fleetStale, 409)
	}
	q := fleetRequestFor(snap, id, "summary", "")
	if !s.fleet.speed.start(time.Now(), q.Nonce) {
		return nil, E(fleetSpeedWait, 429)
	}
	defer s.fleet.speed.stop()
	// Only an already-linked admin can trigger a transfer. The legacy fleet
	// summary is small enough to use for preflight, even against old panels.
	v, e := fleetHTTP(ctx, snap, s.tun, addr, fleetPort, fleetRequestFor(snap, id, "summary", ""))
	if e != nil || v.Status == "legacy" {
		return nil, E(fleetOffline, 502)
	}
	if v.Status != "ready" || v.Role != "admin" {
		return nil, E(fleetDenied, 403)
	}
	if !releaseVersionRE.MatchString(v.Version) || newer("1.49.0", v.Version) {
		return nil, E(fleetStale, 409)
	}
	before, e := s.ts.snapshot(true)
	if e != nil || ctx.Err() != nil || s.fleetSpeedReady(before, realm, id) != addr || listIP(gm(before, "self")) != listIP(gm(snap, "self")) {
		return nil, E(fleetStale, 409)
	}
	result, e := s.speedExchange(ctx, before, addr, q)
	if e != nil {
		return nil, e
	}
	after, e := s.ts.snapshot(true)
	if e != nil || ctx.Err() != nil || s.fleetSpeedReady(after, realm, id) != addr || listIP(gm(after, "self")) != listIP(gm(snap, "self")) {
		return nil, E(fleetStale, 409)
	}
	result["at"], result["source"], result["realm"] = time.Now().Unix(), id, realm
	result["before"], result["after"] = fleetSpeedPath(before, id), fleetSpeedPath(after, id)
	return result, nil
}
