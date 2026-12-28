package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUSBExchangeMatchedPlanAndConflictHandling(t *testing.T) {
	_, v, _, _ := usbManagerFixture(t)
	ctx := t.Context()
	spec := usbPlanSpec{Kind: "exchange", Label: "Team", Volume: v.ID, Path: "local", Conflict: "both", Source: usbSnapshotSource{Peer: "node2", Realm: strings.Repeat("a", 64), Volume: v.ID, Path: "remote", Directory: true}}
	reverse := spec
	reverse.Path, reverse.Source.Path = spec.Source.Path, spec.Path
	if !spec.valid() || !reverse.valid() || spec.pair(false) != reverse.pair(true) {
		t.Fatal("mismatched reciprocal plans")
	}
	reverse.Conflict = "skip"
	if spec.pair(false) == reverse.pair(true) {
		t.Fatal("policy mismatch accepted")
	}
	for _, edit := range []func(*usbPlanSpec){
		func(p *usbPlanSpec) { p.Path = "" },
		func(p *usbPlanSpec) { p.Path = usbEntware },
		func(p *usbPlanSpec) { p.Conflict = "overwrite" },
		func(p *usbPlanSpec) { p.Source.Directory = false },
		func(p *usbPlanSpec) { p.VPS = true },
	} {
		bad := spec
		edit(&bad)
		if bad.valid() {
			t.Fatal("unsafe exchange accepted")
		}
	}
	for file, text := range map[string]string{
		"remote/same.txt": "same", "local/same.txt": "same",
		"remote/nested/sub/one.txt": "one", "local/old.txt": "ours",
		"remote/conflict.txt": "aaa", "local/conflict.txt": "bbb",
		"remote/blocked/file.txt": "not for copy", "local/blocked": "block",
	} {
		usbTestWrite(t, v.root, file, text)
	}
	reader := func(dir string) usbSnapshotReader {
		return usbSnapshotReader{disk: v, usbSnapshotSource: usbSnapshotSource{Volume: v.ID, Path: dir, Directory: true}}
	}
	local, remote := reader("local"), reader("remote")
	src, e := remote.index(ctx)
	if e != nil {
		t.Fatal(e)
	}
	dst, e := local.index(ctx)
	if e != nil {
		t.Fatal(e)
	}
	tasks, n, e := usbMergeEntries(ctx, "skip", remote, local, src, dst)
	if e != nil || n != 2 || len(tasks) != 3 || tasks[2].dest != "nested/sub/one.txt" {
		t.Fatal(tasks, n, e)
	}
	tasks, n, e = usbMergeEntries(ctx, "both", remote, local, src, dst)
	if e != nil || n != 2 || len(tasks) != 4 || !strings.HasPrefix(tasks[0].dest, "conflict.txt.tsk-conflict-") {
		t.Fatal(tasks, n, e)
	}
	usbTestWrite(t, v.root, "local/"+tasks[0].dest, "aaa")
	dst, e = local.index(ctx)
	if e != nil {
		t.Fatal(e)
	}
	tasks, n, e = usbMergeEntries(ctx, "both", remote, local, src, dst)
	if e != nil || n != 2 || len(tasks) != 3 {
		t.Fatal("duplicated conflict copy", tasks, n, e)
	}
	tasks, _, e = usbMergeEntries(ctx, "both", local, remote, dst, src)
	if e != nil || len(tasks) != 2 {
		t.Fatal("echoed conflict copy", tasks, e)
	}
}

func TestUSBExchangeCheckpointContinuesAfterDisconnect(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	ctx := t.Context()
	data := bytes.Repeat([]byte("abcd"), 500000)
	stamp := strings.Repeat("f", 64)
	peer := M{"source": "node2", "realm": stamp, "volume": v.ID, "path": "remote/large.bin", "stamp": stamp, "size": len(data)}
	run := func(interrupt bool) error {
		body := &usbFetchBody{ctx: ctx, job: &usbFetchJob{phase: "connecting", total: -1}, failFast: true}
		defer body.close()
		body.open = func(ctx context.Context, start, total int64, tag string) (io.ReadCloser, int64, string, error) {
			content := data
			if interrupt {
				content = content[:(1<<20)+64]
			}
			if start != 0 && (start != 1<<20 || tag != stamp) {
				t.Fatal("wrong recovery point", start)
			}
			return io.NopCloser(bytes.NewReader(content[start:])), int64(len(data)), stamp, nil
		}
		return a.usbResumeFile(v, "", "large.bin", "fixture", stamp, M{"peer": peer}, body)
	}
	if e := run(true); e == nil {
		t.Fatal("truncated stream succeeded")
	}
	if _, e := os.Stat(filepath.Join(v.root, "large.bin")); !os.IsNotExist(e) {
		t.Fatal("partial file visible")
	}
	key := usbCheckpointPath(a.svc.state, "fixture", stamp, v.ID, "", "large.bin", M{"peer": peer})
	if readJSON(key)["offset"] != float64(1<<20) {
		t.Fatal("checkpoint missing")
	}
	if e := run(false); e != nil {
		t.Fatal(e)
	}
	content, e := os.ReadFile(filepath.Join(v.root, "large.bin"))
	if e != nil || !bytes.Equal(content, data) {
		t.Fatal("resumed file changed")
	}
}

