package main

import (
	"fmt"
	"html"
	"mime"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
)

// Runtime verifies Host against the bound Tailscale IP and port first.
// Native DAV clients normally send neither header. A page on another port
// of the router must not be able to issue a browser PUT with ambient access.
func davSameOrigin(req *http.Request) bool {
	if site := req.Header.Values("Sec-Fetch-Site"); len(site) != 0 {
		if len(site) != 1 {
			return false
		}
		switch site[0] {
		case "same-origin", "same-site", "none":
		default:
			return false
		}
	}
	origins := req.Header.Values("Origin")
	if len(origins) == 0 {
		return true
	}
	return len(origins) == 1 && req.Method != http.MethodPut && origins[0] == "http://"+req.Host
}

// Authorization belongs to the per-share Tailscale listener. No Basic auth,
// browser session, public link or URL parameter can grant access here.
func (s *Service) serveSharedDAV(r shareRule, writer bool, w http.ResponseWriter, req *http.Request, permitted func() bool) {
	volumes, err := usbDisks()
	if err == nil {
		if v, err := usbFind(volumes, r.Volume); err == nil {
			s.serveDAVVolume(v, r, writer, w, req, permitted)
			return
		}
	}
	http.NotFound(w, req)
}

func (s *Service) serveDAVVolume(v usbVolume, r shareRule, writer bool, w http.ResponseWriter, req *http.Request, permitted func() bool) {
	req.Header.Del("Cookie")
	req.Header.Del("Authorization")
	req.Header.Del("Proxy-Authorization")
	h := w.Header()
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'; style-src 'unsafe-inline'; sandbox allow-downloads")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	if req.Context().Err() != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}

	// Validate the decoded path exactly once. Never clean an untrusted path
	// into a different URL, or accept an alternate spelling of a separator.
	u := req.URL
	if r.Kind != "webdav" || !usbIdentity.MatchString(r.Volume) || r.Volume != v.ID || r.Path == "" || !v.allows(r.Path) ||
		u == nil || u.Host != "" || u.IsAbs() || u.User != nil || u.Opaque != "" || u.Fragment != "" ||
		!strings.HasPrefix(u.Path, "/") || strings.Contains(u.Path, "//") || strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") {
		http.NotFound(w, req)
		return
	}
	p := r.Path
	if rel := strings.TrimSuffix(u.Path[1:], "/"); rel != "" {
		p += "/" + rel
		if !v.allows(p) {
			http.NotFound(w, req)
			return
		}
	}

	allow := "OPTIONS, GET, HEAD, PROPFIND"
	if writer {
		allow += ", PUT"
	}
	h.Set("Allow", allow)
	h.Set("DAV", "1")
	switch req.Method {
	case http.MethodPut:
		if !writer || permitted == nil || !davSameOrigin(req) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		s.putDAVFile(v, p, w, req, permitted)
		return
	case http.MethodGet, http.MethodHead, "PROPFIND", http.MethodOptions:
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	f, err := v.open(p)
	if err != nil {
		http.NotFound(w, req)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.IsDir() && strings.HasSuffix(u.Path, "/") {
		http.NotFound(w, req)
		return
	}
	name := path.Base(p)
	if p == r.Path && r.Name != "" {
		name = r.Name
	}
	switch {
	case req.Method == http.MethodOptions:
		w.WriteHeader(http.StatusNoContent)
	case req.Method == "PROPFIND":
		davPropfind(w, req, f, info, p, name, v.open)
	case info.IsDir():
		if !strings.HasSuffix(u.Path, "/") {
			http.Redirect(w, req, davHref(u.Path, true), http.StatusMovedPermanently)
			return
		}
		v.davDirectory(w, req, f, p, name, writer)
	default:
		// Treat uploaded content, including HTML and SVG, as downloads.
		h.Set("Content-Type", "application/octet-stream")
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		h.Set("ETag", davETag(info))
		if strings.Contains(req.Header.Get("Range"), ",") {
			req.Header.Del("Range")
		}
		http.ServeContent(w, req, name, info.ModTime(), f)
	}
}

func (s *Service) putDAVFile(v usbVolume, p string, w http.ResponseWriter, req *http.Request, permitted func() bool) {
	// No partial writes or implicit overwrite. Keep conditional requests
	// honest even when another upload races us at the final rename.
	name := path.Base(p)
	switch {
	case strings.HasSuffix(req.URL.Path, "/") || !dropName(name):
		w.WriteHeader(http.StatusConflict)
		return
	case req.Header.Get("Content-Range") != "" || req.Header.Get("Content-Encoding") != "":
		w.WriteHeader(http.StatusBadRequest)
		return
	case req.Header.Get("If-Match") != "" || req.Header.Get("If") != "":
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	case req.ContentLength < 0 || len(req.TransferEncoding) > 0:
		w.WriteHeader(http.StatusLengthRequired)
		return
	case req.ContentLength > dropMax:
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	if err := s.writeUSBNew(req.Context(), v, path.Dir(p), name, req.ContentLength, req.Body, permitted); err != nil {
		code := http.StatusInternalServerError
		if e, ok := asError(err); ok {
			code = e.Status
			if e.Msg == dropUSBExists && req.Header.Get("If-None-Match") == "*" {
				code = http.StatusPreconditionFailed
			}
		}
		w.WriteHeader(code)
		return
	}
	w.Header().Set("Location", davHref(req.URL.Path, false))
	w.WriteHeader(http.StatusCreated)
}

func (v usbVolume) davDirectory(w http.ResponseWriter, req *http.Request, f *os.File, p, name string, writer bool) {
	page := 0
	if value := req.URL.Query().Get("page"); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 || n > 8192 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		page = n
	}
	rows, more, err := v.items(f, p, page*usbPageSize)
	if err != nil {
		http.NotFound(w, req)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// Preserve the origin for same-folder navigation under Sec-Fetch-Site.
	// Only this fixed, escaped listing is rendered in a browser.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'; style-src 'unsafe-inline'; sandbox allow-same-origin allow-downloads")
	if req.Method == http.MethodHead {
		return
	}
	title := html.EscapeString(name)
	fmt.Fprintf(w, `<!doctype html><html lang="ru"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s · WebDAV</title>
<style>:root{color-scheme:light dark}body{max-width:48rem;margin:3rem auto;padding:0 1.25rem;font:16px/1.5 system-ui;overflow-wrap:anywhere}h1{font-size:1.55rem;margin:.5rem 0}small{opacity:.75}a{display:flex;justify-content:space-between;align-items:center;gap:1rem;color:#168dd2;padding:.65rem 0;border-bottom:1px solid #8885}a small{white-space:nowrap}nav{display:flex;gap:1.5rem}</style>
<main><small>TailscaleKeen · WebDAV</small><h1>%s</h1>`, title, title)
	if writer {
		fmt.Fprint(w, "<p>Можно скачивать файлы и добавлять новые через клиент WebDAV. Замена и удаление отключены.</p>")
	} else {
		fmt.Fprint(w, "<p>Только чтение. Нажмите на файл, чтобы скачать его.</p>")
	}
	if req.URL.Path != "/" {
		parent := path.Dir(strings.TrimSuffix(req.URL.Path, "/"))
		fmt.Fprintf(w, `<a href="%s">↑ На уровень выше</a>`, html.EscapeString(davHref(parent, true)))
	}
	for _, row := range rows {
		label := strconv.FormatInt(row.Size, 10) + " Б"
		if row.Dir {
			label = "Папка"
		}
		href := davHref(req.URL.Path+row.Name, row.Dir)
		fmt.Fprintf(w, `<a href="%s"><bdi>%s</bdi><small>%s</small></a>`, html.EscapeString(href), html.EscapeString(row.Name), label)
	}
	if len(rows) == 0 && !more && page == 0 {
		fmt.Fprint(w, "<p>В папке нет доступных файлов.</p>")
	}
	fmt.Fprint(w, "<nav>")
	if page > 0 {
		fmt.Fprintf(w, `<a href="?page=%d">← Назад</a>`, page-1)
	}
	if more {
		fmt.Fprintf(w, `<a href="?page=%d">Далее →</a>`, page+1)
	}
	fmt.Fprint(w, "</nav></main></html>")
}
