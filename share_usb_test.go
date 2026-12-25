package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func usbFixture(t *testing.T) usbVolume {
	t.Helper()
	root := t.TempDir()
	f, e := os.Open(root)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	v := usbVolume{ID: strings.Repeat("a", 64), Name: "USB", mountID: usbMountID(int(f.Fd())), root: root}
	if v.mountID == "" {
		t.Fatal("Linux procfs mnt_id is required")
	}
	return v
}
func usbTestWrite(t *testing.T, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(p, []byte(text), 0600); e != nil {
		t.Fatal(e)
	}
}
func TestShareUSBMounts(t *testing.T) {
	id := "6193bc24-e31f-46da-8fbb-c9ed0584a024"
	first := "18 10 8:1 / /tmp/mnt/" + id + " rw,nosuid - ext4 /dev/sda1 rw\n"
	data := first +
		"19 10 8:17 / /tmp/mnt/F1AE-5001 rw - vfat /dev/sdb1 rw\n" +
		"20 10 8:17 / /opt rw - vfat /dev/sdb1 rw\n" +
		"21 10 8:1 /etc /tmp/mnt/1234-ABCD rw - ext4 /dev/sda1 rw\n" +
		"22 10 8:3 / /tmp/mnt/NOT_UUID rw - ext4 /dev/sda3 rw\n" +
		"23 10 7:0 / /tmp/mnt/1234-5678 rw - ext4 /dev/loop0 rw\n" +
		"24 10 8:23 / /tmp/mnt/1234-5566 rw - ext4 /dev/sdc1 rw\n" +
		"25 10 8:23 /system /opt rw - ext4 /dev/sdc1 rw\n"
	disks, e := usbMounts(strings.NewReader(data))
	if e != nil || len(disks) != 2 || disks[0].Base != "" || disks[1].Base != usbEntware || disks[0].ID == disks[1].ID || !usbIdentity.MatchString(disks[0].ID) {
		t.Fatal(disks, e)
	}
	moved, e := usbMounts(strings.NewReader(strings.ReplaceAll(first, "sda1", "sdc7")))
	if e != nil || len(moved) != 1 || moved[0].ID != disks[0].ID {
		t.Fatal("ID changed with device name")
	}
	changed, e := usbMounts(strings.NewReader(first + "20 10 8:1 / /opt rw - ext4 /dev/sda1 rw\n"))
	if e != nil || len(changed) != 1 || changed[0].ID == disks[0].ID {
		t.Fatal("changed disk role inherited access")
	}
	dup, e := usbMounts(strings.NewReader(first + first))
	if e != nil || len(dup) != 0 {
		t.Fatal("duplicate filesystem identity")
	}
	if strings.Contains(string(jsonBytes(disks)), id) || strings.Contains(string(jsonBytes(disks)), "/tmp/mnt") {
		t.Fatal("exposed raw mount name")
	}
}