func TestUSBPlanRetentionQuotaProtectsLatestAndEdited(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	disks := func() ([]usbVolume, error) { return []usbVolume{v}, nil }
	p := usbPlan{ID: randHex(16), usbPlanSpec: usbPlanSpec{Volume: v.ID, Label: "Archive", Kind: "backup", Keep: 2, QuotaMiB: 1, ExpireDays: 7, Source: usbSnapshotSource{Volume: v.ID, Path: "note.txt"}}}
	if !p.valid() || p.versionLimit() != 2 || p.byteLimit() != 1<<20 {
		t.Fatal("invalid quota")
	}
	now := time.Now()
	for i, body := range []string{"a", "bb", "ccc"} {
		usbTestWrite(t, v.root, "note.txt", body)
		e := a.runUSBPlan(t.Context(), disks, &p, "", nil, now.Add(time.Duration(i)*time.Minute))
		if (i == 2) != (e != nil) {
			t.Fatal(i, e)
		}
	}
	if len(p.Versions) != 2 {
		t.Fatal("wrong count")
	}
	oldest, newest := p.Versions[0], p.Versions[1]
	if e := a.expireUSBVersions(t.Context(), v, &p, now.Add(8*24*time.Hour)); e != nil || len(p.Versions) != 1 || p.Versions[0].Name != newest.Name {
		t.Fatal("latest lost", e)
	}
	if _, e := os.Stat(filepath.Join(v.root, oldest.Name)); !os.IsNotExist(e) {
		t.Fatal("expired version still live")
	}
	matches, e := filepath.Glob(filepath.Join(v.root, usbTrashPrefix+"*", oldest.Name, "note.txt"))
	if e != nil || len(matches) != 1 {
		t.Fatal("version was not retained in trash")
	}
	if e = a.runUSBPlan(t.Context(), disks, &p, "", nil, now.Add(8*24*time.Hour)); e != nil {
		t.Fatal(e)
	}
	usbTestWrite(t, v.root, newest.Name+"/note.txt", "edited locally")
	if e = a.expireUSBVersions(t.Context(), v, &p, now.Add(18*24*time.Hour)); e == nil || len(p.Versions) != 2 {
		t.Fatal("expired modified version")
	}
}

func TestUSBPlanSnapshotCacheReopensAcrossFiles(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	ctx := t.Context()
	usbTestWrite(t, v.root, "Input/a", "first")
	usbTestWrite(t, v.root, "Input/nested/b", "second")
	p := usbPlan{ID: randHex(16), usbPlanSpec: usbPlanSpec{Kind: "backup", Volume: v.ID, Label: "Archive", Resume: true, Source: usbSnapshotSource{Volume: v.ID, Path: "Input", Directory: true}}}
	r := usbSnapshotReader{disk: v, usbSnapshotSource: p.Source}
	index, e := r.index(ctx)
	if e != nil {
		t.Fatal(e)
	}
	parent, e := v.open("")
	if e != nil {
		t.Fatal(e)
	}
	defer parent.Close()
	stage, e := dropUSBStage(int(parent.Fd()), false)
	if e != nil {
		t.Fatal(e)
	}
	key := usbCheckpointPath(a.svc.state, "fixture", "", v.ID, "", p.Label, M{"url": "plan:" + p.ID})
	prefix := []byte("firstsec")
	if _, e = stage.file.Write(prefix); e != nil {
		t.Fatal(e)
	}
	h := sha256.New()
	h.Write(prefix)
	if e = usbSaveCheckpoint(v, stage, key, index.revision(), h, int64(len(prefix)), "plan-"+p.ID); e != nil {
		t.Fatal(e)
	}
	stage.file.Close()
	if _, e = a.copySnapshot(ctx, r, index, v, "Recovered", "", nil, p); e != nil {
		t.Fatal(e)
	}
	for file, want := range map[string]string{"a": "first", "nested/b": "second"} {
		data, e := os.ReadFile(filepath.Join(v.root, "Recovered", file))
		if e != nil || string(data) != want {
			t.Fatal(file, e)
		}
	}
	if _, e = os.Stat(key); !os.IsNotExist(e) {
		t.Fatal("checkpoint retained after success")
	}
}

