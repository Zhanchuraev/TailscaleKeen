package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

func usbManagerFixture(t *testing.T) (*App, usbVolume, *http.Cookie, string) {
	t.Helper()
	v := usbFixture(t)
	a := testPanel(t)
	writeTestJSON(t, a.acc.path, M{"username": "fixture", "password_hash": "fixture"})
	token, s := a.createSession("fixture")
	a.files.client.Transport = dropRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.Path != "/localapi/v0/drive/shares" {
			t.Fatalf("unexpected backend %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("[]"))}, nil
	})
	return a, v, &http.Cookie{Name: "ts_panel", Value: token}, s.csrf
}

func usbManagerStamp(t *testing.T, v usbVolume, p string) string {
	t.Helper()
	m, err := usbManagerList([]usbVolume{v}, M{"volume": v.ID, "path": usbManagerParent(p)})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range m["entries"].([]usbManagerItem) {
		if item.Name == path.Base(p) {
			return item.Stamp
		}
	}
	t.Fatalf("item %s not found", p)
	return ""
}

func TestUSBManagerAccess(t *testing.T) {
	a, _, cookie, csrf := usbManagerFixture(t)
	for _, endpoint := range []string{"/api/usb-upload", "/api/usb-manager"} {
		for _, test := range []struct {
			cookie *http.Cookie
			csrf   string
			want   int
		}{{nil, "", 401}, {cookie, "", 403}, {cookie, csrf + "bad", 403}} {
			if w := panelRequest(a, "POST", endpoint, M{}, test.cookie, test.csrf); w.Code != test.want {
				t.Fatal(endpoint, w.Code)
			}
		}
		if w := panelRequest(a, "GET", endpoint, nil, cookie, ""); w.Code != 405 {
			t.Fatal(w.Code)
		}
	}
	if w := panelRequest(a, "GET", "/api/usb-download", nil, nil, ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	r := httptest.NewRequest("POST", "/api/usb-manager", strings.NewReader("{}"))
	r.AddCookie(cookie)
	r.Header.Set("X-CSRF-Token", csrf)
	r.Header.Set("Origin", "https://unrelated.invalid")
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}

func TestUSBManagerRoundTrip(t *testing.T) {
	a, v, cookie, csrf := usbManagerFixture(t)
	disks := func() ([]usbVolume, error) { return []usbVolume{v}, nil }
	req := func(method, url, body, fragment string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, url, strings.NewReader(body))
		r.AddCookie(cookie)
		r.Header.Set("X-CSRF-Token", csrf)
		if fragment != "" {
			r.Header.Set("Range", fragment)
		}
		if url == "/api/usb-manager" {
			r.Header.Set("Content-Type", "application/json")
		} else {
			r.Header.Set("Content-Type", "application/octet-stream")
		}
		w := httptest.NewRecorder()
		a.serveUSBManager(w, r, disks)
		if w.Code != want || strings.Contains(w.Body.String(), v.root) {
			t.Fatalf("%s got %d: %s", url, w.Code, w.Body.String())
		}
		return w
	}
	op := func(data M, want int) *httptest.ResponseRecorder {
		data["volume"] = v.ID
		return req("POST", "/api/usb-manager", string(jsonBytes(data)), "", want)
	}
	const name = "Фото 1 & 2.jpg"
	const body = "abcde"
	upload := "/api/usb-upload?volume=" + v.ID + "&path=&name=" + url.QueryEscape(name) + "&size=5"
	req("POST", upload, body, "", 200)
	req("POST", upload, "other", "", 409)
	req("POST", upload, body[:3], "", 400)
	req("POST", upload+"&path=more", body, "", 400)
	req("POST", strings.Replace(upload, "path=", "path=../etc", 1), body, "", 400)
	var data struct {
		Entries []usbManagerItem
		Free    uint64
	}
	if err := json.Unmarshal(op(M{"action": "list", "path": ""}, 200).Body.Bytes(), &data); err != nil || len(data.Entries) != 1 || data.Entries[0].Name != name || data.Entries[0].Dir || data.Entries[0].Size != 5 || data.Free == 0 {
		t.Fatal(err, data)
	}
	stamp := data.Entries[0].Stamp
	get := "/api/usb-download?volume=" + v.ID + "&path=" + url.QueryEscape(name) + "&stamp=" + stamp
	w := req("GET", get, "", "bytes=1-3", 206)
	if w.Body.String() != "bcd" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(w.Header(), w.Body.String())
	}
	req("GET", get, "", "bytes=0-1,2-3", 400)
	req("HEAD", get, "", "", 200)
	req("GET", get+"&path=other", "", "", 400)
	op(M{"action": "mkdir", "path": "", "name": "Photos"}, 200)
	op(M{"action": "mkdir", "path": "", "name": "Photos"}, 409)
	op(M{"action": "mkdir", "path": "", "name": "../etc"}, 400)
	op(M{"action": "move", "path": name, "stamp": stamp, "destination": "Photos/photo.jpg"}, 200)
	req("GET", get, "", "", 409)
	op(M{"action": "move", "path": "Photos", "stamp": usbManagerStamp(t, v, "Photos"), "destination": "Gallery"}, 200)
	if b, err := os.ReadFile(filepath.Join(v.root, "Gallery/photo.jpg")); err != nil || string(b) != body {
		t.Fatal("moved payload", err)
	}
}

