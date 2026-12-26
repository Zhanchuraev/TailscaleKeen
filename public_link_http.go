package main

import (
	"context"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"os"
	"path"
	"strings"
	"time"
)

// Source identity belongs to the socket, never to X-Forwarded-For. Native
// router proxies connect locally through lo. VPS connections arrive on the
// Tailscale device, from the pinned peer in the original network.
func (s *Service) linkCaller(o linkOrigin, r *http.Request) bool {
	addr, e := netip.ParseAddrPort(r.RemoteAddr)
	if e != nil || addr.Port() == 0 {
		return false
	}
	if o.Mode == "keendns" {
		return addr.Addr().IsLoopback() || addr.Addr().String() == o.Bind
	}
	if o.Mode != "vps" || addr.Addr().String() != o.Peer || s.ts == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	if listCaller(ctx, r.RemoteAddr) != o.PeerID {
		return false
	}
	snap, e := s.ts.snapshot(false)
	return e == nil && ctx.Err() == nil && o.ready(snap, nil)
}

func (s *Service) downloadLink(h *linkServer, w http.ResponseWriter, r *http.Request) {
	s.handlePublicDownload(h, w, r, s.linkCaller, usbDisks)
}

func (s *Service) handlePublicDownload(h *linkServer, w http.ResponseWriter, r *http.Request,
	caller func(linkOrigin, *http.Request) bool, disks func() ([]usbVolume, error)) {
	header := w.Header()
	header.Set("Cache-Control", "private, no-store")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("X-Robots-Tag", "noindex, nofollow, noarchive")
	header.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; sandbox")
	reject := func() { http.NotFound(w, r) }
	if (r.Method != http.MethodGet && r.Method != http.MethodHead) || r.ContentLength != 0 || r.URL.IsAbs() || r.URL.RawPath != "" || r.URL.RawQuery != "" || r.URL.ForceQuery {
		reject()
		return
	}
	token, ok := strings.CutPrefix(r.URL.Path, "/d/")
	// Probes never share the real download namespace, even if a
	// third-party checker substitutes a real file token.
	if challenge, yes := strings.CutPrefix(r.URL.Path, "/d/check/"); yes {
		if !s.replyInternetCheck(h, w, r, challenge, caller) {
			reject()
		}
		return
	}
	if !ok || !linkTokenPattern.MatchString(token) {
		reject()
		return
	}
	if len(r.Header.Values("Range")) > 1 || strings.Contains(r.Header.Get("Range"), ",") {
		reject()
		return
	}
	if s.replyLinkCheck(h, w, r, token) {
		return
	}
	grant := h.grant(token)
	if grant == nil || grant.ctx.Err() != nil || grant.link.expired() || h.dead.Load() {
		reject()
		return
	}
	a := &s.shares.public
	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	default:
		http.Error(w, "Busy", 503)
		return
	}
	if !caller(h.origin, r) || s.updateActive() {
		reject()
		return
	}
	l := grant.link
	if l.Password != "" {
		user, pwd, ok := r.BasicAuth()
		valid := false
		if ok && user == "file" && len(pwd) >= 8 && len(pwd) <= 128 {
			select {
			case a.auth <- struct{}{}:
				valid = passwordCheck(l.Password, pwd)
				<-a.auth
			default:
				http.Error(w, "Busy", 429)
				return
			}
		}
		if !valid {
			header.Set("WWW-Authenticate", `Basic realm="File download", charset="UTF-8"`)
			http.Error(w, "Password required", 401)
			return
		}
	}
	if r.Context().Err() != nil || grant.ctx.Err() != nil || l.expired() {
		reject()
		return
	}
	volumes, e := disks()
	if e != nil {
		reject()
		return
	}
	f, e := l.open(volumes)
	if e != nil {
		reject()
		return
	}
	defer f.Close()
	if h.grant(token) != grant || l.expired() {
		reject()
		return
	}
	servePublicFile(grant, w, r, f)
}

// Count complete transfers only. HEAD, partial transfers, failed writes
// and conditional requests never increment the download counter.
type linkWriter struct {
	http.ResponseWriter
	grant   *linkGrant
	status  int
	written int64
}

func (w *linkWriter) WriteHeader(n int) {
	if w.status == 0 {
		w.status = n
		w.ResponseWriter.WriteHeader(n)
	}
}
func (w *linkWriter) Write(b []byte) (int, error) {
	if w.grant.ctx.Err() != nil || w.grant.link.expired() {
		return 0, io.ErrClosedPipe
	}
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	_ = http.NewResponseController(w.ResponseWriter).SetWriteDeadline(time.Now().Add(45 * time.Second))
	n, e := w.ResponseWriter.Write(b)
	w.written += int64(n)
	return n, e
}
func servePublicFile(g *linkGrant, w http.ResponseWriter, r *http.Request, f *os.File) {
	l := g.link
	name := path.Base(l.Path)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	// Keep a stable URL across replacements, but invalidate stale range requests.
	w.Header().Set("ETag", `"`+policyRevision(M{"id": l.ID, "path": l.Path, "volume": l.Volume, "size": l.Size, "mtime": l.Modified})+`"`)
	ctx := g.ctx
	if l.Expires > 0 {
		c, cancel := context.WithDeadline(ctx, time.Unix(l.Expires, 0))
		defer cancel()
		ctx = c
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		_ = f.Close()
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now())
	})
	defer func() {
		if !stop() {
			<-done
		}
	}()
	out := &linkWriter{ResponseWriter: w, grant: g}
	http.ServeContent(out, r, name, time.Unix(0, l.Modified), f)
	if r.Method == http.MethodGet && out.status == http.StatusOK && out.written == l.Size && ctx.Err() == nil && r.Context().Err() == nil {
		g.count.Add(1)
	}
}
