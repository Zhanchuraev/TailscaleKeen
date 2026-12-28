package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

type batchFixture struct {
	s    *Service
	v    usbVolume
	l    publicLink
	send func(string, string, string, func(*http.Request)) *httptest.ResponseRecorder
}

func batchSetup(t *testing.T, files int64) batchFixture {
	t.Helper()
	s, v, _, send := linkRequestFixture(t)
	c, e := s.readLinks()
	if e != nil {
		t.Fatal(e)
	}
	l := &c.Links[0]
	l.UploadMiB, l.Limit, l.UploadBatch = 65536, files, true
	if e = c.validate(); e != nil {
		t.Fatal(e)
	}
	if e = s.installLinks(c, l, nil, nil); e != nil {
		t.Fatal(e)
	}
	// Confirm that the old static upload form is unavailable on an
	// advanced grant, and establish normal HTTP Basic authentication.
	page := send("GET", "/u/"+l.Token, "", nil)
	if page.Code != 200 || !strings.Contains(page.Body.String(), "webkitdirectory") || strings.Contains(page.Body.String(), "@chunk") || strings.Contains(page.Body.String(), "private-note") || strings.Contains(page.Body.String(), l.Token) {
		t.Fatal("sender form", page.Code)
	}
	return batchFixture{s, v, *l, send}
}
func (f batchFixture) part(op, key, name string, total, offset int64, raw string, edit func(*http.Request)) *httptest.ResponseRecorder {
	return f.send("POST", "/u/"+f.l.Token, raw, func(r *http.Request) {
		r.Header.Set("X-TSK-Upload", op)
		r.Header.Set("X-TSK-Key", strings.Repeat(key, 64))
		r.Header.Set("X-TSK-Name", base64.RawURLEncoding.EncodeToString([]byte(name)))
		r.Header.Set("X-TSK-Size", strconv.FormatInt(total, 10))
		r.Header.Set("X-TSK-Offset", strconv.FormatInt(offset, 10))
		if edit != nil {
			edit(r)
		}
	})
}
func (f batchFixture) status(t *testing.T, key, name string, total int64) uploadCheckpoint {
	t.Helper()
	res := f.part("status", key, name, total, 0, "", nil)
	var c uploadCheckpoint
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &c) != nil {
		t.Fatal("status", res.Code)
	}
	return c
}

func TestUploadModesAndBounds(t *testing.T) {
	_, v, _, _ := linkRequestFixture(t)
	var c linkConfig
	p := M{"action": "request", "confirm": true, "mode": "keendns", "domain": "files.router.example:8443", "bind": "127.0.0.1", "port": 18100, "peer": "", "volume": v.ID, "path": "out", "password": "unit-test-fixture", "expires": float64(time.Now().Unix() + 3600), "revision": c.revision(), "uploadMiB": 65536, "uploadCount": 256, "uploadBatch": true}
	cfg, l, e := c.change(p, nil, nil, []usbVolume{v})
	if e != nil || l == nil || l.UploadMiB != 65536 || !l.UploadBatch || l.Limit != 256 || cfg.validate() != nil {
		t.Fatal("explicit batch", e)
	}
	for k, val := range (M{"uploadMiB": 65537, "uploadCount": 257, "uploadBatch": false, "action": "create", "password": ""}) {
		old := p[k]
		p[k] = val
		if _, _, e = c.change(p, nil, nil, []usbVolume{v}); e == nil {
			t.Fatal("accepted", k)
		}
		p[k] = old
	}
	delete(p, "uploadBatch")
	if _, _, e = c.change(p, nil, nil, []usbVolume{v}); e == nil {
		t.Fatal("increased a legacy limit")
	}
	cfg.Links[0].UploadBatch = false
	if cfg.validate() == nil {
		t.Fatal("downgrade allowed")
	}
}

