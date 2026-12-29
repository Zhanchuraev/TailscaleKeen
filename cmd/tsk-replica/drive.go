package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"tailscalekeen/internal/drive"
)

func driveNonce() string                    { var b [24]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }
func (v *vault) drivePath(id string) string { return filepath.Join(v.dir, "drive-"+id+".bin") }
func (v *vault) tree() (drive.Tree, bool) {
	b, e := os.ReadFile(filepath.Join(v.dir, "drive.json"))
	if os.IsNotExist(e) {
		files, err := os.ReadDir(v.dir)
		if err != nil {
			return drive.Tree{}, false
		}
		for _, it := range files {
			if strings.HasPrefix(it.Name(), "drive-") && strings.HasSuffix(it.Name(), ".bin") {
				return drive.Tree{}, false
			}
		}
		return drive.Tree{Revision: strings.Repeat("0", 48), Items: []drive.Entry{}}, true
	}
	var t drive.Tree
	ok := e == nil && len(b) < 300<<10 && json.Unmarshal(b, &t) == nil && t.Valid()
	return t, ok
}

// Under the same exclusive lock as writes. Only clean blobs after the
// authoritative index was actually read. Keep data if the index is missing.
func (v *vault) sweepDrive(items []os.DirEntry) {
	_ = os.Remove(filepath.Join(v.dir, "drive.json.part"))
	if _, e := os.Stat(filepath.Join(v.dir, "drive.json")); e != nil {
		return
	}
	t, ok := v.tree()
	if !ok {
		return
	}
	live := map[string]bool{}
	for _, it := range t.Items {
		live[it.ID] = true
	}
	for _, f := range items {
		if s, ok := strings.CutPrefix(f.Name(), "drive-"); ok && f.Type().IsRegular() {
			if id, ok := strings.CutSuffix(s, ".bin"); ok && drive.ID(id) && !live[id] {
				_ = os.Remove(v.drivePath(id))
			}
		}
	}
}
func (v *vault) privateDrive(w http.ResponseWriter, r *http.Request, action string) {
	t, ok := v.tree()
	if !ok {
		w.WriteHeader(500)
		return
	}
	var p drive.Edit
	if action == "drive" && r.Method == "POST" {
		b, e := io.ReadAll(io.LimitReader(r.Body, 4096))
		if e != nil || len(b) >= 4096 || json.Unmarshal(b, &p) != nil || p.Op == "put" || p.Op == "get" {
			w.WriteHeader(400)
			return
		}
	} else if action == "drive-put" && r.Method == "PUT" || action == "drive-get" && r.Method == "GET" {
		p.Op = strings.TrimPrefix(action, "drive-")
		p.Rev = r.Header.Get("X-Drive-Rev")
		p.ID = r.Header.Get("X-Drive-Id")
		p.Parent = r.Header.Get("X-Drive-Parent")
		p.Name, _ = url.PathUnescape(r.Header.Get("X-Drive-Name"))
	} else {
		w.WriteHeader(405)
		return
	}
	used, e := v.occupied()
	if e != nil {
		w.WriteHeader(500)
		return
	}
	if p.Op != "list" && p.Rev != t.Revision {
		w.WriteHeader(409)
		return
	}
	i := slices.IndexFunc(t.Items, func(it drive.Entry) bool { return it.ID == p.ID })
	var drop, blob string
	switch p.Op {
	case "list":
	case "get":
		if i < 0 || t.Items[i].Folder {
			w.WriteHeader(404)
			return
		}
		orig, err := os.Lstat(v.drivePath(p.ID))
		if err != nil || !orig.Mode().IsRegular() {
			w.WriteHeader(500)
			return
		}
		f, e := os.Open(v.drivePath(p.ID))
		if e != nil {
			w.WriteHeader(500)
			return
		}
		defer f.Close()
		st, e := f.Stat()
		if e != nil || !os.SameFile(orig, st) || !st.Mode().IsRegular() || st.Size() != t.Items[i].Size {
			w.WriteHeader(500)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeContent(w, r, "", st.ModTime(), f)
		return
	case "mkdir", "put":
		it := drive.Entry{ID: driveNonce(), Name: p.Name, Parent: p.Parent, Folder: p.Op == "mkdir"}
		if !it.Folder {
			if r.ContentLength < 0 || r.ContentLength > maxFile || v.quota > 0 && r.ContentLength > v.quota-used || r.Header.Get("Content-Encoding") != "" {
				w.WriteHeader(413)
				return
			}
			blob = v.drivePath(it.ID)
			it.Size = r.ContentLength
			used += it.Size
		}
		t.Items = append(t.Items, it)
	case "edit", "remove":
		if i < 0 {
			w.WriteHeader(404)
			return
		}
		if p.Op == "remove" {
			if !t.Items[i].Folder {
				drop = v.drivePath(p.ID)
				used -= t.Items[i].Size
			}
			t.Items = slices.Delete(t.Items, i, i+1)
		} else {
			t.Items[i].Name = p.Name
			t.Items[i].Parent = p.Parent
		}
	default:
		w.WriteHeader(400)
		return
	}
	if p.Op != "list" {
		t.Revision = driveNonce()
		b, e := json.Marshal(t)
		if !t.Valid() || e != nil || len(b) >= 299<<10 {
			w.WriteHeader(409)
			return
		}
		if blob != "" {
			if p.Rev == strings.Repeat("0", 48) && !v.persist(filepath.Join(v.dir, "drive.json"), drive.Tree{Revision: p.Rev, Items: []drive.Entry{}}) {
				w.WriteHeader(500)
				return
			}
			f, e := os.OpenFile(blob, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if e != nil {
				w.WriteHeader(500)
				return
			}
			n, e := io.Copy(f, io.LimitReader(r.Body, r.ContentLength+1))
			valid := e == nil && n == r.ContentLength && f.Sync() == nil
			if f.Close() != nil || !valid || !v.syncDir() {
				_ = os.Remove(blob)
				w.WriteHeader(500)
				return
			}
		}
		// persist may fail after rename. The next sweep checks the committed
		// generation before removing anything.
		if !v.persist(filepath.Join(v.dir, "drive.json"), t) {
			w.WriteHeader(500)
			return
		}
		if drop != "" && (os.Remove(drop) != nil || !v.syncDir()) {
			w.WriteHeader(500)
			return
		}
	}
	_ = json.NewEncoder(w).Encode(drive.View{Tree: t, Used: used, Quota: v.quota})
}
