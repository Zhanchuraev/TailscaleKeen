package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	qrcode "github.com/skip2/go-qrcode"
)

// The original credentials stay at the top level, including on upgrade.
// Additional logins never inherit owner status from a damaged role.
func identity(auth M, user string) (M, string) {
	if user == "" {
		return nil, ""
	}
	if user == gs(auth, "username") {
		return auth, "owner"
	}
	member := gm(gm(auth, "members"), user)
	role := gs(member, "role")
	if (role != "admin" && role != "viewer") || gs(member, "password_hash") == "" {
		return nil, ""
	}
	return member, role
}

// Bind authorization and saved controller tokens to a single account. Keep
// the previous digest of owner credentials for panels using writeJSON.
func accountRevision(auth M, user string) (string, string) {
	member, role := identity(auth, user)
	if member == nil {
		return "", ""
	}
	record := maps.Clone(member)
	delete(record, "members")
	delete(record, "used_step")
	if role != "owner" {
		record["username"] = user
	}
	raw, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return "", ""
	}
	sum := sha256.Sum256(append(raw, '\n'))
	return hex.EncodeToString(sum[:]), role
}

func (a *Accounts) userRevision(user string) (string, string) {
	auth, err := a.read()
	if err != nil {
		return "", ""
	}
	return accountRevision(auth, user)
}

func (s *Session) allowed(r *http.Request) bool {
	path := r.URL.Path
	if path == "/api/home-cloud" || path == "/api/monitor/controller-history" {
		return s.role == "owner" && r.Method == http.MethodPost
	}
	if path == "/api/logout" || path == "/api/access" {
		return true
	}
	if s.role == "owner" {
		return true
	}
	if s.role == "admin" {
		return path != "/api/rescue" && path != "/api/fleet-hub" && path != "/api/usb-replica" && path != "/api/headscale-deploy" && path != "/api/list-tools" && path != "/api/geo-import" && path != "/api/route-sync" && path != "/api/backup-schedule" && path != "/api/password" && !strings.HasPrefix(path, "/api/panel-port/") && path != "/api/panel-settings"
	}
	if s.role != "viewer" || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return false
	}
	switch path {
	case "/api/dashboard":
		return r.URL.RawQuery == ""
	}
	return false
}

func viewerDashboard(d M) M {
	// No job payloads, notes, login links or cookies. The snapshot is cached
	// by the client and cannot be mutated while preparing a filtered response.
	view := pick(d, []string{"panel_version", "system", "metrics", "client_channel", "monitor_alerts"})
	view["tailscale"] = pick(gm(d, "tailscale"), []string{"self", "peers", "backend_state", "version", "online", "monitor_epoch", "updated_at", "health"})
	gm(view, "tailscale")["prefs"] = M{}
	view["config"] = M{}
	view["devices"] = M{}
	view["jobs"] = []M{}
	return view
}

const otpChallenge = "Введите шестизначный код из приложения."

// RFC 6238 / RFC 4226, default authenticator profile. The time counter is
// persisted atomically with the encrypted seed to reject replay on restart.
func otpCode(key []byte, step int64) string {
	h := hmac.New(sha1.New, key)
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(step))
	h.Write(b[:])
	mac := h.Sum(nil)
	offset := mac[len(mac)-1] & 15
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(mac[offset:])&0x7fffffff)%1000000)
}

func validStep(secret, code string, now time.Time, last int64) (int64, bool) {
	key, err := base32.StdEncoding.DecodeString(secret)
	defer clear(key)
	if err != nil || len(key) != 20 || len(code) != 6 {
		return 0, false
	}
	step := now.Unix() / 30
	for _, candidate := range []int64{step, step - 1, step + 1} {
		if candidate > last && hmac.Equal([]byte(code), []byte(otpCode(key, candidate))) {
			return candidate, true
		}
	}
	return 0, false
}

func otpScope(role, user string) []byte {
	if role == "owner" {
		user = ""
	}
	return jsonBytes([]string{"panel-totp-v1", user})
}

func (a *Accounts) consumeOTP(auth M, user, code string, persist bool) error {
	member, role := identity(auth, user)
	if _, ok := member["totp"]; !ok {
		return nil
	}
	if code == "" {
		return E(otpChallenge, 401)
	}
	secret, err := openAdminToken(a.state, otpScope(role, user), gs(member, "totp"))
	if err != nil {
		return E("Не удалось открыть ключ второго фактора. Проверьте ключ панели.", 503)
	}
	last, ok := member["used_step"].(float64)
	step, valid := validStep(secret, code, time.Now(), int64(last))
	if !ok || !valid {
		return E("Неверный или использованный код. Дождитесь следующего кода.", 401)
	}
	member["used_step"] = step
	if !persist {
		return nil
	}
	return writeJSON(a.path, auth)
}

