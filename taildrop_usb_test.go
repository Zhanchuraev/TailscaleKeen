package main

import (
	"context"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func dropUSBExpect(t *testing.T, err error, status int) {
	t.Helper()
	if e, ok := asError(err); !ok || e.Status != status {
		t.Fatalf("want HTTP %d, got %v", status, err)
	}
}

func dropUSBAllow() bool { return true }

func TestTaildropUSBInput(t *testing.T) {
	s := &Service{state: t.TempDir()}
	for _, bad := range []M{
		{"revision": "stale"}, {"volume": "/opt"}, {"path": "/tmp"}, {"path": ""}, {"path": "a/../b"}, {"path": "a//b"},
		{"name": "../file"}, {"name": "folder/a"}, {"name": ".env"}, {"name": "script.sh"}, {"name": "test.partial"},
		{"size": -1.0}, {"size": "1"}, {"size": 1.1}, {"size": nil}, {"size": math.NaN()}, {"unknown": "x"}, {"size": float64(dropMax + 1)},
	} {
		p := M{"volume": strings.Repeat("a", 64), "path": "Inbox", "name": "test.txt", "size": 1.0, "revision": strings.Repeat("f", 64)}
		for key, val := range bad {
			p[key] = val
		}
		want := 400
		if bad["size"] == float64(dropMax+1) {
			want = 413
		}
		_, err := s.saveDropUSB(t.Context(), nil, p)
		dropUSBExpect(t, err, want)
	}
}

func TestTaildropUSBNoClobber(t *testing.T) {
	v := usbFixture(t)
	s := &Service{state: t.TempDir()}
	ctx := t.Context()
	const name = "Фото 1.jpg"
	const dir = "Inbox"
	data := strings.Repeat("a\x00b", 34000)
	size := int64(len(data))
	usbTestWrite(t, v.root, "Inbox/keep", "ok")
	td := newTaildropAPI()
	gets := 0
	td.client.Transport = dropRoundTrip(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.Method + " " + req.URL.Path {
		case "GET /localapi/v0/files/":
			body = string(jsonBytes([]M{{"Name": name, "Size": size}}))
		case "GET /localapi/v0/files/" + name:
			gets++
			body = data
		default:
			t.Fatalf("unexpected request to inbox %s %s", req.Method, req.URL)
		}
		return &http.Response{StatusCode: 200, ContentLength: int64(len(body)), Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	save := func(n int64) error {
		return s.copyUSBNew(ctx, v, dir, name, n, func() (io.ReadCloser, error) { return td.open(ctx, name, n) }, dropUSBAllow)
	}
	dropUSBExpect(t, save(size+1), 409)
	if e := save(size); e != nil {
		t.Fatal(e)
	}
	dropUSBExpect(t, save(size), 409)
	path := filepath.Join(v.root, dir, name)
	if got, e := os.ReadFile(path); e != nil || string(got) != data || gets != 1 {
		t.Fatalf("bad copy, err=%v gets=%d", e, gets)
	}
	if e := s.writeUSBNew(ctx, v, dir, "empty", 0, strings.NewReader(""), dropUSBAllow); e != nil {
		t.Fatal(e)
	}
	if st, e := os.Stat(filepath.Join(v.root, dir, "empty")); e != nil || st.Size() != 0 {
		t.Fatal("empty file missing")
	}
	if entries, e := os.ReadDir(filepath.Join(v.root, dir)); e != nil || len(entries) != 3 {
		t.Fatalf("temporary files %v %v", entries, e)
	}
}

type dropUSBReader func([]byte) (int, error)

func (read dropUSBReader) Read(b []byte) (int, error) { return read(b) }

func TestTaildropUSBAborted(t *testing.T) {
	v := usbFixture(t)
	s := &Service{state: t.TempDir()}
	path := filepath.Join(v.root, "Inbox")
	if e := os.Mkdir(path, 0700); e != nil {
		t.Fatal(e)
	}
	write := func(ctx context.Context, r io.Reader, allowed func() bool) error {
		return s.writeUSBNew(ctx, v, "Inbox", "file", 3, r, allowed)
	}
	ctx := t.Context()
	s.dropSaving.Store(true)
	dropUSBExpect(t, write(ctx, strings.NewReader("abc"), dropUSBAllow), 429)
	s.dropSaving.Store(false)
	for _, r := range []io.Reader{
		strings.NewReader("ab"), strings.NewReader("abcd"),
		dropUSBReader(func(p []byte) (int, error) { return copy(p, "abc"), io.ErrUnexpectedEOF }),
	} {
		dropUSBExpect(t, write(ctx, r, dropUSBAllow), 503)
	}
	cancelled, cancel := context.WithCancel(ctx)
	defer cancel()
	dropUSBExpect(t, write(cancelled, dropUSBReader(func(p []byte) (int, error) {
		cancel()
		return copy(p, "abc"), io.EOF
	}), dropUSBAllow), 503)
	calls := 0
	dropUSBExpect(t, write(ctx, strings.NewReader("abc"), func() bool { calls++; return calls == 1 }), 403)
	if calls != 2 || s.dropSaving.Load() {
		t.Fatal("access not rechecked or writer not released")
	}
	if entries, e := os.ReadDir(path); e != nil || len(entries) != 0 {
		t.Fatalf("incorrect publication %v %v", entries, e)
	}
}

func TestTaildropUSBTargetChanged(t *testing.T) {
	v := usbFixture(t)
	s := &Service{state: t.TempDir()}
	usbTestWrite(t, v.root, "Inbox/keep", "original")
	path := filepath.Join(v.root, "Inbox")
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	check(os.Symlink("keep", filepath.Join(path, "alias")))
	check(os.Link(filepath.Join(path, "keep"), filepath.Join(path, "hard")))
	check(os.Symlink(path, filepath.Join(v.root, "alias")))
	write := func(v usbVolume, dir, name string, hook func()) error {
		return s.writeUSBNew(t.Context(), v, dir, name, 3, dropUSBReader(func(p []byte) (int, error) {
			hook()
			return copy(p, "abc"), io.EOF
		}), dropUSBAllow)
	}
	failRead := func() { t.Fatal("opened source before checking USB target") }
	bad := v
	bad.mountID = "wrong"
	dropUSBExpect(t, write(bad, "Inbox", "ok", failRead), 409)
	dropUSBExpect(t, write(v, "alias", "ok", failRead), 409)
	dropUSBExpect(t, write(v, "Inbox", "alias", failRead), 409)
	dropUSBExpect(t, write(v, "Inbox", "hard", failRead), 409)
	dropUSBExpect(t, write(v, "Inbox", "raced", func() { usbTestWrite(t, v.root, "Inbox/raced", "original") }), 409)
	moved := filepath.Join(v.root, "moved")
	dropUSBExpect(t, write(v, "Inbox", "swapped", func() {
		check(os.Rename(path, moved))
		check(os.Mkdir(path, 0700))
	}), 409)
	for _, name := range []string{"keep", "alias", "hard", "raced"} {
		data, e := os.ReadFile(filepath.Join(moved, name))
		check(e)
		if string(data) != "original" {
			t.Fatal("overwritten", name)
		}
	}
	for folder, want := range map[string]int{path: 0, moved: 4} {
		entries, e := os.ReadDir(folder)
		check(e)
		if len(entries) != want {
			t.Fatalf("unexpected publication in %s %v", folder, entries)
		}
	}
}

func TestTaildropUSBStageFallback(t *testing.T) {
	v := usbFixture(t)
	dir, e := v.open("")
	if e != nil {
		t.Fatal(e)
	}
	defer dir.Close()
	stage := func() *dropUSBStaged {
		s, e := dropUSBStage(int(dir.Fd()), false)
		if e != nil {
			t.Fatal(e)
		}
		return s
	}
	first := stage()
	defer first.discard()
	if e = first.commit("final", 0); e != nil {
		t.Fatal(e)
	}
	second := stage()
	if e = second.commit("final", 0); e != syscall.EEXIST {
		t.Fatalf("no replace: %v", e)
	}
	second.discard()
	replaced := stage()
	temp := filepath.Join(v.root, replaced.temp)
	if e = os.Remove(temp); e != nil {
		t.Fatal(e)
	}
	if e = os.Symlink("final", temp); e != nil {
		t.Fatal(e)
	}
	if e = replaced.commit("other", 0); e == nil {
		t.Fatal("published symlink")
	}
	replaced.discard()
	if dest, e := os.Readlink(temp); e != nil || dest != "final" {
		t.Fatal("removed foreign link")
	}
	linked := stage()
	if e = os.Link(filepath.Join(v.root, linked.temp), filepath.Join(v.root, "link")); e != nil {
		t.Fatal(e)
	}
	if e = linked.commit("other", 0); e == nil {
		t.Fatal("published hardlink")
	}
	linked.discard()
	if entries, e := os.ReadDir(v.root); e != nil || len(entries) != 3 {
		t.Fatalf("unexpected files %v %v", entries, e)
	}
}

func TestTaildropUSBReserve(t *testing.T) {
	st := syscall.Statfs_t{Bsize: 4096, Bavail: 2048}
	if !dropUSBRoom(st, 0, false) || dropUSBRoom(st, 1, false) || dropUSBRoom(st, 0, true) {
		t.Fatal("USB reserve")
	}
	st.Bavail = 240 * 256
	if !dropUSBRoom(st, 0, true) || dropUSBRoom(st, 1, true) {
		t.Fatal("Entware reserve")
	}
	for _, e := range []error{syscall.ENOSPC, syscall.EDQUOT} {
		dropUSBExpect(t, dropUSBError(e), 507)
	}
}
