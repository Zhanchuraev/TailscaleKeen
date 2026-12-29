package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

func lifetime(days int) int64 {
	if days == 0 {
		return 0
	}
	return time.Now().Unix() + int64(days)*86400
}
func (m record) expired() bool { return m.Until != 0 && m.Until <= time.Now().Unix() }
func (m record) validCatalog() bool {
	if m.Members == "" || m.Generation != "" || m.Size != 0 || digest(m.Members) != m.Digest {
		return false
	}
	items := strings.Split(m.Members, ",")
	if len(items) < 2 || len(items) > 16 {
		return false
	}
	for _, item := range items {
		id, binding, _ := strings.Cut(item, ".")
		if !objectID.MatchString(id) || !objectHash.MatchString(binding) {
			return false
		}
	}
	return true
}
func (v *vault) member(cat record, id string) (record, bool) {
	if !objectID.MatchString(id) || cat.hidden() {
		return record{}, false
	}
	m, ok := v.read(id)
	return m, ok && !m.hidden() && m.Generation != "" && strings.Contains(","+cat.Members+",", ","+id+"."+digest(m.Password)+",")
}
func (v *vault) showCatalog(w http.ResponseWriter, r *http.Request, cat record) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Replica-Catalog", "1")
	nonce := browsePolicy(w)
	if r.Method == "HEAD" {
		return
	}
	fmt.Fprintf(w, `<!doctype html><html lang="ru"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>%s</title><style>:root{color-scheme:light dark}body{font:16px/1.5 system-ui;max-width:44rem;margin:6vh auto;padding:0 1rem;overflow-wrap:anywhere}a{display:block;color:#076ea5;padding:1rem 0;border-bottom:1px solid #879aaa55}small{opacity:.8;margin-left:1em}@media(prefers-color-scheme:dark){a{color:#86caff}}</style><h1>%s</h1>`, html.EscapeString(cat.Name), html.EscapeString(cat.Name))
	browseTools(w)
	count := 0
	for _, item := range strings.Split(cat.Members, ",") {
		id, _, _ := strings.Cut(item, ".")
		if m, ok := v.member(cat, id); ok {
			fmt.Fprintf(w, `<a href="?folder=%s&amp;browse=1"><bdi>%s</bdi><small>%d Б</small></a>`, id, html.EscapeString(strings.TrimSuffix(m.Name, ".zip")), m.Size)
			count++
		}
	}
	if count == 0 {
		fmt.Fprint(w, "Нет доступных папок.")
	}
	finishBrowse(w, nonce)
}

// All publisher operations run under the same exclusive lock as uploads and cleanup.
func (v *vault) manage(w http.ResponseWriter, r *http.Request, id, action string) {
	w.Header().Set("Content-Type", "application/json")
	if action == "drive" || action == "drive-put" || action == "drive-get" {
		v.privateDrive(w, r, action)
		return
	}
	if r.Method == "POST" && action == "delta" && r.Header.Get("X-Replica-Delta") == "1" {
		v.upload(w, r, id)
		return
	}
	if r.Method == "GET" && action == "health" {
		items, e := os.ReadDir(v.dir)
		if e != nil {
			w.WriteHeader(500)
			return
		}
		var bytes int64
		var files, folders, catalogs int
		for _, item := range items {
			key, ok := strings.CutSuffix(item.Name(), ".json")
			if !ok || !objectID.MatchString(key) {
				continue
			}
			m, ok := v.read(key)
			if !ok || m.hidden() {
				continue
			}
			switch {
			case m.Members != "":
				catalogs++
			case m.Generation != "":
				folders++
			default:
				files++
			}
			bytes += m.Size
		}
		used, err := v.occupied()
		if err != nil {
			w.WriteHeader(500)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"version": "12.5", "used": used, "quota": v.quota, "files": files, "folders": folders, "catalogs": catalogs, "bytes": bytes, "maxBytes": int64(maxFile)})
		return
	}
	m, ok := v.read(id)
	if action == "cloud" {
		v.cloud(w, r, id, m, ok)
		return
	}
	if ok && m.hidden() {
		w.WriteHeader(404)
		return
	}
	if r.Method == "GET" && action == "manifest" {
		if !ok || m.expired() || m.Generation == "" || r.Header.Get("If-Match") != `"`+m.Digest+`"` || !same(r.Header.Get("X-Replica-Access"), m.Password) {
			w.WriteHeader(412)
			return
		}
		f, valid := v.open(id, m)
		if !valid {
			w.WriteHeader(409)
			return
		}
		defer v.release(f)
		z := readSnapshot(f, m.Size)
		if z == nil {
			w.WriteHeader(409)
			return
		}
		stamps := []string{}
		for _, x := range z.File {
			if objectHash.MatchString(x.Comment) {
				stamps = append(stamps, x.Comment)
			}
		}
		json.NewEncoder(w).Encode(stamps)
		return
	}
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	var p struct {
		Days         *int
		Name, Access string
		IDs          []string
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil || p.Days == nil || *p.Days < 0 || *p.Days > 30 {
		w.WriteHeader(400)
		return
	}
	base := filepath.Join(v.dir, id+".json")
	switch action {
	case "renew":
		if !ok || m.expired() {
			w.WriteHeader(404)
			return
		}
	case "catalog":
		if _, err := os.Lstat(base); !os.IsNotExist(err) {
			w.WriteHeader(409)
			return
		}
		if len(p.IDs) < 2 || len(p.IDs) > 16 || !objectHash.MatchString(p.Access) || strings.TrimSpace(p.Name) == "" || utf8.RuneCountInString(p.Name) > 80 || strings.ContainsAny(p.Name, "/\\") || strings.IndexFunc(p.Name, unicode.IsControl) >= 0 {
			w.WriteHeader(400)
			return
		}
		seen := map[string]bool{}
		var members []string
		for _, key := range p.IDs {
			if !objectID.MatchString(key) || seen[key] {
				w.WriteHeader(400)
				return
			}
			folder, exists := v.read(key)
			if !exists || folder.hidden() || folder.Generation == "" {
				w.WriteHeader(409)
				return
			}
			seen[key] = true
			members = append(members, key+"."+digest(folder.Password))
		}
		m = record{Name: p.Name, Password: p.Access, Members: strings.Join(members, ",")}
		m.Digest = digest(m.Members)
	default:
		w.WriteHeader(400)
		return
	}
	m.Until = lifetime(*p.Days)
	f, err := os.OpenFile(base+".part", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		w.WriteHeader(500)
		return
	}
	defer os.Remove(base + ".part")
	good := json.NewEncoder(f).Encode(m) == nil && f.Sync() == nil
	if f.Close() != nil || !good {
		w.WriteHeader(500)
		return
	}
	v.gate.Lock()
	defer v.gate.Unlock()
	if r.Context().Err() != nil || os.Rename(base+".part", base) != nil || !v.syncDir() {
		w.WriteHeader(500)
		return
	}
	if action == "renew" {
		for f, key := range v.active {
			if key == id || strings.HasPrefix(key, id+"/") || strings.HasSuffix(key, "/"+id) {
				f.Close()
				delete(v.active, f)
			}
		}
	}
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "until": m.Until})
}

