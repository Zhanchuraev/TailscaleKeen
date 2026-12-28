package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestIncrementAndBoundCatalog(t *testing.T) {
	v := &vault{dir: t.TempDir(), secret: strings.Repeat("x", 40), readers: make(chan struct{}, 3)}
	a, b, cat := newGeneration(), newGeneration(), newGeneration()
	original := strings.Repeat("x", 13<<20)
	zipData := func(ref, content string) []byte {
		var out bytes.Buffer
		z := zip.NewWriter(&out)
		for _, x := range []struct{ name, value, stamp string }{{"Trip/", "", digest("dir")}, {"Trip/a.txt", original, digest("a")}, {"Trip/b.txt", content, digest(content)}} {
			if ref != "" && x.name == "Trip/a.txt" {
				x.value = ""
				x.stamp = "ref:" + ref
			}
			w, e := z.CreateHeader(&zip.FileHeader{Method: zip.Store, Name: x.name, Comment: x.stamp, Modified: time.Unix(1234567890, 0)})
			if e != nil {
				t.Fatal(e)
			}
			if _, e = w.Write([]byte(x.value)); e != nil {
				t.Fatal(e)
			}
		}
		if z.Close() != nil {
			t.Fatal("close")
		}
		return out.Bytes()
	}
	send := func(code int, method, id, action string, data []byte, match string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/tsk-publish/"+id, bytes.NewReader(data))
		r.SetBasicAuth("publisher", v.secret)
		r.Header.Set("X-Replica-Access", digest("original"))
		r.Header.Set("X-Replica-Days", "0")
		r.Header.Set("X-Replica-Protocol", "2")
		r.Header.Set("X-Replica-Folder", "1")
		r.Header.Set("X-Replica-Name", "Trip.zip")
		if action != "" {
			r.Header.Set("X-Replica-Action", action)
		}
		if action == "delta" {
			r.Header.Set("X-Replica-Delta", "1")
		}
		if match != "" {
			r.Header.Set("If-Match", `"`+match+`"`)
		}
		w := httptest.NewRecorder()
		v.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s %s: %d != %d", method, action, w.Code, code)
		}
		return w
	}
	for _, id := range []string{a, b} {
		send(201, "PUT", id, "", zipData("", "second"), "")
	}
	v.purge()
	old, ok := v.read(a)
	if !ok || old.Until != 0 {
		t.Fatal("indefinite copy")
	}
	manifest := send(200, "GET", a, "manifest", nil, old.Digest)
	if !strings.Contains(manifest.Body.String(), digest("a")) {
		t.Fatal("missing entry")
	}
	send(500, "POST", a, "delta", zipData(digest("different"), "new"), old.Digest)
	if after, _ := v.read(a); after != old {
		t.Fatal("lost old snapshot")
	}
	patch := zipData(digest("a"), "new")
	res := send(201, "POST", a, "delta", patch, old.Digest)
	if res.Header().Get("X-Replica-Transfer") != digest(string(patch)) {
		t.Fatal("transfer digest")
	}
	send(412, "POST", a, "delta", patch, old.Digest)
	after, ok := v.read(a)
	if !ok || after.Digest == old.Digest || after.Until != 0 {
		t.Fatal("missing update")
	}
	payload, _ := json.Marshal(map[string]any{"name": "<Test>", "ids": []string{a, b}, "days": 0, "access": digest("catalog")})
	send(200, "POST", cat, "catalog", payload, "")
	get := func(code int, q, password string) string {
		r := httptest.NewRequest("GET", "/tsk-download/"+cat+"?"+q, nil)
		r.SetBasicAuth("file", password)
		w := httptest.NewRecorder()
		v.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("catalog: %d != %d", w.Code, code)
		}
		return w.Body.String()
	}
	get(401, "browse=1", "original")
	if listing := get(200, "browse=1", "catalog"); !strings.Contains(listing, a) || strings.Contains(listing, "<Test>") {
		t.Fatal("listing")
	}
	get(404, "folder="+newGeneration()+"&browse=1", "catalog")
	path := "folder=" + a + "&"
	if !strings.Contains(get(200, path+"browse=1", "catalog"), a+"&amp;entry=") {
		t.Fatal("entry")
	}
	if get(200, path+"entry="+after.Digest+".2", "catalog") != "new" {
		t.Fatal("changed file")
	}
	zipBody := get(200, path+"zip=1", "catalog")
	z, e := zip.NewReader(strings.NewReader(zipBody), int64(len(zipBody)))
	if e != nil {
		t.Fatal(e)
	}
	f, e := z.File[1].Open()
	if e != nil {
		t.Fatal(e)
	}
	content, e := io.ReadAll(f)
	f.Close()
	if e != nil || string(content) != original {
		t.Fatal("reference lost")
	}
	send(200, "POST", cat, "renew", []byte(`{"days":3}`), "")
	if m, _ := v.read(cat); m.Until <= time.Now().Unix() {
		t.Fatal("renew")
	}
	if !strings.Contains(send(200, "GET", cat, "health", nil, "").Body.String(), `"folders":2`) {
		t.Fatal("health")
	}
	send(204, "DELETE", a, "", nil, "")
	get(404, path+"zip=1", "catalog")
	if strings.Contains(get(200, "browse=1", "catalog"), a) {
		t.Fatal("deleted folder")
	}
}
