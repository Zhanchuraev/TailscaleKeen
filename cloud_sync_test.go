package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tailscalekeen/internal/drive"
)

func TestCloudSyncConfig(t *testing.T) {
	s := NewService(t.TempDir())
	p, e := s.cloudPlan()
	if e != nil || p.Enabled || p.Next != 0 || p.Minutes != 60 || len(p.Paths) != 0 {
		t.Fatal("must start disabled")
	}
	if !cloudSyncPaths([]string{"Docs/Отчёт.pdf"}) || !cloudSyncPaths([]string{}) {
		t.Fatal("safe file selection")
	}
	for _, bad := range [][]string{nil, {"secret.key"}, {"../x"}, {"/etc/passwd"}, {"file/./name"}, {"a", "a"}, {"a", "x//file"}, {strings.Repeat("x", 257)}} {
		if cloudSyncPaths(bad) {
			t.Fatal("accepted invalid path")
		}
	}
	d := driveProfile{Base: "https://drive.example.org", Sealed: "test-envelope"}
	v := cloudSyncVolume(t.TempDir())
	p = cloudSyncPlan{Enabled: true, Minutes: 60, Next: 1234, Paths: []string{"test.txt"}, Folder: "USB-1234", Source: v.ID, Target: policyRevision(M{"drive": d})}
	if !p.matches(d, v) || p.matches(d, usbVolume{}) || p.matches(driveProfile{Base: d.Base, Sealed: "replaced"}, v) {
		t.Fatal("source and exact credential pin")
	}
	if e := writeJSON(s.cloudPlanFile(), p); e != nil {
		t.Fatal(e)
	}
	q, e := s.cloudPlan()
	if e != nil || p.revision(d, v) != q.revision(d, v) {
		t.Fatal("revision must survive reload")
	}
	review, e := s.cloudSyncView(q, d, v, "", 0)
	if e != nil || review["base"] != d.Base || strings.Contains(string(jsonBytes(review)), d.Sealed) {
		t.Fatal("unsafe or missing view")
	}
	// A disconnected owner can always disable a schedule without triggering a transfer.
	offline := func(q M) (M, error) {
		return s.cloudSyncWithDisk(context.Background(), q, func() usbVolume { return usbVolume{} })
	}
	pause := M{"action": "sync-save", "rev": q.revision(driveProfile{}, usbVolume{}), "confirm": true, "minutes": 60, "enabled": false, "paths": []any{"test.txt"}}
	for _, bad := range []M{{"action": "sync-run", "confirm": true, "rev": "stale"}, {"action": "sync-view", "offset": -1}, {"action": "sync-view", "path": "../escape"}, {"action": "sync-view", "auth": true}} {
		if _, e := offline(bad); e == nil {
			t.Fatal("invalid command")
		}
	}
	s.hub.mirror.Lock()
	_, e = offline(pause)
	s.hub.mirror.Unlock()
	if e == nil {
		t.Fatal("busy gate")
	}
	out, e := offline(pause)
	if e != nil || out["enabled"] != false || out["next"] != int64(0) {
		t.Fatal("offline pause", e)
	}
	if _, e := offline(pause); e == nil {
		t.Fatal("stale revision")
	}
}

