package main

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func publicArchiveFiles(t *testing.T, w *httptest.ResponseRecorder) map[string]string {
	t.Helper()
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/zip" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") || w.Header().Get("Accept-Ranges") != "none" {
		t.Fatalf("zip response %d", w.Code)
	}
	z, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range z.File {
		if f.Method != zip.Store {
			t.Fatal("unexpected compression")
		}
		r, e := f.Open()
		if e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(r)
		r.Close()
		if e != nil {
			t.Fatal(e)
		}
		if _, ok := files[f.Name]; ok {
			t.Fatal("duplicate")
		}
		files[f.Name] = string(b)
	}
	return files
}
func TestPublicFolderZip(t *testing.T) {
	s, v, l, send := setupLinkBrowser(t, true, 0)
	usbTestWrite(t, v.root, "out/Фото/тест 1.txt", "hello")
	usbTestWrite(t, v.root, "out/Фото/.hidden", "private")
	usbTestWrite(t, v.root, "out/test.key", "private")
	usbTestWrite(t, v.root, "outside", "private")
	if err := os.Mkdir(filepath.Join(v.root, "out", "empty"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../outside", filepath.Join(v.root, "out", "alias")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(v.root, "outside"), filepath.Join(v.root, "out", "hard")); err != nil {
		t.Fatal(err)
	}
	whole := linkFolderZip(l, "")
	one := linkFolderZip(l, "Фото")
	index := send("GET", linkChildPath(l, "", 0), "").Body.String()
	for _, want := range []string{"Скачать папку ZIP", whole, one, "demo.txt", "Открыть папку"} {
		if !strings.Contains(index, want) {
			t.Fatal("missing", want)
		}
	}
	for _, bad := range []string{whole + "/", whole + "/-", whole + "//", linkFolderZip(l, "../"), linkFolderZip(l, "demo.txt"), linkFolderZip(l, "alias"), linkFolderZip(l, "Фото/.."), whole + "/a/b", whole + "?p=1"} {
		if send("GET", bad, "").Code != 404 {
			t.Error("bad archive accepted")
		}
	}
	if send("GET", whole, "bytes=0-").Code != 404 {
		t.Error("unexpected range")
	}
	if head := send("HEAD", whole, ""); head.Code != 200 || head.Body.Len() > 0 {
		t.Fatal("HEAD")
	}
	all := send("GET", whole, "")
	files := publicArchiveFiles(t, all)
	if len(files) != 5 || files["out/demo.txt"] != "alpha" || files["out/Фото/тест 1.txt"] != "hello" {
		t.Fatal(files)
	}
	if _, ok := files["out/empty/"]; !ok {
		t.Fatal("empty folder missing")
	}
	sub := send("GET", one, "")
	files = publicArchiveFiles(t, sub)
	if len(files) != 2 || files["Фото/тест 1.txt"] != "hello" {
		t.Fatal(files)
	}
	cfg, _ := s.readLinks()
	s.shares.public.merge(&cfg)
	if cfg.Links[0].Downloads != 2 || cfg.Links[0].Bytes != int64(all.Body.Len()+sub.Body.Len()) {
		t.Fatal("zip metrics")
	}
}
func TestPublicFolderZipLimit(t *testing.T) {
	s, _, l, send := setupLinkBrowser(t, true, 1)
	whole := linkFolderZip(l, "")
	if send("HEAD", whole, "").Code != 200 || send("GET", whole, "bytes=1-2").Code != 404 {
		t.Fatal("metadata")
	}
	publicArchiveFiles(t, send("GET", whole, ""))
	if send("GET", whole, "").Code != 404 || send("GET", linkChildPath(l, "demo.txt", 0), "").Code != 404 {
		t.Fatal("quota bypass")
	}
	cfg, _ := s.readLinks()
	if cfg.Links[0].Downloads != 1 {
		t.Fatal("charged per member")
	}
}
