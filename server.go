package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

//go:embed web
var webFS embed.FS

type asset struct {
	gzip  *asset
	file  string
	ctype string
	etag  string
	size  int64
}

var staticFiles = map[string]string{
	"access.js":           "text/javascript; charset=utf-8",
	"troubleshoot.js":     "text/javascript; charset=utf-8",
	"fleet.css":           "text/css; charset=utf-8",
	"fleet-files.js":      "text/javascript; charset=utf-8",
	"fleet-services.js":   "text/javascript; charset=utf-8",
	"backup-store.js":     "text/javascript; charset=utf-8",
	"fleet-batch.js":      "text/javascript; charset=utf-8",
	"fleet.js":            "text/javascript; charset=utf-8",
	"admin.js":            "text/javascript; charset=utf-8",
	"file-queue.css":      "text/css; charset=utf-8",
	"usb-manager.css":     "text/css; charset=utf-8",
	"admin.css":           "text/css; charset=utf-8",
	"search.js":           "text/javascript; charset=utf-8",
	"wake.js":             "text/javascript; charset=utf-8",
	"serve.js":            "text/javascript; charset=utf-8",
	"service-domains.js":  "text/javascript; charset=utf-8",
	"service-catalog.js":  "text/javascript; charset=utf-8",
	"service-funnel.js":   "text/javascript; charset=utf-8",
	"file-queue.js":       "text/javascript; charset=utf-8",
	"taildrive.js":        "text/javascript; charset=utf-8",
	"share-usb.js":        "text/javascript; charset=utf-8",
	"service-shares.js":   "text/javascript; charset=utf-8",
	"public-links.js":     "text/javascript; charset=utf-8",
	"usb-manager.js":      "text/javascript; charset=utf-8",
	"cloud-accounts.js":   "text/javascript; charset=utf-8",
	"cloud.js":            "text/javascript; charset=utf-8",
	"service-backups.js":  "text/javascript; charset=utf-8",
	"client_extra.js":     "text/javascript; charset=utf-8",
	"i18n.js":             "text/javascript; charset=utf-8",
	"app.js":              "text/javascript; charset=utf-8",
	"app.css":             "text/css; charset=utf-8",
	"route-sync.js":       "text/javascript; charset=utf-8",
	"publication.js":      "text/javascript; charset=utf-8",
	"routing.js":          "text/javascript; charset=utf-8",
	"routing.css":         "text/css; charset=utf-8",
	"profiles.js":         "text/javascript; charset=utf-8",
	"topology.js":         "text/javascript; charset=utf-8",
	"dashboard.js":        "text/javascript; charset=utf-8",
	"favorites.js":        "text/javascript; charset=utf-8",
	"dashboard.css":       "text/css; charset=utf-8",
	"favorites.css":       "text/css; charset=utf-8",
	"mobile.css":          "text/css; charset=utf-8",
	"path-choice.js":      "text/javascript; charset=utf-8",
	"automation.js":       "text/javascript; charset=utf-8",
	"monitor.js":          "text/javascript; charset=utf-8",
	"performance.js":      "text/javascript; charset=utf-8",
	"fleet-speed.js":      "text/javascript; charset=utf-8",
	"peer-relay.js":       "text/javascript; charset=utf-8",
	"path-diagnostics.js": "text/javascript; charset=utf-8",
	"subnet-ha.js":        "text/javascript; charset=utf-8",
	"recovery.js":         "text/javascript; charset=utf-8",
	"monitor-export.js":   "text/javascript; charset=utf-8",
	"monitor.css":         "text/css; charset=utf-8",
	"traffic.css":         "text/css; charset=utf-8",
	"traffic.js":          "text/javascript; charset=utf-8",
	"keenetic.css":        "text/css; charset=utf-8",
	"favicon.svg":         "image/svg+xml",
	"fonts/Roboto.ttf":    "font/ttf",
	"fonts/OFL.txt":       "text/plain; charset=utf-8",
}

type Session struct {
	role, publicID, ip string
	created            time.Time
	// Only accessed under the operation lock.
	pendingOTP   string
	pendingUntil time.Time
	user         string
	csrf         string
	rev          string
	expires      time.Time
	lifetime     context.Context
	revoke       context.CancelFunc
}

type App struct {
	usbFetch usbFetchState
	state    string
	svc      *Service
	acc      *Accounts
	assets   map[string]*asset
	ports    *Ports
	files    *taildropAPI

	mu           sync.Mutex
	sessions     map[string]*Session
	failures     map[string][]time.Time
	failureEpoch string
	loginSem     chan struct{}
	adminSem     chan struct{}
	troubleSem   chan struct{}
	policyEditor adminPolicyRuntime
	stopping     atomic.Bool
}

