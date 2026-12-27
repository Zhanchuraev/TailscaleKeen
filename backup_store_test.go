package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const storeTestFile = "tsk-20261201T120000Z-000000000001-0123456789abcdef01234567.tskb"

func TestStoreEnvelope(t *testing.T) {
	item := M{"schema": 1, "settings": M{"hostname": "portable", "routes": []any{"192.168.4.0/24"}}}
	pass := "test password 1"
	b, e := storeSeal(pass, storeTestFile, item)
	if e != nil || bytes.Contains(b, []byte("portable")) {
		t.Fatal(e)
	}
	out, e := storeOpen(pass, storeTestFile, b)
	if e != nil || !netEqual(out, item) {
		t.Fatal(e)
	}
	if _, e = storeOpen(pass+"a", storeTestFile, b); e == nil {
		t.Fatal("wrong password accepted")
	}
	if _, e = storeOpen(pass, strings.Replace(storeTestFile, "120000", "130000", 1), b); e == nil {
		t.Fatal("renamed archive accepted")
	}
	b[len(b)-1] ^= 1
	if _, e = storeOpen(pass, storeTestFile, b); e == nil {
		t.Fatal("corrupt archive accepted")
	}
	if len(storeCompare(gm(item, "settings"), gm(out, "settings"))) != 0 {
		t.Fatal("not equal")
	}
	if len(storeCompare(M{"snat": true}, M{"snat": false, "accept_dns": true})) != 2 {
		t.Fatal("missing change")
	}
}

func TestStoreUSB(t *testing.T) {
	root := t.TempDir()
	f, e := os.Open(root)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	disk := usbVolume{root: root, mountID: usbMountID(int(f.Fd()))}
	store, e := openBackupUSB(disk, true)
	if e != nil {
		t.Fatal(e)
	}
	defer store.close()
	b := []byte("archive")
	if e = store.put(storeTestFile, b); e != nil {
		t.Fatal(e)
	}
	if e = store.put(storeTestFile, b); e == nil {
		t.Fatal("overwrite")
	}
	if _, e = store.get("../" + storeTestFile); e == nil {
		t.Fatal("traversal")
	}
	if raw, e := store.get(storeTestFile); e != nil || !bytes.Equal(b, raw) {
		t.Fatal(e)
	}
	if files, e := store.list(); e != nil || len(files) != 1 || files[0] != storeTestFile {
		t.Fatal(files, e)
	}
	name := strings.Replace(storeTestFile, "120000", "130000", 1)
	if e = os.Symlink(filepath.Join(root, storeDir, storeTestFile), filepath.Join(root, storeDir, name)); e != nil {
		t.Fatal(e)
	}
	if _, e = store.get(name); e == nil {
		t.Fatal("symlink accepted")
	}
}

func TestStoreDAV(t *testing.T) {
	ctx := context.Background()
	q := M{"url": "https://files.example.org/backups/", "user": "test", "password": "example"}
	lookup := func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	if _, e := openBackupDAV(ctx, q, lookup); e == nil {
		t.Fatal("private address accepted")
	}
	q["url"] = "http://files.example.org/"
	if _, e := openBackupDAV(ctx, q, lookup); e == nil {
		t.Fatal("plain HTTP")
	}
	var raw []byte
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "test" || p != "example" {
			w.WriteHeader(401)
			return
		}
		switch r.Method {
		case "PUT":
			if r.Header.Get("If-None-Match") != "*" {
				w.WriteHeader(400)
				return
			}
			raw, _ = io.ReadAll(r.Body)
			w.WriteHeader(201)
		case "GET":
			w.Write(raw)
		case "PROPFIND":
			if r.Header.Get("Depth") != "1" {
				w.WriteHeader(400)
				return
			}
			w.WriteHeader(207)
			io.WriteString(w, `<d:multistatus xmlns:d="DAV:"><d:response><d:href>/backups/`+storeTestFile+`</d:href></d:response></d:multistatus>`)
		}
	}))
	defer server.Close()
	v := &backupDAV{ctx, server.Client(), server.URL + "/backups/", "test", "example"}
	defer v.close()
	if e := v.put(storeTestFile, []byte("test")); e != nil {
		t.Fatal(e)
	}
	if b, e := v.get(storeTestFile); e != nil || string(b) != "test" {
		t.Fatal(e)
	}
	if list, e := v.list(); e != nil || len(list) != 1 || list[0] != storeTestFile {
		t.Fatal(list, e)
	}
}
