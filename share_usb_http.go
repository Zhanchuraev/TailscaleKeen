package main

import (
	"fmt"
	"html"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
)

func (s *Service) serveUSBShare(r shareRule, w http.ResponseWriter, req *http.Request) {
	volumes, e := usbDisks()
	if e != nil {
		http.NotFound(w, req)
		return
	}
	v, e := usbFind(volumes, r.Volume)
	if e != nil {
		http.NotFound(w, req)
		return
	}
	v.serve(r, w, req)
}

// Independent of host MIME tables. Do not serve backend template or
// configuration files as source in site mode.
var usbSiteMIME = map[string]string{
	".html": "text/html; charset=utf-8", ".htm": "text/html; charset=utf-8",
	".txt": "text/plain; charset=utf-8", ".css": "text/css; charset=utf-8",
	".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8",
	".json": "application/json", ".webmanifest": "application/manifest+json",
	".jpeg": "image/jpeg", ".jpg": "image/jpeg", ".png": "image/png", ".gif": "image/gif",
	".svg": "image/svg+xml", ".webp": "image/webp", ".ico": "image/x-icon", ".avif": "image/avif",
	".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf", ".otf": "font/otf",
	".mp4": "video/mp4", ".webm": "video/webm", ".mp3": "audio/mpeg", ".ogg": "audio/ogg",
	".pdf": "application/pdf", ".wasm": "application/wasm",
}

func (v usbVolume) serve(r shareRule, w http.ResponseWriter, req *http.Request) {
	// Cookies are scoped to a host, not a TCP port. Never consume, log or
	// reflect any credentials the browser sent for the router's other UIs.
	req.Header.Del("Cookie")
	req.Header.Del("Authorization")
	req.Header.Del("Proxy-Authorization")
	h := w.Header()
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'; style-src 'unsafe-inline'; sandbox allow-downloads")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("X-Frame-Options", "DENY")
	if req.Method != "GET" && req.Method != "HEAD" {
		h.Set("Allow", "GET, HEAD")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	missing := func() { http.NotFound(w, req) }
	u := req.URL
	if !validUSBShare(r) || r.Volume != v.ID || !v.allows(r.Path) || u == nil || u.Host != "" || u.IsAbs() || u.User != nil ||
		!strings.HasPrefix(u.Path, "/") || strings.Contains(u.Path, "//") || strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") {
		missing()
		return
	}
	rel := strings.TrimSuffix(strings.TrimPrefix(u.Path, "/"), "/")
	if (rel != "" && (!usbPathOK(rel) || r.Kind == "file")) || (r.Kind == "file" && u.Path != "/") {
		missing()
		return
	}
	p := r.Path
	if rel != "" {
		p += "/" + rel
	}
	f, e := v.open(p)
	if e != nil {
		missing()
		return
	}
	defer f.Close()
	fi, e := f.Stat()
	if e != nil || rel == "" && (fi.IsDir() != (r.Kind != "file")) {
		missing()
		return
	}
	name := path.Base(p)
	if fi.IsDir() {
		if !strings.HasSuffix(u.Path, "/") {
			http.Redirect(w, req, (&url.URL{Path: u.Path + "/"}).EscapedPath(), http.StatusMovedPermanently)
			return
		}
		if r.Kind == "folder" {
			v.directory(w, req, f, p, rel)
			return
		}
		if r.Kind != "site" {
			missing()
			return
		}
		f, e = v.index(p)
		if e != nil {
			missing()
			return
		}
		defer f.Close()
		fi, e = f.Stat()
		if e != nil {
			missing()
			return
		}
		name = "index.html"
	} else if rel != "" && strings.HasSuffix(u.Path, "/") {
		missing()
		return
	}
	if r.Kind == "site" {
		media := usbSiteMIME[strings.ToLower(path.Ext(name))]
		if media == "" {
			missing()
			return
		}
		// The host may also serve an admin UI on a different port. Sandbox each
		// document in an opaque origin, with no forms, frames or top navigation.
		h.Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'; sandbox allow-scripts; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; img-src 'self' data:; media-src 'self'; font-src 'self'; connect-src 'self'")
		// Chrome treats static assets of an opaque sandbox as cross-site.
		// Allow their embedding without granting CORS access or credentials.
		h.Set("Cross-Origin-Resource-Policy", "cross-origin")
		h.Set("Content-Type", media)
	} else {
		h.Set("Content-Type", "application/octet-stream")
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	}
	if strings.Contains(req.Header.Get("Range"), ",") {
		req.Header.Del("Range")
	}
	http.ServeContent(w, req, name, fi.ModTime(), f)
}

func (v usbVolume) directory(w http.ResponseWriter, req *http.Request, f *os.File, p, rel string) {
	page := 0
	if value := req.URL.Query().Get("page"); value != "" {
		n, e := strconv.Atoi(value)
		if e != nil || n < 0 || n > 8192 {
			http.NotFound(w, req)
			return
		}
		page = n
	}
	entries, more, e := v.items(f, p, page*usbPageSize)
	if e != nil {
		http.NotFound(w, req)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if req.Method == "HEAD" {
		return
	}
	title := html.EscapeString(path.Base(p))
	fmt.Fprintf(w, "<!doctype html><html lang=\"ru\"><meta charset=utf-8><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>%s</title><style>:root{color-scheme:light dark}body{max-width:60rem;margin:3rem auto;padding:0 1.25rem;font:16px/1.5 system-ui;overflow-wrap:anywhere}a{display:block;color:#168dd2;padding:.65rem 0;border-bottom:1px solid #8885}h1{font-size:1.55rem}</style><h1>%s</h1>", title, title)
	if rel != "" {
		fmt.Fprint(w, "<a href=\"../\">↑ На уровень выше</a>")
	}
	if page > 0 {
		fmt.Fprintf(w, "<a href=\"?page=%d\">← Назад</a>", page-1)
	}
	for _, item := range entries {
		suffix := ""
		if item.Dir {
			suffix = "/"
		}
		fmt.Fprintf(w, "<a href=\"./%s%s\">%s%s</a>", html.EscapeString(url.PathEscape(item.Name)), suffix, html.EscapeString(item.Name), suffix)
	}
	if more {
		fmt.Fprintf(w, "<a href=\"?page=%d\">Далее →</a>", page+1)
	}
	fmt.Fprint(w, "</html>")
}