func TestUploadBatchPrivateResumeAndQuota(t *testing.T) {
	f := batchSetup(t, 1)
	const name = "Отчёты/Март/таблица.csv"
	const total = uploadChunkSize + 5
	head := strings.Repeat("a", int(uploadChunkSize))
	if got := f.part("chunk", "a", name, total, 0, head, nil); got.Code != 204 {
		t.Fatal("block", got.Code)
	}
	if f.s.dropSaving.Load() || f.s.shares.public.inbox.notice() != nil {
		t.Fatal("temporary block held the writer or announced a file")
	}
	root := filepath.Join(f.v.root, "out", f.l.uploadName())
	if _, e := os.Stat(root); !os.IsNotExist(e) {
		t.Fatal("published partial file")
	}
	if r := f.part("chunk", "b", "other.txt", 1, 0, "b", nil); r.Code != 429 {
		t.Fatal("reserved slot bypass", r.Code)
	}
	if r := f.part("chunk", "a", name, total, 0, head, nil); r.Code != 409 {
		t.Fatal("rewound")
	}
	if r := f.part("chunk", "a", "other.csv", total, uploadChunkSize, "hello", nil); r.Code != 409 {
		t.Fatal("changed relative name")
	}
	if r := f.part("status", "a", name, total, 0, "", func(r *http.Request) { r.SetBasicAuth("file", "wrong-password") }); r.Code != 401 {
		t.Fatal("cached credentials ignored")
	}
	short := f.part("chunk", "a", name, total, uploadChunkSize, "hi", func(r *http.Request) { r.ContentLength = 5 })
	if short.Code != 409 {
		t.Fatal("short body accepted", short.Code)
	}
	sum := sha256.Sum256([]byte(head))
	c := f.status(t, "a", name, total)
	if c.Remaining != 1 || c.Offset != uploadChunkSize || c.Done || c.Proof != uploadProof("", sum[:]) {
		t.Fatal("changed checkpoint")
	}
	if got := f.part("chunk", "a", name, total, uploadChunkSize, "hello", nil); got.Code != 201 {
		t.Fatal("final", got.Code)
	}
	if receipt := f.status(t, "a", name, total); !receipt.Done || receipt.Remaining != 0 {
		t.Fatal("lost response could not be acknowledged")
	}
	if got := f.part("status", "b", name, total, 0, "", nil); got.Code != 404 {
		t.Fatal("receipt leak")
	}
	if got := f.part("chunk", "a", name, total, uploadChunkSize, "hello", nil); got.Code != 404 {
		t.Fatal("quota exceeded")
	}
	b, e := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
	if e != nil || string(b) != head+"hello" {
		t.Fatal("data mismatch", e)
	}
	cfg, _ := f.s.readLinks()
	f.s.shares.public.merge(&cfg)
	if cfg.Links[0].Downloads != 1 || cfg.Links[0].Bytes != total {
		t.Fatal("wrong billing")
	}
	notice := f.s.shares.public.inbox.notice()
	if notice == nil || notice.Count != 1 || strings.Contains(string(jsonBytes(notice)), name) || strings.Contains(string(jsonBytes(notice)), f.l.Token) {
		t.Fatal("inbox notice")
	}
}

