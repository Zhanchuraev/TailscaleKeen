package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/netip"
	"strconv"
	"syscall"
	"time"
)

// Stream bounded blocks outside the metadata RPC, using its pinned peer
// transport and the explicit USB grant. No paths or credentials in URLs.
const usbPeerEndpoint = "/api/usb-peer"
const usbPeerType = "application/octet-stream"

// Only authenticated peer-to-peer pulls have a larger budget. Taildrop,
// browser uploads, URL downloads and local ZIP processing retain their caps.
const usbPeerMax = int64(1 << 40)
const usbPeerTimeout = 24 * time.Hour

func usbPeerRequest(r *http.Request) (fleetRequest, bool) {
	var q fleetRequest
	if r.Method != "POST" || r.ContentLength <= 0 || r.ContentLength > 16<<10 || r.URL.RawQuery != "" || r.URL.RawPath != "" || r.URL.IsAbs() ||
		r.Header.Get("Content-Type") != "application/json" || r.Header.Get("X-TailscaleKeen") != fleetProtocol {
		return q, false
	}
	for _, k := range []string{"Origin", "Sec-Fetch-Site", "Cookie", "Authorization", "X-Forwarded-For", "Forwarded", "X-Real-IP", "Content-Encoding", "Range"} {
		if len(r.Header.Values(k)) != 0 {
			return q, false
		}
	}
	if !catalogDecode(r.Body, 16<<10, &q) || !q.valid() || q.Extra == nil || q.Extra.Kind != "files" {
		return q, false
	}
	p := q.Extra.Params
	if gs(p, "action") == "exchange" {
		return q, len(p) == 2 && usbIdentity.MatchString(gs(p, "pair"))
	}
	size, ok := nativeInteger(p["size"], 0, int(usbPeerMax))
	offset, valid := nativeInteger(p["offset"], 0, size)
	return q, len(p) == 6 && ok && valid && (size == 0 || offset < size) && gs(p, "action") == "pull" && usbIdentity.MatchString(gs(p, "volume")) &&
		usbPathOK(gs(p, "path")) && usbIdentity.MatchString(gs(p, "stamp"))
}

func (s *Service) usbPeerGrant(ctx context.Context, q fleetRequest, remote, local netip.AddrPort) string {
	if ctx.Err() != nil || s.updateActive() || listCaller(ctx, remote.String()) != q.Source {
		return ""
	}
	snap, err := s.ts.snapshot(true)
	if err != nil || !s.fleetVerified(snap, q, remote, local) || ctx.Err() != nil {
		return ""
	}
	// Two streams may arrive or renew at the same time. Wait briefly for
	// the other access check, never trust an old grant on contention.
	for attempt := 0; !s.fleet.mu.TryLock(); attempt++ {
		if attempt >= 25 {
			return ""
		}
		select {
		case <-ctx.Done():
			return ""
		case <-time.After(10 * time.Millisecond):
		}
	}
	defer s.fleet.mu.Unlock()
	acl, e := s.fleetAccess(snap)
	if e != nil || !acl.extras(q.Source).allows("files", acl.role(q.Source)) {
		return ""
	}
	return acl.Realm
}

func (a *App) serveUSBPeer(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "close")
	deny := func() { w.WriteHeader(http.StatusNotFound) }
	s := a.svc
	remote, local, ok := fleetSource(r)
	if !ok || a.stopping.Load() || int(local.Port()) != fleetPort || fleetPortOf(s) != fleetPort {
		deny()
		return
	}
	defer s.fleet.serving.Add(-1)
	if s.fleet.serving.Add(1) > 3 {
		deny()
		return
	}
	q, ok := usbPeerRequest(r)
	if !ok {
		deny()
		return
	}
	if auth, e := a.acc.read(); e != nil || gs(auth, "password_hash") == "" {
		deny()
		return
	}
	timeout := dropTimeout
	if gs(q.Extra.Params, "action") == "pull" {
		timeout = usbPeerTimeout
	}
	ctx, cancel, e := s.usbSubscribeFor(r.Context(), timeout)
	if e != nil {
		deny()
		return
	}
	defer cancel()
	realm := s.usbPeerGrant(ctx, q, remote, local)
	if realm == "" {
		deny()
		return
	}
	if gs(q.Extra.Params, "action") == "exchange" {
		deadline, _ := ctx.Deadline()
		if http.NewResponseController(w).SetWriteDeadline(deadline) != nil || !a.receiveUSBExchange(ctx, q, realm) || s.usbPeerGrant(ctx, q, remote, local) != realm {
			deny()
			return
		}
		w.Header().Set("X-Fleet-Nonce", q.Nonce)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	select {
	case a.files.downloads <- struct{}{}:
		defer func() { <-a.files.downloads }()
	default:
		deny()
		return
	}
	volumes, e := usbDisks()
	if e != nil {
		deny()
		return
	}
	p := q.Extra.Params
	v, e := usbFind(volumes, gs(p, "volume"))
	if e != nil {
		deny()
		return
	}
	deadline, _ := ctx.Deadline()
	ctrl := http.NewResponseController(w)
	if ctrl.SetWriteDeadline(deadline) != nil {
		deny()
		return
	}
	// Interrupt blocked network writes on profile change even if the peer stalls.
	done := make(chan struct{})
	interrupt := context.AfterFunc(ctx, func() {
		_ = ctrl.SetWriteDeadline(time.Now())
		close(done)
	})
	defer func() {
		if !interrupt() {
			<-done
		}
	}()
	allowed := func() bool {
		return !a.stopping.Load() && s.usbPeerGrant(ctx, q, remote, local) == realm && ctx.Err() == nil
	}
	usbPeerSend(ctx, w, v, q, allowed)
}

