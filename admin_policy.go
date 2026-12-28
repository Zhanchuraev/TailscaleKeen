package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

// Headscale v0: keep HuJSON as opaque text. The controller owns syntax,
// user, tag and test validation, including in read-only file mode.
const adminPolicyLimit = 256 << 10

var (
	adminPolicyRevision = regexp.MustCompile(`^[a-f0-9]{32}$`)
	errPolicyCheck      = errors.New("Проверьте правила заново. Изменился текст, сервер или срок проверки истёк.")
	errPolicyReadOnly   = errors.New("Для записи через API нужен режим базы данных и непустая исходная политика.")
	errPolicyBackup     = errors.New("Не удалось проверить копию правил на роутере. Изменения не отправлены.")
	errPolicyLimit      = errors.New("Файл правил должен содержать от 1 байта до 256 КиБ текста UTF-8.")
	errPolicyMismatch   = errors.New("Правила на сервере изменились. Заново загрузите их и проверьте свой черновик.")
	errPolicyUnknown    = errors.New("Результат сохранения неизвестен. Заново загрузите правила с сервера перед повторной проверкой.")
	errPolicyBusy       = errors.New("Дождитесь окончания проверки или сохранения правил.")
	errPolicyForbidden  = errors.New("Недостаточно прав. Проверьте разрешения API на чтение и изменение правил Headscale.")
)

type adminPolicyContext struct {
	state, session string
	runtime        *adminPolicyRuntime
	pair           *adminPeerPair
	revokePair     *adminPeerPair
}
type adminPolicyRuntime struct {
	batchTickets map[string]adminPolicyTicket
	alert        adminCareAlert
	careMu       sync.Mutex
	mu           sync.Mutex
	tickets      map[string]adminPolicyTicket
}
type adminPolicyTicket struct {
	scope   string
	expires time.Time
}
type adminPolicyDocument struct {
	Policy   *string    `json:"policy"`
	Mode     string     `json:"mode"`
	Updated  *time.Time `json:"updated"`
	Revision string     `json:"-"`
}
type adminPolicyProblem struct {
	Code    string `json:"code"`
	Details struct {
		Problems []struct {
			Message string `json:"message"`
			Line    int    `json:"line"`
			Column  int    `json:"column"`
		} `json:"policyErrors"`
		Failed []struct {
			Kind  string `json:"kind"`
			Index int    `json:"index"`
		} `json:"failedTests"`
	} `json:"details"`
}

