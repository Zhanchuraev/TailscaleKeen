package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUSBJobQueueOwnerCapacityOrderAndCancellation(t *testing.T) {
	a := testPanel(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	session := &Session{publicID: "a", expires: time.Now().Add(time.Minute), lifetime: ctx}
	other := &Session{publicID: "b", expires: session.expires, lifetime: ctx}
	release := make(chan struct{})
	ran := make(chan int, 9)
	first, e := a.enqueueUSB(session, "test", func(ctx context.Context, j *usbFetchJob) error {
		select {
		case <-release:
			ran <- 0
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = a.enqueueUSB(other, "test", nil); e == nil {
		t.Fatal("different login")
	}
	for i := 1; i <= 7; i++ {
		state, e := a.enqueueUSB(session, "test", func(context.Context, *usbFetchJob) error { ran <- i; return nil })
		if e != nil || state["queued"] != i || state["id"] != first["id"] {
			t.Fatal(i, state, e)
		}
	}
	if _, e = a.enqueueUSB(session, "test", nil); e == nil {
		t.Fatal("queue full")
	}
	close(release)
	for i := 0; i <= 7; i++ {
		select {
		case n := <-ran:
			if i != n {
				t.Fatal("wrong order", n)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	for {
		m, e := a.usbFetch.state("a", M{"action": "fetch-state", "id": first["id"]})
		if e != nil {
			t.Fatal(e)
		}
		if gs(m, "phase") == "done" {
			if m["queued"] != 0 || len(m["recent"].([]M)) != 7 {
				t.Fatal(m)
			}
			break
		}
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
		time.Sleep(time.Millisecond)
	}
	next, e := a.enqueueUSB(session, "test", func(ctx context.Context, _ *usbFetchJob) error { <-ctx.Done(); return ctx.Err() })
	if e != nil {
		t.Fatal(e)
	}
	if _, e = a.enqueueUSB(session, "test", func(context.Context, *usbFetchJob) error { ran <- 9; return nil }); e != nil {
		t.Fatal(e)
	}
	if _, e = a.usbFetch.state("a", M{"action": "fetch-stop", "id": first["id"]}); e == nil {
		t.Fatal("stale stop")
	}
	if m, e := a.usbFetch.state("a", M{"action": "fetch-empty", "id": next["id"]}); e != nil || m["queued"] != 0 {
		t.Fatal(m, e)
	}
	if _, e = a.usbFetch.state("a", M{"action": "fetch-stop", "id": next["id"]}); e != nil {
		t.Fatal(e)
	}
}

func TestUSBZipAndTrashRoundtrip(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	ctx := t.Context()
	usbTestWrite(t, v.root, "docs/вложение/file.txt", "example")
	if e := a.usbZip(ctx, v, "docs", usbManagerStamp(t, v, "docs"), "stuff.zip"); e != nil {
		t.Fatal(e)
	}
	stamp := usbManagerStamp(t, v, "stuff.zip")
	if e := a.usbUnzip(ctx, v, "stuff.zip", stamp, "out"); e != nil {
		t.Fatal(e)
	}
	check := func() {
		b, e := os.ReadFile(filepath.Join(v.root, "out/docs/вложение/file.txt"))
		if e != nil || string(b) != "example" {
			t.Fatal(string(b), e)
		}
	}
	check()
	if e := a.usbUnzip(ctx, v, "stuff.zip", stamp, "out"); e == nil {
		t.Fatal("overwritten")
	}
	for _, op := range []string{"restore", "purge"} {
		request := M{"volume": v.ID, "path": "out", "action": "trash", "confirm": true, "stamp": usbManagerStamp(t, v, "out")}
		if _, e := a.usbTrash(ctx, v, request); e != nil {
			t.Fatal(e)
		}
		if _, e := v.open("out"); e == nil {
			t.Fatal("visible")
		}
		list, e := a.usbTrash(ctx, v, M{"volume": v.ID, "path": "", "action": "trash-list"})
		if e != nil || len(list["entries"].([]M)) != 1 {
			t.Fatal(e, list)
		}
		row := list["entries"].([]M)[0]
		if gs(row, "name") != "out" || !gb(row, "dir") {
			t.Fatal(row)
		}
		command := M{"action": op, "volume": v.ID, "path": "", "confirm": true, "id": row["id"], "stamp": stamp}
		if _, e = a.usbTrash(ctx, v, command); e == nil {
			t.Fatal("stale stamp")
		}
		command["stamp"] = row["stamp"]
		if _, e = a.usbTrash(ctx, v, command); e != nil {
			t.Fatal(e)
		}
		if op == "restore" {
			check()
		}
	}
	entries, e := os.ReadDir(v.root)
	if e != nil || len(entries) != 2 {
		t.Fatal(entries, e)
	}
	usbTestWrite(t, v.root, "docs/.secret", "hidden")
	if e := a.usbZip(ctx, v, "docs", usbManagerStamp(t, v, "docs"), "hidden.zip"); e == nil {
		t.Fatal("hidden source archived")
	}
}

func TestUSBPrivateStagesNeverShared(t *testing.T) {
	_, v, l, send := setupLinkBrowser(t, true, 0)
	for _, hidden := range []string{".tsk-trash-" + strings.Repeat("a", 32) + "/note.txt", ".tsk-tree-" + strings.Repeat("b", 32) + "/item", ".tsk-" + strings.Repeat("c", 32) + ".partial"} {
		file := "out/" + hidden
		usbTestWrite(t, v.root, file, "hidden payload")
		if v.allows(file) || usbPathOK(file) {
			t.Fatal(hidden)
		}
		if _, e := v.open(file); e == nil {
			t.Fatal("private read")
		}
		if _, e := usbManagerList([]usbVolume{v}, M{"volume": v.ID, "path": file}); e == nil {
			t.Fatal("private listing")
		}
		if resp := send("GET", linkChildPath(l, hidden, 0), ""); resp.Code != 404 {
			t.Fatal("public child", resp.Code)
		}
		if resp := send("GET", linkChildPath(l, "", 0), ""); resp.Code != 200 || strings.Contains(resp.Body.String(), ".tsk-") {
			t.Fatal("public listing", resp.Code)
		}
		q := M{"volume": v.ID, "path": file, "stamp": strings.Repeat("d", 64), "size": 14, "offset": 0, "action": "pull"}
		w := httptest.NewRecorder()
		usbPeerSend(t.Context(), w, v, fleetRequest{Extra: &fleetExtraCommand{Kind: "files", Params: q}}, func() bool { return true })
		if w.Code != 404 {
			t.Fatal("peer read")
		}
		s := NewService(t.TempDir())
		delete(q, "offset")
		delete(q, "action")
		q["source"] = "p1"
		q["realm"] = strings.Repeat("d", 64)
		if s.usbPeerFetch(q) != nil {
			t.Fatal("peer selected staging path")
		}
	}
}

func TestUSBBadArchivesDiscardStage(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	for _, invalid := range []string{"../bad", "/etc/passwd", "data/.key", "data/a.sh", "other\\item", "symlink", "ok.txt"} {
		var raw bytes.Buffer
		writer := zip.NewWriter(&raw)
		f, e := writer.Create("ok.txt")
		if e != nil {
			t.Fatal(e)
		}
		if _, e = f.Write([]byte("ok")); e != nil {
			t.Fatal(e)
		}
		h := &zip.FileHeader{Name: invalid}
		if invalid == "symlink" {
			h.SetMode(os.ModeSymlink | 0777)
		}
		if _, e = writer.CreateHeader(h); e != nil {
			t.Fatal(e)
		}
		if e = writer.Close(); e != nil {
			t.Fatal(e)
		}
		usbTestWrite(t, v.root, "test.zip", raw.String())
		if e = a.usbUnzip(t.Context(), v, "test.zip", usbManagerStamp(t, v, "test.zip"), "out"); e == nil {
			t.Fatal("invalid entry", invalid)
		}
		if files, e := os.ReadDir(v.root); e != nil || len(files) != 1 {
			t.Fatal("partial output", files, e)
		}
	}
}

func TestUSBPeerDirectoryVisibleEntriesOnly(t *testing.T) {
	a, dst, _, _ := usbManagerFixture(t)
	src := usbFixture(t)
	usbTestWrite(t, src.root, "tree/dir/note.txt", "visible")
	usbTestWrite(t, src.root, "tree/.temporary", "private")
	list := func(ctx context.Context, p M) (any, error) {
		args := gm(p, "params")
		delete(args, "action")
		v, e := usbManagerList([]usbVolume{src}, args)
		if e != nil {
			return nil, e
		}
		return json.RawMessage(jsonBytes(v)), nil
	}
	open := func(p M) usbFetchOpen {
		return func(context.Context, int64, int64, string) (io.ReadCloser, int64, string, error) {
			f, st, e := src.managerOpen(gs(p, "path"), gs(p, "stamp"))
			if e != nil {
				return nil, 0, "", e
			}
			return f, st.Size(), gs(p, "stamp"), nil
		}
	}
	peer := M{"source": "p1", "realm": strings.Repeat("c", 64), "volume": src.ID, "path": "tree", "stamp": usbManagerStamp(t, src, "tree")}
	copyDir := func(dest string, granted bool) error {
		return a.usbNewTree(t.Context(), dst, dest, func(w *usbTreeWriter) error {
			return w.pullFolder(peer, list, open, func() bool { return granted })
		})
	}
	if e := copyDir("import", false); e == nil {
		t.Fatal("missing final authorization")
	}
	if e := copyDir("import", true); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(path.Join(dst.root, "import/dir/note.txt"))
	if e != nil || string(b) != "visible" {
		t.Fatal(e, string(b))
	}
	if _, e = os.Stat(path.Join(dst.root, "import/.temporary")); !os.IsNotExist(e) {
		t.Fatal("hidden data")
	}
	peer["stamp"] = strings.Repeat("a", 64)
	if e = copyDir("wrong", true); e == nil {
		t.Fatal("stale source")
	}
}

func TestUSBResumeFromCheckpoint(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	data := strings.Repeat("abc", 1<<20)
	p := M{"url": "https://example.org/export.zip?hidden-ticket"}
	key := usbCheckpointPath(a.svc.state, "owner", "scope", v.ID, "", "result", p)
	j := func() *usbFetchJob { return &usbFetchJob{total: -1, phase: "connecting"} }
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	first := &usbFetchBody{ctx: ctx, job: j()}
	// Simulate cancellation after the first checkpoint, without running a peer.
	first.open = func(context.Context, int64, int64, string) (io.ReadCloser, int64, string, error) {
		return io.NopCloser(&usbInterruptReader{r: strings.NewReader(data), cancel: cancel}), int64(len(data)), "private-tag", nil
	}
	if e := a.usbResumeFile(v, "", "result", "owner", "scope", p, first); e == nil {
		t.Fatal("cancelled")
	}
	first.close()
	raw, e := os.ReadFile(key)
	if e != nil || bytes.Contains(raw, []byte("hidden-ticket")) || bytes.Contains(raw, []byte("private-tag")) || bytes.Contains(raw, []byte("result")) {
		t.Fatal("checkpoint missing or contains credentials", e)
	}
	if n := readJSON(key)["offset"]; n != float64(1<<20) {
		t.Fatal(n)
	}
	if key == usbCheckpointPath(a.svc.state, "other", "scope", v.ID, "", "result", p) {
		t.Fatal("cross-account restore")
	}
	if rows, e := a.usbCheckpointTrash(t.Context(), v, "owner", "", nil); e != nil || len(rows) != 1 || !gb(rows[0], "partial") {
		t.Fatal("missing owner partial", rows, e)
	}
	if rows, e := a.usbCheckpointTrash(t.Context(), v, "other", "", nil); e != nil || len(rows) != 0 {
		t.Fatal("other account", rows, e)
	}
	starts := []int64{}
	second := &usbFetchBody{ctx: t.Context(), job: j(), open: func(ctx context.Context, start, total int64, tag string) (io.ReadCloser, int64, string, error) {
		starts = append(starts, start)
		if total >= 0 && (tag != "private-tag" || total != int64(len(data))) {
			t.Fatal("resume validator")
		}
		return io.NopCloser(strings.NewReader(data[start:])), int64(len(data)), "private-tag", nil
	}}
	defer second.close()
	if e := a.usbResumeFile(v, "", "result", "owner", "scope", p, second); e != nil {
		t.Fatal(e)
	}
	if len(starts) != 2 || starts[1] != 1<<20 {
		t.Fatal(starts)
	}
	if _, e = os.Stat(key); !os.IsNotExist(e) {
		t.Fatal("checkpoint not retired")
	}
	out, e := os.ReadFile(path.Join(v.root, "result"))
	if e != nil || string(out) != data {
		t.Fatal(e, "data differs")
	}
}

type usbInterruptReader struct {
	r      *strings.Reader
	cancel context.CancelFunc
}

func (r *usbInterruptReader) Read(b []byte) (int, error) {
	if r.r.Len() <= 2<<20 {
		r.cancel()
	}
	return r.r.Read(b)
}

func TestUSBQueueChangeDoesNotTouchActiveJob(t *testing.T) {
	released := 0
	active := &usbFetchJob{id: "a", owner: "alice", phase: "running"}
	pending := func(id string) *usbFetchJob { return &usbFetchJob{id: id, release: func() { released++ }} }
	q := usbFetchState{job: active, waiting: []*usbFetchJob{pending("first"), pending("last")}}
	p := M{"action": "fetch-first", "id": "a", "pending": "last"}
	if _, err := q.state("bob", p); err == nil {
		t.Fatal("other session")
	}
	if _, err := q.state("alice", p); err != nil || q.waiting[0].id != "last" {
		t.Fatal("move", err)
	}
	p["action"] = "fetch-remove"
	if _, err := q.state("alice", p); err != nil || q.waiting[0].id != "first" || released != 1 {
		t.Fatal("cancel", err)
	}
	if _, err := q.state("alice", p); err == nil {
		t.Fatal("stale")
	}
	if q.job != active || active.phase != "running" {
		t.Fatal("active changed")
	}
}

func TestUSBCheckpointChangedPayloadAndCleanup(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	parent, e := v.open("")
	if e != nil {
		t.Fatal(e)
	}
	defer parent.Close()
	stage, e := dropUSBStage(int(parent.Fd()), false)
	if e != nil {
		t.Fatal(e)
	}
	defer stage.file.Close()
	key := usbCheckpointPath(a.svc.state, "user", "realm", v.ID, "", "record", M{"url": "https://example.org/a"})
	sum := sha256.New()
	sum.Write([]byte("ok"))
	if _, e = stage.file.Write([]byte("ok")); e != nil {
		t.Fatal(e)
	}
	if e = usbSaveCheckpoint(v, stage, key, "version", sum, 2); e != nil {
		t.Fatal(e)
	}
	if _, e = stage.file.WriteAt([]byte("no"), 0); e != nil {
		t.Fatal(e)
	}
	if _, _, e = usbResumeStage(t.Context(), v, parent, readJSON(key), sha256.New()); e == nil {
		t.Fatal("corrupt prefix")
	}
	rows, e := a.usbCheckpointTrash(t.Context(), v, "user", "", nil)
	if e != nil || len(rows) != 1 {
		t.Fatal(rows, e)
	}
	p := M{"action": "discard-partial", "volume": v.ID, "path": "", "id": rows[0]["id"], "stamp": rows[0]["stamp"], "confirm": true}
	if _, e = a.usbCheckpointTrash(t.Context(), v, "other", "", p); e == nil {
		t.Fatal("wrong owner")
	}
	if _, e = a.usbCheckpointTrash(t.Context(), v, "user", "", p); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(key); !os.IsNotExist(e) {
		t.Fatal("metadata")
	}
	if _, e = os.Stat(path.Join(v.root, stage.temp)); !os.IsNotExist(e) {
		t.Fatal("leftover")
	}
}
