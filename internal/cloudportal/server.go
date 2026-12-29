// Package cloudportal serves the optional, unprivileged user-facing site.
// No panel cookie, router command or administrator endpoint is exposed here.
package cloudportal

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

//go:embed static
var assets embed.FS

const dir = "/opt/etc/usbcloud"
const stateDir = "/opt/var/lib/cloudportal"
const sessionKey = "__Host-tsk_drive"
const api = "https://127.0.0.1:18442/api/v2/"

type config struct{ Origin, Observer, Secret string }
type session struct {
	Name, Token, CSRF, Identity, Version string
	Until                                time.Time
}
type portal struct {
	config
	client      *http.Client
	mu          sync.Mutex
	sessions    map[string]session
	locks       [32]sync.Mutex
	attempts    []time.Time
	davFailures []time.Time
	observer    string
	until       time.Time
	work        chan struct{}
	storage     string
}

var nameRE = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{2,31}$")
var objectRE = regexp.MustCompile("^[A-Za-z0-9_-]{5,128}$")

func random() string {
	b := make([]byte, 24)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}
func fingerprint(a ...string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(a, "\x00"))))
}
func (p *portal) dav() string { return strings.Replace(p.Origin, "https://cloud.", "https://dav.", 1) }
func (p *portal) enabled() bool {
	data, e := os.ReadFile(dir + "/dav.enabled")
	return e == nil && strings.TrimSpace(string(data)) == p.dav()
}
func (p *portal) throttle() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	for len(p.attempts) > 0 && now.Sub(p.attempts[0]) > time.Minute {
		p.attempts = p.attempts[1:]
	}
	if len(p.attempts) >= 24 {
		return false
	}
	p.attempts = append(p.attempts, now)
	return true
}
func (p *portal) getSession(r *http.Request) (string, session) {
	c, e := r.Cookie(sessionKey)
	if e != nil {
		return "", session{}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.sessions[c.Value]
	if !ok || time.Now().After(s.Until) {
		delete(p.sessions, c.Value)
		return "", session{}
	}
	return c.Value, s
}
func (p *portal) save(w http.ResponseWriter, id string, s session) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.sessions, id)
	for k, v := range p.sessions {
		if time.Now().After(v.Until) {
			delete(p.sessions, k)
		}
	}
	if len(p.sessions) >= 256 {
		return false
	}
	id = random()
	p.sessions[id] = s
	http.SetCookie(w, &http.Cookie{Name: sessionKey, Path: "/", Value: id, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	return true
}
func (p *portal) forget(w http.ResponseWriter, id string) {
	p.mu.Lock()
	delete(p.sessions, id)
	p.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: sessionKey, Path: "/", MaxAge: -1, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}
func jsonOut(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
func problem(w http.ResponseWriter, code int) {
	msg := map[int]string{400: "invalid", 401: "auth", 403: "forbidden", 404: "missing", 409: "conflict", 413: "quota", 429: "busy", 503: "busy", 507: "quota"}[code]
	if msg == "" {
		code = 502
		msg = "error"
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	jsonOut(w, map[string]string{"error": msg})
}
func limited(h http.Handler) http.Handler {
	sem := make(chan struct{}, 14)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
		default:
			problem(w, 503)
			return
		}
		h.ServeHTTP(w, r)
	})
}
func proxied(port string, tr http.RoundTripper, origin string, dav bool) *httputil.ReverseProxy {
	target, _ := url.Parse("https://127.0.0.1:" + port)
	return &httputil.ReverseProxy{Transport: tr, ErrorLog: log.New(io.Discard, "", 0), Rewrite: func(pr *httputil.ProxyRequest) {
		pr.SetURL(target)
		pr.Out.Host = strings.TrimPrefix(origin, "https://")
		pr.Out.Header.Del("X-Real-IP")
		pr.Out.Header.Del("X-Original-URL")
		if dav {
			pr.Out.Header.Del("Cookie")
		} else {
			pr.Out.Header.Del("Authorization")
			pr.Out.Header.Del("Cookie")
			for _, c := range pr.In.Cookies() {
				if c.Name != sessionKey {
					pr.Out.AddCookie(c)
				}
			}
		}
	}}
}
func (p *portal) davRate(failed bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	for len(p.davFailures) > 0 && now.Sub(p.davFailures[0]) > time.Minute {
		p.davFailures = p.davFailures[1:]
	}
	if len(p.davFailures) >= 24 {
		return false
	}
	if failed {
		p.davFailures = append(p.davFailures, now)
	}
	return true
}

