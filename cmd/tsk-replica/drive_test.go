package main

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"tailscalekeen/internal/drive"
	"testing"
)

func TestPrivateDrive(t *testing.T) {
	v := &vault{dir: t.TempDir(), secret: strings.Repeat("x", 40), quota: 6}
	var current drive.View
	call := func(edit drive.Edit, contents string, status int, auth bool) string {
		t.Helper()
		method, action := "POST", "drive"
		b, _ := json.Marshal(edit)
		if edit.Op == "put" {
			method, action, b = "PUT", "drive-put", []byte(contents)
		}
		if edit.Op == "get" {
			method, action, b = "GET", "drive-get", nil
		}
		r := httptest.NewRequest(method, "/tsk-publish/"+driveNonce(), strings.NewReader(string(b)))
		if auth {
			r.SetBasicAuth("publisher", v.secret)
		}
		r.Header.Set("X-Replica-Action", action)
		r.Header.Set("X-Drive-Rev", edit.Rev)
		r.Header.Set("X-Drive-Id", edit.ID)
		r.Header.Set("X-Drive-Name", url.PathEscape(edit.Name))
		r.Header.Set("X-Drive-Parent", edit.Parent)
		w := httptest.NewRecorder()
		v.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s got %d want %d", edit.Op, w.Code, status)
		}
		if status == 200 && edit.Op != "get" {
			if json.Unmarshal(w.Body.Bytes(), &current) != nil || !current.Valid() {
				t.Fatal("invalid view")
			}
		}
		return w.Body.String()
	}
	call(drive.Edit{Op: "list"}, "", 403, false)
	call(drive.Edit{Op: "list"}, "", 200, true)
	stale := current.Revision
	call(drive.Edit{Op: "mkdir", Name: "Файлы", Rev: stale}, "", 200, true)
	parent := current.Items[0].ID
	call(drive.Edit{Op: "mkdir", Name: "Old", Rev: stale}, "", 409, true)
	call(drive.Edit{Op: "edit", Name: "Loop", ID: parent, Parent: parent, Rev: current.Revision}, "", 409, true)
	call(drive.Edit{Op: "put", Name: "../x", Rev: current.Revision}, "abc", 409, true)
	call(drive.Edit{Op: "put", Name: "один.txt", Parent: parent, Rev: current.Revision}, "hello", 200, true)
	key := current.Items[1].ID
	if current.Used != 5 {
		t.Fatal("quota")
	}
	call(drive.Edit{Op: "put", Name: "ОДИН.txt", Parent: parent, Rev: current.Revision}, "x", 409, true)
	call(drive.Edit{Op: "put", Name: "too large", Rev: current.Revision}, "xx", 413, true)
	call(drive.Edit{Op: "remove", ID: parent, Rev: current.Revision}, "", 409, true)
	call(drive.Edit{Op: "edit", ID: key, Name: "report.txt", Rev: current.Revision}, "", 200, true)
	call(drive.Edit{Op: "remove", ID: parent, Rev: current.Revision}, "", 200, true)
	v.purge()
	if got := call(drive.Edit{Op: "get", ID: key, Rev: current.Revision}, "", 200, true); got != "hello" {
		t.Fatal("wrong bytes")
	}
	w := httptest.NewRecorder()
	v.ServeHTTP(w, httptest.NewRequest("GET", "/tsk-download/"+key, nil))
	if w.Code == 200 {
		t.Fatal("public")
	}
	call(drive.Edit{Op: "remove", ID: key, Rev: current.Revision}, "", 200, true)
	if current.Used != 0 || len(current.Items) != 0 {
		t.Fatal("not empty")
	}
}
func TestPrivateDriveLostIndex(t *testing.T) {
	v := &vault{dir: t.TempDir(), secret: strings.Repeat("x", 40)}
	if !(drive.View{Tree: drive.Tree{Revision: driveNonce(), Items: []drive.Entry{}}}).Valid() {
		t.Fatal("quota is optional")
	}
	name := v.drivePath(driveNonce())
	if os.WriteFile(name, []byte("important"), 0600) != nil {
		t.Fatal("setup failed")
	}
	if _, ok := v.tree(); ok {
		t.Fatal("missing index mistaken for empty drive")
	}
	v.purge()
	if _, e := os.Stat(name); e != nil {
		t.Fatal("deleted blob after loss of index")
	}
}
