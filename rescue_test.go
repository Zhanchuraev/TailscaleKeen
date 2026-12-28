package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRescueStaging(t *testing.T) {
	src := t.TempDir()
	dest := t.TempDir()
	for _, p := range []string{"etc", "bin", "var/lib/opkg", "var/log", "data", "lib", "tmp"} {
		if err := os.MkdirAll(filepath.Join(src, p), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"etc/client", "bin/client", "var/lib/opkg/status", "var/log/private", "data/public.zip", "tmp/cache"} {
		if err := os.WriteFile(filepath.Join(src, p), []byte("test"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if e := os.Symlink("/opt/bin/client", filepath.Join(src, "bin", "app")); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink("/etc/shadow", filepath.Join(src, "etc", "outside")); e != nil {
		t.Fatal(e)
	}
	v := rescueInfo{Format: 1, Model: "router", Arch: "arm64", Firmware: "5.1", Created: 1}
	var buf bytes.Buffer
	cfg := []byte(strings.Repeat("startup\n", 20))
	if e := rescueCreate(src, v, cfg, &buf); e != nil {
		t.Fatal(e)
	}
	if _, e := rescueRead(bytes.NewReader(buf.Bytes()), v, ""); e != nil {
		t.Fatal(e)
	}
	wrong := v
	wrong.Model = "other"
	if _, e := rescueRead(bytes.NewReader(buf.Bytes()), wrong, dest); e == nil {
		t.Fatal("model check")
	}
	for _, size := range []int{1, buf.Len() / 2, buf.Len() - 3} {
		if _, e := rescueRead(bytes.NewReader(buf.Bytes()[:size]), v, dest); e == nil {
			t.Fatal("truncated", size)
		}
	}
	rows, e := os.ReadDir(dest)
	if e != nil || len(rows) != 0 {
		t.Fatal("partial staging visible")
	}
	dir, e := rescueRead(bytes.NewReader(buf.Bytes()), v, dest)
	if e != nil {
		t.Fatal(e)
	}
	for _, p := range []string{"opt/bin/app", "opt/bin/client", "opt/etc/client", "opt/var/lib/opkg/status"} {
		if b, e := os.ReadFile(filepath.Join(dir, p)); e != nil || string(b) != "test" {
			t.Fatal(p, e)
		}
	}
	for _, p := range []string{"opt/etc/outside", "opt/var/log", "opt/data", "opt/tmp"} {
		if _, e := os.Lstat(filepath.Join(dir, p)); !os.IsNotExist(e) {
			t.Fatal(p)
		}
	}
	if b, e := os.ReadFile(filepath.Join(dir, "startup-config.txt")); e != nil || !bytes.Equal(b, cfg) {
		t.Fatal("startup")
	}
}
func TestRescueBoundaries(t *testing.T) {
	for _, p := range []string{"/opt/etc/test", "opt/../etc/a", "opt/data", "opt/tmp", "opt/etc/a\\b", "opt/var/log", "../file", "opt/root/a", "opt/etc//f"} {
		if rescuePath(p) {
			t.Fatal(p)
		}
	}
	for _, dst := range []string{"../../../etc/shadow", "/var/log", "/opt/../../etc/shadow", "/etc/passwd", "/opt/../outside"} {
		if _, ok := rescueSymlink("opt/bin/test", dst); ok {
			t.Fatal(dst)
		}
	}
}
