package main

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestUSBPrepareMixedBatchAndScope(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	owner := &Session{publicID: "login", user: "name", lifetime: t.Context(), expires: time.Now().Add(time.Minute)}
	scope := strings.Repeat("c", 64)
	file := M{"realm": scope, "source": "peer", "volume": v.ID, "path": "a/demo.txt", "size": float64(3), "stamp": strings.Repeat("d", 64)}
	dir := M{"realm": scope, "source": "peer", "volume": v.ID, "path": "a/folder", "directory": true, "stamp": strings.Repeat("b", 64)}
	p := M{"action": "copy-batch", "volume": v.ID, "path": "out", "items": []any{file, dir}, "restart": true, "confirm": true}
	tasks, realm, e := a.prepareUSBBatch(owner, v, p)
	if e != nil || realm != scope || len(tasks) != 2 || tasks[0].kind != "peer" || tasks[1].kind != "folder" {
		t.Fatal(e, "bad batch")
	}
	for _, change := range []struct{ k, value string }{
		{"source", "other"}, {"volume", strings.Repeat("f", 64)}, {"realm", strings.Repeat("a", 64)}, {"path", "b/folder"}, {"path", "a/DEMO.txt"}, {"path", "a/../etc"}, {"path", "a/.tsk-space"}, {"stamp", ""},
	} {
		old := dir[change.k]
		dir[change.k] = change.value
		if _, _, e = a.prepareUSBBatch(owner, v, p); e == nil {
			t.Fatal(change)
		}
		dir[change.k] = old
	}
	p["confirm"] = false
	if _, _, e = a.prepareUSBBatch(owner, v, p); e == nil {
		t.Fatal("missing confirmation")
	}
}

func TestUSBBatchAdmission(t *testing.T) {
	a := testPanel(t)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	owner := &Session{publicID: "a", lifetime: ctx, expires: time.Now().Add(time.Minute)}
	release := make(chan struct{})
	runs := make(chan int, 8)
	work := &usbWork{"peer", func(ctx context.Context, j *usbFetchJob) error {
		select {
		case <-release:
			runs <- j.position
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
	group := []*usbWork{work, work, work, work, work}
	state, e := a.enqueueUSBBatch(owner, group)
	if e != nil || state["position"] != 1 || state["queued"] != 4 {
		t.Fatal(e, state)
	}
	if _, e = a.enqueueUSBBatch(owner, group); e == nil {
		t.Fatal("overbooked")
	}
	state, e = a.usbFetch.state(owner.publicID, nil)
	if e != nil || state["queued"] != 4 {
		t.Fatal("partially admitted batch")
	}
	close(release)
	for i := 1; i <= 5; i++ {
		select {
		case got := <-runs:
			if got != i {
				t.Fatal(got, i)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

func TestUSBPartialBrowserUpload(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	owner := &Session{publicID: "login", user: "name", lifetime: t.Context(), expires: time.Now().Add(time.Minute)}
	other := &Session{publicID: "different-login", user: "name", lifetime: t.Context(), expires: owner.expires}
	nonce := strings.Repeat("f", 64)
	data := strings.Repeat("ab", 1<<20)
	const offset = 1 << 20
	p := M{"action": "upload-state", "volume": v.ID, "path": "", "name": "demo.dat", "token": nonce, "size": len(data)}
	upload := func(user *Session, start int, body string) error {
		r := httptest.NewRequest("POST", "/api/usb-upload", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/octet-stream")
		r.Header.Set("X-USB-Transfer", nonce)
		r.Header.Set("X-USB-Offset", strconv.Itoa(start))
		r.ContentLength = int64(len(data) - start)
		return a.uploadChunk(t.Context(), r, v, M{"volume": v.ID, "path": "", "name": "demo.dat", "size": strconv.Itoa(len(data))}, user)
	}
	if e := upload(owner, 0, data[:offset+7]); e == nil {
		t.Fatal("short upload completed")
	}
	if _, err := os.Stat(filepath.Join(v.root, "demo.dat")); !os.IsNotExist(err) {
		t.Fatal("incomplete file visible")
	}
	m, e := a.uploadOffset(owner, v, p)
	if e != nil || m["offset"] != offset {
		t.Fatal(m, e)
	}
	if state, e := a.uploadOffset(other, v, p); e != nil || state["offset"] != 0 {
		t.Fatal("checkpoint crossed logins", state, e)
	}
	if upload(other, offset, data[offset:]) == nil || upload(owner, offset+1, data[offset+1:]) == nil {
		t.Fatal("foreign or stale offset accepted")
	}
	partial, e := a.usbCheckpointTrash(t.Context(), v, owner.user, "", nil)
	if e != nil || len(partial) != 1 || !gb(partial[0], "browser") || strings.Contains(string(jsonBytes(partial)), nonce) {
		t.Fatal("unsafe partial list", e)
	}
	if e := upload(owner, offset, data[offset:]); e != nil {
		t.Fatal(e)
	}
	if b, e := os.ReadFile(filepath.Join(v.root, "demo.dat")); e != nil || string(b) != data {
		t.Fatal("wrong file", e)
	}
	if _, e = a.uploadOffset(owner, v, p); e == nil {
		t.Fatal("would overwrite completed file")
	}
	partial, e = a.usbCheckpointTrash(t.Context(), v, owner.user, "", nil)
	if e != nil || len(partial) != 0 {
		t.Fatal("orphaned checkpoint", e)
	}
}

func TestUSBHintBoundToOwnerProfileAndRecord(t *testing.T) {
	a := testPanel(t)
	key := "usb-fetch-user-checkpoint.private.json"
	realm := "clean"
	sealed, e := sealAdminToken(a.svc.state, usbHintScope(key, realm), string(jsonBytes(M{"name": "resume.bin", "total": 4096})))
	if e != nil {
		t.Fatal(e)
	}
	m := M{"hint": sealed}
	if a.usbHint(key, "other", m) != nil || a.usbHint(key+"2", realm, m) != nil || a.usbHint(key, "", m) != nil || gs(a.usbHint(key, realm, m), "name") != "resume.bin" {
		t.Fatal("hint scope")
	}
}

func TestUSBSpaceExcludesPrivateAndLinkedEntries(t *testing.T) {
	v := usbFixture(t)
	usbTestWrite(t, v.root, "out/nested/largest", strings.Repeat("x", 100))
	usbTestWrite(t, v.root, "out/small", "a")
	for _, name := range []string{"etc/private", "out/.tsk-staged", "out/password.key", "out/.hidden/image.bin", "out/shared"} {
		usbTestWrite(t, v.root, name, strings.Repeat("x", 256))
	}
	if err := os.Symlink("../etc", filepath.Join(v.root, "out", "alias")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(v.root, "out", "shared"), filepath.Join(v.root, "out", "alias2")); err != nil {
		t.Fatal(err)
	}
	report, e := usbSpace(t.Context(), v, "")
	if e != nil || report["files"] != 2 || report["folders"] != 2 || gb(report, "partial") {
		t.Fatal(report, e)
	}
	if report["available"].(uint64) > report["free"].(uint64) || !strings.HasPrefix(string(jsonBytes(report["largest"])), `[{"path":"out/nested/largest"`) {
		t.Fatal(report)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	report, e = usbSpace(ctx, v, "out")
	if e != nil || !gb(report, "partial") || report["files"] != 0 {
		t.Fatal(report, e)
	}
	if _, e = usbSpace(t.Context(), v, "etc"); e == nil {
		t.Fatal("protected directory scanned")
	}
}