func TestUploadBatchIsolationAndCancellation(t *testing.T) {
	f := batchSetup(t, 4)
	for _, name := range []string{"../outside", "a/../outside", "a//b", "/absolute", ".hidden/foo", "id_rsa", "shell.php", "C:\\file", "a/.tsk-control", "a/ends."} {
		if r := f.part("chunk", "a", name, 1, 0, "x", nil); r.Code != 404 {
			t.Fatal("unsafe name", name)
		}
	}
	for _, edit := range []func(*http.Request){
		func(r *http.Request) { r.Header.Add("X-TSK-Key", strings.Repeat("b", 64)) },
		func(r *http.Request) { r.Header.Set("Content-Range", "bytes 0-0/1") },
		func(r *http.Request) { r.Header.Set("Origin", "https://other.invalid") },
		func(r *http.Request) { r.Header.Set("X-TSK-Size", strconv.FormatInt(64<<30+1, 10)) },
		func(r *http.Request) { r.Header.Set("X-TSK-Offset", "000") },
		func(r *http.Request) { r.Header.Set("X-TSK-Upload", "1") },
		func(r *http.Request) { r.Header.Add("Authorization", "Basic bad") },
	} {
		if r := f.part("chunk", "a", "test.bin", 1, 0, "x", edit); r.Code != 404 && r.Code != 401 {
			t.Fatal("invalid headers accepted", r.Code)
		}
	}
	if f.part("status", "e", "big.bin", 64<<30, 0, "", nil).Code != 200 {
		t.Fatal("large files rejected")
	}
	if f.send("GET", "/d/"+f.l.Token, "", nil).Code != 404 || f.send("GET", "/u/"+f.l.Token+"/anything", "", nil).Code != 404 {
		t.Fatal("not write-only")
	}
	usbTestWrite(t, f.v.root, "out/"+f.l.uploadName()+"/safe.txt", "unchanged")
	if f.part("chunk", "a", "safe.txt", 1, 0, "x", nil).Code != 409 {
		t.Fatal("overwritten")
	}
	base := filepath.Join(f.v.root, "out", f.l.uploadName())
	if e := os.Symlink(f.v.root, filepath.Join(base, "link")); e != nil {
		t.Fatal(e)
	}
	if f.part("chunk", "b", "link/unsafe.txt", 1, 0, "x", nil).Code != 409 {
		t.Fatal("followed symlink")
	}
	if _, e := os.Stat(filepath.Join(f.v.root, "unsafe.txt")); !os.IsNotExist(e) {
		t.Fatal("file escaped")
	}
	if got, _ := os.ReadFile(filepath.Join(base, "safe.txt")); string(got) != "unchanged" {
		t.Fatal("overwrite")
	}
	for _, key := range []string{"c", "d"} {
		file := key + ".bin"
		if f.part("chunk", key, file, uploadChunkSize+1, 0, strings.Repeat(key, int(uploadChunkSize)), nil).Code != 204 {
			t.Fatal("start")
		}
		if key == "c" {
			if f.part("cancel", key, file, uploadChunkSize+1, 0, "", nil).Code != 204 || f.status(t, key, file, uploadChunkSize+1).Offset != 0 {
				t.Fatal("cancel")
			}
		}
	}
	f.s.shares.public.servers[f.l.Port].close()
	u := &f.s.shares.public.inbox
	for until := time.Now().Add(2 * time.Second); ; {
		u.mu.Lock()
		pending := len(u.waiting)
		u.mu.Unlock()
		if pending == 0 {
			break
		}
		if time.Now().After(until) {
			t.Fatal("revocation retained partial data")
		}
		time.Sleep(time.Millisecond)
	}
	cfg, _ := f.s.readLinks()
	if cfg.Links[0].Downloads != 0 || f.s.dropSaving.Load() {
		t.Fatal("charged failure")
	}
}

type uploadBarrier struct {
	io.Reader
	arrived chan struct{}
	release chan struct{}
}

func (b *uploadBarrier) Read(p []byte) (int, error) {
	if b.arrived != nil {
		b.arrived <- struct{}{}
		b.arrived = nil
		<-b.release
	}
	return b.Reader.Read(p)
}
func TestUploadBatchParallel(t *testing.T) {
	f := batchSetup(t, 3)
	arrived := make(chan struct{}, 2)
	release := make(chan struct{})
	done := make(chan int, 2)
	for _, key := range []string{"a", "b"} {
		go func() {
			out := f.part("chunk", key, "folder/"+key, 1, 0, key, func(r *http.Request) {
				r.Body = io.NopCloser(&uploadBarrier{r.Body, arrived, release})
			})
			done <- out.Code
		}()
	}
	deadline := time.After(4 * time.Second)
	for range 2 {
		select {
		case <-arrived:
		case <-deadline:
			close(release)
			t.Fatal("uploads were not concurrent")
		}
	}
	for _, key := range []string{"a", "c"} {
		if got := f.part("chunk", key, "folder/"+key, 1, 0, key, nil); got.Code != 429 {
			t.Errorf("unexpected admission %d", got.Code)
		}
	}
	close(release)
	for range 2 {
		if code := <-done; code != 201 {
			t.Fatal(code)
		}
	}
	if f.s.dropSaving.Load() {
		t.Fatal("writer leak")
	}
	if got := f.part("chunk", "c", "empty", 0, 0, "", nil); got.Code != 201 {
		t.Fatal("empty file", got.Code)
	}
	if n := f.s.shares.public.inbox.notice(); n == nil || n.Count != 3 {
		t.Fatal("missing notices")
	}
}
