package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOfflineReplica(t *testing.T) {
	v := &vault{dir: t.TempDir(), secret: strings.Repeat("x", 40), readers: make(chan struct{}, 2)}
	id := strings.Repeat("a", 48)
	publish := "/tsk-publish/" + id
	read := "/tsk-download/" + id
	secret := "independent random example"
	request := func(method, path, user, password string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader("example"))
		r.Header.Set("X-Replica-Days", "3")
		r.Header.Set("X-Replica-Access", digest(secret))
		r.Header.Set("X-Replica-Name", "video.mp4")
		r.SetBasicAuth(user, password)
		if method == "GET" {
			r.Header.Set("Range", "bytes=1-3")
		}
		w := httptest.NewRecorder()
		v.ServeHTTP(w, r)
		return w
	}
	if request("PUT", publish, "publisher", "no").Code != 403 || request("GET", read, "file", secret).Code != 404 {
		t.Fatal("not uploaded")
	}
	first := request("PUT", publish, "publisher", v.secret)
	if first.Code != 201 || first.Header().Get("X-Replica-Digest") != digest("example") {
		t.Fatal("upload", first.Code)
	}
	if request("PUT", publish, "publisher", v.secret).Code != 409 {
		t.Fatal("overwrite")
	}
	if request("GET", read, "file", v.secret).Code != 401 || request("HEAD", read, "file", "").Code != 401 {
		t.Fatal("auth")
	}
	r := request("GET", read, "file", secret)
	if r.Code != 206 || r.Body.String() != "xam" || !strings.Contains(r.Header().Get("Content-Disposition"), "video.mp4") {
		t.Fatal("range/name", r.Code)
	}
	if request("DELETE", publish, "file", secret).Code != 403 || request("DELETE", publish, "publisher", v.secret).Code != 204 || request("GET", read, "file", secret).Code != 404 {
		t.Fatal("revoke")
	}
	if request("PUT", publish, "publisher", v.secret).Code != 201 {
		t.Fatal("second")
	}
	m, ok := v.read(id)
	if !ok || m.Until < time.Now().Unix() {
		t.Fatal("metadata")
	}
	m.Until = 1
	b, _ := json.Marshal(m)
	path := filepath.Join(v.dir, id+".json")
	if os.WriteFile(path, b, 0600) != nil || request("GET", read, "file", secret).Code != 404 {
		t.Fatal("expired")
	}
	v.purge()
	if _, e := os.Stat(filepath.Join(v.dir, id+".bin")); !os.IsNotExist(e) {
		t.Fatal("cleanup")
	}

}

func TestReplicaRestartAfterPartialWrite(t *testing.T) {
	v := &vault{dir: t.TempDir(), secret: strings.Repeat("x", 40), readers: make(chan struct{}, 2)}
	id := strings.Repeat("a", 48)
	base := filepath.Join(v.dir, id)
	other := filepath.Join(v.dir, "unrelated.bin")
	for _, name := range []string{base + ".bin", base + ".json.part", other} {
		if e := os.WriteFile(name, []byte("aborted"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	v.purge()
	for _, name := range []string{base + ".bin", base + ".json.part"} {
		if _, e := os.Stat(name); !os.IsNotExist(e) {
			t.Fatal("orphaned file", name, e)
		}
	}
	if _, e := os.Stat(other); e != nil {
		t.Fatal("unrelated file removed", e)
	}
	put := func(days string, truncated bool) int {
		r := httptest.NewRequest("PUT", "/tsk-publish/"+id, strings.NewReader("payload"))
		r.Header.Set("X-Replica-Days", days)
		r.Header.Set("X-Replica-Access", digest("test"))
		r.SetBasicAuth("publisher", v.secret)
		if truncated {
			r.ContentLength++
		}
		w := httptest.NewRecorder()
		v.ServeHTTP(w, r)
		return w.Code
	}
	for _, days := range []string{"0", "-1", "31", "1.5"} {
		if put(days, false) != 400 {
			t.Fatal("bad expiry accepted")
		}
	}
	if put("1", true) != 500 {
		t.Fatal("short PUT accepted")
	}
	if _, e := os.Stat(base + ".bin"); !os.IsNotExist(e) {
		t.Fatal("failed PUT left data")
	}
	start := time.Now().Unix()
	if put("30", false) != 201 {
		t.Fatal("retry failed")
	}
	v.purge()
	m, ok := v.read(id)
	if !ok || m.Until < start+30*86400 || m.Until > time.Now().Unix()+30*86400 {
		t.Fatal("wrong expiry")
	}
	if _, e := os.Stat(base + ".json.part"); !os.IsNotExist(e) {
		t.Fatal("publication left temporary metadata")
	}
	f, ok := v.open(id, m)
	if !ok {
		t.Fatal("reader unavailable")
	}
	defer v.release(f)
	if !v.remove(id) {
		t.Fatal("could not revoke")
	}
	if _, e := f.Read(make([]byte, 1)); e == nil {
		t.Fatal("revoked stream still active")
	}
	if put("1", false) != 201 {
		t.Fatal("could not publish again")
	}
	if stale, ok := v.open(id, m); ok {
		v.release(stale)
		t.Fatal("old authorization opened new object")
	}
}
