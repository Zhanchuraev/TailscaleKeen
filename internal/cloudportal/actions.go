package cloudportal

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type action struct {
	Username, Password, Path, To, ID string
	Days                             int
	Enabled                          *bool
}

func (p *portal) handle(w http.ResponseWriter, r *http.Request, op string) {
	post := r.Method == "POST"
	if !post && r.Method != "GET" {
		problem(w, 403)
		return
	}
	var input action
	id, s := p.getSession(r)
	if post {
		if id == "" || s.CSRF == "" || r.Header.Get("X-CSRF-Token") != s.CSRF {
			problem(w, 403)
			return
		}
		if op != "upload" {
			typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
			d.DisallowUnknownFields()
			if typ != "application/json" || d.Decode(&input) != nil || d.Decode(&struct{}{}) != io.EOF {
				problem(w, 400)
				return
			}
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if post && op == "logout" {
		p.forget(w, id)
		if s.Token != "" {
			p.call(ctx, s, "GET", "user/logout", nil, nil)
		}
		jsonOut(w, obj{"ok": true})
		return
	}
	if post && op == "login" {
		if !p.throttle() {
			problem(w, 429)
			return
		}
		if !nameRE.MatchString(input.Username) || len(input.Password) > 256 || input.Password == "" {
			problem(w, 401)
			return
		}
		token, until := p.token(ctx, input.Username, input.Password, false)
		if token == "" {
			problem(w, 401)
			return
		}
		u, c := p.account(ctx, input.Username)
		if c != 0 {
			problem(w, c)
			return
		}
		identity, version := u.identity()
		if !p.save(w, id, session{Name: u.Name, Token: token, CSRF: random(), Identity: identity, Version: version, Until: until}) {
			problem(w, 503)
			return
		}
		jsonOut(w, obj{"ok": true})
		return
	}
	var user userInfo
	if s.Token != "" {
		u, c := p.account(ctx, s.Name)
		if c == 503 {
			problem(w, c)
			return
		}
		identity, version := u.identity()
		if c != 0 || identity != s.Identity || version != s.Version {
			p.forget(w, id)
			id = ""
			s = session{}
		} else {
			user = u
		}
	}
	if op == "session" && !post {
		if id == "" {
			s = session{CSRF: random(), Until: time.Now().Add(10 * time.Minute)}
			if !p.save(w, id, s) {
				problem(w, 503)
				return
			}
		}
		jsonOut(w, obj{"authenticated": s.Token != "", "csrf": s.CSRF, "user": s.Name, "quota": user.Quota, "used": user.Used, "canShare": s.Token != "" && user.sharing(), "legacy": "/web/client/login"})
		return
	}
	if s.Token == "" {
		problem(w, 401)
		return
	}
	q := r.URL.Query()
	name := q.Get("path")
	if !post && op == "file" {
		if !valid(name) {
			problem(w, 400)
			return
		}
		p.download(w, r, "user/files?path="+url.QueryEscape("/"+name), path.Base(name), s, q.Get("preview") == "1")
		return
	}
	select {
	case p.work <- struct{}{}:
		defer func() { <-p.work }()
	default:
		problem(w, 503)
		return
	}
	lock := &p.locks[int(s.Identity[0])%len(p.locks)]
	if !lock.TryLock() {
		problem(w, 503)
		return
	}
	defer lock.Unlock()
	v, code := p.metadata(s)
	if code != 0 {
		problem(w, code)
		return
	}
	var result obj
	switch {
	case !post && op == "shares" || post && (op == "share" || op == "revoke"):
		if !user.sharing() {
			problem(w, 403)
			return
		}
		result, code = p.links(ctx, s, v, op, input)
	case !post:
		result, code = p.query(ctx, s, v, op, name, q.Get("q"))
	case op == "upload":
		code = p.upload(r, s, v, user, name, q.Get("replace") == "1")
	case op == "restore-version" && !user.permits(input.Path, "overwrite"):
		code = 403
	default:
		code = p.modify(ctx, s, v, op, input)
	}
	if code != 0 {
		if code == 401 {
			p.forget(w, id)
		}
		problem(w, code)
		return
	}
	if result == nil {
		result = obj{"ok": true}
	}
	jsonOut(w, result)
}

// A virtual folder may have a different access mode from the user's home.
// Inherit the nearest *directory* permissions, never a sibling's prefix.
func (u userInfo) permits(name, permission string) bool {
	for dir := path.Dir("/" + name); ; dir = path.Dir(dir) {
		if rights, ok := u.Permissions[dir]; ok {
			return slices.Contains(rights, "*") || slices.Contains(rights, permission) ||
				(permission == "rename" || permission == "delete") && slices.Contains(rights, permission+"_files")
		}
		if dir == "/" {
			return false
		}
	}
}

// Different portal users may share storage under different mount names.
// Serialize commits with the same basename without blocking unrelated uploads.
var pendingNames sync.Map

func reserveName(name string) (func(), bool) {
	key := strings.ToLower(path.Base(name))
	if _, busy := pendingNames.LoadOrStore(key, struct{}{}); busy {
		return nil, false
	}
	return func() { pendingNames.Delete(key) }, true
}

// Listing for display skips unsupported file types. A name is only free if
// the *unfiltered* parent listing succeeded and no such entry was present.
func (p *portal) vacant(ctx context.Context, s session, name string) int {
	var rows []struct{ Name string }
	code, _ := p.call(ctx, s, "GET", "user/dirs?path="+url.QueryEscape("/"+parent(name)), nil, &rows)
	if code != 0 {
		return code
	}
	for _, row := range rows {
		if strings.EqualFold(row.Name, path.Base(name)) {
			return 409
		}
	}
	return 0
}

// Upload and version restore use the same two-step replacement. Only undo
// a definite failure, and never write over an entry created in the meantime.
func (p *portal) install(ctx context.Context, s session, v *saved, src, dst string, old entry) int {
	unlock, ok := reserveName(dst)
	if !ok {
		return 503
	}
	defer unlock()
	if old.Path == "" {
		if code := p.vacant(ctx, s, dst); code != 0 {
			return code
		}
		return p.move(ctx, s, src, dst)
	}
	now, code := p.find(ctx, s, v, dst)
	if code != 0 {
		return code
	}
	if old.Path != dst || now.Folder || old.Size != now.Size || old.Modified != now.Modified {
		return 409
	}
	prev, code := p.archive(ctx, s, v, old, true)
	if code != 0 {
		return code
	}
	code = p.vacant(ctx, s, dst)
	if code == 0 {
		code = p.move(ctx, s, src, dst)
		if code == 0 || code == 408 || code > 500 && code != 507 {
			// A timed-out move may still complete. Keep the durable recovery record.
			return code
		}
	} else if code == 409 {
		return code
	}
	recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	if p.vacant(recovery, s, dst) == 0 && p.move(recovery, s, vault+"/"+prev, dst) == 0 {
		delete(v.Versions, prev)
		if e := p.persist(s, v); e != 0 {
			return e
		}
	}
	return code
}

func (p *portal) upload(r *http.Request, s session, v *saved, user userInfo, name string, replace bool) int {
	if !valid(name) {
		return 400
	}
	ctx := r.Context()
	if !user.permits(name, "upload") || replace && !user.permits(name, "overwrite") {
		return 403
	}
	if !user.permits(name, "rename") || !user.permits(name, "delete") {
		// Write-only roles cannot promote or clean up a staging file. Permit
		// creation directly through SFTPGo, never an unversioned replacement.
		if replace {
			return 403
		}
		unlock, ok := reserveName(name)
		if !ok {
			return 503
		}
		defer unlock()
		if code := p.vacant(ctx, s, name); code != 0 {
			if code == 409 {
				return 403
			}
			return code
		}
		return p.put(ctx, r, s, name)
	}
	old, c := p.find(ctx, s, v, name)
	if c == 0 && !user.permits(name, "overwrite") {
		return 403
	}
	if c == 0 && (old.Folder || !replace) {
		return 409
	}
	if c != 0 && c != 404 {
		return c
	}
	tmp := path.Join(parent(name), staging+random())
	if code := p.put(ctx, r, s, tmp); code != 0 {
		return code
	}
	done := false
	defer func() {
		if !done {
			cleanup, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			p.remove(cleanup, s, tmp, false)
		}
	}()
	if code := p.install(ctx, s, v, tmp, name, old); code != 0 {
		return code
	}
	done = true
	return 0
}

func (p *portal) modify(ctx context.Context, s session, v *saved, op string, a action) int {
	switch op {
	case "restore", "restore-version", "purge":
		if len(a.ID) != 48 || !objectRE.MatchString(a.ID) {
			return 400
		}
		if op == "purge" {
			row, ok := v.Trash[a.ID]
			if !ok {
				return 404
			}
			if c := p.remove(ctx, s, vault+"/"+a.ID, row.Folder); c != 0 {
				return c
			}
			delete(v.Trash, a.ID)
			return p.persist(s, v)
		}
		return p.restore(ctx, s, v, a.ID, a.Path, op == "restore-version")
	}
	if !valid(a.Path) {
		return 400
	}
	row, c := p.find(ctx, s, v, a.Path)
	if op == "mkdir" {
		if c == 0 {
			return 409
		}
		if c != 404 {
			return c
		}
		return p.mkdir(ctx, s, a.Path)
	}
	if c != 0 {
		return c
	}
	switch op {
	case "favorite":
		if a.Enabled == nil {
			return 400
		}
		if *a.Enabled {
			if len(v.Favorites) >= 256 {
				return 507
			}
			v.Favorites[row.Path] = true
		} else {
			delete(v.Favorites, row.Path)
		}
	case "move":
		if !valid(a.To) || strings.HasPrefix(a.To, a.Path+"/") {
			return 400
		}
		unlock, ok := reserveName(a.To)
		if !ok {
			return 503
		}
		defer unlock()
		if c := p.vacant(ctx, s, a.To); c != 0 {
			return c
		}
		if c := p.move(ctx, s, a.Path, a.To); c != 0 {
			return c
		}
		for n := range v.Favorites {
			if n == a.Path || strings.HasPrefix(n, a.Path+"/") {
				delete(v.Favorites, n)
				v.Favorites[a.To+n[len(a.Path):]] = true
			}
		}
		for key, item := range v.Versions {
			if item.Path == a.Path || strings.HasPrefix(item.Path, a.Path+"/") {
				item.Path = a.To + item.Path[len(a.Path):]
				item.Name = path.Base(item.Path)
				v.Versions[key] = item
			}
		}
	case "trash":
		_, e := p.archive(ctx, s, v, row, false)
		return e
	default:
		return 400
	}
	return p.persist(s, v)
}
func (p *portal) links(ctx context.Context, s session, v *saved, op string, a action) (obj, int) {
	const label = "TSK Drive"
	if op == "share" {
		if !valid(a.Path) || a.Days < 1 || a.Days > 30 {
			return nil, 400
		}
		item, c := p.find(ctx, s, v, a.Path)
		if c != 0 {
			return nil, c
		}
		if item.Folder {
			return nil, 400
		}
		expires := time.Now().Add(time.Duration(a.Days) * 24 * time.Hour).UnixMilli()
		code, id := p.call(ctx, s, "POST", "user/shares", obj{"name": label, "scope": 1, "paths": []string{"/" + a.Path}, "expires_at": expires}, nil)
		if code != 0 {
			return nil, code
		}
		if !objectRE.MatchString(id) {
			return nil, 502
		}
		return obj{"ok": true, "id": id, "url": p.Origin + "/s/" + id, "expires": expires / 1000}, 0
	}
	out := []obj{}
	for offset := 0; offset < 1000; offset += 100 {
		var list []struct {
			ID      string `json:"id"`
			Name    string
			Scope   int
			Paths   []string
			Expires int64 `json:"expires_at"`
		}
		if c, _ := p.call(ctx, s, "GET", "user/shares?limit=100&offset="+strconv.Itoa(offset), nil, &list); c != 0 {
			return nil, c
		}
		for _, row := range list {
			if row.Name != label || len(row.Paths) != 1 || row.Scope != 1 || !objectRE.MatchString(row.ID) || !valid(strings.TrimPrefix(row.Paths[0], "/")) {
				continue
			}
			if op == "revoke" && row.ID == a.ID {
				c, _ := p.call(ctx, s, "DELETE", "user/shares/"+row.ID, nil, nil)
				return obj{"ok": true}, c
			}
			out = append(out, obj{"id": row.ID, "path": strings.TrimPrefix(row.Paths[0], "/"), "url": p.Origin + "/s/" + row.ID, "expires": row.Expires / 1000})
		}
		if len(list) < 100 {
			break
		}
	}
	if op == "revoke" {
		return nil, 404
	}
	return obj{"items": out}, 0
}
