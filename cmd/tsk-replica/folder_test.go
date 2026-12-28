package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFolderSnapshotsAtomicAndResumable(t *testing.T) {
	v := &vault{dir: t.TempDir(), secret: strings.Repeat("x", 40), readers: make(chan struct{}, 2)}
	id := newGeneration()
	data := func(name, value string, count int) []byte {
		b := new(bytes.Buffer)
		z := zip.NewWriter(b)
		if _, e := z.CreateHeader(&zip.FileHeader{Name: "Photos/"}); e != nil {
			t.Fatal(e)
		}
		for i := range count {
			f, e := z.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("Photos/%04d-%s", i, name), Method: zip.Store})
			if e != nil {
				t.Fatal(e)
			}
			if _, e = f.Write([]byte(value)); e != nil {
				t.Fatal(e)
			}
		}
		if e := z.Close(); e != nil {
			t.Fatal(e)
		}
		return b.Bytes()
	}
	request := func(method, q string, b []byte, match string) *httptest.ResponseRecorder {
		prefix := "/tsk-publish/"
		if method == "GET" {
			prefix = "/tsk-download/"
		}
		r := httptest.NewRequest(method, prefix+id+q, bytes.NewReader(b))
		if method == "GET" {
			if match != "deny" {
				r.SetBasicAuth("file", "reader")
			}
			if match == "resume" {
				r.Header.Set("Range", "bytes=1-3")
			}
		} else {
			r.SetBasicAuth("publisher", v.secret)
			r.Header.Set("X-Replica-Days", "3")
			r.Header.Set("X-Replica-Access", digest("reader"))
			r.Header.Set("X-Replica-Folder", "1")
			r.Header.Set("X-Replica-Name", "Photos.zip")
			if match != "" {
				r.Header.Set("If-Match", `"`+match+`"`)
			}
		}
		out := httptest.NewRecorder()
		v.ServeHTTP(out, r)
		return out
	}
	one := data("<file>.jpg", "first", 1)
	if request("HEAD", "", nil, "").Code != 204 || request("PUT", "", one, "").Code != 201 {
		t.Fatal("publish")
	}
	m, _ := v.read(id)
	old := filepath.Join(v.dir, m.binary(id))
	if w := request("GET", "?browse=1", nil, "deny"); w.Code != 401 {
		t.Fatal("missing authentication")
	}
	if w := request("GET", "?browse=1", nil, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "&lt;file&gt;") {
		t.Fatal("folder browser")
	}
	entry := "?entry=" + m.Digest + ".1"
	if w := request("GET", entry, nil, "resume"); w.Code != 206 || w.Body.String() != "irs" {
		t.Fatal("range", w.Code, w.Body.String())
	}
	if request("PUT", "", one[:len(one)/2], m.Digest).Code == 201 || request("PUT", "", one, digest("wrong")).Code != 412 {
		t.Fatal("accepted partial or stale PUT")
	}
	if w := request("GET", "", nil, ""); !bytes.Equal(w.Body.Bytes(), one) {
		t.Fatal("damaged prior copy")
	}
	next := data("тест.jpg", "second", 4095)
	if request("PUT", "", next, m.Digest).Code != 201 {
		t.Fatal("refresh")
	}
	if current, ok := v.read(id); !ok || current.Until != m.Until || current.Password != m.Password {
		t.Fatal("changed credentials or expiry")
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("old data survived replacement")
	}
	if request("GET", entry, nil, "").Code != 404 {
		t.Fatal("stale index rebound")
	}
	if w := request("GET", "", nil, ""); !bytes.Equal(w.Body.Bytes(), next) {
		t.Fatal("wrong snapshot")
	}
	if request("DELETE", "", nil, "").Code != 204 || request("GET", "?browse=1", nil, "").Code != 404 {
		t.Fatal("revocation")
	}
	if files, _ := os.ReadDir(v.dir); len(files) > 0 {
		t.Fatal("orphaned snapshot")
	}
}