func TestUSBManagerGuard(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	usbTestWrite(t, v.root, "one", "keep")
	usbTestWrite(t, v.root, "two", "preserve")
	stamp := usbManagerStamp(t, v, "one")
	move := func(src, dst, key string) error {
		return a.mutateUSB(t.Context(), v, M{"action": "move", "volume": v.ID, "path": src, "destination": dst, "stamp": key})
	}
	for _, dst := range []string{"/etc", "../a", "folder/../name", ".secret", "a.pem", "var/config", "one/inside", "two", ""} {
		if move("one", dst, stamp) == nil {
			t.Fatal("unexpected move", dst)
		}
	}
	if data, e := os.ReadFile(filepath.Join(v.root, "two")); e != nil || string(data) != "preserve" {
		t.Fatal(e, string(data))
	}
	usbTestWrite(t, v.root, "one", "edited")
	dropUSBExpect(t, move("one", "new", stamp), 409)
	usbTestWrite(t, v.root, "docs/.secret", "hidden")
	dropUSBExpect(t, move("docs", "renamed", usbManagerStamp(t, v, "docs")), 409)
	if e := os.Symlink("../docs", filepath.Join(v.root, "alias")); e != nil {
		t.Fatal(e)
	}
	if move("one", "alias/item", usbManagerStamp(t, v, "one")) == nil {
		t.Fatal("symlink accepted")
	}
	original := usbManagerStamp(t, v, "one")
	v.mountID = "unexpected"
	if move("one", "other", original) == nil {
		t.Fatal("removed volume accepted")
	}
	v.Base = usbEntware
	if move("one", "other", original) == nil {
		t.Fatal("escaped Entware base")
	}
}

func TestUSBManagerShared(t *testing.T) {
	a, _, _, _ := usbManagerFixture(t)
	v, cfg, _ := linkFixture(t)
	cfg.Links[0].Folder = true
	if e := cfg.Links[0].selectFile(v.ID, "out", []usbVolume{v}); e != nil {
		t.Fatal(e)
	}
	if e := cfg.validate(); e != nil {
		t.Fatal(e)
	}
	if e := writeJSON(a.svc.linkPath(), cfg); e != nil {
		t.Fatal(e)
	}
	usbTestWrite(t, v.root, "private.txt", "secret")
	for _, pair := range [][2]string{{"private.txt", "out/private.txt"}, {"out", "new"}, {"out/demo.txt", "moved.txt"}} {
		p := M{"action": "move", "volume": v.ID, "path": pair[0], "stamp": usbManagerStamp(t, v, pair[0]), "destination": pair[1]}
		dropUSBExpect(t, a.mutateUSB(t.Context(), v, p), 403)
	}
	dropUSBExpect(t, a.mutateUSB(t.Context(), v, M{"action": "mkdir", "volume": v.ID, "path": "out", "name": "sub"}), 403)
	r := httptest.NewRequest("POST", "/api/usb-upload", strings.NewReader("hello"))
	r.Header.Set("Content-Type", "application/octet-stream")
	dropUSBExpect(t, a.uploadUSB(t.Context(), r, v, M{"volume": v.ID, "name": "upload.txt", "size": "5", "path": "out"}), 403)
}

