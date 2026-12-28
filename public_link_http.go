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
	upload := strings.HasPrefix(r.URL.Path, "/u/")
	post := upload && r.Method == http.MethodPost
	if (!post && ((r.Method != http.MethodGet && r.Method != http.MethodHead) || r.ContentLength != 0)) || r.URL.IsAbs() || r.URL.RawPath != "" || r.URL.RawQuery != "" || r.URL.ForceQuery {
		reject()
		return
	}
	token, ok := strings.CutPrefix(r.URL.Path, "/d/")
	if upload {
		token, ok = strings.CutPrefix(r.URL.Path, "/u/")
	}
	// Probes never share the real download namespace, even if a
	// third-party checker substitutes a real file token.
	if challenge, yes := strings.CutPrefix(r.URL.Path, "/d/check/"); yes {
		if !s.replyInternetCheck(h, w, r, challenge, caller) {
			reject()
		}
		return
	}
	token, child, sub := strings.Cut(token, "/")
	if !ok || (!linkTokenPattern.MatchString(token) && (upload || !publicAlias.MatchString(token))) || sub && child == "" {
		reject()
		return
	}
	if len(r.Header.Values("Range")) > 1 || strings.Contains(r.Header.Get("Range"), ",") {
		reject()
		return
	}
	if !upload && !sub && s.replyLinkCheck(h, w, r, token) {
		return
	}
	grant := h.grant(token)
	// A lost final acknowledgement may be checked with the original opaque
	// transfer key after the last slot has been charged. No further writes.
	receipt := post && grant != nil && grant.link.UploadBatch && r.Header.Get("X-TSK-Upload") == "status"
	if grant == nil || (grant.link.UploadMiB > 0) != upload || upload && sub || grant.ctx.Err() != nil || grant.link.expired() || h.dead.Load() || grant.link.spent(grant.count.Load()) && !grant.link.Presentation.Resume && !receipt || sub && !grant.link.Folder && child != "preview" && (child != "page" || len(r.Header.Values("Range")) != 0) {
		reject()
		return
	}
	cachedUpload := false
	if upload {
		if len(r.Header.Values("Range")) != 0 || post && !grant.link.validUploadRequest(r) {
			reject()
			return
		}
		cachedUpload = post && grant.link.UploadBatch && grant.inbox.known(r)
		if !cachedUpload && !grant.upload.permit(time.Now(), max(8, min(16, int(grant.link.Limit))*3+2)) || cachedUpload && !grant.inbox.rate.permit(time.Now(), 1024) {
			http.Error(w, "Busy", http.StatusTooManyRequests)
			return
		}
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
		valid := cachedUpload
		hash, _ := l.lookupLogin(user)
		if !cachedUpload && ok && len(r.Header.Values("Authorization")) == 1 && hash != "" && len(pwd) >= 8 && len(pwd) <= 128 {
			select {
			case a.auth <- struct{}{}:
				valid = passwordCheck(hash, pwd)
				if valid && l.UploadBatch {
					grant.inbox.remember(r)
				}
				<-a.auth
			default:
				http.Error(w, "Busy", 429)
				return
			}
		}
		if !valid {
			header.Set("WWW-Authenticate", l.challenge())
			http.Error(w, "Password required", 401)
			return
		}
	}
	if view, count := grant.pageQuota(r); view.spent(count) && !receipt {
		login := ""
		if l.Password != "" {
			login, _, _ = r.BasicAuth()
		}
		if tag, _ := grant.resumes.resume(r, login, "", false); !l.Presentation.Resume || tag == "" {
			reject()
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
	if upload {
		v, e := usbFind(volumes, l.Volume)
		if e != nil {
			reject()
			return
		}
		if !post {
			l.Downloads = grant.count.Load()
			l.uploadPage(w, r)
			return
		}
		if l.UploadBatch {
			s.receiveUploadPart(v, f, h, grant, w, r, caller)
			return
		}
		if !grant.receiving.CompareAndSwap(false, true) {
			http.Error(w, "Busy", http.StatusConflict)
			return
		}
		defer grant.receiving.Store(false)
		s.receivePublicFile(v, f, h, grant, w, r, caller)
		return
	}
	if l.Folder {
		v, err := usbFind(volumes, l.Volume)
		if err != nil || !s.servePublicChild(v, f, grant, w, r, child) {
			reject()
		}
		return
	}
	if sub && child != "preview" {
		view, count := grant.pageQuota(r)
		if grant.ctx.Err() != nil || view.spent(count) {
			reject()
			return
		}
		view.filePage(w, r, count)
		return
	}
	s.servePublicFile(grant, w, r, f, l, child == "preview")
}

// Unlimited links count completed 200 responses. Limited links charge
// at the start of a GET, including an interrupted download.
type linkWriter struct {
	transfer        *linkTransfer
	personal        *linkPacer
	personalSpeed   int
	resumable       bool
	limited         bool
	stream, request context.Context
	reserve         func() bool
	denied          bool
	http.ResponseWriter
	grant   *linkGrant
	status  int
	written int64
}

func (w *linkWriter) WriteHeader(n int) {
	if w.status == 0 {
		if w.limited {
			if !w.resumable {
				w.Header().Set("Accept-Ranges", "none")
			}
			if n == http.StatusOK && w.reserve != nil && !w.reserve() {
				w.status = http.StatusNotFound
				w.denied = true
				for _, k := range []string{"Content-Type", "Content-Length", "Content-Disposition", "ETag", "Last-Modified"} {
					w.Header().Del(k)
				}
				http.Error(w.ResponseWriter, "Not found", http.StatusNotFound)
				return
			}
		}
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
	if w.denied {
		return 0, io.ErrClosedPipe
	}
	sent := 0
	for len(b) > 0 {
		size := len(b)
		if speed := w.grant.link.SpeedKiB; speed > 0 {
			size = min(size, speed*128)
		}
		if w.personalSpeed > 0 {
			size = min(size, w.personalSpeed*128)
		}
		if !w.paceChunk(size) {
			return sent, io.ErrClosedPipe
		}
		if w.stream.Err() != nil || w.request.Err() != nil {
			return sent, io.ErrClosedPipe
		}
		_ = http.NewResponseController(w.ResponseWriter).SetWriteDeadline(time.Now().Add(45 * time.Second))
		n, e := w.ResponseWriter.Write(b[:size])
		w.written += int64(n)
		if w.transfer != nil {
			w.transfer.sent.Add(int64(n))
		}
		sent += n
		if e != nil {
			return sent, e
		}
		if n != size {
			return sent, io.ErrShortWrite
		}
		b = b[n:]
	}
	return sent, nil
}
func (s *Service) servePublicFile(g *linkGrant, w http.ResponseWriter, r *http.Request, f *os.File, l publicLink, preview bool) {
	name := path.Base(l.Path)
	login := ""
	if l.Password != "" {
		login, _, _ = r.BasicAuth()
	}
	_, quota := l.lookupLogin(login)
	limited := l.Limit > 0 || quota != nil && quota.Limit > 0
	disposition, kind := "attachment", "application/octet-stream"
	if preview {
		if kind = l.preview(f, name); limited || kind == "" {
			http.NotFound(w, r)
			return
		}
		disposition = "inline"
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		// Browser-native media viewers fetch the same resource again (often
		// with a Range). Allow only the matching kind, never scripts or frames.
		resource := "media-src"
		switch {
		case strings.HasPrefix(kind, "image/"):
			resource = "img-src"
		case kind == "application/pdf":
			resource = "object-src"
		}
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'; "+resource+" 'self'")
	}
	object := policyRevision(M{"id": l.ID, "path": l.Path, "volume": l.Volume, "size": l.Size, "mtime": l.Modified})
	etag := `"` + object + `"`
	resume := limited && l.Presentation.Resume && r.Method == http.MethodGet
	offset := int64(0)
	if resume {
		if len(r.Header.Values("If-Range")) > 0 || (r.Header.Get("Range") != "" && r.Header.Get("Range") != "bytes=0-") {
			etag, offset = g.resumes.resume(r, login, object, true)
			if etag == "" || offset <= 0 || offset >= l.Size {
				http.NotFound(w, r)
				return
			}
		} else {
			etag = `"` + randHex(20) + `"`
		}
	}
	w.Header().Set("ETag", etag)
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": name}))
	ctx, abort := context.WithCancel(g.ctx)
	defer abort()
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
	out := &linkWriter{ResponseWriter: w, grant: g, limited: limited, stream: ctx, request: r.Context(), resumable: resume}
	if quota != nil && quota.SpeedKiB > 0 {
		out.personal = &g.accountPace[l.accountSlot(login)]
		out.personalSpeed = quota.SpeedKiB
	}
	if offset > 0 {
		out.reserve = func() bool { return false }
	}
	if limited && offset == 0 {
		r = r.Clone(r.Context())
		r.Header.Del("Range")
		r.Header.Del("If-Range")
		if r.Method == http.MethodGet {
			out.reserve = func() bool { return s.reserveLinkDownload(g, login) }
		}
	}
	if r.Method == http.MethodGet {
		active := &s.shares.public.transfers
		out.transfer = active.begin(l, login, offset, abort)
		defer active.end(out.transfer)
	}
	http.ServeContent(out, r, name, time.Unix(0, l.Modified), f)
	if g.traffic != nil && r.Method == http.MethodGet && (out.status == 200 || out.status == 206) {
		g.traffic.Add(out.written)
	}
	complete := offset+out.written == l.Size && ctx.Err() == nil && r.Context().Err() == nil
	if resume && !out.transfer.stopped.Load() && (out.status == 200 || out.status == 206) && offset+out.written < l.Size && out.written > 0 && ctx.Err() == nil {
		g.resumes.save(etag, login, object, offset, offset+out.written)
	}

	if r.Method == http.MethodGet && (out.status == 200 || out.status == 206) {
		s.shares.public.journal.record(&l, r, out, login, complete)
	}
	if !limited && r.Method == http.MethodGet && out.status == http.StatusOK && complete {
		g.count.Add(1)
	}
}

// Persist a limited download before sending its first byte. Serialize against
// concurrent requests and changes to the grant, never during the transfer.
func (s *Service) reserveLinkDownload(g *linkGrant, login string) bool {
	a := &s.shares
	a.mu.Lock()
	defer a.mu.Unlock()
	return s.reserveAccountLocked(g, login)
}

func (s *Service) reserveLinkLocked(g *linkGrant) bool {
	return s.reserveAccountLocked(g, g.link.loginName())
}
func (s *Service) reserveAccountLocked(g *linkGrant, login string) bool {
	a := &s.shares
	l := g.link
	if a.stopped || s.updateActive() || g.ctx.Err() != nil || l.expired() || l.Paused {
		return false
	}
	h := a.public.servers[l.Port]
	if h == nil || h.dead.Load() || h.grant(l.Token) != g {
		return false
	}
	cfg, err := s.readLinks()
	if err != nil {
		return false
	}
	a.public.merge(&cfg)
	for i, item := range cfg.Links {
		if item.withoutStats() != l {
			continue
		}
		if l.spent(item.Downloads) {
			return false
		}
		_, q := cfg.Links[i].lookupLogin(login)
		if l.Password != "" && q == nil {
			return false
		}
		if q != nil && q.Limit > 0 {
			if q.Used >= q.Limit {
				return false
			}
			q.Used++
		} else if l.Limit <= 0 {
			return false
		}
		cfg.Links[i].Downloads++
		if writeJSON(s.linkPath(), cfg) != nil {
			return false
		}
		g.count.Add(1)
		if q != nil && q.Limit > 0 {
			g.charged[l.accountSlot(login)].Store(q.Used)
		}
		return true
	}
	return false
}
