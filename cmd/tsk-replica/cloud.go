package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Credentials are scoped to one object. Keep usage out of the generation
// metadata so a long-running upload cannot overwrite a concurrent debit.
type account struct {
	Name  string `json:"name"`
	Key   string `json:"key,omitempty"`
	Limit int64  `json:"limit"`
	Used  int64  `json:"used,omitempty"`
}
type savedGeneration struct {
	Generation, Digest string
	Size               int64
}

var accountName = regexp.MustCompile("^[A-Za-z0-9._-]{1,32}$")

func (m record) accounts() ([]account, bool) {
	var a []account
	if m.Accounts == "" {
		return []account{}, true
	}
	if json.Unmarshal([]byte(m.Accounts), &a) != nil || len(a) > 16 {
		return nil, false
	}
	for _, u := range a {
		if !objectHash.MatchString(u.Key) || u.Limit < 1 || u.Name == "file" || !accountName.MatchString(u.Name) {
			return nil, false
		}
	}
	return a, true
}
func (m record) hidden() bool { return m.TrashUntil != 0 || m.expired() }
func (m record) validHistory() bool {
	p := m.Previous
	return m.TrashUntil >= 0 && (p == (savedGeneration{}) || m.Keep && m.Generation != "" && objectID.MatchString(p.Generation) && p.Generation != m.Generation && objectHash.MatchString(p.Digest) && p.Size > 0 && p.Size <= maxFile)
}
func (v *vault) persist(path string, data any) bool {
	f, e := os.OpenFile(path+".part", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return false
	}
	defer os.Remove(path + ".part")
	ok := json.NewEncoder(f).Encode(data) == nil && f.Sync() == nil
	return f.Close() == nil && ok && os.Rename(path+".part", path) == nil && v.syncDir()
}
func (v *vault) usage(id string) (map[string]int64, bool) {
	counts := map[string]int64{}
	b, e := os.ReadFile(filepath.Join(v.dir, id+".usage"))
	if os.IsNotExist(e) {
		return counts, true
	}
	return counts, e == nil && json.Unmarshal(b, &counts) == nil && counts != nil
}

// Caller holds gate. Do not remove a binary while a reader still
// pins its blocks outside the directory quota on Unix.
func (v *vault) discard(name string) {
	for f := range v.active {
		if f.Name() == name {
			f.Close()
			delete(v.active, f)
		}
	}
	_ = os.Remove(name)
}
func (v *vault) interrupt(id string) {
	for f, key := range v.active {
		if key == id || strings.HasSuffix(key, "/"+id) || strings.HasPrefix(key, id+"/") {
			f.Close()
			delete(v.active, f)
		}
	}
}

// Reserve the entire response, including ranges, BEFORE sending any bytes.
// Interrupted downloads can consume the reservation; this is a hard budget.
type metered struct {
	http.ResponseWriter
	v             *vault
	id            string
	user          account
	sent, blocked bool
	left          int64
}