func TestUSBPlanVPSRoundTripAndAuthenticatedRestore(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	disks := func() ([]usbVolume, error) { return []usbVolume{v}, nil }
	usbTestWrite(t, v.root, "Inbox/Nested/private-file.txt", strings.Repeat("sensitive content", 20000))
	usbTestWrite(t, v.root, "Inbox/empty", "")
	p := usbPlan{ID: randHex(16), usbPlanSpec: usbPlanSpec{Volume: v.ID, Label: "Archive", Kind: "backup", Source: usbSnapshotSource{Volume: v.ID, Path: "Inbox", Directory: true}}}
	ctx := t.Context()
	if e := a.runUSBPlan(ctx, disks, &p, "", nil, time.Now()); e != nil {
		t.Fatal(e)
	}
	version := p.Versions[0]
	version.Remote = "tsk-usb-" + randHex(16) + ".tskf"
	reader := usbSnapshotReader{disk: v, usbSnapshotSource: usbSnapshotSource{Volume: v.ID, Path: version.Name, Directory: true}}
	var sealed []byte
	var writes, reads int
	dav := &backupDAV{ctx: ctx, base: "https://dav.example.test/", user: "fake", password: "test", client: &http.Client{Transport: dropRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/"+version.Remote {
			t.Fatal("unexpected target")
		}
		if r.Method == "PUT" {
			writes++
			if r.Header.Get("If-None-Match") != "*" {
				t.Fatal("unsafe PUT")
			}
			var e error
			sealed, e = io.ReadAll(r.Body)
			r.Body.Close()
			if e != nil || int64(len(sealed)) != r.ContentLength || bytes.Contains(sealed, []byte("sensitive content")) || bytes.Contains(sealed, []byte("private-file")) {
				t.Fatal("archive encoding", e)
			}
			return &http.Response{StatusCode: 201, Body: http.NoBody}, nil
		}
		if r.Method != "GET" {
			t.Fatal("unexpected method")
		}
		reads++
		return &http.Response{StatusCode: 200, ContentLength: int64(len(sealed)), Body: io.NopCloser(bytes.NewReader(sealed))}, nil
	})}}
	pass := "test fixture only"
	if e := usbDAVWrite(dav, pass, version, reader); e != nil || writes != 1 || reads != 1 {
		t.Fatal("verify", e, writes, reads)
	}
	restore := func(dest string) error {
		return a.usbNewTree(ctx, v, dest, func(w *usbTreeWriter) error { return usbDAVRead(dav, pass, version, w) })
	}
	if e := restore("Recovered"); e != nil {
		t.Fatal(e)
	}
	content, e := os.ReadFile(filepath.Join(v.root, "Recovered/Nested/private-file.txt"))
	if e != nil || string(content) != strings.Repeat("sensitive content", 20000) {
		t.Fatal("wrong copy")
	}
	sealed[len(sealed)-1] ^= 1
	if e := restore("Damaged"); e == nil {
		t.Fatal("altered archive restored")
	}
	if _, e := os.Stat(filepath.Join(v.root, "Damaged")); !os.IsNotExist(e) {
		t.Fatal("damaged archive published")
	}
}

