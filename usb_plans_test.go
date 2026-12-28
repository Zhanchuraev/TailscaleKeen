package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUSBPlanAccessAndSchedule(t *testing.T) {
	a := testPanel(t)
	writeTestJSON(t, a.acc.path, M{"username": "fixture", "password_hash": "fixture", "members": M{
		"operator": M{"role": "admin", "password_hash": "fixture"},
		"reader":   M{"role": "viewer", "password_hash": "fixture"},
	}})
	for _, name := range []string{"fixture", "operator", "reader"} {
		token, s := a.createSession(name)
		cookie := &http.Cookie{Name: "ts_panel", Value: token}
		for _, csrf := range []string{"", s.csrf} {
			want := 403
			if csrf != "" && name == "fixture" {
				want = 200
			}
			reply := panelRequest(a, "POST", "/api/usb-manager", M{"action": "plan-list"}, cookie, csrf)
			if reply.Code != want {
				t.Fatalf("%s wanted %d got %d", name, want, reply.Code)
			}
		}
	}
	const now = 1800000000
	store := usbPlanStore{Plans: []usbPlan{
		{ID: "manual", Next: 1},
		{ID: "paused", usbPlanSpec: usbPlanSpec{Hours: 6}, Next: 2, Paused: true},
		{ID: "new", usbPlanSpec: usbPlanSpec{Hours: 1}, Next: now},
		{ID: "old", usbPlanSpec: usbPlanSpec{Hours: 1}, Next: now - 1},
	}}
	if store.due(now-2) != "" || store.due(now) != "old" {
		t.Fatal("incorrect due plan")
	}
	store.Plans[3].Paused = true
	if store.due(now) != "new" {
		t.Fatal("paused plan started")
	}
}

func TestUSBPlanReviewReadbackAndVersionRecovery(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	disks := func() ([]usbVolume, error) { return []usbVolume{v}, nil }
	usbTestWrite(t, v.root, "photos/set/image.jpg", "one")
	usbTestWrite(t, v.root, "photos/.hidden", "private")
	ctx := t.Context()
	session := &Session{role: "owner"}
	state, e := a.usbPlanAction(ctx, session, M{"action": "plan-list"}, disks)
	if e != nil || len(state["plans"].([]usbPlan)) != 0 {
		t.Fatal(state, e)
	}
	if _, e = os.Stat(a.usbPlansPath()); !os.IsNotExist(e) {
		t.Fatal("default schedule changed state")
	}
	spec := usbPlanSpec{Kind: "backup", Volume: v.ID, Label: "Photo", Hours: 6, Source: usbSnapshotSource{Volume: v.ID, Path: "photos", Directory: true}}
	prepare := func() M {
		t.Helper()
		result, e := a.usbPlanAction(ctx, session, M{"action": "plan-preview", "spec": spec, "revision": state["revision"]}, disks)
		if e != nil || result["count"] != 2 {
			t.Fatal(result, e)
		}
		return M{"action": "plan-save", "revision": state["revision"], "spec": spec, "proof": result["proof"], "confirm": true}
	}
	stale := prepare()
	usbTestWrite(t, v.root, "photos/set/image.jpg", "first version")
	if _, e = a.usbPlanAction(ctx, session, stale, disks); e == nil {
		t.Fatal("accepted a changed file")
	}
	q := prepare()
	saved, e := a.usbPlanAction(ctx, session, q, disks)
	if e != nil || saved["revision"] == state["revision"] {
		t.Fatal(saved, e)
	}
	if _, e = a.usbPlanAction(ctx, session, q, disks); e == nil {
		t.Fatal("accepted duplicate save")
	}
	current := func() usbPlanStore {
		t.Helper()
		s, e := a.readUSBPlans()
		if e != nil || len(s.Plans) != 1 {
			t.Fatal(s, e)
		}
		return s
	}
	run := func(name string) error {
		s := current()
		return a.executeUSBPlan(ctx, disks, s.Plans[0].ID, s.revision(), name, nil)
	}
	if e = run(""); e != nil {
		t.Fatal(e)
	}
	first := current().Plans[0]
	if len(first.Versions) != 1 || first.Status != "done" || first.Next-first.Last != 6*3600 {
		t.Fatalf("first copy %+v", first)
	}
	if e = run(""); e != nil || current().Plans[0].Status != "unchanged" {
		t.Fatal(e)
	}
	usbTestWrite(t, v.root, "photos/set/image.jpg", "new version")
	if e = run(""); e != nil || len(current().Plans[0].Versions) != 2 {
		t.Fatal(e)
	}
	name := first.Versions[0].Name
	if e = run(name); e != nil {
		t.Fatal(e)
	}
	copies, e := filepath.Glob(filepath.Join(v.root, "Restore-*", "set", "image.jpg"))
	if e != nil || len(copies) != 1 {
		t.Fatal(copies, e)
	}
	for path, want := range map[string]string{copies[0]: "first version", filepath.Join(v.root, "photos/set/image.jpg"): "new version"} {
		data, e := os.ReadFile(path)
		if e != nil || string(data) != want {
			t.Fatal(string(data), e)
		}
	}
	if _, e = os.Stat(filepath.Join(v.root, name, ".hidden")); !os.IsNotExist(e) {
		t.Fatal("hidden file copied")
	}
	usbTestWrite(t, v.root, name+"/set/image.jpg", "tampered")
	if e = run(name); e == nil {
		t.Fatal("accepted damaged version")
	}
	copies, e = filepath.Glob(filepath.Join(v.root, "Restore-*"))
	if e != nil || len(copies) != 1 {
		t.Fatal("partial restore published")
	}
	c := current()
	if _, e = a.usbPlanAction(ctx, session, M{"action": "plan-remove", "id": c.Plans[0].ID, "revision": c.revision(), "confirm": true}, disks); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(v.root, name)); e != nil {
		t.Fatal("removing plan deleted a version")
	}
}