func (w *metered) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *metered) WriteHeader(status int) {
	if w.sent {
		return
	}
	w.sent = true
	if status == 200 || status == 206 {
		n, e := strconv.ParseInt(w.Header().Get("Content-Length"), 10, 64)
		w.left = n
		if e != nil || n < 0 || !w.v.charge(w.id, w.user, n) {
			w.blocked = true
			for _, h := range []string{"Content-Length", "Content-Disposition", "Content-Range", "Content-Type", "ETag"} {
				w.Header().Del(h)
			}
			status = 403
		}
	} else {
		w.left = 1 << 20
	}
	w.ResponseWriter.WriteHeader(status)
}
func (w *metered) Write(b []byte) (int, error) {
	if !w.sent {
		w.WriteHeader(200)
	}
	if w.blocked || int64(len(b)) > w.left {
		return 0, io.ErrClosedPipe
	}
	w.left -= int64(len(b))
	return w.ResponseWriter.Write(b)
}
func (v *vault) charge(id string, u account, n int64) bool {
	v.gate.Lock()
	defer v.gate.Unlock()
	m, ok := v.read(id)
	if !ok || m.hidden() {
		return false
	}
	a, ok := m.accounts()
	if !ok {
		return false
	}
	used, ok := v.usage(id)
	if !ok {
		return false
	}
	k := digest(u.Key)
	if used[k] < 0 || used[k] > u.Limit-n {
		return false
	}
	for _, x := range a {
		if x == u {
			counts := map[string]int64{}
			for _, current := range a {
				key := digest(current.Key)
				counts[key] = used[key]
			}
			counts[k] += n
			return v.persist(filepath.Join(v.dir, id+".usage"), counts)
		}
	}
	return false
}
func (v *vault) cloud(w http.ResponseWriter, r *http.Request, id string, m record, ok bool) {
	if !ok || m.expired() || m.TrashUntil != 0 && m.TrashUntil <= time.Now().Unix() {
		w.WriteHeader(404)
		return
	}
	var p struct {
		Op, Name, Key, Previous string
		Limit                   int64
	}
	if r.Method == "POST" {
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
		d.DisallowUnknownFields()
		if d.Decode(&p) != nil || d.Decode(&struct{}{}) != io.EOF || p.Op == "" {
			w.WriteHeader(400)
			return
		}
	} else if r.Method != "GET" {
		w.WriteHeader(405)
		return
	}
	users, ok := m.accounts()
	if !ok {
		w.WriteHeader(409)
		return
	}
	if m.TrashUntil != 0 && p.Op != "" && p.Op != "restore" {
		w.WriteHeader(409)
		return
	}
	pos := -1
	for i, u := range users {
		if u.Name == p.Name {
			pos = i
		}
	}
	var drop string
	switch p.Op {
	case "":
	case "trash":
		m.TrashUntil = lifetime(7)
		if m.Until != 0 && m.Until < m.TrashUntil {
			m.TrashUntil = m.Until
		}
	case "restore":
		if m.TrashUntil == 0 {
			w.WriteHeader(409)
			return
		}
		m.TrashUntil = 0
	case "keep", "forget":
		if m.Generation == "" {
			w.WriteHeader(400)
			return
		}
		m.Keep = p.Op == "keep"
		if !m.Keep {
			drop = m.Previous.Generation
			m.Previous = savedGeneration{}
		}
	case "rollback":
		old := m.Previous
		if old.Generation == "" || p.Previous != old.Digest {
			w.WriteHeader(409)
			return
		}
		f, err := os.Open(filepath.Join(v.dir, id+"."+old.Generation+".bin"))
		if err != nil {
			w.WriteHeader(409)
			return
		}
		defer f.Close()
		h := sha256.New()
		size, err := io.Copy(h, io.LimitReader(f, old.Size+1))
		if err != nil || size != old.Size || hex.EncodeToString(h.Sum(nil)) != old.Digest || readSnapshot(f, size) == nil || r.Context().Err() != nil {
			w.WriteHeader(409)
			return
		}
		m.Previous = savedGeneration{m.Generation, m.Digest, m.Size}
		m.Generation, m.Digest, m.Size = old.Generation, old.Digest, old.Size
	case "add", "limit", "remove":
		if !accountName.MatchString(p.Name) || strings.EqualFold(p.Name, "file") || p.Op != "remove" && (p.Limit < 1 || p.Limit > 1<<50) {
			w.WriteHeader(400)
			return
		}
		if p.Op == "add" {
			if pos >= 0 || !objectHash.MatchString(p.Key) || len(users) >= 16 {
				w.WriteHeader(409)
				return
			}
			users = append(users, account{Name: p.Name, Key: p.Key, Limit: p.Limit})
		} else if pos < 0 {
			w.WriteHeader(404)
			return
		} else if p.Op == "remove" {
			users = append(users[:pos], users[pos+1:]...)
		} else {
			users[pos].Limit = p.Limit
		}
		b, _ := json.Marshal(users)
		m.Accounts = string(b)
	default:
		w.WriteHeader(400)
		return
	}
	v.gate.Lock()
	counts, ok := v.usage(id)
	if ok && p.Op != "" {
		ok = r.Context().Err() == nil && !m.expired() && v.persist(filepath.Join(v.dir, id+".json"), m)
		if p.Op == "remove" || p.Op == "limit" || p.Op == "trash" || p.Op == "rollback" {
			v.interrupt(id)
		}
		if ok && drop != "" {
			v.discard(filepath.Join(v.dir, id+"."+drop+".bin"))
		}
	}
	v.gate.Unlock()
	if !ok {
		w.WriteHeader(500)
		return
	}
	for i, u := range users {
		users[i].Used = counts[digest(u.Key)]
		users[i].Key = ""
	}
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "trashUntil": m.TrashUntil, "keep": m.Keep, "previous": m.Previous.Digest, "previousBytes": m.Previous.Size, "users": users})
}

// One publisher at a time. Include trash, rollback generations, temporary
// allocations and failed uploads in the physical storage budget.
func (v *vault) occupied() (int64, error) {
	items, e := os.ReadDir(v.dir)
	if e != nil {
		return 0, e
	}
	var n int64
	for _, it := range items {
		if strings.HasSuffix(it.Name(), ".bin") {
			info, e := it.Info()
			if e != nil {
				return 0, e
			}
			n += info.Size()
		}
	}
	return n, nil
}

type budgetWriter struct {
	out  io.Writer
	left int64
}

func (b *budgetWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > b.left {
		return 0, fmt.Errorf("storage quota exceeded")
	}
	n, e := b.out.Write(p)
	b.left -= int64(n)
	return n, e
}
