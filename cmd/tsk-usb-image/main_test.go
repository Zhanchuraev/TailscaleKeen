package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOfflineImage(t *testing.T) {
	base := t.TempDir()
	source := filepath.Join(base, "source")
	b := bytes.Repeat([]byte{1, 2, 3, 4}, 4096)
	if e := os.WriteFile(source, b, 0600); e != nil {
		t.Fatal(e)
	}
	f, e := os.Open(source)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	disk1 := disk{strings.Repeat("a", 64), int64(len(b)), 512}
	path := filepath.Join(base, "disk.img")
	if e = createImage(f, disk1, path); e != nil {
		t.Fatal(e)
	}
	if createImage(f, disk1, path) == nil {
		t.Fatal("overwritten")
	}
	r, img, e := loadImage(path)
	if e != nil {
		t.Fatal(e)
	}
	defer img.Close()
	if _, e = confirmation(r, disk1); e == nil {
		t.Fatal("same disk")
	}
	dst := disk1
	dst.ID = strings.Repeat("b", 64)
	if _, e = confirmation(r, dst); e != nil {
		t.Fatal(e)
	}
	dst.Bytes += 512
	if _, e = confirmation(r, dst); e == nil {
		t.Fatal("size mismatch")
	}
	out, e := os.CreateTemp(base, "target")
	if e != nil {
		t.Fatal(e)
	}
	defer out.Close()
	if e = restoreImage(r, img, out); e != nil {
		t.Fatal(e)
	}
	b[0]++
	if checkImage(r, bytes.NewReader(b)) == nil || checkImage(r, bytes.NewReader(b[1:])) == nil {
		t.Fatal("corrupt image")
	}
	if _, _, e = openUSB(source, true); e == nil {
		t.Fatal("accepted regular file")
	}
	if _, _, e = openUSB("/dev/sdb1", true); e == nil {
		t.Fatal("accepted partition")
	}
}