// A pending enrolment belongs only to this session and expires in five
// minutes. No use of storage or external QR services in the browser.
func (s *Session) beginOTP() (M, error) {
	var key [20]byte
	rand.Read(key[:])
	secret := base32.StdEncoding.EncodeToString(key[:])
	clear(key[:])
	uri := "otpauth://totp/TailscaleKeen:" + url.PathEscape(s.user) + "?issuer=TailscaleKeen&secret=" + secret + "&digits=6&period=30"
	png, err := qrcode.Encode(uri, qrcode.Medium, 240)
	if err != nil {
		return nil, E("Не удалось создать QR-код", 500)
	}
	s.pendingOTP = secret
	s.pendingUntil = time.Now().Add(5 * time.Minute)
	return M{"secret": secret, "qr": base64.StdEncoding.EncodeToString(png)}, nil
}

func (a *App) accessView(current *Session) (M, error) {
	auth, err := a.acc.read()
	if err != nil {
		return nil, err
	}
	if rev, role := accountRevision(auth, current.user); rev != current.rev || role != current.role {
		return nil, E("Войдите в панель", 401)
	}
	owner := current.role == "owner"
	users := []M{}
	add := func(name string) {
		rec, role := identity(auth, name)
		if rec == nil {
			return
		}
		users = append(users, M{"username": name, "role": role, "otp": gs(rec, "totp") != ""})
	}
	add(current.user)
	if owner {
		var names []string
		for name := range gm(auth, "members") {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			add(name)
		}
	}
	sessions := []M{}
	a.mu.Lock()
	for _, s := range a.sessions {
		if s.user == "" || !s.expires.After(time.Now()) || (!owner && s.user != current.user) {
			continue
		}
		if rev, _ := accountRevision(auth, s.user); rev == "" || rev != s.rev {
			continue
		}
		sessions = append(sessions, M{"id": s.publicID, "user": s.user, "ip": s.ip, "current": s == current, "created": s.created.Unix(), "expires": s.expires.Unix()})
	}
	a.mu.Unlock()
	sort.Slice(sessions, func(i, j int) bool { return sessions[i]["created"].(int64) > sessions[j]["created"].(int64) })
	out := M{"users": users, "sessions": sessions}
	if owner {
		out["events"] = a.accessEvents()
	}
	return out, nil
}

func (a *App) revokeMember(name string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for tok, s := range a.sessions {
		if s.user == name {
			a.retireSession(tok)
		}
	}
}

func (a *App) revokeByID(s *Session, id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	for token, other := range a.sessions {
		if other != s && other.user != "" && other.publicID == id && (s.role == "owner" || other.user == s.user) {
			a.retireSession(token)
			return nil
		}
	}
	return E("Сеанс уже завершён или недоступен", 409)
}

func (a *App) accessCommand(r *http.Request, token string, s *Session, data M) reply {
	var result M
	op := gs(data, "op")
	issued, _, err := a.throttled(clientIP(r), func() (string, *Session, error) {
		var newToken string
		var next *Session
		err := withOpLock(a.state, func() error {
			if a.session(token) != s {
				return E("Войдите в панель", 401)
			}
			if a.svc.updateActive() {
				return E("Дождитесь обновления панели", 409)
			}
			auth, err := a.acc.read()
			if err != nil {
				return err
			}
			own, role := identity(auth, s.user)
			if role != s.role || own == nil {
				return E("Войдите в панель", 401)
			}
			switch op {
			case "revoke":
				return a.revokeByID(s, gs(data, "id"))
			case "cancel":
				s.pendingOTP = ""
				return nil
			case "confirm":
				if gs(own, "totp") != "" || s.pendingOTP == "" || time.Now().After(s.pendingUntil) {
					return E("Запрос истёк. Начните подключение заново.", 409)
				}
				step, ok := validStep(s.pendingOTP, gs(data, "otp"), time.Now(), 0)
				if !ok {
					return E("Проверьте код и время на роутере.", 403)
				}
				sealed, err := sealAdminToken(a.state, otpScope(role, s.user), s.pendingOTP)
				if err != nil {
					return E("Не удалось сохранить второй фактор", 500)
				}
				own["totp"] = sealed
				own["used_step"] = step
			default:
				if !passwordCheck(gs(own, "password_hash"), gs(data, "current_password")) {
					return E("Неверный текущий пароль", 403)
				}
				switch op {
				case "begin":
					if gs(own, "totp") != "" {
						return E("Второй фактор уже включён", 409)
					}
					result, err = s.beginOTP()
					return err
				case "disable":
					if gs(own, "totp") == "" {
						return E("Второй фактор уже отключён", 409)
					}
					if err := a.acc.consumeOTP(auth, s.user, gs(data, "otp"), false); err != nil {
						return E("Введите новый действующий код из приложения", 403)
					}
					delete(own, "totp")
					delete(own, "used_step")
				case "password":
					if role == "owner" {
						return E("Используйте настройки владельца", 403)
					}
					_, pw, err := validateAccount(s.user, data["password"], data["password_confirm"])
					if err != nil {
						return err
					}
					if utf8.RuneCountInString(pw) < 12 {
						return E("Для дополнительного пользователя нужно не менее 12 знаков.")
					}
					own["password_hash"] = passwordHash(pw)
				case "add", "role", "remove":
					if role != "owner" {
						return E("Доступно только владельцу", 403)
					}
					name := gs(data, "username")
					if name == s.user || !usernameRE.MatchString(name) {
						return E("Проверьте имя пользователя", 400)
					}
					members := gm(auth, "members")
					if members == nil {
						members = M{}
						auth["members"] = members
					}
					member := gm(members, name)
					grant := gs(data, "role")
					if op != "remove" && grant != "admin" && grant != "viewer" {
						return E("Выберите роль")
					}
					if op == "add" {
						if member != nil || len(members) >= 32 {
							return E("Имя занято или достигнут предел в 32 дополнительных пользователя.", 409)
						}
						_, pw, err := validateAccount(name, data["password"], data["password_confirm"])
						if err != nil {
							return err
						}
						if utf8.RuneCountInString(pw) < 12 {
							return E("Для дополнительного пользователя нужно не менее 12 знаков.")
						}
						members[name] = M{"password_hash": passwordHash(pw), "role": grant}
					} else {
						if member == nil {
							return E("Пользователь не найден", 409)
						}
						if op == "remove" {
							delete(members, name)
						} else {
							member["role"] = grant
						}
					}
					if err := writeJSON(a.acc.path, auth); err != nil {
						return err
					}
					a.revokeMember(name)
					return nil
				default:
					return E("Неизвестная операция", 400)
				}
			}
			if err := writeJSON(a.acc.path, auth); err != nil {
				return err
			}
			s.pendingOTP = ""
			a.revokeMember(s.user)
			newToken, next = a.issueSession(s.user, clientIP(r))
			result = M{"ok": true, "csrf": next.csrf}
			return nil
		})
		return newToken, next, err
	})
	if err != nil {
		return errReply(err, "Не удалось изменить доступ к панели.")
	}
	if result == nil {
		result = M{"ok": true}
	}
	rp := jsonReply(200, result)
	if issued != "" {
		rp.cookie = cookieFor(issued)
	}
	return rp
}

