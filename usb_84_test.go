package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestUSBReopenBrowserWithOriginalFileOnly(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	owner := &Session{role: "owner", publicID: "login", user: "name", lifetime: t.Context(), expires: time.Now().Add(time.Minute)}
	next := &Session{role: "owner", publicID: "new-login", user: "name", lifetime: t.Context(), expires: owner.expires}
	const offset = 1 << 20
	data := strings.Repeat("ab", offset)
	sum := sha256.Sum256([]byte(data))
	token := hex.EncodeToString(sum[:])
	send := func(user *Session, start int, body string) error {
		r := httptest.NewRequest("POST", "/api/usb-upload", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/octet-stream")
		r.Header.Set("X-USB-Transfer", token)
		r.Header.Set("X-USB-Offset", strconv.Itoa(start))
		r.Header.Set("X-USB-Persist", "sha256")
		r.ContentLength = int64(len(data) - start)
		return a.uploadChunk(t.Context(), r, v, M{"volume": v.ID, "path": "", "name": "demo.dat", "size": strconv.Itoa(len(data))}, user)
	}
	if send(owner, 0, data[:offset+7]) == nil {
		t.Fatal("short upload completed")
	}
	partial, e := a.usbCheckpointTrash(t.Context(), v, next.user, "", nil)
	if e != nil || len(partial) != 1 || gs(partial[0], "kind") != "browser" || gs(partial[0], "name") != "demo.dat" || strings.Contains(string(jsonBytes(partial)), token) {
		t.Fatal("bad recovery hint", e)
	}
	row := partial[0]
	p := M{"action": "upload-state", "volume": v.ID, "path": "", "name": "demo.dat", "size": len(data), "persist": true, "id": row["id"], "stamp": row["stamp"], "token": token}
	for _, k := range []string{"token", "id", "stamp"} {
		saved := p[k]
		p[k] = strings.Repeat("0", 64)
		if _, e = a.uploadOffset(next, v, p); e == nil {
			t.Fatal("wrong field accepted", k)
		}
		p[k] = saved
	}
	next.user = "different"
	if _, e = a.uploadOffset(next, v, p); e == nil {
		t.Fatal("different user accepted")
	}
	next.user = owner.user
	state, e := a.uploadOffset(next, v, p)
	if e != nil || state["offset"] != offset {
		t.Fatal("missing offset", state, e)
	}
	if send(next, offset, strings.Repeat("x", offset)) == nil {
		t.Fatal("incorrect suffix accepted")
	}
	if _, err := os.Stat(filepath.Join(v.root, "demo.dat")); !os.IsNotExist(err) {
		t.Fatal("incorrect suffix published")
	}
	if e = send(next, offset, data[offset:]); e != nil {
		t.Fatal(e)
	}
	if b, e := os.ReadFile(filepath.Join(v.root, "demo.dat")); e != nil || string(b) != data {
		t.Fatal("wrong file", e)
	}
	if _, e = a.uploadOffset(next, v, p); e == nil {
		t.Fatal("overwrite")
	}
}

func TestUSBQueueJournalScopeAndExplicitRecovery(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	session := &Session{role: "owner", publicID: "login", user: "name", lifetime: t.Context(), expires: time.Now().Add(time.Minute)}
	realm := strings.Repeat("c", 64)
	file := usbQueueFile(a.svc.state, session.user, realm)
	const address = "https://example.test/test?token=hidden-value"
	item := usbQueueRecord(M{"action": "fetch", "volume": v.ID, "name": "saved-name.bin", "path": "", "url": address}, "https", true)
	usbTestWrite(t, v.root, "docs/data.txt", "abc")
	zip := usbQueueRecord(M{"action": "archive", "volume": v.ID, "name": "data.zip", "path": "docs", "stamp": usbManagerStamp(t, v, "docs")}, "archive", false)
	entries := []usbQueueEntry{item, zip}
	if strings.Contains(string(jsonBytes(entries)), "hidden-value") {
		t.Fatal("saved URL")
	}
	if e := usbWriteQueue(file, entries); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(file)
	if e != nil || strings.Contains(string(raw), "saved-name") || strings.Contains(string(raw), "hidden-value") {
		t.Fatal("queue plaintext", e)
	}
	other := usbQueueFile(a.svc.state, session.user, "next")
	if os.WriteFile(other, raw, 0600) != nil {
		t.Fatal("write test copy")
	}
	if _, e := usbReadQueue(other); e == nil {
		t.Fatal("queue crossed profiles")
	}
	do := func(p M) (M, error) { return a.restoreUSBQueue(session, p, []usbVolume{v}, realm, file) }
	view, e := a.restoreUSBQueue(session, M{"action": "queue-list"}, nil, realm, file)
	if e != nil || gs(view["items"].([]M)[0], "blocked") != "disk" || strings.Contains(string(jsonBytes(view)), "hidden-value") {
		t.Fatal("missing drive", view, e)
	}
	view, e = do(M{"action": "queue-list"})
	if e != nil || len(view["items"].([]M)) != 2 || a.usbFetch.job != nil {
		t.Fatal("queue was started", e)
	}
	p := M{"action": "queue-run", "confirm": true, "ids": []any{item.ID}, "revision": view["revision"], "urls": M{item.ID: address + "changed"}}
	if _, e = do(p); e == nil || a.usbFetch.job != nil {
		t.Fatal("incorrect original link accepted")
	}
	p["ids"] = []any{zip.ID}
	p["confirm"] = false
	if _, e = do(p); e == nil {
		t.Fatal("unconfirmed restore")
	}
	p["confirm"] = true
	p["urls"] = M{}
	job, e := do(p)
	if e != nil || gs(job, "kind") != "archive" {
		t.Fatal("restore", e)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		current, e := a.usbFetch.state(session.publicID, nil)
		if e != nil || gs(current, "phase") == "failed" || time.Now().After(deadline) {
			t.Fatal(current, e)
		}
		if gs(current, "phase") == "done" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, e = os.Stat(filepath.Join(v.root, "data.zip")); e != nil {
		t.Fatal(e)
	}
	if _, e = do(p); e == nil {
		t.Fatal("stale revision accepted")
	}
	usbTestWrite(t, v.root, "saved-name.bin", "occupied")
	view, e = do(M{"action": "queue-list"})
	if e != nil || len(view["items"].([]M)) != 1 || gs(view["items"].([]M)[0], "blocked") != "exists" {
		t.Fatal("completed record or collision", view, e)
	}
	if _, e = do(M{"action": "queue-forget", "ids": []any{item.ID}, "confirm": true, "revision": view["revision"]}); e != nil {
		t.Fatal(e)
	}
	if rows, e := usbReadQueue(file); e != nil || len(rows) != 0 {
		t.Fatal("forgotten job survived", e)
	}
}

func TestUSBSavedQueueReorderAndControl(t *testing.T) {
	a := testPanel(t)
	file := usbQueueFile(a.svc.state, "u", "r")
	rows := []usbQueueEntry{{ID: "first"}, {ID: "second"}, {ID: "third"}}
	session := &Session{publicID: "session", lifetime: t.Context(), expires: time.Now().Add(time.Minute)}
	work := &usbWork{"peer", func(ctx context.Context, j *usbFetchJob) error { <-ctx.Done(); return ctx.Err() }}
	state, e := a.enqueueUSBBatch(session, []*usbWork{work, work, work}, &usbQueueAdmission{file: file, entries: rows})
	if e != nil {
		t.Fatal(e)
	}
	q := state["queue"].([]M)
	action := func(op string, pending any) {
		p := M{"action": "fetch-" + op, "id": state["id"]}
		if pending != nil {
			p["pending"] = pending
		}
		if _, e := a.usbFetch.state(session.publicID, p); e != nil {
			t.Fatal(e)
		}
	}
	action("first", q[1]["id"])
	if saved, e := usbReadQueue(file); e != nil || len(saved) != 3 || saved[1].ID != "third" {
		t.Fatal("bad order", e)
	}
	action("remove", q[1]["id"])
	action("empty", nil)
	action("stop", nil)
	if saved, e := usbReadQueue(file); e != nil || len(saved) != 0 {
		t.Fatal("stopped job survived", e)
	}
}

func TestUSBMirrorReviewAndAtomicRecovery(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	for name, text := range map[string]string{"source/nested/new.txt": "abc", "source/same": "same", "source/change": "new", "target/same": "same", "target/change": "old", "target/delete": "extra"} {
		usbTestWrite(t, v.root, name, text)
	}
	reader := usbSnapshotReader{disk: v, usbSnapshotSource: usbSnapshotSource{Volume: v.ID, Path: "source", Directory: true}}
	review, e := usbMirrorPreview(t.Context(), v, "target", reader)
	if e != nil {
		t.Fatal(e)
	}
	if review.removed != 1 || len(review.changes) != 4 {
		t.Fatal("wrong preview", review.changes)
	}
	assert := func(p, expected string) {
		b, e := os.ReadFile(filepath.Join(v.root, p))
		if e != nil || string(b) != expected {
			t.Fatal(p, e)
		}
	}
	assert("target/change", "old")
	assert("target/delete", "extra")
	apply := func() error {
		return a.applyUSBMirror(t.Context(), v, review, reader, &usbFetchJob{phase: "connecting"})
	}
	usbTestWrite(t, v.root, "target/changed-after-review", "new")
	if apply() == nil {
		t.Fatal("stale target accepted")
	}
	assert("target/change", "old")
	review, e = usbMirrorPreview(t.Context(), v, "target", reader)
	if e != nil {
		t.Fatal(e)
	}
	usbTestWrite(t, v.root, "source/change", "new revision")
	if apply() == nil {
		t.Fatal("stale source accepted")
	}
	assert("target/change", "old")
	review, e = usbMirrorPreview(t.Context(), v, "target", reader)
	if e != nil {
		t.Fatal(e)
	}
	if e = apply(); e != nil {
		if problem, ok := asError(e); ok && problem.Msg == "usb_exchange" {
			assert("target/change", "old")
			assert("target/delete", "extra")
			t.Skip("filesystem lacks atomic exchange")
		}
		t.Fatal(e)
	}
	assert("target/change", "new revision")
	assert("target/nested/new.txt", "abc")
	if _, e = os.Stat(filepath.Join(v.root, "target/delete")); !os.IsNotExist(e) {
		t.Fatal("surplus file retained")
	}
	bin, e := a.usbTrash(t.Context(), v, M{"action": "trash-list", "path": "", "volume": v.ID})
	if e != nil || len(bin["entries"].([]M)) != 1 {
		t.Fatal(bin, e)
	}
	original := usbTrashPrefix + gs(bin["entries"].([]M)[0], "id") + "/target/"
	assert(original+"change", "old")
	assert(original+"delete", "extra")
	if apply() == nil {
		t.Fatal("review replayed against new target")
	}
}

func TestUSBMirrorRequiresExactReviewAndRemovalCount(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	user := &Session{role: "owner", publicID: "one", lifetime: t.Context(), expires: time.Now().Add(time.Minute)}
	preview := &usbMirrorReview{id: "review", owner: user.publicID, volume: v.ID, dest: "target", expires: user.expires, removed: 1, changes: []M{{"op": "delete"}}}
	a.usbFetch.mirror = preview
	p := M{"action": "mirror-apply", "volume": v.ID, "path": "target", "confirm": true, "removed": 1, "id": "review"}
	reject := func() {
		t.Helper()
		if _, e := a.usbMirrorAction(t.Context(), user, p, []usbVolume{v}); e == nil || a.usbFetch.job != nil {
			t.Fatal("invalid review accepted")
		}
	}
	for k, bad := range (M{"id": "other", "path": "other", "removed": 0, "confirm": false}) {
		old := p[k]
		p[k] = bad
		reject()
		p[k] = old
	}
	user.publicID = "two"
	reject()
	user.publicID = "one"
	preview.expires = time.Now().Add(-time.Minute)
	reject()
}

func TestUSBMirrorRejectsHiddenAndAmbiguousFiles(t *testing.T) {
	for _, bad := range []string{"target/.secret", "target/FOLDER", "target/folder", "target/id.key"} {
		t.Run(bad, func(t *testing.T) {
			v := usbFixture(t)
			usbTestWrite(t, v.root, "source/folder/document", "abc")
			usbTestWrite(t, v.root, bad, "private")
			r := usbSnapshotReader{disk: v, usbSnapshotSource: usbSnapshotSource{Volume: v.ID, Path: "source", Directory: true}}
			if _, e := usbMirrorPreview(t.Context(), v, "target", r); e == nil {
				t.Fatal("accepted", bad)
			}
			if _, e := usbMirrorPreview(t.Context(), v, v.Base, r); e == nil {
				t.Fatal("root allowed")
			}
		})
	}
}
