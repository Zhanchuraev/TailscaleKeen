package main

import (
	"context"
	"io"
	"maps"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A checkpoint in a child file must survive disconnect and reread only
// the suffix, even when the previous file is already complete.
func TestUSBFolderResumesAcrossEntries(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	realm := strings.Repeat("a", 64)
	stamp := strings.Repeat("c", 64)
	peer := M{"source": "source", "realm": realm, "path": "folder", "volume": v.ID, "stamp": stamp, "directory": true}
	r := usbSnapshotReader{usbSnapshotSource: usbSnapshotSource{Peer: "source", Realm: realm, Path: "folder", Volume: v.ID, Directory: true}}
	payload := strings.Repeat("x", 2<<20)
	index := usbSnapshotIndex{Root: stamp, Entries: []usbSnapshotEntry{{"a", stamp, 5, false}, {"b", stamp, 0, true}, {"b/c", stamp, int64(len(payload)), false}}, Bytes: 5 + int64(len(payload))}
	calls := 0
	r.fetch = func(p M) usbFetchOpen {
		return func(_ context.Context, offset, total int64, tag string) (io.ReadCloser, int64, string, error) {
			calls++
			switch calls {
			case 1:
				if gs(p, "path") != "folder/a" || offset != 0 {
					t.Fatal(p, offset)
				}
				return io.NopCloser(strings.NewReader("first")), 5, stamp, nil
			case 2:
				if gs(p, "path") != "folder/b/c" || offset != 0 {
					t.Fatal(p, offset)
				}
				return io.NopCloser(strings.NewReader(payload[:1<<20])), int64(len(payload)), stamp, nil
			case 3:
				if gs(p, "path") != "folder/b/c" || offset != 1<<20 || total != int64(len(payload)) || tag != stamp {
					t.Fatal(p, offset, total, tag)
				}
				return io.NopCloser(strings.NewReader(payload[offset:])), int64(len(payload)), stamp, nil
			default:
				t.Fatal("unexpected read")
			}
			return nil, 0, "", errUSBSource
		}
	}
	key := usbCheckpointPath(a.svc.state, "fixture", realm, v.ID, "", "copy", M{"peer": peer})
	reopen := func(index usbSnapshotIndex) (*usbSnapshotCache, error) {
		hint, e := sealAdminToken(a.svc.state, usbHintScope(key, realm), string(jsonBytes(M{"peer": peer, "name": "copy", "total": index.Bytes})))
		if e != nil {
			t.Fatal(e)
		}
		c := &usbSnapshotCache{key: key}
		e = a.fillSnapshotBytes(t.Context(), c, r, index, v, nil, "", hint, "")
		return c, e
	}
	first, e := reopen(index)
	first.close()
	if e == nil || calls != 2 {
		t.Fatal("missing disconnect", calls)
	}
	if a.usbHint(key, realm, readJSON(key)) == nil || a.usbHint(key, "other", readJSON(key)) != nil {
		t.Fatal("bad recovery hint")
	}
	changed := index
	changed.Root = "changed"
	stale, e := reopen(changed)
	stale.close()
	if e == nil || calls != 2 {
		t.Fatal("accepted changed tree")
	}
	next, e := reopen(index)
	defer next.close()
	if e != nil || calls != 3 {
		t.Fatal(e, calls)
	}
	got, e := io.ReadAll(next.file)
	if e != nil || string(got) != "first"+payload {
		t.Fatal("incorrect assembled tree")
	}
	next.keep = false
}

func TestUSBFolderQueueAndExactDiff(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	src := usbSnapshotReader{disk: v, usbSnapshotSource: usbSnapshotSource{Volume: v.ID, Path: "remote", Directory: true}}
	dst := src
	dst.Path = "local"
	for k, x := range map[string]string{"remote/a": "abs", "local/a": "abc", "remote/b": "same", "local/b": "same", "remote/one": "remote", "local/other": "local"} {
		usbTestWrite(t, v.root, k, x)
	}
	x, e := src.index(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	y, e := dst.index(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	diff, e := usbCompareTrees(t.Context(), src, dst, x, y)
	if e != nil || diff["same"] != 1 {
		t.Fatal(e, diff)
	}
	rows := diff["differences"].([]M)
	if len(rows) != 3 || rows[0]["kind"] != "different" || rows[1]["kind"] != "remote" || rows[2]["kind"] != "local" {
		t.Fatal(rows)
	}
	realm := strings.Repeat("c", 64)
	rev, _ := a.acc.userRevision("fixture")
	peer := M{"source": "other", "realm": realm, "path": "remote", "volume": v.ID, "stamp": x.Root, "directory": true}
	record := usbQueueRecord(M{"action": "fetch", "volume": v.ID, "path": "", "name": "copy", "peer": peer}, "folder", true)
	admission := usbQueueAdmission{entries: []usbQueueEntry{record}}
	if e := admission.arm(v, rev); e != nil {
		t.Fatal(e)
	}
	item := admission.entries[0]
	item.Auto.Run = "previous"
	if !item.bootEligible(rev, realm) || item.bootEligible(rev, "other") {
		t.Fatal("bad boot scope")
	}
	src.Realm = realm
	if e := a.resumeUSBTree(t.Context(), v, "copy", x, src, "fixture", M{"peer": peer}, &usbFetchJob{auto: item.Auto}); e != nil {
		t.Fatal(e)
	}
	data, e := os.ReadFile(filepath.Join(v.root, "copy", "one"))
	if e != nil || string(data) != "remote" {
		t.Fatal(e)
	}
}

func TestFleetBatchBoundedAndScoped(t *testing.T) {
	b := newFleetCopyBatch(5)
	owner := [2]string{"scope", "requester"}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var q fleetCopySlot
	first := make(chan int, 5)
	latch := make(chan struct{})
	group, e := q.startBatch(ctx, cancel, owner, 5, b, func(counter *atomic.Int64) error {
		return b.run(ctx, func(i int) error {
			first <- i
			select {
			case <-latch:
				counter.Add(1)
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	})
	if e != nil {
		t.Fatal(e)
	}
	for range 2 {
		select {
		case <-first:
		case <-ctx.Done():
			t.Fatal("not parallel")
		}
	}
	select {
	case <-first:
		t.Fatal("unbounded")
	default:
	}
	op := M{"action": "usb-copy-first", "id": group["id"], "position": 5, "confirm": true}
	if _, e = q.control([2]string{"scope", "other"}, op); e == nil {
		t.Fatal("not scoped")
	}
	if _, e = q.control(owner, op); e != nil || b.view()[2]["position"] != 5 {
		t.Fatal(e, b.view())
	}
	op["action"] = "usb-copy-skip"
	op["position"] = 1
	if _, e = q.control(owner, op); e == nil {
		t.Fatal("removed in-flight")
	}
	op["position"] = 3
	if _, e = q.control(owner, op); e != nil {
		t.Fatal(e)
	}
	close(latch)
	for {
		snapshot, e := q.control(owner, M{"action": "usb-copy-queue"})
		if e != nil {
			t.Fatal(e)
		}
		if snapshot["status"] == "partial" {
			if snapshot["received"] != int64(4) || snapshot["items"].([]M)[2]["status"] != "skipped" {
				t.Fatal(snapshot)
			}
			break
		}
		if snapshot["status"] != "copying" || ctx.Err() == context.DeadlineExceeded {
			t.Fatal(snapshot)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestFleetBatchAdmission(t *testing.T) {
	v := usbFixture(t)
	usbTestWrite(t, v.root, "out/keep", "abc")
	item := M{"volume": v.ID, "path": "src/a", "stamp": strings.Repeat("a", 64), "directory": false, "size": 4}
	other := maps.Clone(item)
	p := M{"action": "usb-copy-batch", "volume": v.ID, "items": []any{item, other}, "path": "out", "stamp": usbManagerStamp(t, v, "out"), "source": "source", "confirm": true}
	for _, name := range []string{"src/A", "out/a", "src/keep", "src/../b"} {
		other["path"] = name
		if _, _, _, e := fleetBatchTargets(v, p); e == nil {
			t.Fatal(name)
		}
	}
	other["path"] = "src/b"
	items, dir, total, e := fleetBatchTargets(v, p)
	if e != nil || total != 8 || len(items) != 2 {
		t.Fatal(e, total)
	}
	dir.Close()
}

func TestUSBPeerSparseLargeSuffix(t *testing.T) {
	v := usbFixture(t)
	const size = 65 << 30
	f, e := os.Create(filepath.Join(v.root, "large.bin"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.WriteAt([]byte("last"), size-4); e != nil {
		f.Close()
		t.Skip("filesystem does not support a 65 GiB sparse file")
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	stamp := usbManagerStamp(t, v, "large.bin")
	req := fleetRequest{Protocol: fleetProtocol, Source: "home", Target: "remote", Nonce: strings.Repeat("a", 32), Op: "extra", Extra: &fleetExtraCommand{Kind: "files", Params: M{"volume": v.ID, "path": "large.bin", "stamp": stamp, "size": size, "offset": size - 4, "action": "pull"}}}
	response := httptest.NewRecorder()
	usbPeerSend(t.Context(), response, v, req, func() bool { return true })
	if !usbPeerReply(response.Result(), req, stamp, 4) || response.Body.String() != "last" {
		t.Fatal(response.Code, response.Body.Len())
	}
}

func TestUSBFolderBadFileBoundaryNeverResumes(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	stamp := strings.Repeat("f", 64)
	source := usbSnapshotReader{usbSnapshotSource: usbSnapshotSource{Peer: "source", Realm: stamp, Path: "dir", Volume: v.ID, Directory: true}}
	source.fetch = func(p M) usbFetchOpen {
		return func(_ context.Context, offset, total int64, tag string) (io.ReadCloser, int64, string, error) {
			return io.NopCloser(strings.NewReader(strings.Repeat("x", 1<<20) + "!")), 1 << 20, stamp, nil
		}
	}
	index := usbSnapshotIndex{Root: stamp, Entries: []usbSnapshotEntry{{"a", stamp, 1 << 20, false}, {"b", stamp, 2, false}}, Bytes: (1 << 20) + 2}
	c := &usbSnapshotCache{key: filepath.Join(a.svc.state, "test-folder-boundary.private.json")}
	defer c.close()
	if e := a.fillSnapshotBytes(t.Context(), c, source, index, v, nil, "", "plan-"+randHex(16), ""); e == nil {
		t.Fatal("accepted oversized stream")
	}
	if n, ok := nativeInteger(readJSON(c.key)["offset"], 0, 1<<20); !ok || n == 1<<20 {
		t.Fatal("accepted a prefix with an invalid file boundary", n)
	}
	c.keep = false
}