// Only fixed server-side operation names. Never log query strings, request
// bodies, file names, cookies, QR data, credentials or plan identifiers.
func (a *App) accessAudit(s *Session, ip, path string, fields M, status int) {
	if s == nil || s.user == "" || status == 404 || !strings.HasPrefix(path, "/api/") {
		return
	}
	op := strings.TrimPrefix(path, "/api/")
	// Passive refresh calls can be numerous. Avoid writing these to flash.
	switch op {
	case "fleet-read", "fleet-control", "service-catalog-read", "peer-lists", "share-usb-list", "public-link-qr", "coexistence", "traffic-path", "network-insights":
		return
	case "path-choice", "rescue", "backup-store", "public-links", "backup-schedule", "route-sync", "list-tools":
		if len(fields) == 0 || gs(fields, "action") == "view" || gs(fields, "op") == "view" {
			return
		}
	}
	if strings.HasPrefix(op, "panel-port/") {
		op = "panel-port"
	}
	if strings.HasPrefix(op, "taildrop/") {
		op = "taildrop"
	}
	if len(op) > 48 || strings.Trim(op, "abcdefghijklmnopqrstuvwxyz-/") != "" {
		return
	}
	entry := M{"user": s.user, "ip": ip, "operation": op, "status": status}
	if path == "/api/home-cloud" {
		switch action := gs(fields, "action"); action {
		case "view", "sync-view", "activity":
			return
		case "start", "stop", "create", "password", "disable", "enable", "sync-save", "sync-run", "rights", "remove-user", "share-create", "share-grant", "share-revoke", "dav":
			entry["operation"] = "home-cloud/" + action
		}
	}
	if path == "/api/admin" {
		label, target := adminAuditLabel(fields)
		entry["operation"] = label
		if target != "" {
			entry["target"] = target
		}
	}
	if path == "/api/access" {
		switch action := gs(fields, "op"); action {
		case "begin", "confirm", "cancel", "disable", "password", "revoke", "add", "role", "remove":
			entry["operation"] = "access/" + action
			if status == 200 && (action == "add" || action == "role" || action == "remove") {
				entry["target"] = gs(fields, "username")
			}
		}
	}
	if path == "/api/actions/plan" && status == 200 {
		if action := gs(fields, "action"); len(action) <= 64 && strings.Trim(action, "abcdefghijklmnopqrstuvwxyz_-") == "" {
			entry["operation"] = "plan/" + action
		}
	}
	a.svc.event("panel_access", entry)
}

func (a *App) accessEvents() []M {
	events := []M{}
	for _, name := range []string{a.svc.audit, filepath.Join(a.state, "audit.previous.jsonl")} {
		text, ok := tailFile(name, 60000)
		if !ok {
			continue
		}
		lines := strings.Split(text, "\n")
		for i := len(lines) - 1; i >= 0 && len(events) < 60; i-- {
			var m M
			if !strings.Contains(lines[i], "panel_access") || json.Unmarshal([]byte(lines[i]), &m) != nil || gs(m, "event") != "panel_access" {
				continue
			}
			item := pick(gm(m, "details"), []string{"user", "ip", "operation", "status", "target"})
			item["at"] = m["at"]
			events = append(events, item)
		}
	}
	return events
}
