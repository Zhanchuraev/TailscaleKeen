package cloudportal

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

type obj = map[string]any
type userInfo struct {
	ID          int64               `json:"id"`
	Status      int                 `json:"status"`
	Name        string              `json:"username"`
	Home        string              `json:"home_dir"`
	Updated     int64               `json:"updated_at"`
	Created     int64               `json:"created_at"`
	Changed     int64               `json:"last_password_change"`
	Quota       int64               `json:"quota_size"`
	Used        int64               `json:"used_quota_size"`
	Permissions map[string][]string `json:"permissions"`
	Filters     struct {
		Web    []string `json:"web_client"`
		Denied []string `json:"denied_protocols"`
	} `json:"filters"`
}

func (u userInfo) identity() (string, string) {
	a, _ := json.Marshal([]any{u.Name, u.Home, u.ID, u.Created})
	b, _ := json.Marshal([]any{u.Updated, u.Changed})
	return fingerprint(string(a)), fingerprint(string(b))
}
func (u userInfo) sharing() bool {
	for _, v := range u.Filters.Web {
		if v == "shares-disabled" || v == "passwordless-shares-disabled" {
			return false
		}
	}
	return true
}

func (p *portal) token(ctx context.Context, user, pw string, admin bool) (string, time.Time) {
	target := api + "user/token"
	if admin {
		target = api + "token"
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", target, nil)
	req.SetBasicAuth(user, pw)
	res, e := p.client.Do(req)
	if e != nil {
		return "", time.Time{}
	}
	defer res.Body.Close()
	var t struct {
		Token   string    `json:"access_token"`
		Expires time.Time `json:"expires_at"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 16384)).Decode(&t) != nil || t.Token == "" || !t.Expires.After(time.Now()) {
		return "", time.Time{}
	}
	return t.Token, t.Expires
}
func (p *portal) account(ctx context.Context, name string) (userInfo, int) {
	var u userInfo
	if !nameRE.MatchString(name) {
		return u, 401
	}
	p.mu.Lock()
	token, exp := p.observer, p.until
	p.mu.Unlock()
	if token == "" || time.Until(exp) < time.Minute {
		token, exp = p.token(ctx, p.Observer, p.Secret, true)
		if token == "" {
			return u, 503
		}
		p.mu.Lock()
		p.observer, p.until = token, exp
		p.mu.Unlock()
	}
	code, _ := p.call(ctx, session{Token: token}, "GET", "users/"+name, nil, &u)
	if code == 401 {
		p.mu.Lock()
		p.observer = ""
		p.mu.Unlock()
		return u, 503
	}
	if code == 404 || u.Name != name || u.Status != 1 {
		return u, 401
	}
	if code != 0 {
		return u, 503
	}
	for _, f := range u.Filters.Denied {
		if f == "HTTP" {
			return u, 401
		}
	}
	return u, 0
}
func (p *portal) call(ctx context.Context, s session, method, endpoint string, body any, out any) (int, string) {
	var src io.Reader
	if body != nil {
		buf, _ := json.Marshal(body)
		src = bytes.NewReader(buf)
	}
	req, e := http.NewRequestWithContext(ctx, method, api+endpoint, src)
	if e != nil {
		return 400, ""
	}
	req.Header.Set("Authorization", "Bearer "+s.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, e := p.client.Do(req)
	if e != nil {
		return 503, ""
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return res.StatusCode, ""
	}
	if out != nil {
		b, e := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		if e != nil || len(b) >= 4<<20 || json.Unmarshal(b, out) != nil {
			return 502, ""
		}
	} else {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	}
	return 0, res.Header.Get("X-Object-ID")
}

var inline = map[string]string{".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".png": "image/png", ".webp": "image/webp", ".avif": "image/avif", ".pdf": "application/pdf", ".mp4": "video/mp4", ".mov": "video/quicktime", ".webm": "video/webm", ".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".aac": "audio/aac", ".ogg": "audio/ogg", ".wav": "audio/wav", ".flac": "audio/flac", ".txt": "text/plain", ".md": "text/plain", ".csv": "text/plain", ".json": "text/plain", ".log": "text/plain"}

func (p *portal) download(w http.ResponseWriter, r *http.Request, end, name string, s session, preview bool) {
	req, _ := http.NewRequestWithContext(r.Context(), "GET", api+end, nil)
	if s.Token != "" {
		req.Header.Set("Authorization", "Bearer "+s.Token)
	}
	for _, k := range []string{"Range", "If-Range"} {
		if q := r.Header.Get(k); q != "" {
			req.Header.Set(k, q)
		}
	}
	res, e := p.client.Do(req)
	if e != nil {
		problem(w, 503)
		return
	}
	defer res.Body.Close()
	if res.StatusCode != 200 && res.StatusCode != 206 {
		problem(w, res.StatusCode)
		return
	}
	if name == "" {
		_, attrs, _ := mime.ParseMediaType(res.Header.Get("Content-Disposition"))
		name = path.Base(attrs["filename"])
		if name == "." || name == "/" {
			name = "download"
		}
	}
	for _, k := range []string{"Content-Range", "Content-Length", "Last-Modified", "Accept-Ranges", "ETag"} {
		if v := res.Header.Get(k); v != "" {
			w.Header().Set(k, v)
		}
	}
	typ, kind := "application/octet-stream", "attachment"
	if t := inline[strings.ToLower(path.Ext(name))]; preview && t != "" {
		typ, kind = t, "inline"
	}
	w.Header().Set("Content-Type", typ)
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'self'; base-uri 'none'")
	w.Header().Set("Content-Disposition", mime.FormatMediaType(kind, map[string]string{"filename": name}))
	w.WriteHeader(res.StatusCode)
	if r.Method != "HEAD" {
		_, _ = io.Copy(w, res.Body)
	}
}
func (p *portal) put(ctx context.Context, r *http.Request, s session, name string) int {
	if r.ContentLength < 0 || r.ContentLength > 1<<40 {
		return 413
	}
	var body io.Reader = r.Body
	if r.ContentLength == 0 {
		body = nil
	}
	req, e := http.NewRequestWithContext(ctx, "POST", api+"user/files/upload?path="+url.QueryEscape("/"+name), body)
	if e != nil {
		return 400
	}
	req.ContentLength = r.ContentLength
	req.Header.Set("If-None-Match", "*")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Authorization", "Bearer "+s.Token)
	res, e := p.client.Do(req)
	if e != nil {
		return 503
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusPreconditionFailed {
		return http.StatusConflict
	}
	if res.StatusCode != 201 {
		return res.StatusCode
	}
	return 0
}