func NewApp(state string, svc *Service) (*App, error) {
	a := &App{
		state: state, svc: svc, acc: NewAccounts(state),
		assets:   map[string]*asset{},
		files:    newTaildropAPI(),
		sessions: map[string]*Session{}, failures: map[string][]time.Time{},
		loginSem: make(chan struct{}, 2), adminSem: make(chan struct{}, 2),
		troubleSem: make(chan struct{}, 1),
	}
	if err := a.acc.ensure(); err != nil {
		return nil, err
	}
	svc.fleet.files = a.files
	a.failureEpoch = a.acc.epoch()
	// ETag считается один раз при запуске; содержимое отдаётся прямо из встроенной ФС.
	paths := map[string]string{"index.html": "text/html; charset=utf-8"}
	for k, v := range staticFiles {
		paths[k] = v
	}
	buf := make([]byte, 16*1024)
	for name, ctype := range paths {
		as, err := indexAsset("web/"+name, ctype, buf)
		if err != nil {
			return nil, err
		}
		// A regular go build and older releases only embed the originals.
		as.gzip, _ = indexAsset(as.file+".gz", ctype, buf)
		a.assets[name] = as
	}
	return a, nil
}

func indexAsset(file, ctype string, buf []byte) (*asset, error) {
	f, err := webFS.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	hash := sha256.New()
	n, err := io.CopyBuffer(hash, f, buf)
	if err != nil {
		return nil, err
	}
	return &asset{file: file, ctype: ctype, etag: `"` + hex.EncodeToString(hash.Sum(nil)) + `"`, size: n}, nil
}

// ---- сессии ----

// Called with a.mu held. Retiring a session also stops its remote admin calls.
func (a *App) retireSession(token string) {
	if rec := a.sessions[token]; rec != nil && rec.revoke != nil {
		rec.revoke()
	}
	delete(a.sessions, token)
}