func (p *portal) davServer() http.Handler {
	proxy := proxied("18443", p.client.Transport, p.dav(), true)
	proxy.ModifyResponse = func(res *http.Response) error {
		if res.StatusCode == 401 && res.Request.Header.Get("Authorization") != "" {
			p.davRate(true)
		}
		return nil
	}
	return limited(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, no-store")
		if !p.enabled() {
			http.NotFound(w, r)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != p.dav() {
			problem(w, 403)
			return
		}
		switch r.Method {
		case "OPTIONS", "PROPFIND", "PROPPATCH", "GET", "HEAD", "PUT", "MKCOL", "DELETE", "LOCK", "UNLOCK":
		case "COPY", "MOVE":
			dest, err := url.Parse(r.Header.Get("Destination"))
			if err != nil || dest.User != nil || dest.RawQuery != "" || dest.Fragment != "" || dest.Scheme+"://"+dest.Host != p.dav() || !valid(strings.TrimPrefix(strings.TrimSuffix(dest.Path, "/"), "/")) {
				problem(w, 400)
				return
			}
		default:
			problem(w, 403)
			return
		}
		path := strings.TrimPrefix(strings.TrimSuffix(r.URL.Path, "/"), "/")
		if path != "" && !valid(path) {
			problem(w, 403)
			return
		}
		if r.Method != "OPTIONS" {
			user, _, ok := r.BasicAuth()
			if !ok || !nameRE.MatchString(user) {
				w.Header().Set("WWW-Authenticate", `Basic realm="WebDAV", charset="UTF-8"`)
				problem(w, 401)
				return
			}
		}
		if r.Header.Get("Authorization") != "" && !p.davRate(false) {
			w.Header().Set("Retry-After", "60")
			problem(w, 429)
			return
		}
		proxy.ServeHTTP(w, r)
	}))
}
func (p *portal) web() http.Handler {
	tree, _ := fs.Sub(assets, "static")
	ui := http.StripPrefix("/static/", http.FileServer(http.FS(tree)))
	legacy := proxied("18441", p.client.Transport, p.Origin, false)
	return limited(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "private, no-store")
		if strings.HasPrefix(path, "/web/client") || strings.HasPrefix(path, "/static/") && path != "/static/app.js" && path != "/static/app.css" {
			legacy.ServeHTTP(w, r)
			return
		}
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; connect-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; img-src 'self' data:; media-src 'self'; frame-src 'self'; frame-ancestors 'self'; base-uri 'none'; form-action 'self'")
		switch {
		case path == "/" && r.Method == "GET":
			b, _ := fs.ReadFile(tree, "index.html")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("X-Cloud-Portal", "1")
			_, _ = w.Write(b)
		case path == "/static/app.js" || path == "/static/app.css":
			ui.ServeHTTP(w, r)
		case strings.HasPrefix(path, "/drive-api/"):
			// Some router proxies strip Origin, including on same-origin POST.
			// handle requires a strict cookie and a matching per-session CSRF header
			// on every POST, including login. Never accept a foreign Origin.
			if o := r.Header.Get("Origin"); o != "" && o != p.Origin {
				problem(w, 403)
				return
			}
			if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				problem(w, 403)
				return
			}
			p.handle(w, r, strings.TrimPrefix(path, "/drive-api/"))
		case strings.HasPrefix(path, "/s/") && objectRE.MatchString(path[3:]) && (r.Method == "GET" || r.Method == "HEAD"):
			p.download(w, r, "shares/"+path[3:]+"?compress=false", "", session{}, false)
		default:
			http.NotFound(w, r)
		}
	}))
}

// Run is invoked separately by the provisioned, non-root service account.
// Fail closed if its exact upstream certificate or loopback binding is unavailable.
func Run(ctx context.Context) error {
	if os.Geteuid() != 40102 {
		return errors.New("portal service uid required")
	}
	var cfg config
	b, e := os.ReadFile(dir + "/portal.json")
	if e != nil || json.Unmarshal(b, &cfg) != nil || !nameRE.MatchString(cfg.Observer) || len(cfg.Secret) < 32 {
		return errors.New("portal config")
	}
	u, e := url.Parse(cfg.Origin)
	if e != nil || u.Scheme != "https" || !strings.HasPrefix(u.Host, "cloud.") || u.User != nil || u.Hostname() == "" || cfg.Origin != "https://"+u.Host {
		return errors.New("portal origin")
	}
	roots := x509.NewCertPool()
	b, e = os.ReadFile(dir + "/upstream.crt")
	if e != nil || !roots.AppendCertsFromPEM(b) {
		return errors.New("portal trust")
	}
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}, MaxIdleConnsPerHost: 4, MaxConnsPerHost: 20, ResponseHeaderTimeout: 90 * time.Second, IdleConnTimeout: 45 * time.Second, DisableCompression: true}
	p := &portal{config: cfg, client: &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, sessions: map[string]session{}, work: make(chan struct{}, 4), storage: stateDir}
	cert, key := filepath.Join(dir, "portal.crt"), filepath.Join(dir, "portal.key")
	errc := make(chan error, 2)
	for i, h := range []http.Handler{p.web(), p.davServer()} {
		ln, e := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", 18444+i))
		if e != nil {
			return e
		}
		s := &http.Server{Handler: h, ReadHeaderTimeout: 12 * time.Second, IdleTimeout: 60 * time.Second, ReadTimeout: 2 * time.Hour, WriteTimeout: 2 * time.Hour, MaxHeaderBytes: 32768, ErrorLog: log.New(io.Discard, "", 0), TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
		defer s.Close()
		go func() { errc <- s.ServeTLS(ln, cert, key) }()
	}
	select {
	case <-ctx.Done():
		return nil
	case e := <-errc:
		return e
	}
}
