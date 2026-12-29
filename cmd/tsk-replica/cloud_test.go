package main

import (
	"archive/zip"
	"bytes"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCloudLifecycle(t *testing.T) {
	v := &vault{dir: t.TempDir(), secret: strings.Repeat("x", 40), readers: make(chan struct{}, 2)}
	id := newGeneration()
	upload := func(name, match string, code int) string {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		z.Create("demo/")
		f, e := z.CreateHeader(&zip.FileHeader{Name: "demo/" + name, Method: zip.Store})
		if e != nil {
			t.Fatal(e)
		}
		f.Write([]byte("12345678"))
		z.Close()
		r := httptest.NewRequest("PUT", "/tsk-publish/"+id, &b)
		r.SetBasicAuth("publisher", v.secret)
		r.Header.Set("X-Replica-Days", "2")
		r.Header.Set("X-Replica-Access", digest("read"))
		r.Header.Set("X-Replica-Folder", "1")
		if match != "" {
			r.Header.Set("If-Match", `"`+match+`"`)
		}
		w := httptest.NewRecorder()
		v.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("put %d", w.Code)
		}
		return w.Header().Get("X-Replica-Digest")
	}
	cloud := func(body string, code int) {
		r := httptest.NewRequest("POST", "/tsk-publish/"+id, strings.NewReader(body))
		r.SetBasicAuth("publisher", v.secret)
		r.Header.Set("X-Replica-Action", "cloud")
		w := httptest.NewRecorder()
		v.ServeHTTP(w, r)
		if w.Code != code || strings.Contains(w.Body.String(), digest("guest")) {
			t.Fatalf("cloud %d wanted %d", w.Code, code)
		}
	}
	get := func(q string, code int) string {
		r := httptest.NewRequest("GET", "/tsk-download/"+id+q, nil)
		r.SetBasicAuth("alice", "guest")
		if q == "" {
			r.Header.Set("Range", "bytes=1-3")
		}
		w := httptest.NewRecorder()
		v.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("get %d wanted %d", w.Code, code)
		}
		return w.Body.String()
	}
	v.quota = 4
	upload("one", "", 507)
	v.quota = 1 << 20
	first := upload("one", "", 201)
	cloud(`{"op":"keep"}`, 200)
	cloud(`{"op":"add","name":"file","key":"`+digest("guest")+`","limit":5}`, 400)
	cloud(`{"op":"add","name":"alice","key":"`+digest("guest")+`","limit":5}`, 200)
	get("", 206)
	get("", 403)
	second := upload("two", first, 201)
	v.purge()
	if page := get("?browse=1", 200); !strings.Contains(page, "Поиск") || !strings.Contains(page, second) {
		t.Fatal("listing")
	}
	get("", 403)
	cloud(`{"op":"limit","name":"alice","limit":6}`, 200)
	get("", 206)
	m, _ := v.read(id)
	f, ok := v.open(id, m)
	if !ok {
		t.Fatal("open")
	}
	cloud(`{"op":"trash"}`, 200)
	if _, e := f.Stat(); e == nil {
		t.Fatal("open reader survived trash")
	}
	get("", 404)
	v.purge()
	upload("three", second, 412)
	cloud(`{"op":"restore"}`, 200)
	cloud(`{"op":"rollback","previous":"`+second+`"}`, 409)
	cloud(`{"op":"rollback","previous":"`+first+`"}`, 200)
	if !strings.Contains(get("?browse=1", 200), first) {
		t.Fatal("old data lost")
	}
	cloud(`{"op":"remove","name":"alice"}`, 200)
	get("", 401)
	cloud(`{"op":"forget"}`, 200)
	m, _ = v.read(id)
	if m.Keep || m.Previous.Generation != "" {
		t.Fatal("history retained")
	}
	m.TrashUntil = 1
	if !v.persist(filepath.Join(v.dir, id+".json"), m) {
		t.Fatal("write")
	}
	v.purge()
	if entries, _ := os.ReadDir(v.dir); len(entries) != 0 {
		t.Fatal("cleanup failed", len(entries))
	}
}