func policyTime(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func (a *adminAPI) containsPolicySecret(s string) bool {
	return len(a.token) >= 8 && strings.Contains(s, a.token)
}

func (a *adminAPI) policyIssues(body []byte) []M {
	var p adminPolicyProblem
	if json.Unmarshal(body, &p) != nil || p.Code != "policy_invalid" {
		return nil
	}
	issues := []M{}
	for _, v := range p.Details.Problems {
		if len(issues) >= 12 {
			break
		}
		msg := strings.Join(strings.Fields(v.Message), " ")
		if msg == "" || len(msg) > 1024 || a.containsPolicySecret(msg) || strings.IndexFunc(msg, unicode.IsControl) >= 0 {
			msg = "Headscale: policy_invalid"
		}
		issues = append(issues, M{"line": max(0, v.Line), "column": max(0, v.Column), "message": msg})
	}
	for _, v := range p.Details.Failed {
		if len(issues) >= 16 {
			break
		}
		kind := "tests"
		if v.Kind == "ssh" {
			kind = "sshTests"
		}
		issues = append(issues, M{"line": 0, "column": 0, "message": "Headscale: " + kind + "[" + strconv.Itoa(max(0, v.Index)) + "]"})
	}
	if len(issues) == 0 {
		issues = append(issues, M{"message": "Headscale: policy_invalid", "line": 0, "column": 0})
	}
	return issues
}

// Only these three calls are possible. Never follow a redirect or expose
// file paths, credentials, arbitrary headers or the full problem body.
func (a *adminAPI) requestPolicy(text, rev string, check bool) (doc adminPolicyDocument, issues []M, err error) {
	if a.cloud {
		return a.cloudPolicy(text, rev, check)
	}
	method, path := http.MethodGet, "/policy"
	var body io.Reader
	if text != "" {
		if !adminPolicyRevision.MatchString(rev) {
			return doc, nil, errAdminRequest
		}
		method = http.MethodPut
		if check {
			path += "?dryRun=true"
		}
		b := jsonBytes(M{"policy": text})
		if len(b) > 1<<20 {
			return doc, nil, errPolicyLimit
		}
		body = bytes.NewReader(b)
	} else if check || rev != "" {
		return doc, nil, errAdminRequest
	}
	writing := method == http.MethodPut && !check
	invalid := errAdminInvalid
	if writing {
		invalid = errPolicyUnknown
	}
	req, e := http.NewRequestWithContext(a.ctx, method, a.base+path, body)
	if e != nil {
		return doc, nil, errAdminRequest
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	req.Header.Set("Accept", "application/json")
	if method == http.MethodPut {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("If-Match", `"`+rev+`"`)
	}
	resp, e := a.do(req)
	if e != nil {
		return doc, nil, invalid
	}
	defer resp.Body.Close()
	if a.requireClock {
		serverTime, err := http.ParseTime(resp.Header.Get("Date"))
		if err != nil || !windowTimeOK(time.Now(), serverTime) {
			return doc, nil, errPeerClock
		}
	}
	switch resp.StatusCode {
	case 401:
		return doc, nil, errors.New("Токен недействителен или срок его действия истёк.")
	case 403:
		return doc, nil, errPolicyForbidden
	case 409, 412:
		return doc, nil, errPolicyMismatch
	case 429:
		return doc, nil, errors.New("Сервер ограничил число запросов. Повторите позже.")
	case 200:
	case 400, 422:
		if !check {
			return doc, nil, invalid
		}
	default:
		return doc, nil, invalid
	}
	cap := min(a.remaining, int64(2<<20))
	data, e := io.ReadAll(io.LimitReader(resp.Body, cap+1))
	a.remaining -= int64(len(data))
	if e != nil || int64(len(data)) > cap || !utf8.Valid(data) {
		return doc, nil, invalid
	}
	if resp.StatusCode != 200 {
		if problems := a.policyIssues(data); problems != nil {
			return doc, problems, nil
		}
		return doc, nil, invalid
	}
	if json.Unmarshal(data, &doc) != nil || doc.Policy == nil || (doc.Mode != "file" && doc.Mode != "database") || a.containsPolicySecret(*doc.Policy) || strings.ContainsRune(*doc.Policy, 0) {
		return doc, nil, invalid
	}
	if len(*doc.Policy) > adminPolicyLimit {
		return doc, nil, errPolicyLimit
	}
	if method == http.MethodPut && *doc.Policy != text {
		if strings.HasPrefix(text, adminRoomHeader) {
			if check {
				return doc, nil, errRoomCheck
			}
			return doc, nil, errRoomSave
		}
		return doc, nil, invalid
	}
	if check {
		return doc, nil, nil
	}
	tags := resp.Header.Values("ETag")
	if len(tags) != 1 || len(tags[0]) != 34 || tags[0][0] != '"' || tags[0][33] != '"' || !adminPolicyRevision.MatchString(tags[0][1:33]) {
		return doc, nil, invalid
	}
	doc.Revision = tags[0][1:33]
	return doc, nil, nil
}

// Keep one encrypted previous version plus a write-ahead record. A lost
// reply can be reconciled by the next GET without replaying the PUT.
type adminPolicyCopy struct {
	Text     string
	After    string
	Revision string
	At       time.Time
}
type adminPolicyHistory struct {
	Previous *adminPolicyCopy
	Pending  *adminPolicyCopy
}
type adminPolicyStore struct {
	state, scope string
}

func (b adminPolicyStore) path() string {
	if strings.HasPrefix(b.scope, "care-") {
		return filepath.Join(b.state, "admin-"+b.scope+".private.json")
	}
	return filepath.Join(b.state, "admin-policy-"+b.scope+".private.json")
}
func (b adminPolicyStore) read() (hist adminPolicyHistory, err error) {
	return readAdminPrivate[adminPolicyHistory](b)
}
func readAdminPrivate[T any](b adminPolicyStore) (hist T, err error) {
	f, e := os.OpenFile(b.path(), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if os.IsNotExist(e) {
		return hist, nil
	}
	if e != nil {
		return hist, errPolicyBackup
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 5<<20 {
		return hist, errPolicyBackup
	}
	var cipherText []byte
	if json.NewDecoder(f).Decode(&cipherText) != nil {
		return hist, errPolicyBackup
	}
	box, e := adminCipher(b.state, false)
	if e != nil {
		return hist, errPolicyBackup
	}
	buf, e := box.Open(nil, nil, cipherText, []byte(b.scope))
	defer clear(buf)
	if e != nil || json.Unmarshal(buf, &hist) != nil {
		var empty T
		return empty, errPolicyBackup
	}
	return hist, nil
}

func (b adminPolicyStore) save(hist adminPolicyHistory) error {
	if _, e := os.Lstat(b.path()); os.IsNotExist(e) {
		// Limit per-token histories on small Entware volumes.
		list, e := os.ReadDir(b.state)
		if e != nil {
			return errPolicyBackup
		}
		count := 0
		for _, item := range list {
			if strings.HasPrefix(item.Name(), "admin-policy-") && strings.HasSuffix(item.Name(), ".private.json") {
				count++
			}
		}
		if count >= 16 {
			return errPolicyBackup
		}
	}
	return saveAdminPrivate(b, hist)
}
func saveAdminPrivate[T any](b adminPolicyStore, hist T) error {
	box, e := adminCipher(b.state, true)
	if e != nil {
		return errPolicyBackup
	}
	raw := jsonBytes(hist)
	defer clear(raw)
	if len(raw) > 3<<20 {
		return errPolicyBackup
	}
	if writeJSON(b.path(), box.Seal(nil, nil, raw, []byte(b.scope))) != nil {
		return errPolicyBackup
	}
	check, e := readAdminPrivate[T](b)
	if e != nil || !bytes.Equal(jsonBytes(check), raw) {
		return errPolicyBackup
	}
	return nil
}

func policyContent(text string) string {
	return policyRevision(M{"document": text})
}
func (hist adminPolicyHistory) matching(doc adminPolicyDocument) *adminPolicyCopy {
	hash := policyContent(*doc.Policy)
	for _, item := range []*adminPolicyCopy{hist.Pending, hist.Previous} {
		if item != nil && item.After == hash && (item.Revision == "" || item.Revision == doc.Revision) && item.Text != *doc.Policy {
			return item
		}
	}
	return nil
}

func (a *adminAPI) policyRequest(q adminRequest) (any, error) {
	c := q.policyCtx
	if c.state == "" || c.session == "" || c.runtime == nil {
		return nil, errAdminRequest
	}
	apply := q.Action == "applyPolicy"
	editing := apply || q.Action == "checkPolicy"
	if q.Action == "getPolicy" && q.Revision != "" || q.Action != "getPolicy" && !adminPolicyRevision.MatchString(q.Revision) ||
		apply && !planIDRE.MatchString(q.Ticket) || !apply && q.Ticket != "" || !editing && q.Policy != "" {
		return nil, errAdminRequest
	}
	if editing && (len(q.Policy) > adminPolicyLimit || strings.TrimSpace(q.Policy) == "" || strings.ContainsRune(q.Policy, 0) || !utf8.ValidString(q.Policy) || a.containsPolicySecret(q.Policy)) {
		return nil, errPolicyLimit
	}
	rt := c.runtime
	if !rt.mu.TryLock() {
		return nil, errPolicyBusy
	}
	defer rt.mu.Unlock()
	store := adminPolicyStore{c.state, policyRevision(M{"purpose": "admin-policy-v1", "controller": a.base, "credential": a.token})}
	bind := policyRevision(M{"scope": store.scope, "session": c.session, "revision": q.Revision, "text": q.Policy})
	for k, t := range rt.tickets {
		if !time.Now().Before(t.expires) {
			delete(rt.tickets, k)
		}
	}
	if apply {
		t, ok := rt.tickets[q.Ticket]
		if !ok || t.scope != bind {
			return nil, errPolicyCheck
		}
		delete(rt.tickets, q.Ticket)
	}
	current, _, err := a.requestPolicy("", "", false)
	if err != nil {
		return nil, err
	}
	if q.Action != "getPolicy" && q.Revision != current.Revision {
		return nil, errPolicyMismatch
	}
	hist, herr := store.read()
	copy := hist.matching(current)
	if current.Mode != "database" || herr != nil {
		copy = nil
	}
	if !editing {
		at := ""
		if copy != nil {
			at = policyTime(&copy.At)
		}
		if q.Action == "getPolicyBackup" {
			if copy == nil {
				return nil, errPolicyBackup
			}
			return M{"policy": copy.Text, "backupAt": at}, nil
		}
		return M{"mode": current.Mode, "updated": policyTime(current.Updated), "policy": *current.Policy, "revision": current.Revision, "canRestore": copy != nil, "backupAt": at}, nil
	}
	writable := current.Mode == "database" && strings.TrimSpace(*current.Policy) != ""
	if apply && !writable {
		return nil, errPolicyReadOnly
	}
	if a.cloud && (!cloudObject(q.Policy) || strings.Contains(q.Policy, adminRoomHeader) || strings.Contains(q.Policy, adminPeerMarker)) {
		return nil, errAdminRequest
	}
	rooms, err := readAdminRooms(q.Policy)
	if err != nil {
		return nil, err
	}
	if strings.Contains(q.Policy, adminPeerMarker) != (c.pair != nil) {
		return nil, errPeerWindow
	}
	check, issues, err := a.requestPolicy(q.Policy, current.Revision, true)
	if err != nil {
		return nil, err
	}
	if len(issues) > 0 {
		if apply {
			return nil, errPolicyCheck
		}
		return M{"valid": false, "issues": issues, "ticket": ""}, nil
	}
	if check.Mode != current.Mode {
		return nil, errPolicyMismatch
	}
	if c.revokePair != nil {
		// Revocation can only remove the one additional rule. A new node
		// joining the network must not strand an existing temporary grant.
		// Reproduce that precise change from the original policy, then
		// require a byte-for-byte match to the live policy on both passes.
		expected, _, e := addPeerWindow(q.Policy, c.revokePair)
		if e != nil || c.pair != nil || expected != *current.Policy {
			return nil, errPolicyMismatch
		}
	} else if err = a.verifyAdminRooms(rooms); err != nil {
		return nil, err
	}
	if c.pair != nil {
		if err := a.verifyWindowPair(c.pair); err != nil {
			return nil, err
		}
	}
	if !apply {
		ticket := ""
		if writable && *current.Policy != q.Policy {
			if herr != nil {
				return nil, herr
			}
			if len(rt.tickets) >= 32 {
				return nil, errPolicyBusy
			}
			if rt.tickets == nil {
				rt.tickets = make(map[string]adminPolicyTicket)
			}
			ticket = randHex(16)
			rt.tickets[ticket] = adminPolicyTicket{bind, time.Now().Add(3 * time.Minute)}
		}
		return M{"valid": true, "issues": []M{}, "ticket": ticket}, nil
	}
	if herr != nil {
		return nil, herr
	}
	if *current.Policy == q.Policy {
		return nil, errPolicyMismatch
	}
	stage := &adminPolicyCopy{Text: *current.Policy, After: policyContent(q.Policy), At: time.Now().UTC()}
	if err = store.save(adminPolicyHistory{Previous: copy, Pending: stage}); err != nil {
		return nil, err
	}
	saved, _, err := a.requestPolicy(q.Policy, current.Revision, false)
	if err != nil {
		return nil, err
	}
	if saved.Mode != "database" || saved.Revision == current.Revision {
		return nil, errPolicyUnknown
	}
	readback, _, err := a.requestPolicy("", "", false)
	if rooms != nil && err == nil && readback.Policy != nil && *readback.Policy != q.Policy {
		return nil, errRoomSave
	}
	if a.cloud && saved.Revision == "" {
		saved.Revision = readback.Revision
	}
	if err != nil || readback.Mode != "database" || readback.Revision == current.Revision || readback.Revision != saved.Revision || *readback.Policy != q.Policy {
		return nil, errPolicyUnknown
	}
	stage.Revision = saved.Revision
	// The verified pending copy also works if the final rename is interrupted.
	if err = store.save(adminPolicyHistory{Previous: stage}); err != nil {
		return nil, errPolicyUnknown
	}
	return M{"ok": true}, nil
}
