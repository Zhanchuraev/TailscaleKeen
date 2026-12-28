package main

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOwnerOnlyRescue(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/api/rescue", nil)
	for _, role := range []string{"owner", "admin", "viewer", ""} {
		if (&Session{role: role}).allowed(r) != (role == "owner") {
			t.Fatal(role)
		}
	}
}
func TestRestorePrivateVolume(t *testing.T) {
	v := usbFixture(t)
	m := rescueInfo{Format: 1, Model: "test", Firmware: "5", Arch: "arm64", Created: 100}
	src := t.TempDir()
	usbTestWrite(t, src, "etc/fake", "settings")
	usbTestWrite(t, src, "share/tsk-public/other", "unrelated")
	writer := func(w io.Writer) error { return rescueCreate(src, m, []byte(strings.Repeat("cfg", 17)), w) }
	name, e := rescueStore(v, m, writer)
	if e != nil {
		t.Fatal(e)
	}
	files := rescueCatalog(v)["files"].([]string)
	if len(files) != 1 || files[0] != name || usbPathOK(rescueFolder+"/"+name) {
		t.Fatal(files)
	}
	if _, e := rescueStore(v, m, func(dst io.Writer) error { _, e := io.WriteString(dst, "bad"); return e }); e == nil {
		t.Fatal("broken stream")
	}
	if _, e := rescueProcess(v, m, "../"+name, ""); e == nil {
		t.Fatal("traversal")
	}
	wrong := m
	wrong.Arch = "different"
	if _, e := rescueProcess(v, wrong, name, ""); !errors.Is(e, errRescueIncompatible) {
		t.Fatal("different architecture", e)
	}
	info, e := rescueProcess(v, m, name, "")
	if e != nil || info["state"] != "verified" || info["items"].(int) < 3 || info["created"] != int64(100) {
		t.Fatal(e, info)
	}
	if _, e := rescueProcess(v, m, name, "changed"); e == nil {
		t.Fatal("stale")
	}
	if rows, e := os.ReadDir(filepath.Join(v.root, rescueFolder)); e != nil || len(rows) != 1 {
		t.Fatal("leftovers", e)
	}
	restored, e := rescueProcess(v, m, name, gs(info, "revision"))
	if e != nil || restored["state"] != "restored" {
		t.Fatal(e)
	}
	base := filepath.Join(v.root, gs(restored, "destination"), "opt")
	if b, e := os.ReadFile(filepath.Join(base, "etc/fake")); e != nil || string(b) != "settings" {
		t.Fatal(e)
	}
	if _, e := os.Stat(filepath.Join(base, usbEntware)); !os.IsNotExist(e) {
		t.Fatal("included public USB content")
	}
	if e = os.Chmod(filepath.Join(v.root, rescueFolder, name), 0644); e != nil {
		t.Fatal(e)
	}
	if _, e := rescueProcess(v, m, name, ""); e == nil {
		t.Fatal("loose permissions")
	}
	v.Base = usbEntware
	if _, e := rescueDir(v, true); e == nil {
		t.Fatal("live drive")
	}
}