func TestShareUSBIsolation(t *testing.T) {
	v := usbFixture(t)
	usbTestWrite(t, v.root, "etc/passwords.txt", "private")
	usbTestWrite(t, v.root, "Docs/hello.txt", "Hello")
	usbTestWrite(t, v.root, "Docs/secret.pem", "private")
	usbTestWrite(t, v.root, "Docs/.ssh/key", "private")
	usbTestWrite(t, v.root, "private.txt", "private")
	must := func(e error) {
		if e != nil {
			t.Fatal(e)
		}
	}
	must(os.Link(filepath.Join(v.root, "private.txt"), filepath.Join(v.root, "Docs/hard.txt")))
	must(os.Symlink("../etc", filepath.Join(v.root, "Docs/link")))
	must(os.Symlink("hello.txt", filepath.Join(v.root, "Docs/inside.txt")))
	must(syscall.Mkfifo(filepath.Join(v.root, "Docs/fifo"), 0600))
	d, e := usbBrowse([]usbVolume{v}, M{"volume": v.ID, "path": "Docs"})
	if e != nil || len(d["entries"].([]usbItem)) != 1 || d["entries"].([]usbItem)[0].Name != "hello.txt" {
		t.Fatal(d, e)
	}
	r := shareRule{Kind: "file", Path: "Docs/hello.txt", Volume: v.ID}
	must(v.validate(r))
	for _, p := range []string{"", "/Docs/hello.txt", "..", "Docs//hello.txt", "Docs/../private.txt", "Docs\\hello.txt", "Docs/hello.txt:stream", "Docs/hard.txt", "Docs/link/passwords.txt", "Docs/inside.txt", "etc/passwords.txt", "Docs/secret.pem", "Docs/fifo", "Docs/.ssh/key", "Docs/\n", "Docs/\x00"} {
		r.Path = p
		if v.validate(r) == nil {
			t.Errorf("accepted %q", p)
		}
	}
	for _, p := range []M{{"volume": "", "path": "Docs"}, {"volume": "unknown", "path": ""}, {"volume": v.ID, "path": ".."}, {"volume": v.ID, "path": "Docs", "offset": 1.5}, {"volume": v.ID, "path": "Docs", "other": 1}} {
		if _, e := usbBrowse([]usbVolume{v}, p); e == nil {
			t.Fatal("invalid request accepted")
		}
	}
	v.mountID = "wrong"
	if _, e := usbBrowse([]usbVolume{v}, M{"volume": v.ID, "path": "Docs"}); e == nil {
		t.Fatal("stale volume exposed")
	}
}
func TestShareUSBPrepare(t *testing.T) {
	v := usbFixture(t)
	parent := filepath.Join(v.root, "share")
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	if v.prepare() == nil {
		t.Fatal("ordinary disk should not allow setup")
	}
	v.Base = usbEntware
	if err := v.prepare(); err != nil {
		t.Fatal(err)
	}
	if v.prepare() == nil {
		t.Fatal("must not overwrite an existing folder")
	}
	if _, err := prepareUSBDirectory(M{"volume": v.ID, "confirm": true, "path": "other"}); err == nil {
		t.Fatal("arbitrary path")
	}
	if _, err := prepareUSBDirectory(M{"volume": v.ID, "confirm": false}); err == nil {
		t.Fatal("consent")
	}
	v = usbFixture(t)
	v.Base = usbEntware
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(v.root, "share")); err != nil {
		t.Fatal(err)
	}
	if v.prepare() == nil {
		t.Fatal("symlinked parent")
	}
	if _, err := os.Stat(filepath.Join(outside, "tsk-public")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
func TestShareUSBEntware(t *testing.T) {
	v := usbFixture(t)
	v.Base = usbEntware
	usbTestWrite(t, v.root, "etc/passwords.txt", "private")
	q := M{"volume": v.ID, "path": ""}
	response, e := usbBrowse([]usbVolume{v}, q)
	if e != nil || !gb(response, "setup") {
		t.Fatal(response, e)
	}
	if _, e = os.Stat(filepath.Join(v.root, usbEntware)); !os.IsNotExist(e) {
		t.Fatal("read created a folder")
	}
	usbTestWrite(t, v.root, usbEntware+"/ok.txt", "ok")
	response, e = usbBrowse([]usbVolume{v}, q)
	if e != nil || gb(response, "setup") || gs(response, "path") != usbEntware || len(response["entries"].([]usbItem)) != 1 {
		t.Fatal(response, e)
	}
	for _, p := range []string{"bin", "etc/passwords.txt", "share", "share/tsk-public-old", "share/tsk-public/..", "share/tsk-public//ok.txt"} {
		if v.allows(p) {
			t.Fatal("unexpected access", p)
		}
	}
}
func TestShareUSBReplacement(t *testing.T) {
	v := usbFixture(t)
	r := shareRule{Kind: "file", Path: "Docs/report.txt", Volume: v.ID}
	usbTestWrite(t, v.root, r.Path, "original")
	opened, e := v.open(r.Path)
	if e != nil {
		t.Fatal(e)
	}
	defer opened.Close()
	check := func(status int, content string) {
		t.Helper()
		rec := httptest.NewRecorder()
		v.serve(r, rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != status || status == http.StatusOK && rec.Body.String() != content {
			t.Fatalf("unexpected response %d", rec.Code)
		}
	}
	target := filepath.Join(v.root, r.Path)
	usbTestWrite(t, v.root, "replacement.txt", "updated")
	if e := os.Rename(filepath.Join(v.root, "replacement.txt"), target); e != nil {
		t.Fatal(e)
	}
	if data, e := io.ReadAll(opened); e != nil || string(data) != "original" {
		t.Fatalf("existing download switched files: %v", e)
	}
	check(200, "updated")
	if e := os.Remove(target); e != nil {
		t.Fatal(e)
	}
	check(404, "")
	usbTestWrite(t, v.root, "private.txt", "private")
	if e := os.Symlink("../private.txt", target); e != nil {
		t.Fatal(e)
	}
	check(404, "")
	r.Path = "private.txt"
	v.mountID = "unmounted"
	check(404, "")
	if _, e := usbFind(nil, r.Volume); e == nil {
		t.Fatal("missing filesystem remained available")
	}
}
func TestShareUSBPages(t *testing.T) {
	v := usbFixture(t)
	for i := 0; i <= usbPageSize; i++ {
		usbTestWrite(t, v.root, fmt.Sprintf("Folder/file%d", i), "x")
	}
	q := M{"volume": v.ID, "path": "Folder"}
	a, e := usbBrowse([]usbVolume{v}, q)
	if e != nil || !gb(a, "truncated") || a["next"] != usbPageSize || len(a["entries"].([]usbItem)) != usbPageSize {
		t.Fatal("page 1", e)
	}
	q["offset"] = float64(usbPageSize)
	b, e := usbBrowse([]usbVolume{v}, q)
	if e != nil || gb(b, "truncated") || len(b["entries"].([]usbItem)) != 1 {
		t.Fatal("page 2", e)
	}
}

func TestShareUSBHTTP(t *testing.T) {
	v := usbFixture(t)
	r := shareRule{Kind: "file", Path: "Web/hello.txt", Volume: v.ID}
	usbTestWrite(t, v.root, "Web/hello.txt", "abcdef")
	usbTestWrite(t, v.root, "Web/data/<bold>.txt", "ok")
	usbTestWrite(t, v.root, "Web/.hidden", "private")
	usbTestWrite(t, v.root, "private.txt", "private")
	call := func(method, target string, code int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, target, nil)
		req.Header.Set("Cookie", "ts_panel=test")
		req.Header.Set("Authorization", "Bearer test")
		if req.URL.RawQuery == "range" {
			req.Header.Set("Range", "bytes=1-3")
		}
		rec := httptest.NewRecorder()
		v.serve(r, rec, req)
		if req.Header.Get("Cookie") != "" || req.Header.Get("Authorization") != "" || rec.Header().Get("Set-Cookie") != "" || rec.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatal("credentials or cross-origin access on USB response")
		}
		if rec.Code != code || strings.Contains(rec.Body.String(), "private") || strings.Contains(rec.Body.String(), v.root) {
			t.Fatalf("%s %s got %d expected %d", method, target, rec.Code, code)
		}
		return rec
	}
	if rec := call("GET", "/?range", 206); rec.Body.String() != "bcd" || !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatal("bad file range")
	}
	if rec := call("HEAD", "/", 200); rec.Body.Len() != 0 || rec.Header().Get("Content-Length") != "6" {
		t.Fatal("bad HEAD")
	}
	for _, method := range []string{"PUT", "DELETE", "POST"} {
		call(method, "/", 405)
	}
	call("GET", "/hello.txt", 404)
	r.Kind = "folder"
	r.Path = "Web"
	if rec := call("GET", "/data/", 200); strings.Contains(rec.Body.String(), "<bold>") || !strings.Contains(rec.Body.String(), "&lt;bold&gt;") {
		t.Fatal("unsafe HTML")
	}
	if rec := call("GET", "/data", 301); rec.Header().Get("Location") != "/data/" {
		t.Fatal("unexpected redirect")
	}
	call("GET", "/data/%3Cbold%3E.txt", 200)
	for _, p := range []string{"/%2e%2e/private.txt", "/.hidden", "//foo", "/data%2fhello.txt", "/hello.txt/", "/data/../hello.txt", "/data%5cfoo", "http://test.invalid/"} {
		call("GET", p, 404)
	}
	r.Kind = "site"
	if v.validate(r) == nil {
		t.Fatal("no index")
	}
	call("GET", "/", 404)
	usbTestWrite(t, v.root, "Web/index.htm", "Hello site")
	usbTestWrite(t, v.root, "Web/app.js", "1")
	usbTestWrite(t, v.root, "Web/code.rb", "private")
	if e := v.validate(r); e != nil {
		t.Fatal(e)
	}
	rec := call("GET", "/", 200)
	csp := rec.Header().Get("Content-Security-Policy")
	if rec.Body.String() != "Hello site" || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") || !strings.Contains(csp, "sandbox") || strings.Contains(csp, "allow-same-origin") || rec.Header().Get("Cross-Origin-Opener-Policy") != "same-origin" {
		t.Fatal("unexpected index")
	}
	call("GET", "/app.js", 200)
	call("GET", "/code.rb", 404)
	call("GET", "/data/", 404)
	if e := os.Rename(filepath.Join(v.root, "Web"), filepath.Join(v.root, "gone")); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink("gone", filepath.Join(v.root, "Web")); e != nil {
		t.Fatal(e)
	}
	call(http.MethodGet, "/app.js", 404)
}