func usbPeerSend(ctx context.Context, w http.ResponseWriter, v usbVolume, q fleetRequest, allowed func() bool) {
	p := q.Extra.Params
	size, _ := nativeInteger(p["size"], 0, int(usbPeerMax))
	offset, _ := nativeInteger(p["offset"], 0, size)
	src, stamp := gs(p, "path"), gs(p, "stamp")
	f, info, e := v.managerOpen(src, stamp)
	if e != nil {
		w.WriteHeader(404)
		return
	}
	defer f.Close()
	if !info.Mode().IsRegular() || info.Size() != int64(size) || !allowed() {
		w.WriteHeader(404)
		return
	}
	h := w.Header()
	securityHeaders(h)
	h.Set("Content-Type", usbPeerType)
	h.Set("Content-Length", strconv.Itoa(size-offset))
	h.Set("X-Fleet-Nonce", q.Nonce)
	h.Set("X-Fleet-From", q.Target)
	h.Set("X-Fleet-To", q.Source)
	h.Set("X-Fleet-Stamp", stamp)
	w.WriteHeader(http.StatusOK)
	// Withhold the final block until the stamp and permissions are rechecked.
	// A truncated stream is never committed at the receiver.
	next := time.Now().Add(5 * time.Second)
	buf := make([]byte, 64<<10)
	for offset < size {
		block := buf[:min(len(buf), size-offset)]
		if _, e := f.ReadAt(block, int64(offset)); e != nil || ctx.Err() != nil {
			return
		}
		offset += len(block)
		if offset == size || time.Now().After(next) {
			if !allowed() {
				return
			}
			after, e := f.Stat()
			if e != nil {
				return
			}
			st, ok := after.Sys().(*syscall.Stat_t)
			if !ok || v.managerStamp(src, *st) != stamp {
				return
			}
			next = time.Now().Add(5 * time.Second)
		}
		if ctx.Err() != nil {
			return
		}
		if n, e := w.Write(block); e != nil || n != len(block) {
			return
		}
	}
}

func usbPeerReply(resp *http.Response, q fleetRequest, stamp string, size int64) bool {
	if resp.StatusCode != http.StatusOK || resp.ContentLength != size || len(resp.TransferEncoding) > 0 || resp.Header.Get("Content-Encoding") != "" {
		return false
	}
	for k, v := range map[string]string{"Content-Type": usbPeerType, "X-Fleet-From": q.Target, "X-Fleet-To": q.Source, "X-Fleet-Nonce": q.Nonce, "X-Fleet-Stamp": stamp} {
		if len(resp.Header.Values(k)) != 1 || resp.Header.Get(k) != v {
			return false
		}
	}
	return true
}

func (s *Service) usbPeerFetch(p M) usbFetchOpen {
	size, ok := nativeInteger(p["size"], 0, int(usbPeerMax))
	source, realm, volume, file, stamp := gs(p, "source"), gs(p, "realm"), gs(p, "volume"), gs(p, "path"), gs(p, "stamp")
	if len(p) != 6 || !ok || !usbIdentity.MatchString(volume) || !usbPathOK(file) || !usbIdentity.MatchString(stamp) ||
		!serviceScopeRE.MatchString(realm) || !lanPeerID.MatchString(source) {
		return nil
	}
	return func(ctx context.Context, start, total int64, tag string) (io.ReadCloser, int64, string, error) {
		if start < 0 || start > int64(size) || total >= 0 && (total != int64(size) || tag != stamp) {
			return nil, 0, "", errUSBSource
		}
		snap, e := s.ts.snapshot(true)
		if e != nil || !s.catalogOnline(snap) || !lanServiceReady(snap) || lanPeerRealm(snap) != realm {
			return nil, 0, "", errUSBSource
		}
		peer := catalogPeer(snap, source)
		q := fleetRequestFor(snap, source, "extra", "")
		q.Extra = &fleetExtraCommand{Kind: "files", Params: M{"action": "pull", "volume": volume, "path": file, "stamp": stamp, "size": size, "offset": start}}
		transport, host, e := fleetTransport(snap, s.tun, peer, fleetPort, q)
		if e != nil {
			return nil, 0, "", errUSBSource
		}
		transport.ResponseHeaderTimeout = 25 * time.Second
		req, e := http.NewRequestWithContext(ctx, "POST", "http://"+host+usbPeerEndpoint, bytes.NewReader(jsonBytes(q)))
		if e != nil {
			return nil, 0, "", errUSBSource
		}
		req.Header.Set("X-TailscaleKeen", fleetProtocol)
		req.Header.Set("Content-Type", "application/json")
		resp, e := transport.RoundTrip(req)
		if e != nil {
			return nil, 0, "", errUSBSource
		}
		if !usbPeerReply(resp, q, stamp, int64(size)-start) || listCaller(ctx, host) != source {
			resp.Body.Close()
			return nil, 0, "", errUSBSource
		}
		return resp.Body, int64(size), stamp, nil
	}
}
