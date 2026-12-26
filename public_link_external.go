package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Server-side only. A change of profile, controller or peer must not
// silently disclose the domain to another device with the same address.
type linkProbeBinding struct {
	Control string `json:"control"`
	Self    string `json:"self"`
	Peer    string `json:"peer"`
	IP      string `json:"ip"`
}

func (s *Service) probePeer(snap M) (linkProbeBinding, bool) {
	var b linkProbeBinding
	if !lanServiceReady(snap) {
		return b, false
	}
	path := filepath.Join(s.state, "link-probe.json")
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0022 != 0 || st.Size() > 2048 {
		return b, false
	}
	f, err := os.Open(path)
	if err != nil {
		return b, false
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(st, actual) {
		return b, false
	}
	dec := json.NewDecoder(io.LimitReader(f, 2049))
	dec.DisallowUnknownFields()
	if dec.Decode(&b) != nil || dec.Decode(new(any)) != io.EOF || b.Control != gs(gm(snap, "prefs"), "ControlURL") || b.Self != idOf(gm(snap, "self")) {
		return linkProbeBinding{}, false
	}
	ip := catalogPeer(snap, b.Peer)
	return b, ip.IsValid() && lanServiceTunnelIP(ip) && ip.String() == b.IP
}

// The proof is generated on the router. Only its one-time path (not
// the expected response, credentials or any part of the file) leaves
// via the control channel. The verifier must obtain it over public TLS.
func (s *Service) replyInternetCheck(h *linkServer, w http.ResponseWriter, r *http.Request, token string, caller func(linkOrigin, *http.Request) bool) bool {
	if r.Method != http.MethodGet || !linkTokenPattern.MatchString(token) || len(r.Header.Values("Range")) > 1 ||
		(r.Header.Get("Range") != "" && r.Header.Get("Range") != "bytes=0-42") {
		return false
	}
	p := s.shares.public.external.consume(h, token)
	if p == nil || h.dead.Load() || !caller(h.origin, r) || s.updateActive() || p.ctx.Err() != nil {
		return false
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-TSK-Probe", "1")
	http.ServeContent(w, r, "", time.Time{}, strings.NewReader(p.answer+strings.Repeat(".", 21)))
	return true
}

func (s *Service) checkFromInternet(p *linkChallenge, l publicLink) string {
	if s.ts == nil || !s.profileGate.TryRLock() {
		return "unavailable"
	}
	defer s.profileGate.RUnlock()
	snap, err := s.ts.snapshot(true)
	if err != nil {
		return "unavailable"
	}
	b, ok := s.probePeer(snap)
	if !ok {
		return "unavailable"
	}
	if l.Mode == "vps" && (l.PeerID == b.Peer || l.Peer == b.IP) {
		return "same"
	}
	if !l.ready(snap, linkLAN()) {
		return "inactive"
	}
	tr := &http.Transport{DialContext: listDialer(s.tun, snap), DisableCompression: true, DisableKeepAlives: true, MaxResponseHeaderBytes: 4096}
	defer tr.CloseIdleConnections()
	result := p.requestProof(tr, b.IP, l.Domain)
	if result == "ok" {
		current, err := s.ts.snapshot(true)
		peer, valid := s.probePeer(current)
		if err != nil || !valid || peer != b || !l.ready(current, linkLAN()) {
			return "unavailable"
		}
	}
	return result
}

// A single request to a literal mesh address. No redirects, host lookup,
// web credentials or upstream response details are passed to the browser.
func (p *linkChallenge) requestProof(tr http.RoundTripper, ip, domain string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil || !lanServiceTunnelIP(addr) || domain == "" || linkDomain(domain) != domain {
		return "unavailable"
	}
	data := jsonBytes(M{"domain": domain, "challenge": p.path})
	req, err := http.NewRequestWithContext(p.ctx, http.MethodPost, "http://"+addr.String()+":19843/v1/check", bytes.NewReader(data))
	if err != nil {
		return "unavailable"
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := tr.RoundTrip(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(p.ctx.Err(), context.DeadlineExceeded) {
			return "timeout"
		}
		return "unavailable"
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "unavailable"
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 513))
	if err != nil || len(raw) > 512 || p.ctx.Err() != nil {
		return "unavailable"
	}
	var reply struct {
		Result string `json:"result"`
		Proof  string `json:"proof"`
	}
	if json.Unmarshal(raw, &reply) != nil {
		return "unavailable"
	}
	switch reply.Result {
	case "ok":
		if reply.Proof != p.answer {
			return "other"
		}
	case "dns", "private", "tls", "connect", "timeout", "other", "busy", "denied", "same", "range":
	default:
		return "unavailable"
	}
	return reply.Result
}