// Cheap preflight only. Check the on-disk account revision before dispatch.
func (a *App) liveSession(token string) *Session {
	if token == "" {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	rec := a.sessions[token]
	if rec != nil && !rec.expires.After(time.Now()) {
		a.retireSession(token)
		return nil
	}
	return rec
}

func (a *App) session(token string) *Session {
	rec := a.liveSession(token)
	if rec == nil || rec.user == "" {
		return rec
	}
	// Reading from USB may block. Do not hold the session lock over I/O.
	if rev, role := a.acc.userRevision(rec.user); rev != "" && rec.rev == rev && role == rec.role {
		return a.liveSession(token)
	}
	a.dropSession(token)
	return nil
}

func (a *App) createSession(user string) (string, *Session) {
	return a.issueSession(user, "")
}

func (a *App) issueSession(user, ip string) (string, *Session) {
	rev, role := "", ""
	if user != "" {
		rev, role = a.acc.userRevision(user)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	for k, v := range a.sessions {
		if !v.expires.After(now) {
			a.retireSession(k)
		}
	}
	// Публичные сессии никогда не вытесняют вошедшего администратора.
	var peers []string
	for k, v := range a.sessions {
		if (v.user != "") == (user != "") {
			peers = append(peers, k)
		}
	}
	limit := 64
	if user != "" {
		limit = 128
	}
	sort.Slice(peers, func(i, j int) bool { return a.sessions[peers[i]].expires.Before(a.sessions[peers[j]].expires) })
	if n := len(peers) - limit + 1; n > 0 {
		for _, k := range peers[:n] {
			a.retireSession(k)
		}
	}
	token := b64Token()
	rec := &Session{user: user, role: role, ip: ip, publicID: randHex(16), created: now, csrf: b64Token(), rev: rev, expires: now.Add(8 * time.Hour)}
	if user != "" {
		rec.lifetime, rec.revoke = context.WithCancel(context.Background())
	}
	a.sessions[token] = rec
	return token, rec
}

func b64Token() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func (a *App) clearSessions() {
	a.mu.Lock()
	for token := range a.sessions {
		a.retireSession(token)
	}
	a.mu.Unlock()
}

func (a *App) dropSession(token string) {
	a.mu.Lock()
	a.retireSession(token)
	a.mu.Unlock()
}

// throttled ограничивает попытки входа: 10 неудач за 5 минут на адрес, не более 2 одновременных проверок.
func (a *App) throttled(ip string, action func() (string, *Session, error)) (string, *Session, error) {
	a.mu.Lock()
	if epoch := a.acc.epoch(); epoch != a.failureEpoch {
		a.failures = map[string][]time.Time{}
		a.failureEpoch = epoch
	}
	cut := time.Now().Add(-5 * time.Minute)
	for k, list := range a.failures {
		kept := list[:0]
		for _, t := range list {
			if t.After(cut) {
				kept = append(kept, t)
			}
		}
		if len(kept) == 0 {
			delete(a.failures, k)
		} else {
			a.failures[k] = kept
		}
	}
	if _, known := a.failures[ip]; !known && len(a.failures) >= 512 {
		a.mu.Unlock()
		return "", nil, E("Вход временно занят. Повторите через несколько минут.", 429)
	}
	if len(a.failures[ip]) >= 10 {
		a.mu.Unlock()
		return "", nil, E("Слишком много попыток. Повторите через 5 минут.", 429)
	}
	a.mu.Unlock()
	select {
	case a.loginSem <- struct{}{}:
	default:
		return "", nil, E("Вход временно занят. Повторите через несколько секунд.", 429)
	}
	defer func() { <-a.loginSem }()
	token, rec, err := action()
	if err != nil {
		if e, ok := asError(err); ok && e.Msg != otpChallenge {
			a.mu.Lock()
			a.failures[ip] = append(a.failures[ip], time.Now())
			a.mu.Unlock()
			a.svc.event("account_attempt_failed", M{"status": e.Status})
		}
		return "", nil, err
	}
	return token, rec, nil
}

func (a *App) login(ip, username, password string) (string, *Session, error) {
	return a.loginOTP(ip, username, password, "")
}

func (a *App) loginOTP(ip, username, password, code string) (string, *Session, error) {
	return a.throttled(ip, func() (string, *Session, error) {
		var token string
		var rec *Session
		err := withOpLock(a.state, func() error {
			auth, err := a.acc.read()
			if err != nil {
				return err
			}
			member, role := identity(auth, username)
			hash := gs(member, "password_hash")
			if member == nil {
				hash = gs(auth, "password_hash")
			}
			if !passwordCheck(hash, password) || role == "" {
				return E("Неверный логин или пароль", 401)
			}
			if err := a.acc.consumeOTP(auth, username, code, true); err != nil {
				return err
			}
			token, rec = a.issueSession(username, ip)
			a.mu.Lock()
			delete(a.failures, ip)
			a.mu.Unlock()
			return nil
		})
		return token, rec, err
	})
}

func (a *App) setupAccount(ip string, fields M) (string, *Session, error) {
	return a.throttled(ip, func() (string, *Session, error) {
		var token string
		var rec *Session
		err := withOpLock(a.state, func() error {
			// A panel update may have started while reading the request body.
			if a.svc.updateActive() {
				return E("Дождитесь обновления панели перед созданием учётной записи", 409)
			}
			if err := a.acc.setup(fields); err != nil {
				return err
			}
			a.clearSessions()
			a.svc.event("account_created", nil)
			token, rec = a.issueSession(gs(fields, "username"), ip)
			return nil
		})
		return token, rec, err
	})
}

func (a *App) changeAccount(ip string, fields M) (string, *Session, error) {
	return a.throttled(ip, func() (string, *Session, error) {
		var token string
		var rec *Session
		err := withOpLock(a.state, func() error {
			user, err := a.acc.change(fields)
			if err != nil {
				return err
			}
			a.clearSessions()
			a.svc.event("account_changed", nil)
			token, rec = a.issueSession(user, ip)
			return nil
		})
		return token, rec, err
	})
}

// ---- HTTP ----

type reply struct {
	encoded      bool
	varyEncoding bool
	status       int
	body         []byte
	ctype        string
	cookie       string
	download     string
	etag         string
	asset        *asset
}

func jsonReply(status int, v any) reply {
	return reply{status: status, body: jsonBytes(v), ctype: "application/json; charset=utf-8"}
}

func errReply(err error, generic string) reply {
	if e, ok := asError(err); ok {
		return jsonReply(e.Status, M{"error": e.Msg})
	}
	return jsonReply(500, M{"error": generic})
}

const csp = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

func (a *App) write(w http.ResponseWriter, r *http.Request, rp reply) {
	h := w.Header()
	size := int64(len(rp.body))
	if rp.varyEncoding {
		h.Add("Vary", "Accept-Encoding")
	}
	if rp.encoded {
		h.Set("Content-Encoding", "gzip")
	}
	if rp.asset != nil && rp.status == 200 {
		size = rp.asset.size
	}
	if rp.status != 304 {
		h.Set("Content-Type", rp.ctype)
		h.Set("Content-Length", strconv.FormatInt(size, 10))
	}
	if rp.etag != "" {
		h.Set("Cache-Control", "private, max-age=0, must-revalidate")
		h.Set("ETag", rp.etag)
	} else {
		h.Set("Cache-Control", "no-store")
	}
	securityHeaders(h)
	if rp.cookie != "" {
		if r.TLS != nil {
			rp.cookie += "; Secure"
		}
		h.Set("Set-Cookie", rp.cookie)
	}
	if rp.download != "" {
		h.Set("Content-Disposition", `attachment; filename="`+rp.download+`"`)
	}
	w.WriteHeader(rp.status)
	if r.Method == http.MethodHead || rp.status == 304 {
		return
	}
	if rp.asset != nil && rp.status == 200 {
		if f, err := webFS.Open(rp.asset.file); err == nil {
			_, _ = io.Copy(w, f)
			f.Close()
		}
		return
	}
	_, _ = w.Write(rp.body)
}

func securityHeaders(h http.Header) {
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", csp)
}

func cookieFor(token string) string {
	return "ts_panel=" + token + "; Path=/; HttpOnly; SameSite=Strict; Max-Age=28800"
}

const clearCookie = "ts_panel=; Path=/; HttpOnly; SameSite=Strict; Max-Age=0"

func (a *App) current(r *http.Request) (string, *Session) {
	c, err := r.Cookie("ts_panel")
	if err != nil {
		return "", nil
	}
	return c.Value, a.session(c.Value)
}

func (a *App) csrf(r *http.Request, s *Session) error {
	if origins := r.Header.Values("Origin"); len(origins) > 0 {
		// Also allow a same-host HTTPS frontend when TLS terminates at the router.
		if len(origins) != 1 || r.Host == "" ||
			(origins[0] != "https://"+r.Host && (r.TLS != nil || origins[0] != "http://"+r.Host)) {
			return E("Запрос с другого сайта запрещён", 403)
		}
	}
	tok := r.Header.Get("X-CSRF-Token")
	if s == nil || len(r.Header.Values("X-CSRF-Token")) != 1 || tok == "" || !hmac.Equal([]byte(tok), []byte(s.csrf)) {
		return E("Проверка сессии не пройдена. Обновите страницу.", 403)
	}
	return nil
}

func (a *App) require(r *http.Request, post bool) (string, *Session, error) {
	token, s := a.current(r)
	if s == nil || s.user == "" {
		return "", nil, E("Войдите в панель", 401)
	}
	if post {
		if err := a.csrf(r, s); err != nil {
			return "", nil, err
		}
	}
	if !s.allowed(r) {
		return "", nil, E("Недостаточно прав", 403)
	}
	return token, s, nil
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if rec := recover(); rec != nil {
			a.write(w, r, jsonReply(500, M{"error": "Внутренняя ошибка панели. Подробности доступны администратору."}))
		}
	}()
	if r.URL.Path == "/api/usb-replica" && (r.Header.Get("X-Drive-Rev") != "" || r.Method == "GET" && r.URL.Query().Has("drive")) {
		a.servePrivateDrive(w, r)
		return
	}
	if r.URL.Path == "/api/usb-manager" || r.URL.Path == "/api/usb-upload" || r.URL.Path == "/api/usb-download" {
		a.serveUSBManager(w, r, usbDisks)
		return
	}
	if r.URL.Path == "/api/taildrop" || strings.HasPrefix(r.URL.Path, "/api/taildrop/") {
		a.serveTaildrop(w, r)
		return
	}
	if r.URL.Path == "/api/usb-peer" {
		a.serveUSBPeer(w, r)
		return
	}
	if r.URL.Path == "/api/fleet-peer" {
		a.write(w, r, a.serveFleetPeer(r))
		return
	}
	if r.URL.Path == fleetSpeedEndpoint {
		a.serveFleetSpeed(w, r, listCaller)
		return
	}
	if r.URL.Path == "/api/monitor/metrics" {
		_, _, err := a.require(r, false)
		a.svc.serveMonitorMetrics(w, r, err == nil)
		return
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		a.write(w, r, a.doGet(r))
	case http.MethodPost:
		if r.URL.Path == "/api/headscale-deploy" {
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(6 * time.Minute))
		} else if r.URL.Path == "/api/usb-replica" {
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(replicaTimeout + time.Minute))
		} else if r.URL.Path == "/api/fleet-hub" {
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(dropTimeout + time.Minute))
		}
		a.write(w, r, a.doPost(r))
	default:
		a.write(w, r, jsonReply(405, M{"error": "Метод не поддерживается"}))
	}
}

