package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func scheduledSnapshot() M {
	return M{"self": M{"ID": "offsite-test"}, "online": true, "backend_state": "Running", "prefs": M{
		"Hostname": "edge", "ControlURL": "https://controller.example", "NetfilterMode": float64(2),
		"CorpDNS": true, "RouteAll": true, "NoSNAT": false, "NoStatefulFiltering": false, "ShieldsUp": false,
		"RunSSH": false, "RunWebClient": false, "AdvertiseRoutes": []any{"192.168.10.0/24", "0.0.0.0/0", "::/0"},
		"PrivateNodeKey": "never-export-me"}}
}

func TestStoreScheduleAccess(t *testing.T) {
	req := httptest.NewRequest("POST", "/api/backup-schedule", nil)
	for _, role := range []string{"owner", "admin", "viewer", ""} {
		sess := Session{role: role}
		if sess.allowed(req) != (role == "owner") {
			t.Fatal("unexpected permission", role)
		}
	}
	s := NewService(t.TempDir())
	now := time.Date(2026, 1, 1, 1, 15, 0, 0, time.UTC)
	if r, e := s.checkStoreSchedule(t.Context(), M{"op": "tick"}, now); r != nil || e != nil {
		t.Fatal("ran while off")
	}
	if _, e := s.backupSchedule(t.Context(), M{"op": "tick"}); e == nil {
		t.Fatal("external trigger accepted")
	}
	cfg := &storeSchedule{URL: "https://dav.example/backups/", User: "offsite-user", Password: "offsite-password", Passphrase: "portable archive secret", Days: 14, UTC: "01:30", Realm: monitorRealm(scheduledSnapshot()), Attempt: now.Unix()}
	if cfg.next() != now.Add(15*time.Minute).Unix() {
		t.Fatal("wrong UTC slot")
	}
	cfg.Attempt = cfg.next()
	if cfg.next() != now.Add(24*time.Hour+15*time.Minute).Unix() {
		t.Fatal("same slot repeated")
	}
	if err := s.saveStoreSchedule(cfg); err != nil {
		t.Fatal(err)
	}
	st, e := os.Stat(s.storeSchedulePath())
	if e != nil || st.Mode().Perm() != 0600 {
		t.Fatal("file permissions")
	}
	c, rev, e := s.loadStoreSchedule()
	if e != nil || !netEqual(c, cfg) {
		t.Fatal("round trip")
	}
	data, _ := os.ReadFile(s.storeSchedulePath())
	summary := storeScheduleStatus(c, rev, c.Realm, false)
	for _, secret := range []string{cfg.URL, cfg.User, cfg.Password, cfg.Passphrase} {
		if bytes.Contains(data, []byte(secret)) || strings.Contains(string(jsonBytes(summary)), secret) {
			t.Fatal("leaked credential")
		}
	}
	if r, e := s.checkStoreSchedule(t.Context(), M{"op": "tick"}, now.Add(time.Hour)); r != nil || e != nil {
		t.Fatal("attempt after restart")
	}
	if _, e := s.backupSchedule(t.Context(), M{"op": "stop", "revision": rev}); e == nil {
		t.Fatal("missing confirmation")
	}
	if _, e := s.backupSchedule(t.Context(), M{"op": "stop", "revision": "off", "confirmed": true}); e == nil {
		t.Fatal("stale revision")
	}
	if e := os.WriteFile(s.storeSchedulePath(), []byte("corrupt"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, _, e := s.loadStoreSchedule(); e == nil {
		t.Fatal("corrupt schedule accepted")
	}
	if _, e := s.backupSchedule(t.Context(), M{"op": "stop", "revision": rev, "confirmed": true}); e == nil {
		t.Fatal("removed changed schedule")
	}
	_, bad, _ := s.loadStoreSchedule()
	if _, e := s.backupSchedule(t.Context(), M{"op": "stop", "revision": bad, "confirmed": true}); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(s.storeSchedulePath()); !os.IsNotExist(e) {
		t.Fatal("credentials left after disable")
	}
}

func TestStoreScheduleRetentionAndReplacement(t *testing.T) {
	// Empty folder with one manual backup invisible to automatic retention.
	files := map[string][]byte{storeTestFile: []byte("manual")}
	var mu sync.Mutex
	var badRead, weak bool
	var deleted int
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		id := strings.TrimPrefix(r.URL.Path, "/backups/")
		switch r.Method {
		case "PROPFIND":
			w.WriteHeader(207)
			io.WriteString(w, "<multistatus xmlns=\"DAV:\"><response><href>/backups/"+storeTestFile+"</href></response></multistatus>")
		case "PUT":
			if files[id] != nil || r.Header.Get("If-None-Match") != "*" {
				w.WriteHeader(412)
				return
			}
			files[id], _ = io.ReadAll(r.Body)
			w.WriteHeader(201)
		case "GET":
			if files[id] == nil {
				w.WriteHeader(404)
				return
			}
			tag := "\"original\""
			if weak {
				tag = "W/" + tag
			}
			w.Header().Set("ETag", tag)
			if badRead {
				io.WriteString(w, "damaged")
				return
			}
			w.Write(files[id])
		case "DELETE":
			if id == storeTestFile || weak || badRead || r.Header.Get("If-Match") != "\"original\"" {
				t.Error("unsafe delete")
				w.WriteHeader(412)
				return
			}
			deleted++
			delete(files, id)
			w.WriteHeader(204)
		default:
			w.WriteHeader(405)
		}
	}))
	defer server.Close()
	now := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	snap := scheduledSnapshot()
	if !scheduleReady(snap) {
		t.Fatal("missing test profile")
	}
	c := &storeSchedule{Realm: monitorRealm(snap), Days: 1, Passphrase: "portable test archive"}
	dav := &backupDAV{t.Context(), server.Client(), server.URL + "/backups/", "tester", "test"}
	defer dav.close()
	if got := c.writeDAV(dav, snap, now); got != "" || len(c.Receipts) != 1 {
		t.Fatal(got)
	}
	first := c.Receipts[0].File
	mu.Lock()
	blob := bytes.Clone(files[first])
	badRead = true
	mu.Unlock()
	recovered, e := storeOpen(c.Passphrase, first, blob)
	if e != nil || bytes.Contains(jsonBytes(recovered), []byte("never-export-me")) || bytes.Contains(jsonBytes(recovered), []byte("0.0.0.0/0")) {
		t.Fatal("unexpected archive")
	}
	svc := NewService(t.TempDir())
	fakeReadClient(t, svc)
	imported, e := svc.importBackup(recovered)
	if e != nil || !netEqual(gm(imported, "settings"), gm(recovered, "settings")) {
		t.Fatal("replacement import", e)
	}
	if _, e := svc.getBackup(gs(imported, "id")); e != nil {
		t.Fatal("replacement archive", e)
	}
	if got := c.writeDAV(dav, snap, now.Add(25*time.Hour)); got != "verify" || c.Verified != now.Unix() {
		t.Fatal("damaged archive marked valid", got)
	}
	mu.Lock()
	badRead = false
	weak = true
	mu.Unlock()
	if got := c.writeDAV(dav, snap, now.Add(26*time.Hour)); got != "cleanup" {
		t.Fatal("weak ETag accepted", got)
	}
	mu.Lock()
	weak = false
	files[first] = []byte("unrelated replacement")
	mu.Unlock()
	if dav.prune(c.Receipts[0]) {
		t.Fatal("deleted modified object")
	}
	mu.Lock()
	files[first] = blob
	mu.Unlock()
	if got := c.writeDAV(dav, snap, now.Add(27*time.Hour)); got != "" {
		t.Fatal(got)
	}
	mu.Lock()
	defer mu.Unlock()
	if files[first] != nil || deleted != 1 || string(files[storeTestFile]) != "manual" || len(c.Receipts) != 2 {
		t.Fatal("wrong retention")
	}
	other := scheduledSnapshot()
	gm(other, "self")["ID"] = "other"
	if c.run(context.Background(), other, now) != "profile" {
		t.Fatal("wrong network accepted")
	}
	delete(gm(other, "prefs"), "AdvertiseRoutes")
	if scheduleReady(other) {
		t.Fatal("partial settings accepted")
	}
}