func TestUSBManagerLateGrant(t *testing.T) {
	a, _, _, _ := usbManagerFixture(t)
	v, cfg, _ := linkFixture(t)
	cfg.Links[0].Folder = true
	if e := cfg.Links[0].selectFile(v.ID, "out", []usbVolume{v}); e != nil {
		t.Fatal(e)
	}
	// A folder that became public during an upload must not acquire the
	// incoming file, even if the transfer completed successfully.
	src := dropUSBReader(func(p []byte) (int, error) {
		if e := writeJSON(a.svc.linkPath(), cfg); e != nil {
			t.Fatal(e)
		}
		return copy(p, "hidden"), io.EOF
	})
	r := httptest.NewRequest("POST", "/api/usb-upload", src)
	r.ContentLength = 6
	r.Header.Set("Content-Type", "application/octet-stream")
	dropUSBExpect(t, a.uploadUSB(t.Context(), r, v, M{"volume": v.ID, "name": "test.txt", "size": "6", "path": "out"}), 403)
	files, e := os.ReadDir(filepath.Join(v.root, "out"))
	if e != nil || len(files) != 1 || files[0].Name() != "demo.txt" || a.svc.dropSaving.Load() {
		t.Fatal("late publication or incomplete cleanup", e)
	}
}

func TestUSBManagerSend(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	usbTestWrite(t, v.root, "in/photo.jpg", "abc")
	status := dropStatus{BackendState: "Running", Self: dropPeer{ID: "router", UserID: 1}, Peer: map[string]dropPeer{}}
	device := dropPeer{ID: "phone", UserID: 1, Online: true, InNetworkMap: true, TaildropTarget: 1}
	if e := json.Unmarshal([]byte(`{"TailscaleIPs":["100.64.1.2"]}`), &device); e != nil {
		t.Fatal(e)
	}
	status.Peer["key"] = device
	delivered := 0
	a.files.client.Transport = dropRoundTrip(func(r *http.Request) (*http.Response, error) {
		body := ""
		switch r.Method + " " + r.URL.Path {
		case "GET /localapi/v0/status":
			body = string(jsonBytes(status))
		case "PUT /localapi/v0/file-put/phone/photo.jpg":
			b, e := io.ReadAll(r.Body)
			if e != nil || string(b) != "abc" || r.ContentLength != 3 || r.Header.Get("Cookie") != "" {
				t.Fatal("bad payload")
			}
			delivered++
		default:
			t.Fatal("wrong endpoint", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, ContentLength: int64(len(body)), Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	p := M{"action": "send", "volume": v.ID, "path": "in/photo.jpg", "stamp": usbManagerStamp(t, v, "in/photo.jpg"), "target": "phone", "revision": dropRevision(status)}
	if e := a.sendUSB(t.Context(), v, p); e != nil {
		t.Fatal(e)
	}
	for _, id := range []string{"other", "missing"} {
		p["target"] = id
		dropUSBExpect(t, a.sendUSB(t.Context(), v, p), 409)
	}
	p["target"] = "phone"
	device.UserID = 2
	status.Peer["key"] = device
	dropUSBExpect(t, a.sendUSB(t.Context(), v, p), 409)
	status.Self.ID = "other-router"
	dropUSBExpect(t, a.sendUSB(t.Context(), v, p), 409)
	if delivered != 1 {
		t.Fatal(delivered)
	}
}