// The incoming ZIP describes the complete new tree. A reference can reuse
// only an entry of the previous generation with the same name and stamp.
func (v *vault) merge(w http.ResponseWriter, r *http.Request, id string, m record, out io.Writer) (int64, error) {
	old, ok := v.open(id, m)
	if !ok {
		return 0, io.ErrUnexpectedEOF
	}
	defer v.release(old)
	src := readSnapshot(old, m.Size)
	if src == nil {
		return 0, io.ErrUnexpectedEOF
	}
	previous := map[string]*zip.File{}
	for _, f := range src.File {
		if objectHash.MatchString(f.Comment) {
			previous[f.Name] = f
		}
	}
	temp := filepath.Join(v.dir, id+".delta.part")
	f, e := os.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if e != nil {
		return 0, e
	}
	defer os.Remove(temp)
	defer f.Close()
	h := sha256.New()
	n, e := io.Copy(io.MultiWriter(f, h), io.LimitReader(r.Body, r.ContentLength+1))
	if e != nil || n != r.ContentLength {
		return 0, io.ErrUnexpectedEOF
	}
	patch := readSnapshot(f, n)
	if patch == nil {
		return 0, io.ErrUnexpectedEOF
	}
	if src.File[0].Name != patch.File[0].Name {
		return 0, io.ErrUnexpectedEOF
	}
	counter := &boundedOutput{out: out}
	z := zip.NewWriter(counter)
	seen := map[string]bool{}
	for _, x := range patch.File {
		if seen[x.Name] || r.Context().Err() != nil {
			return 0, io.ErrUnexpectedEOF
		}
		seen[x.Name] = true
		if stamp, ref := strings.CutPrefix(x.Comment, "ref:"); ref {
			prev := previous[x.Name]
			if prev == nil || stamp != prev.Comment || x.UncompressedSize64 != 0 {
				return 0, io.ErrUnexpectedEOF
			}
			x = prev
		} else if !objectHash.MatchString(x.Comment) {
			return 0, io.ErrUnexpectedEOF
		}
		dst, e := z.CreateHeader(&zip.FileHeader{Name: x.Name, Comment: x.Comment, Method: zip.Store, Modified: x.Modified.UTC()})
		if e != nil {
			return 0, e
		}
		if strings.HasSuffix(x.Name, "/") {
			continue
		}
		reader, e := x.Open()
		if e != nil {
			return 0, e
		}
		count, e := io.Copy(dst, reader)
		if reader.Close() != nil || e != nil || uint64(count) != x.UncompressedSize64 {
			return 0, io.ErrUnexpectedEOF
		}
	}
	if e = z.Close(); e != nil {
		return 0, e
	}
	w.Header().Set("X-Replica-Transfer", fmt.Sprintf("%x", h.Sum(nil)))
	w.Header().Set("X-Replica-Wire-Size", strconv.FormatInt(n, 10))
	return counter.n, nil
}

type boundedOutput struct {
	out io.Writer
	n   int64
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	if b.n+int64(len(p)) > maxFile {
		return 0, io.ErrShortWrite
	}
	n, e := b.out.Write(p)
	b.n += int64(n)
	return n, e
}