func TestCloudSyncUSBGuards(t *testing.T) {
	v := cloudSyncVolume(t.TempDir())
	if v.ID == "" {
		t.Fatal("missing source identity")
	}
	usbTestWrite(t, v.root, "Docs/report.txt", "old bytes")
	outside := t.TempDir()
	usbTestWrite(t, outside, "test.txt", "external selection")
	if os.Symlink(outside, filepath.Join(v.root, "elsewhere")) != nil || os.Link(filepath.Join(outside, "test.txt"), filepath.Join(v.root, "hardlink")) != nil {
		t.Fatal("unsafe input fixture")
	}
	for _, p := range []string{"Docs", "elsewhere/test.txt", "hardlink", "../test.txt", "/etc/passwd"} {
		if f, _, _ := cloudSyncFile(v, p); f != nil {
			f.Close()
			t.Fatalf("invalid source %q opened", p)
		}
	}
	name := "Docs/report.txt"
	f, st, stamp := cloudSyncFile(v, name)
	if f == nil {
		t.Fatal("normal file")
	}
	defer f.Close()
	rdr := &cloudReader{f: f, v: v, name: name, stamp: stamp, left: st.Size}
	if e := os.Rename(filepath.Join(v.root, name), filepath.Join(v.root, "previous")); e != nil {
		t.Fatal(e)
	}
	usbTestWrite(t, v.root, name, "new bytes")
	if _, e := io.ReadAll(rdr); e == nil || !rdr.changed.Load() {
		t.Fatal("accepted replacement during transfer")
	}
	label := cloudSyncLabel(strings.Repeat("д", 105)+".jpg", stamp, 1700000000)
	if !drive.Name(label) || !strings.HasSuffix(label, ".jpg") {
		t.Fatal("invalid UTF8 label")
	}
}

func TestCloudSyncPrivateVersioning(t *testing.T) {
	v := cloudSyncVolume(t.TempDir())
	name := "Фото/Резерв.txt"
	usbTestWrite(t, v.root, name, "one")
	p := cloudSyncPlan{Folder: "USB-fixture", Copies: map[string]cloudSyncRecord{}}
	remote := drive.View{Tree: drive.Tree{Revision: randHex(24), Items: []drive.Entry{}}}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pwd, ok := r.BasicAuth()
		if !ok || user != "publisher" || pwd != "test" || !strings.HasPrefix(r.URL.Path, "/tsk-publish/") {
			t.Error("wrong credentials or URL")
			w.WriteHeader(403)
			return
		}
		w.Header().Set("X-Replica-Protocol", "2")
		item := drive.Entry{ID: randHex(24)}
		switch r.Header.Get("X-Replica-Action") {
		case "drive":
			var edit drive.Edit
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&edit) != nil || edit.Op != "mkdir" || edit.Rev != remote.Revision || edit.Name != "USB-fixture" {
				t.Error("bad folder")
				w.WriteHeader(409)
				return
			}
			item.Name, item.Folder = edit.Name, true
		case "drive-put":
			if r.Method != "PUT" || r.Header.Get("X-Drive-Rev") != remote.Revision || r.Header.Get("X-Drive-Parent") != remote.Items[0].ID {
				t.Error("bad upload")
				w.WriteHeader(409)
				return
			}
			item.Name, _ = url.PathUnescape(r.Header.Get("X-Drive-Name"))
			item.Parent = remote.Items[0].ID
			data, e := io.ReadAll(r.Body)
			if e != nil || int64(len(data)) != r.ContentLength || string(data) != "one" && string(data) != "two!" {
				t.Error("corrupt upload")
				w.WriteHeader(400)
				return
			}
			item.Size = r.ContentLength
		default:
			t.Error("unexpected request")
			w.WriteHeader(405)
			return
		}
		remote.Revision = randHex(24)
		remote.Items = append(remote.Items, item)
		json.NewEncoder(w).Encode(remote)
	}))
	defer server.Close()
	c := cloudSink{ctx: context.Background(), base: server.URL, secret: "test", client: server.Client(), view: remote}
	if c.folder(&p) != "" || !drive.ID(p.Parent) {
		t.Fatal("folder creation")
	}
	if c.put(v, &p, name) != "ok" || c.put(v, &p, name) != "unchanged" {
		t.Fatal("expected one upload")
	}
	old := p.Copies[name]
	usbTestWrite(t, v.root, name, "two!")
	if c.put(v, &p, name) != "ok" || len(c.view.Items) != 3 || old.ID == p.Copies[name].ID || c.view.Items[1].ID != old.ID {
		t.Fatal("versioning")
	}
	c.view.Items[2].ID = randHex(24)
	if c.put(v, &p, name) != "conflict" {
		t.Fatal("remote replacement ignored")
	}
	c.view.Items[0].ID = randHex(24)
	if c.folder(&p) != "conflict" {
		t.Fatal("remote folder replacement ignored")
	}
}