func acceptsGzip(headers []string) bool {
	wildcard := false
	for _, header := range headers {
		for item := range strings.SplitSeq(header, ",") {
			name, weight, weighted := strings.Cut(item, ";")
			name = strings.TrimSpace(name)
			if name != "*" && !strings.EqualFold(name, "gzip") {
				continue
			}
			allowed := true
			if weighted {
				key, value, ok := strings.Cut(weight, "=")
				q, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
				allowed = ok && strings.EqualFold(strings.TrimSpace(key), "q") && err == nil && q > 0 && q <= 1
			}
			if name != "*" {
				return allowed
			}
			wildcard = allowed
		}
	}
	return wildcard
}

func (a *App) staticReply(r *http.Request, name string) reply {
	as := a.assets[name]
	if as == nil {
		return jsonReply(404, M{"error": "Файл не найден"})
	}
	out := reply{status: 200, ctype: as.ctype, varyEncoding: as.gzip != nil}
	if as.gzip != nil && acceptsGzip(r.Header.Values("Accept-Encoding")) {
		as = as.gzip
		out.encoded = true
	}
	out.asset = as
	if name == "index.html" {
		return out
	}
	out.etag = as.etag
	for _, t := range strings.Split(r.Header.Get("If-None-Match"), ",") {
		if strings.TrimSpace(t) == as.etag {
			out.status = 304
			return out
		}
	}
	return out
}