func TestUSBExchangePriorityPairAndInterval(t *testing.T) {
	_, v, _, _ := usbManagerFixture(t)
	spec := usbPlanSpec{Kind: "exchange", Label: "Team", Volume: v.ID, Path: "local", Conflict: "local", Minutes: 15, Source: usbSnapshotSource{Peer: "node2", Realm: strings.Repeat("a", 64), Volume: v.ID, Path: "remote", Directory: true}}
	reverse := spec
	reverse.Path, reverse.Source.Path = spec.Source.Path, spec.Path
	if !spec.valid() || spec.interval() != 15*time.Minute || spec.pair(false) == reverse.pair(true) {
		t.Fatal("mismatched priority or schedule")
	}
	reverse.Conflict = "peer"
	reverse.Minutes = 0
	if !reverse.valid() || reverse.pair(false) != spec.pair(true) || spec.pair(false) != reverse.pair(true) {
		t.Fatal("paired priorities")
	}
	backup := usbPlan{usbPlanSpec: usbPlanSpec{Kind: "backup", Volume: v.ID, Path: ""}, Versions: []usbVersion{{Name: "remote"}}}
	if !reverse.priorityOverlap(backup) || spec.priorityOverlap(backup) {
		t.Fatal("overlapping backup version")
	}
	backup.Kind = "exchange"
	backup.Path = "remote/nested"
	if !reverse.priorityOverlap(backup) {
		t.Fatal("overlapping exchange")
	}
	backup.Path = "remote2"
	if reverse.priorityOverlap(backup) {
		t.Fatal("unrelated directory blocked")
	}
	store := usbPlanStore{Plans: []usbPlan{{usbPlanSpec: spec, ID: "plan", Next: 100}}}
	if store.due(100) != "plan" || store.due(99) != "" {
		t.Fatal("minute schedule")
	}
	store.Plans[0].Paused = true
	if store.due(100) != "" {
		t.Fatal("paused plan ran")
	}
	spec.Hours = 1
	if spec.valid() {
		t.Fatal("ambiguous schedule")
	}
	spec.Hours = 0
	spec.Minutes = 1
	if spec.valid() {
		t.Fatal("unapproved frequency")
	}
	spec.Kind, spec.Conflict, spec.Minutes = "sync", "", 15
	if spec.valid() {
		t.Fatal("minute schedule leaked into other plan types")
	}
}

func TestUSBExchangePriorityPreservesPreviousFile(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	ctx := t.Context()
	const name = "nested/stock.csv"
	usbTestWrite(t, v.root, "local/"+name, "old")
	usbTestWrite(t, v.root, "remote/"+name, "new")
	reader := func(dir string) usbSnapshotReader {
		return usbSnapshotReader{disk: v, usbSnapshotSource: usbSnapshotSource{Volume: v.ID, Path: dir, Directory: true}}
	}
	local, remote := reader("local"), reader("remote")
	merge := func(policy string) []usbExchangeItem {
		t.Helper()
		src, e := remote.index(ctx)
		if e != nil {
			t.Fatal(e)
		}
		dst, e := local.index(ctx)
		if e != nil {
			t.Fatal(e)
		}
		tasks, _, e := usbMergeEntries(ctx, policy, remote, local, src, dst)
		if e != nil {
			t.Fatal(e)
		}
		return tasks
	}
	if len(merge("local")) != 0 {
		t.Fatal("priority reversed")
	}
	tasks := merge("peer")
	if len(tasks) != 1 || tasks[0].oldStamp == "" || !usbConflictSuffix.MatchString(tasks[0].dest) {
		t.Fatal(tasks)
	}
	item := tasks[0]
	write := func(file, text string) { t.Helper(); usbTestWrite(t, v.root, "local/"+file, text) }
	check := func(file, text string) {
		t.Helper()
		data, e := os.ReadFile(filepath.Join(v.root, "local", file))
		if e != nil || string(data) != text {
			t.Fatal(file, string(data), e)
		}
	}
	swap := func(allow bool) error { return a.swapUSBExchange(ctx, local, item, func() bool { return allow }) }
	write(item.dest, "bad")
	if swap(true) == nil {
		t.Fatal("accepted altered content")
	}
	write(item.dest, "new")
	if swap(false) == nil {
		t.Fatal("accepted stale realm")
	}
	check(name, "old")
	tasks = merge("peer")
	if len(tasks) != 1 || !tasks[0].reuse {
		t.Fatal("did not recover fully staged file")
	}
	item = tasks[0]
	if e := swap(true); e != nil {
		t.Fatal(e)
	}
	check(name, "new")
	check(item.dest, "old")
	if len(merge("peer")) != 0 {
		t.Fatal("repeated conflict")
	}
	write(name, "local edit")
	item = merge("peer")[0]
	write(item.dest, "new")
	write(name, "later edit")
	if swap(true) == nil {
		t.Fatal("overwrote a concurrent edit")
	}
	check(name, "later edit")
	check(item.dest, "new")
}
