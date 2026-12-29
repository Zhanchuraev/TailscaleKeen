// tsk-replica is an optional, independent file store behind a TLS reverse proxy.
// There is no panel login, list API, outbound access or remote command interface.
package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const maxFile = 64 << 30

var objectID = regexp.MustCompile("^[0-9a-f]{48}$")
var objectHash = regexp.MustCompile("^[0-9a-f]{64}$")

type record struct {
	Accounts               string          `json:",omitempty"`
	TrashUntil             int64           `json:",omitempty"`
	Keep                   bool            `json:",omitempty"`
	Previous               savedGeneration `json:",omitzero"`
	Password, Digest, Name string
	Size, Until            int64
	Members                string `json:",omitempty"`
	Generation             string `json:",omitempty"`
}
type vault struct {
	dir, secret string
	quota       int64
	mu          sync.Mutex
	readers     chan struct{}
	gate        sync.Mutex
	active      map[*os.File]string
}

func digest(raw string) string { h := sha256.Sum256([]byte(raw)); return hex.EncodeToString(h[:]) }
func same(a, b string) bool    { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
func (v *vault) read(id string) (record, bool) {
	var m record
	var required struct{ Until *int64 }
	b, e := os.ReadFile(filepath.Join(v.dir, id+".json"))
	ok := e == nil && json.Unmarshal(b, &required) == nil && required.Until != nil && json.Unmarshal(b, &m) == nil && objectHash.MatchString(m.Password) && objectHash.MatchString(m.Digest) && m.Until >= 0 && (m.Size > 0 && m.Members == "" || m.validCatalog()) && m.Size <= maxFile && (m.Generation == "" || objectID.MatchString(m.Generation))
	return m, ok && m.validHistory()
}
func (v *vault) syncDir() bool {
	if runtime.GOOS == "windows" {
		return true
	}
	d, err := os.Open(v.dir)
	if err != nil {
		return false
	}
	defer d.Close()
	return d.Sync() == nil
}

// Serialize only the short open/revoke step. A concurrent upload should not
// prevent downloading other files. Unlink alone does not stop open readers.
func (v *vault) remove(id string) bool {
	v.gate.Lock()
	defer v.gate.Unlock()
	for f, key := range v.active {
		if key == id || strings.HasSuffix(key, "/"+id) || strings.HasPrefix(key, id+"/") {
			f.Close()
			delete(v.active, f)
		}
	}
	files := []string{".json", ".bin", ".json.part", ".usage", ".usage.part"}
	if m, ok := v.read(id); ok && m.Generation != "" {
		files = append(files, "."+m.Generation+".bin")
		if m.Previous.Generation != "" {
			files = append(files, "."+m.Previous.Generation+".bin")
		}
	}
	for _, s := range files {
		if e := os.Remove(filepath.Join(v.dir, id+s)); e != nil && !os.IsNotExist(e) {
			return false
		}
	}
	return v.syncDir()
}

func (v *vault) open(id string, m record) (*os.File, bool) {
	v.gate.Lock()
	defer v.gate.Unlock()
	// The same ID could have been removed and re-published since auth.
	if now, ok := v.read(id); !ok || now != m || m.hidden() {
		return nil, false
	}
	name := filepath.Join(v.dir, m.binary(id))
	st, e := os.Lstat(name)
	if e != nil || !st.Mode().IsRegular() {
		return nil, false
	}
	f, e := os.Open(name)
	if e != nil {
		return nil, false
	}
	info, e := f.Stat()
	if e != nil || !os.SameFile(info, st) {
		f.Close()
		return nil, false
	}
	if v.active == nil {
		v.active = make(map[*os.File]string)
	}
	v.active[f] = id
	return f, true
}

func (v *vault) release(f *os.File) {
	v.gate.Lock()
	defer v.gate.Unlock()
	delete(v.active, f)
	f.Close()
}
func (v *vault) purge() {
	v.mu.Lock()
	defer v.mu.Unlock()
	items, err := os.ReadDir(v.dir)
	if err != nil {
		return
	}
	v.sweepDrive(items)
	for _, f := range items {
		if !f.Type().IsRegular() {
			continue
		}
		id, suffix, ok := strings.Cut(f.Name(), ".")
		if !ok || !objectID.MatchString(id) {
			continue
		}
		if part, ok := strings.CutSuffix(suffix, ".bin"); ok && objectID.MatchString(part) {
			m, valid := v.read(id)
			_, err := os.Lstat(filepath.Join(v.dir, id+".json"))
			if os.IsNotExist(err) || valid && m.Generation != part && m.Previous.Generation != part {
				_ = os.Remove(filepath.Join(v.dir, f.Name()))
			}
			continue
		}
		switch suffix {
		case "json":
			if m, valid := v.read(id); valid && (m.expired() || m.TrashUntil != 0 && m.TrashUntil <= time.Now().Unix()) {
				v.remove(id)
			}
		case "usage.part":
			// Quota debits run under gate, independently of uploads.
			v.gate.Lock()
			_ = os.Remove(filepath.Join(v.dir, f.Name()))
			v.gate.Unlock()
		case "json.part", "delta.part":
			// Exclusive writer lock: no active upload can own this part.
			_ = os.Remove(filepath.Join(v.dir, f.Name()))
		case "bin":
			// Interrupted PUT or DELETE. Never discard data on an I/O
			// failure reading the directory or metadata.
			if _, err := os.Lstat(filepath.Join(v.dir, id+".json")); os.IsNotExist(err) {
				v.remove(id)
			}
		}
	}
}
func (v *vault) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Referrer-Policy", "no-referrer")
	path, id, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if !ok || !objectID.MatchString(id) || r.URL.RawQuery != "" && path != "tsk-download" || r.URL.RawPath != "" || r.URL.ForceQuery {
		w.WriteHeader(404)
		return
	}
	user, secret, _ := r.BasicAuth()
	if path == "tsk-publish" {
		if !same(digest(secret), digest(v.secret)) || user != "publisher" || len(v.secret) < 32 {
			w.WriteHeader(403)
			return
		}
		w.Header().Set("X-Replica-Protocol", "2")
		if r.Method == "HEAD" && r.Header.Get("X-Replica-Folder") == "1" {
			w.Header().Set("X-Replica-Folder", "1")
			w.WriteHeader(204)
			return
		}
		if !v.mu.TryLock() {
			w.WriteHeader(409)
			return
		}
		defer v.mu.Unlock()
		if action := r.Header.Get("X-Replica-Action"); action != "" {
			v.manage(w, r, id, action)
			return
		}
		if r.Method == "DELETE" {
			if v.remove(id) {
				w.WriteHeader(204)
			} else {
				w.WriteHeader(500)
			}
			return
		}
		if r.Method != "PUT" {
			w.WriteHeader(405)
			return
		}
		v.upload(w, r, id)
		return
	}
	if path != "tsk-download" || r.Method != "GET" && r.Method != "HEAD" {
		w.WriteHeader(404)
		return
	}
	m, ok := v.read(id)
	if !ok || m.hidden() {
		w.WriteHeader(404)
		return
	}
	if !same(digest(secret), m.Password) || user != "file" {
		var guest account
		if users, valid := m.accounts(); valid {
			for _, u := range users {
				if same(digest(secret), u.Key) && user == u.Name {
					guest = u
				}
			}
		}
		if guest.Name == "" {
			w.Header().Set("WWW-Authenticate", `Basic realm="File"`)
			w.WriteHeader(401)
			return
		}
		if r.Method == "GET" && r.URL.RawQuery != "browse=1" && !(m.Members != "" && strings.HasSuffix(r.URL.RawQuery, "&browse=1")) {
			w = &metered{ResponseWriter: w, v: v, id: id, user: guest}
		}
	}
	select {
	case v.readers <- struct{}{}:
		defer func() { <-v.readers }()
	default:
		w.WriteHeader(429)
		return
	}
	var parent string
	var cat record
	if m.Members != "" {
		if r.URL.RawQuery == "browse=1" {
			v.showCatalog(w, r, m)
			return
		}
		key, q, ok := strings.Cut(r.URL.RawQuery, "&")
		target, has := strings.CutPrefix(key, "folder=")
		folder, valid := v.member(m, target)
		if !ok || !has || !valid || q == "" {
			w.WriteHeader(404)
			return
		}
		parent, cat, id, m = id, m, target, folder
		if q == "zip=1" {
			q = ""
		}
		r.URL.RawQuery = q
	}
	f, valid := v.open(id, m)
	if !valid {
		w.WriteHeader(404)
		return
	}
	defer v.release(f)
	until := m.Until
	if parent != "" {
		v.gate.Lock()
		cur, ok := v.read(parent)
		if !ok || cur != cat || cur.hidden() {
			v.gate.Unlock()
			w.WriteHeader(404)
			return
		}
		v.active[f] = id + "/" + parent
		v.gate.Unlock()
		if cat.Until != 0 && (until == 0 || cat.Until < until) {
			until = cat.Until
		}
	}
	if until != 0 {
		deadline := time.Unix(until, 0)
		expire := time.AfterFunc(time.Until(deadline), func() { f.Close() })
		defer expire.Stop()
		if time.Until(deadline) < time.Hour {
			_ = http.NewResponseController(w).SetWriteDeadline(deadline)
		}
	}
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() != m.Size {
		w.WriteHeader(409)
		return
	}
	if r.URL.RawQuery != "" {
		if m.Generation == "" {
			w.WriteHeader(404)
			return
		}
		prefix := ""
		if parent != "" {
			prefix = "folder=" + id + "&"
		}
		serveSnapshot(w, r, m, f, prefix)
		return
	}
	if m.Generation != "" {
		w.Header().Set("X-Replica-Folder", "1")
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": m.Name}))
	w.Header().Set("ETag", `"`+m.Digest+`"`)
	http.ServeContent(w, r, "download.bin", st.ModTime(), f)
}
func (v *vault) upload(w http.ResponseWriter, r *http.Request, id string) {
	pass := r.Header.Get("X-Replica-Access")
	days, e := strconv.Atoi(r.Header.Get("X-Replica-Days"))
	if !objectHash.MatchString(pass) || days < 0 || days == 0 && r.Header.Get("X-Replica-Protocol") != "2" || days > 30 || e != nil || r.ContentLength <= 0 || r.ContentLength > maxFile {
		w.WriteHeader(400)
		return
	}
	base := filepath.Join(v.dir, id)
	folder := r.Header.Get("X-Replica-Folder") == "1"
	match := r.Header.Get("If-Match")
	var previous record
	if match != "" {
		m, ok := v.read(id)
		if !folder || !ok || m.Generation == "" || match != `"`+m.Digest+`"` || m.hidden() || !same(m.Password, pass) {
			w.WriteHeader(412)
			return
		}
		previous = m
	} else if _, e := os.Lstat(base + ".json"); !os.IsNotExist(e) {
		w.WriteHeader(409)
		return
	}
	delta := r.Header.Get("X-Replica-Delta")
	if delta != "" && (delta != "1" || match == "" || !folder) {
		w.WriteHeader(400)
		return
	}
	available := int64(maxFile)
	if v.quota > 0 {
		used, err := v.occupied()
		if err != nil || v.quota-used < r.ContentLength {
			w.WriteHeader(507)
			return
		}
		if delta != "" {
			used += r.ContentLength
		}
		available = min(available, v.quota-used)
	}
	var gen string
	if folder {
		gen = newGeneration()
	}
	dest := filepath.Join(v.dir, record{Generation: gen}.binary(id))
	f, e := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if e != nil {
		w.WriteHeader(409)
		return
	}
	done := false
	defer func() {
		f.Close()
		if !done {
			_ = os.Remove(dest)
			_ = os.Remove(base + ".json.part")
		}
	}()
	h := sha256.New()
	var size int64
	if delta != "" {
		size, e = v.merge(w, r, id, previous, &budgetWriter{io.MultiWriter(f, h), available})
	} else {
		size, e = io.Copy(io.MultiWriter(f, h), io.LimitReader(r.Body, r.ContentLength+1))
		if size != r.ContentLength {
			e = io.ErrUnexpectedEOF
		}
	}
	if size <= 0 || size > maxFile || e != nil || folder && readSnapshot(f, size) == nil || f.Sync() != nil || f.Close() != nil {
		w.WriteHeader(500)
		return
	}
	name, e := url.PathUnescape(r.Header.Get("X-Replica-Name"))
	if e != nil || len(name) > 255 || name == "" || !filepath.IsLocal(name) || strings.ContainsAny(name, "/\\\r\n\x00") {
		name = "download.bin"
	}
	m := record{Password: pass, Digest: hex.EncodeToString(h.Sum(nil)), Name: name, Size: size, Until: lifetime(days), Generation: gen}
	if match != "" {
		m.Until = previous.Until
		m.Name = previous.Name
		m.Accounts, m.Keep = previous.Accounts, previous.Keep
		if m.Keep {
			m.Previous = savedGeneration{previous.Generation, previous.Digest, previous.Size}
		}
	}
	b, _ := json.Marshal(m)
	// Commit metadata only after both files are durable. Until rename
	// clients cannot observe the object, even across a process restart.
	meta, err := os.OpenFile(base+".json.part", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		w.WriteHeader(500)
		return
	}
	_, err = meta.Write(b)
	if err == nil {
		err = meta.Sync()
	}
	closeErr := meta.Close()
	v.gate.Lock()
	defer v.gate.Unlock()
	if err != nil || closeErr != nil || r.Context().Err() != nil || m.expired() || !v.syncDir() || os.Rename(base+".json.part", base+".json") != nil {
		w.WriteHeader(500)
		return
	}
	done = true
	if !v.syncDir() {
		w.WriteHeader(500)
		return
	}
	if previous.Previous.Generation != "" {
		v.discard(base + "." + previous.Previous.Generation + ".bin")
	}
	if previous.Generation != "" && !m.Keep {
		v.discard(filepath.Join(v.dir, previous.binary(id)))
	}
	if folder {
		w.Header().Set("X-Replica-Folder", "1")
	}
	w.Header().Set("X-Replica-Size", strconv.FormatInt(m.Size, 10))
	w.Header().Set("X-Replica-Digest", m.Digest)
	w.Header().Set("X-Replica-Until", strconv.FormatInt(m.Until, 10))
	w.WriteHeader(201)
}
func main() {
	v := &vault{dir: os.Getenv("TSK_DIRECTORY"), secret: os.Getenv("TSK_PUBLISH_PASSWORD"), readers: make(chan struct{}, 8)}
	if raw := os.Getenv("TSK_QUOTA_BYTES"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 1<<20 {
			log.Fatal("invalid quota")
		}
		v.quota = n
	}
	st, e := os.Stat(v.dir)
	if len(v.secret) < 32 || len(v.secret) > 128 || e != nil || !st.IsDir() || !filepath.IsAbs(v.dir) || st.Mode().Perm()&0077 != 0 {
		log.Fatal("Provide private directory and publisher password")
	}
	go func() {
		for {
			v.purge()
			time.Sleep(time.Hour)
		}
	}()
	srv := &http.Server{Addr: "127.0.0.1:18198", Handler: v, ReadHeaderTimeout: 10 * time.Second, MaxHeaderBytes: 16384, ReadTimeout: 24 * time.Hour, WriteTimeout: 24 * time.Hour, IdleTimeout: 30 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