func (a *App) doGet(r *http.Request) reply {
	path := r.URL.Path
	query := r.URL.Query()
	if path == "/" || path == "/login" {
		return a.staticReply(r, "index.html")
	}
	if strings.HasPrefix(path, "/static/") {
		name := strings.TrimPrefix(path, "/static/")
		if _, ok := staticFiles[name]; !ok {
			return jsonReply(404, M{"error": "Файл не найден"})
		}
		return a.staticReply(r, name)
	}
	if path == "/api/session" {
		_, s := a.current(r)
		cookie := ""
		if s == nil {
			var token string
			token, s = a.createSession("")
			cookie = cookieFor(token)
		}
		auth, authErr := a.acc.read()
		if authErr != nil {
			return errReply(authErr, "")
		}
		var user any
		if s.user != "" {
			user = s.user
		}
		return reply{status: 200, ctype: "application/json; charset=utf-8", cookie: cookie, body: jsonBytes(M{
			"authenticated": s.user != "", "user": user, "role": s.role, "csrf": s.csrf,
			"configured": gs(auth, "password_hash") != "", "version": Version, "panel_update": a.svc.publicUpdate(query),
		})}
	}
	_, current, err := a.require(r, false)
	if err != nil {
		return errReply(err, "")
	}
	svc := a.svc
	var data any
	switch {
	case path == "/api/access":
		data, err = a.accessView(current)
	case path == "/api/routing":
		var p M
		p, err = routingInputs(query)
		if err == nil {
			data, err = svc.readOperation("routing", p)
		}
	case path == "/api/app-connector":
		data, err = svc.readOperation("app-connector", nil)
	case path == "/api/public-routes":
		data, err = svc.readOperation("public-routes", nil)
	case path == "/api/site-routes":
		data, err = svc.readOperation("site-routes", nil)
	case path == "/api/device-egress":
		data, err = svc.readOperation("device-egress", nil)
	case path == "/api/router-clients":
		data, err = svc.routerClients()
	case path == "/api/wake":
		data, err = svc.readOperation("wake", nil)
	case path == "/api/exit-failover":
		var snap M
		snap, err = svc.ts.snapshot(false)
		if err == nil {
			data = svc.exitInfo(snap)
		}
	case path == "/api/profiles":
		data, err = svc.readOperation("profiles", nil)
	case path == "/api/dashboard":
		data, err = svc.dashboardView(r.Header.Get("X-Panel-Jobs") == "summary" || current.role == "viewer")
		if err == nil && current.role == "owner" {
			if _, err := os.Lstat(controlHistoryPath); err == nil {
				data.(M)["controller_history"] = true
			}
		}
		if err == nil && a.policyEditor.alert.due(a.state, current.role, time.Now()) {
			data.(M)["admin_access_warning"] = true
		}
		if err == nil && a.policyEditor.alert.keyWarning(a.state, current.role, time.Now()) {
			data.(M)["admin_key_warning"] = true
		}
		if err == nil && current.role == "viewer" {
			data = viewerDashboard(data.(M))
		}
	case path == "/api/policy-hook":
		data = svc.hooks.inspect().public()
	case path == "/api/awg":
		data, err = svc.readOperation("awg", nil)
	case path == "/api/serve":
		data, err = svc.readOperation("serve", nil)
	case path == "/api/lan-services":
		data, err = svc.lanServiceView()
	case path == "/api/fleet":
		data, err = svc.fleetView(r.Context(), nil)
	case path == "/api/fleet-updates":
		data, err = svc.fleetUpdatesView()
	case path == "/api/service-catalog":
		data, err = svc.serviceCatalogView()
	case path == "/api/service-funnel":
		data, err = svc.serviceFunnelView()
	case path == "/api/taildrive":
		data, err = svc.sharePanel(false, true)
	case path == "/api/public-links":
		data, err = svc.publicLinks(nil)
	case path == "/api/service-shares" || path == "/api/service-proxies":
		data, err = svc.shareView(path == "/api/service-proxies")
	case path == "/api/service-domains":
		data, err = svc.serviceDomainView()
	case path == "/api/service-backups":
		data, err = svc.serviceBackupView()
	case path == "/api/update-notices":
		data = svc.updateNotices(query.Get("fresh") == "1")
	case path == "/api/automation":
		data, err = svc.automationView()
	case path == "/api/monitor":
		data, err = svc.networkSnapshot(false)
	case path == "/api/monitor/devices":
		data, err = svc.monitorDeviceView(query.Get("device"), query.Get("period"), query.Get("epoch"))
	case path == "/api/monitor/history":
		data, err = svc.monitorHistoryView(query.Get("period"))
	case path == "/api/monitor/relay":
		data, err = svc.peerRelayView()
	case path == "/api/monitor/subnet-ha":
		data, err = svc.subnetHAView(r.Context(), nil)
	case path == "/api/monitor/recovery":
		data, err = svc.recoveryView(nil)
	case path == "/api/health":
		data = svc.healthReport()
	case path == "/api/support-report":
		rp := jsonReply(200, svc.healthReport())
		rp.download = "tailscalekeen-support.json"
		return rp
	case path == "/api/devices":
		data, err = svc.devices.list(nil)
	case path == "/api/lan-auto":
		data, err = svc.segmentReport()
		if view, ok := data.(segmentChecks); err == nil && ok && current.role == "owner" && view.Transition != "" {
			data = segmentOnHost().withTrust(view)
		}
	case path == "/api/native", path == "/api/egress", path == "/api/lan-segments", path == "/api/lan-devices", path == "/api/updates", path == "/api/uninstall-plan":
		bridges := query["bridge"]
		if len(bridges) == 0 {
			bridges = []string{"br0"}
		}
		data, err = svc.readOperation(strings.TrimPrefix(path, "/api/"), M{"bridges": bridges})
	case path == "/api/panel-updates":
		data, err = svc.releaseInfo(query.Get("fresh") == "1")
	case path == "/api/panel-settings":
		auth, authErr := a.acc.read()
		if authErr != nil {
			return errReply(authErr, "")
		}
		p := a.ports.status()
		p["username"] = gs(auth, "username")
		data = p
	case path == "/api/panel-update-status":
		data = svc.updateStatus()
	case path == "/api/jobs":
		data = svc.jobs.list()
	case strings.HasPrefix(path, "/api/jobs/"):
		data, err = svc.jobs.get(path[strings.LastIndex(path, "/")+1:])
	case path == "/api/logs":
		kind := "panel"
		if v := query["kind"]; len(v) > 0 {
			kind = v[0]
		}
		data, err = svc.logs(kind)
	case path == "/api/backups":
		if query.Has("page") {
			n, e := strconv.Atoi(query.Get("page"))
			if e != nil || n < 1 {
				err = E("Неверная страница архива")
			} else {
				data = svc.backupPage(n)
			}
		} else {
			data = svc.backups()
		}
	case strings.HasPrefix(path, "/api/backups/"):
		id := path[strings.LastIndex(path, "/")+1:]
		var b M
		if b, err = svc.getBackup(id); err == nil {
			rp := jsonReply(200, b)
			rp.download = "tailscale-settings-" + id + ".json"
			return rp
		}
	default:
		err = E("Страница не найдена", 404)
	}
	if err != nil {
		return errReply(err, "Внутренняя ошибка панели. Подробности доступны администратору.")
	}
	return jsonReply(200, data)
}