func TestUSBPlanFileBackupAndGuards(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	ctx := t.Context()
	disks := func() ([]usbVolume, error) { return []usbVolume{v}, nil }
	usbTestWrite(t, v.root, "book.txt", "first")
	spec := usbPlanSpec{Kind: "backup", Label: "Books", Volume: v.ID, Source: usbSnapshotSource{Volume: v.ID, Path: "book.txt"}}
	p := usbPlan{usbPlanSpec: spec, ID: randHex(16)}
	if !p.valid() {
		t.Fatal("valid plan")
	}
	if e := a.runUSBPlan(ctx, disks, &p, "", nil, time.Now()); e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(v.root, p.Versions[0].Name, "book.txt")
	if b, e := os.ReadFile(file); e != nil || string(b) != "first" {
		t.Fatal(e)
	}
	if e := a.runUSBPlan(ctx, disks, &p, p.Versions[0].Name, nil, time.Now()); e != nil {
		t.Fatal(e)
	}
	for _, change := range []func(*usbPlanSpec){
		func(q *usbPlanSpec) { q.Path = "../bad" },
		func(q *usbPlanSpec) { q.Source.Directory = true; q.Path = "book.txt/out" },
		func(q *usbPlanSpec) { q.Label = ".hidden" },
		func(q *usbPlanSpec) { q.Hours = 2 },
		func(q *usbPlanSpec) { q.Source.Peer = "unexpected" },
		func(q *usbPlanSpec) { q.Source.Path = "path/.hidden" },
		func(q *usbPlanSpec) { q.Kind = "cleanup"; q.Days = 1 },
	} {
		bad := spec
		change(&bad)
		if bad.valid() {
			t.Fatalf("accepted %+v", bad)
		}
	}
	usbTestWrite(t, v.root, "book.txt", "changed")
	for len(p.Versions) < usbVersionCount {
		p.Versions = append(p.Versions, p.Versions[0])
	}
	if e := a.runUSBPlan(ctx, disks, &p, "", nil, time.Now()); e == nil {
		t.Fatal("quota exceeded")
	}
	if b, e := os.ReadFile(file); e != nil || string(b) != "first" {
		t.Fatal("earlier version overwritten")
	}
	if e := os.WriteFile(a.usbPlansPath(), []byte("{"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := a.readUSBPlans(); e == nil {
		t.Fatal("damaged state treated as empty")
	}
}

func TestUSBPlanPeerPagesAndRevokedAccess(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	ctx := t.Context()
	stamp := strings.Repeat("b", 64)
	denied := false
	source := usbSnapshotSource{Volume: v.ID, Path: "Inbox", Realm: stamp, Peer: "router2", Directory: true}
	r := usbSnapshotReader{usbSnapshotSource: source}
	r.list = func(ctx context.Context, p M) (any, error) {
		q := gm(p, "params")
		if denied || gs(q, "path") != source.Path || gs(p, "source") != source.Peer || gs(p, "realm") != source.Realm {
			return nil, errUSBSource
		}
		return json.RawMessage(jsonBytes(M{"path": source.Path, "directory_stamp": stamp, "entries": []M{{"name": "readme", "stamp": stamp, "size": 4}}})), nil
	}
	r.fetch = func(p M) usbFetchOpen {
		if gs(p, "path") != "Inbox/readme" {
			t.Fatal(p)
		}
		return func(context.Context, int64, int64, string) (io.ReadCloser, int64, string, error) {
			denied = true
			return io.NopCloser(strings.NewReader("read")), 4, stamp, nil
		}
	}
	index, e := r.index(ctx)
	if e != nil || index.Bytes != 4 {
		t.Fatal(index, e)
	}
	if _, e = a.copySnapshot(ctx, r, index, v, "Snapshot", "", nil); e == nil {
		t.Fatal("grant changed during transfer")
	}
	if _, e = os.Stat(filepath.Join(v.root, "Snapshot")); !os.IsNotExist(e) {
		t.Fatal("partial snapshot published")
	}
	for _, bad := range []M{
		{"path": "Inbox", "directory_stamp": stamp, "truncated": true, "next": 0, "entries": []M{}},
		{"path": "Inbox", "directory_stamp": stamp, "entries": []M{{"name": "../escape", "stamp": stamp}}},
		{"path": "Inbox", "directory_stamp": stamp, "entries": []M{{"name": "file", "stamp": stamp, "size": dropMax + 1}}},
		{"path": "Inbox", "directory_stamp": stamp, "entries": []M{{"name": "file", "stamp": stamp}, {"name": "file", "stamp": stamp}}},
	} {
		r.list = func(context.Context, M) (any, error) { return json.RawMessage(jsonBytes(bad)), nil }
		if _, e = r.index(ctx); e == nil {
			t.Fatal("accepted invalid peer page")
		}
	}
}

func TestUSBPlanTrashRetainsNewAndChangedEntries(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	ctx := t.Context()
	usbTestWrite(t, v.root, "Reports/old.txt", "first")
	usbTestWrite(t, v.root, "Reports/current.txt", "keep")
	usbTestWrite(t, v.root, "Reports/draft/child.txt", "draft")
	for _, file := range []string{"Reports/old.txt", "Reports/draft"} {
		_, e := a.usbTrash(ctx, v, M{"action": "trash", "volume": v.ID, "path": file, "stamp": usbManagerStamp(t, v, file), "confirm": true})
		if e != nil {
			t.Fatal(e)
		}
	}
	p := usbPlan{usbPlanSpec: usbPlanSpec{Volume: v.ID, Kind: "cleanup", Label: "Trash", Path: "Reports", Hours: 24, Days: 7}}
	base := time.Now()
	run := func(days int, want int) {
		t.Helper()
		if e := a.cleanUSBTrash(ctx, v, &p, base.Add(time.Duration(days)*24*time.Hour)); e != nil || p.Cleaned != want {
			t.Fatal(days, p.Cleaned, e)
		}
	}
	run(0, 0)
	run(6, 0)
	children, e := filepath.Glob(filepath.Join(v.root, "Reports", usbTrashPrefix+"*", "draft", "child.txt"))
	if e != nil || len(children) != 1 {
		t.Fatal(children, e)
	}
	if e = os.WriteFile(children[0], []byte("updated child"), 0600); e != nil {
		t.Fatal(e)
	}
	run(7, 1)
	if _, e = os.Stat(children[0]); e != nil {
		t.Fatal("purged recently modified child")
	}
	run(14, 1)
	if _, e = os.Stat(filepath.Join(v.root, "Reports", "current.txt")); e != nil {
		t.Fatal("touched live files")
	}
}