func (a *App) readBody(r *http.Request) (M, error) {
	n := r.ContentLength
	limit := int64(1 << 20)
	switch r.URL.Path {
	case "/api/login", "/api/setup", "/api/access":
		limit = 16 << 10
	case "/api/admin":
		limit = 512 << 10
	}
	if n <= 0 || n > limit {
		return nil, E("Недопустимый размер запроса", 413)
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		return nil, E("Ожидается JSON", 415)
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, n))
	defer clear(raw)
	if err != nil || int64(len(raw)) != n || !utf8.Valid(raw) {
		return nil, E("Повреждённый JSON")
	}
	var m M
	if err := json.Unmarshal(raw, &m); err != nil {
		if json.Valid(raw) {
			return nil, E("Ожидается объект JSON")
		}
		return nil, E("Повреждённый JSON")
	}
	if m == nil {
		return nil, E("Ожидается объект JSON")
	}
	return m, nil
}

func (a *App) doPost(r *http.Request) (response reply) {
	generic := "Не удалось выполнить действие. Проверьте состояние перед повтором."
	if a.stopping.Load() {
		return errReply(E("Панель завершает работу. Дождитесь завершения текущей операции.", 503), generic)
	}
	path := r.URL.Path
	if path == "/api/setup" && a.svc.updateActive() {
		return errReply(E("Дождитесь обновления панели перед созданием учётной записи", 409), generic)
	}
	// Check the in-memory session and CSRF before allocating the JSON body.
	// Login and first setup also require a CSRF-bearing guest session.
	token := ""
	if c, err := r.Cookie("ts_panel"); err == nil {
		token = c.Value
	}
	session := a.liveSession(token)
	guestEndpoint := path == "/api/login" || path == "/api/setup"
	if !guestEndpoint && (session == nil || session.user == "") {
		return errReply(E("Войдите в панель", 401), generic)
	}
	if err := a.csrf(r, session); err != nil {
		return errReply(err, generic)
	}
	if !guestEndpoint && !session.allowed(r) {
		return errReply(E("Недостаточно прав", 403), generic)
	}
	if path == "/api/geo-import" {
		if session.role != "owner" || r.ContentLength < 1 || r.ContentLength > geoMax || r.URL.RawQuery != "" || r.Header.Get("Content-Type") != "application/octet-stream" || a.svc.updateActive() {
			return errReply(E(geoInvalid), generic)
		}
		if !a.svc.routeSyncMu.TryLock() {
			return errReply(E(fleetBusy, 409), generic)
		}
		defer a.svc.routeSyncMu.Unlock()
		rows, e := parseGeo(r.Body, r.Header.Get("X-Geo-Format"), r.Header.Get("X-Geo-Group"))
		if e != nil {
			return errReply(e, generic)
		}
		if a.session(token) != session {
			return errReply(E(fleetDenied, 403), generic)
		}
		return jsonReply(200, M{"entries": rows})
	}
	data, err := a.readBody(r)
	if err != nil {
		return errReply(err, generic)
	}
	if a.session(token) != session {
		return errReply(E("Войдите в панель", 401), generic)
	}
	if guestEndpoint {
		old := token
		var rec *Session
		if path == "/api/setup" {
			token, rec, err = a.setupAccount(clientIP(r), data)
		} else {
			u, _ := data["username"].(string)
			p, _ := data["password"].(string)
			token, rec, err = a.loginOTP(clientIP(r), u, p, gs(data, "otp"))
			if err != nil && err.Error() == otpChallenge {
				return jsonReply(401, M{"error": otpChallenge, "otp_required": true})
			}
		}
		if err != nil {
			return errReply(err, generic)
		}
		a.dropSession(old)
		a.accessAudit(rec, clientIP(r), path, nil, 200)
		rp := jsonReply(200, M{"authenticated": true, "user": rec.user, "role": rec.role, "csrf": rec.csrf})
		rp.cookie = cookieFor(token)
		return rp
	}
	svc := a.svc
	if path != "/api/logout" && svc.updateActive() {
		return errReply(E("Обновляется панель. Дождитесь завершения и войдите снова.", 409), generic)
	}
	var result any
	defer func() { a.accessAudit(session, clientIP(r), path, data, response.status) }()
	switch {
	case path == "/api/access":
		return a.accessCommand(r, token, session, data)
	case path == "/api/headscale-deploy":
		if session.role != "owner" {
			return errReply(E(fleetDenied, 403), generic)
		}
		result, err = deployHeadscale(r, data)
	case path == "/api/admin":
		result, err = a.adminCall(r, data, session)
	case path == "/api/list-access":
		result, err = svc.setListReaders(data)
	case path == "/api/peer-lists":
		result, err = svc.fetchListView(r.Context(), data)
	case path == "/api/lan-service-check":
		result, err = svc.checkLANService(r.Context(), data)
	case path == "/api/fleet-control":
		result, err = svc.fleetControlView(r.Context(), data)
	case path == "/api/list-tools":
		result, err = svc.listTools(r.Context(), data)
	case path == "/api/route-sync":
		result, err = svc.routeSync(r.Context(), data)
	case path == "/api/backup-schedule":
		result, err = svc.backupSchedule(r.Context(), data)
	case path == "/api/monitor/controller-history":
		if session.role != "owner" || r.URL.RawQuery != "" || len(gs(data, "epoch")) != 24 || len(data) > 2 || r.ContentLength > 8192 {
			return errReply(E(fleetDenied, 403), generic)
		}
		if report, ok := data["agent_report"].(string); ok {
			result, err = svc.verifyPathAgent(gs(data, "epoch"), report)
		} else {
			period := "day"
			if len(data) == 2 {
				name, ok := data["period"].(string)
				if !ok {
					return errReply(E(fleetDenied, 403), generic)
				}
				period = name
			}
			result, err = svc.controllerHistory(r.Context(), gs(data, "epoch"), period)
		}
		if a.session(token) != session {
			return errReply(E(fleetDenied, 403), generic)
		}
	case path == "/api/home-cloud":
		if session.role != "owner" || r.URL.RawQuery != "" || r.ContentLength > 65536 {
			return errReply(E(fleetDenied, 403), generic)
		}
		result, err = svc.homeCloud(r.Context(), data)
	case path == "/api/fleet-hub" || path == "/api/usb-replica":
		if session.role != "owner" || r.URL.RawQuery != "" {
			return errReply(E(fleetDenied, 403), generic)
		}
		if path == "/api/fleet-hub" {
			result, err = svc.fleetHub(r.Context(), data)
		} else {
			result, err = svc.usbReplica(r.Context(), data)
		}
	case path == "/api/fleet-extra":
		if fleetExtraOwnerOnly(gs(data, "kind")) && session.role != "owner" {
			return errReply(E(fleetDenied, 403), generic)
		}
		if gs(data, "kind") == "route-sync" {
			return errReply(E(fleetDenied, 403), generic)
		}
		result, err = svc.fleetExtraView(r.Context(), data)
	case path == "/api/fleet-speed":
		if r.URL.RawQuery != "" || r.ContentLength > 1024 {
			return errReply(E(fleetStale, 409), generic)
		}
		result, err = svc.fleetSpeed(r.Context(), data)
	case path == "/api/fleet-decision":
		result, err = svc.fleetDecision(r.Context(), data)
	case path == "/api/fleet-read":
		if len(data) != 2 {
			return errReply(E(fleetStale, 409), generic)
		}
		result, err = svc.fleetView(r.Context(), data)
	case path == "/api/fleet-check":
		result, err = svc.fleetCheck(data)
	case path == "/api/service-catalog-read":
		result, err = svc.readServiceCatalog(r.Context(), data)
	case path == "/api/public-links":
		result, err = svc.publicLinks(data)
	case path == "/api/public-link-qr":
		result, err = svc.publicLinkQR(data)
	case path == "/api/share-usb-list":
		result, err = svc.shareUSBList(data)
	case path == "/api/share-usb-prepare":
		result, err = prepareUSBDirectory(data)
	case path == "/api/service-archive":
		result, err = svc.serviceArchive(data)
	case path == "/api/logout":
		a.dropSession(token)
		rp := jsonReply(200, M{"ok": true})
		rp.cookie = clearCookie
		return rp
	case path == "/api/actions/plan":
		result, err = svc.planFor(data, session.role == "owner")
		if conflict, ok := err.(*listConflictError); ok && gs(data, "action") == "public_routes" {
			return jsonReply(409, M{"error": listOverlap, "route_conflict": conflict.rows, "route_conflicts": conflict.groups})
		}
	case path == "/api/awg/generate", path == "/api/awg/export":
		if len(data) != 0 {
			return errReply(E("Это действие не принимает параметров"), generic)
		}
		if path == "/api/awg/generate" {
			result, err = generateAWGProfile()
		} else {
			result, err = svc.readOperation("awg-export", nil)
		}
	case path == "/api/awg/confirm":
		result, err = svc.confirmAWG(gs(data, "id"))
	case path == "/api/awg/rollback":
		result, err = svc.jobs.start("Возврат прежнего транспорта", func(log func(string)) (any, error) {
			return svc.awgOperations().finish(gs(data, "id"), false)
		})
	case path == "/api/actions/apply":
		id, _ := data["plan_id"].(string)
		result, err = svc.apply(id)
	case path == "/api/actions/cancel":
		id, _ := data["plan_id"].(string)
		result, err = svc.cancelPlan(id)
	case path == "/api/exit-check":
		result, err = svc.exitCheck(r.Context(), data)
	case path == "/api/traffic-path" || path == "/api/coexistence" || path == "/api/network-insights":
		if r.ContentLength > 4096 || r.URL.RawQuery != "" || data == nil {
			return errReply(E("invalid_request"), generic)
		}
		select {
		case a.troubleSem <- struct{}{}:
			defer func() { <-a.troubleSem }()
		default:
			return errReply(E("busy", 429), generic)
		}
		if path == "/api/network-insights" {
			result, err = svc.networkInsights(r.Context(), data)
		} else if path == "/api/traffic-path" {
			result, err = svc.checkTrafficPath(r.Context(), data)
		} else if len(data) == 0 {
			result, err = svc.coexistence(r.Context())
		} else {
			return errReply(E("invalid_request"), generic)
		}
	case path == "/api/monitor/relay" || path == "/api/monitor/path-diagnostics" || path == "/api/monitor/subnet-ha":
		if len(data) == 0 {
			return errReply(E("invalid_request"), generic)
		}
		select {
		case a.troubleSem <- struct{}{}:
			defer func() { <-a.troubleSem }()
		default:
			return errReply(E("busy", 429), generic)
		}
		switch {
		case path == "/api/monitor/relay":
			result, err = svc.peerRelayApply(data)
		case path == "/api/monitor/path-diagnostics":
			result, err = svc.pathDiagnostics(r.Context(), data)
		case path == "/api/monitor/subnet-ha":
			result, err = svc.subnetHAView(r.Context(), data)
		}
	case path == "/api/lan-handover":
		if session.role != "owner" || r.URL.RawQuery != "" || r.ContentLength < 1 || r.ContentLength > 16384 {
			return errReply(E(fleetDenied, 403), generic)
		}
		result, err = svc.segmentHandover(data, policyRevision(M{"session": session.csrf}), func() bool {
			return r.Context().Err() == nil && a.session(token) == session
		})
	case path == "/api/path-choice":
		result, err = svc.pathChoiceRequest(r, data)
	case path == "/api/automation":
		result, err = svc.automationSave(data)
	case path == "/api/monitor/check":
		if len(data) != 0 {
			return errReply(E("Это действие не принимает параметров"), generic)
		}
		result, err = svc.networkSnapshot(true)
	case path == "/api/monitor/recovery":
		if data == nil {
			return errReply(E("Нет параметров", 400), generic)
		}
		result, err = svc.recoveryView(data)
	case path == "/api/monitor/archive":
		result, err = svc.setMonitorArchive(data)
	case path == "/api/monitor/peer-path":
		result, err = svc.monitorPeerPath(data)
	case path == "/api/monitor/target":
		result, err = svc.setMonitorTarget(data)
	case path == "/api/monitor/token":
		if !adminAllowedRequest(r) || r.URL.RawQuery != "" {
			return errReply(E("Для токена используйте HTTPS или локальный адрес панели", 403), generic)
		}
		result, err = svc.monitorToken(data)
	case path == "/api/client-tools":
		result, err = svc.clientTools(data)
	case path == "/api/diagnostics":
		kind, _ := data["kind"].(string)
		target, _ := data["target"].(string)
		result, err = svc.diagnostics(kind, target)
	case path == "/api/devices":
		result, err = svc.devices.save(data)
	case path == "/api/backups":
		result, err = svc.backupSettings()
	case path == "/api/rescue":
		if session.role != "owner" {
			err = E(fleetDenied, 403)
		} else {
			result, err = svc.rescuePanel(data)
		}
	case path == "/api/backup-store":
		result, err = svc.backupStore(r.Context(), data)
	case path == "/api/backups/import":
		item, _ := data["backup"].(M)
		if item == nil {
			err = E("Неверный формат копии")
		} else {
			result, err = svc.importBackup(item)
		}
	case path == "/api/backups/delete":
		id, _ := data["backup"].(string)
		if err = svc.deleteBackup(id); err == nil {
			result = M{"ok": true}
		}
	case path == "/api/password":
		var rec *Session
		var tok string
		if tok, rec, err = a.changeAccount(clientIP(r), data); err == nil {
			rp := jsonReply(200, M{"ok": true, "authenticated": true, "user": rec.user, "csrf": rec.csrf})
			rp.cookie = cookieFor(tok)
			return rp
		}
	case strings.HasPrefix(path, "/api/panel-port/"):
		result, err = a.ports.action(path, data, r)
	default:
		err = E("Действие не найдено", 404)
	}
	if err != nil {
		return errReply(err, generic)
	}
	return jsonReply(200, result)
}
