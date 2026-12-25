package main

import (
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Exercise the actual LocalAPI codec and ownership files without connecting
// to the installed client, even when running the tests on a real router.
func taildriveMock(t *testing.T, reply func(method, body string) (int, string)) *taildropAPI {
	t.Helper()
	td := newTaildropAPI()
	td.client.Transport = dropRoundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != "http://local-tailscaled.sock/localapi/v0/drive/shares" ||
			req.Header.Get("Authorization")+req.Header.Get("Cookie")+req.Header.Get("X-CSRF-Token") != "" {
			t.Fatalf("unexpected LocalAPI request %s", req.URL)
		}
		if _, ok := req.Context().Deadline(); !ok {
			t.Fatal("unbounded LocalAPI request")
		}
		data, err := io.ReadAll(req.Body)
		req.Body.Close()
		if err != nil || req.Method == "GET" && len(data) != 0 || req.Method == "PUT" && req.Header.Get("Content-Type") != "application/json" {
			t.Fatalf("bad %s request %v", req.Method, err)
		}
		code, body := reply(req.Method, string(data))
		if code == 0 {
			return nil, errors.New("private socket error")
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	return td
}

func taildriveSnap() M {
	return M{"backend_state": "Running", "online": true,
		"self":  M{"ID": "router-a", "TailscaleIPs": []string{"100.65.0.17"}},
		"prefs": M{"ControlURL": "https://controller.example.test"}}
}

func taildriveError(t *testing.T, err error, want string, status int) {
	t.Helper()
	if e, ok := asError(err); !ok || e.Status != status || e.Msg != want {
		t.Fatalf("got %v, want %d %q", err, status, want)
	}
}

func TestTaildriveView(t *testing.T) {
	s := &Service{state: t.TempDir()}
	snap := taildriveSnap()
	code, body := 200, `[{"name":"external","path":"/private/folder","who":"private-user"}]`
	td := taildriveMock(t, func(method, data string) (int, string) {
		if method != "GET" {
			t.Fatalf("unexpected %s", method)
		}
		return code, body
	})
	view := s.nativeView(snap, td)
	rows := nativeMaps(view["shares"])
	if !gb(view, "ready") || len(rows) != 1 || gs(rows[0], "name") != "external" || gb(rows[0], "owned") ||
		gs(view, "revision") == "" || strings.Contains(string(jsonBytes(view)), "private") {
		t.Fatal(view)
	}
	if td.drivePrivate(usbVolume{root: "/private"}, "folder/data") {
		t.Fatal("missed an unmanaged shared path")
	}
	// A different profile must never reuse a preview, even for the same list.
	gm(snap, "self")["ID"] = "router-b"
	if gs(s.nativeView(snap, td), "revision") == gs(view, "revision") {
		t.Fatal("profile-independent revision")
	}
	gm(snap, "prefs")["ShieldsUp"] = true
	if gb(s.nativeView(snap, td), "ready") {
		t.Fatal("ShieldsUp allowed a new share")
	}
	for _, test := range []struct {
		status       int
		text, reason string
	}{
		{403, "private policy error", "permission"}, {404, "private build error", "unsupported"},
		{500, "private failure", "unavailable"}, {0, "", "unavailable"},
		{200, `[{"name":"bad","path":"relative"}]`, "unavailable"},
		{200, `[{"name":"foo","path":"/a"},{"name":"FOO","path":"/b"}]`, "unavailable"},
		{200, `[]{}`, "unavailable"}, {200, strings.Repeat(" ", 1<<20) + "[]", "unavailable"},
	} {
		code, body = test.status, test.text
		got := s.nativeView(snap, td)
		if gs(got, "reason") != test.reason || len(got) != 1 {
			t.Fatalf("status %d: %v", code, got)
		}
	}
}

func TestTaildriveChangeGuard(t *testing.T) {
	s := &Service{state: t.TempDir()}
	snap := taildriveSnap()
	v := usbFixture(t)
	usbTestWrite(t, v.root, "Docs/Work/report.txt", "ok")
	disks := func() ([]usbVolume, error) { return []usbVolume{v}, nil }
	var items []driveShare
	code := 200
	td := taildriveMock(t, func(method, body string) (int, string) {
		if method != "GET" {
			t.Fatalf("validation made a %s request", method)
		}
		return code, string(jsonBytes(items))
	})
	p := M{"name": "reports", "path": "Docs/Work", "volume": v.ID, "operation": "add", "confirm": true, "revision": driveRevision(lanPeerRealm(snap), items)}
	for _, change := range []M{{"name": "Reports"}, {"name": "a/b"}, {"confirm": false}, {"path": ""}, {"path": "Docs/Work/report.txt"}, {"path": "Docs/../Work"}, {"extra": true}} {
		q := maps.Clone(p)
		maps.Copy(q, change)
		_, err := s.driveChange(q, snap, td, disks)
		taildriveError(t, err, driveBad, 400)
	}
	for _, code = range []int{403, 404, 500, 0} {
		_, err := s.driveChange(p, snap, td, disks)
		taildriveError(t, err, driveChanged, 409)
	}
	code = 200
	snap["online"] = false
	_, err := s.driveChange(p, snap, td, disks)
	taildriveError(t, err, driveBad, 400)
	snap["online"] = true
	for _, other := range []driveShare{
		{Name: "REPORTS", Path: "/unrelated"},
		{Name: "foreign", Path: filepath.Join(v.root, "docs")},
		{Name: "foreign", Path: filepath.Join(v.root, "Docs", "Work", "nested")},
	} {
		items = []driveShare{other}
		p["revision"] = driveRevision(lanPeerRealm(snap), items)
		_, err = s.driveChange(p, snap, td, disks)
		taildriveError(t, err, driveOverlap, 409)
	}
	v.Base = usbEntware
	usbTestWrite(t, v.root, usbEntware+"/Work/report.txt", "ok")
	items = []driveShare{{Name: "alias", Path: "/opt/" + usbEntware + "/Work"}}
	p["revision"] = driveRevision(lanPeerRealm(snap), items)
	p["path"] = v.Base
	_, err = s.driveChange(p, snap, td, disks)
	taildriveError(t, err, driveBad, 400)
	p["path"] = v.Base + "/Work"
	_, err = s.driveChange(p, snap, td, disks)
	taildriveError(t, err, driveOverlap, 409)
	if td.drivePrivate(v, v.Base+"/Work/file") {
		t.Fatal("ignored /opt alias")
	}
}

func TestTaildriveCommitAndRemove(t *testing.T) {
	s := &Service{state: t.TempDir()}
	snap := taildriveSnap()
	v := usbFixture(t)
	usbTestWrite(t, v.root, "Photos/a.jpg", "ok")
	disks := func() ([]usbVolume, error) { return []usbVolume{v}, nil }
	other := driveShare{Name: "external", Path: "/private/foreign", Who: "other"}
	own := driveShare{Name: "photos", Path: filepath.Join(v.root, "Photos")}
	items := []driveShare{other}
	var mutations []string
	marker := s.driveMarker(lanPeerRealm(snap), own.Name)
	ignoreDelete := false
	td := taildriveMock(t, func(method, body string) (int, string) {
		if method == "GET" {
			return 200, string(jsonBytes(items))
		}
		mutations = append(mutations, method)
		if _, ok := s.readDriveGrant(marker); !ok {
			t.Fatalf("%s without ownership file", method)
		}
		switch method {
		case "PUT":
			var sent driveShare
			if json.Unmarshal([]byte(body), &sent) != nil || sent != own || len(items) != 1 {
				t.Fatalf("unexpected PUT %s", body)
			}
			items = append(items, own)
			return 201, ""
		case "DELETE":
			if body != own.Name || len(items) != 2 || items[1] != own {
				t.Fatalf("unexpected DELETE %s", body)
			}
			if !ignoreDelete {
				items = items[:1]
			}
			return 204, ""
		default:
			t.Fatalf("unexpected method %s", method)
			return 0, ""
		}
	})
	record := func(params M) M {
		t.Helper()
		g, e := s.driveChange(params, snap, td, disks)
		if e != nil {
			t.Fatal(e)
		}
		return M{"params": params, "drive_check": policyRevision(M{"change": g})}
	}
	add := M{"name": own.Name, "volume": v.ID, "path": "Photos", "operation": "add", "confirm": true, "revision": gs(s.nativeView(snap, td), "revision")}
	plan := record(add)
	stale := maps.Clone(plan)
	stale["drive_check"] = "invalid"
	_, e := s.commitDrive(stale, snap, td, disks)
	taildriveError(t, e, driveChanged, 409)
	items[0].Who = "changed"
	_, e = s.commitDrive(plan, snap, td, disks)
	taildriveError(t, e, driveChanged, 409)
	items[0] = other
	if len(mutations) != 0 {
		t.Fatal("stale plan sent a mutation")
	}
	if _, e := s.commitDrive(plan, snap, td, disks); e != nil {
		t.Fatal(e)
	}
	view := s.nativeView(snap, td)
	rows := nativeMaps(view["shares"])
	if len(rows) != 2 || gb(rows[0], "owned") || !gb(rows[1], "owned") || strings.Contains(string(jsonBytes(view)), v.root) {
		t.Fatal(view)
	}
	remove := func(name string) M {
		return M{"operation": "remove", "name": name, "revision": gs(s.nativeView(snap, td), "revision")}
	}
	unowned := func(name string) {
		t.Helper()
		_, e := s.driveChange(remove(name), snap, td, disks)
		taildriveError(t, e, driveChanged, 409)
	}
	unowned(other.Name)
	gm(snap, "self")["ID"] = "router-b"
	unowned(own.Name)
	gm(snap, "self")["ID"] = "router-a"
	items[1].Path = "/private/other"
	unowned(own.Name)
	items[1] = own
	removePlan := record(remove(own.Name))
	ignoreDelete = true
	_, e = s.commitDrive(removePlan, snap, td, disks)
	taildriveError(t, e, driveUncertain, 409)
	if !s.ownedDrive(lanPeerRealm(snap), own) {
		t.Fatal("unconfirmed deletion lost ownership")
	}
	ignoreDelete = false
	if _, e = s.commitDrive(removePlan, snap, td, nil); e != nil {
		t.Fatal(e)
	}
	if !slices.Equal(items, []driveShare{other}) || !slices.Equal(mutations, []string{"PUT", "DELETE", "DELETE"}) {
		t.Fatal(items, mutations)
	}
	if _, e = os.Stat(marker); !os.IsNotExist(e) {
		t.Fatal("obsolete marker retained", e)
	}
	if data, e := os.ReadFile(filepath.Join(own.Path, "a.jpg")); e != nil || string(data) != "ok" {
		t.Fatal("unshare affected USB data", e)
	}
}

func TestTaildriveUncertainWrite(t *testing.T) {
	v := usbFixture(t)
	usbTestWrite(t, v.root, "Photos/a.jpg", "ok")
	disks := func() ([]usbVolume, error) { return []usbVolume{v}, nil }
	snap := taildriveSnap()
	for _, code := range []int{403, 500, 0, 201} {
		s := &Service{state: t.TempDir()}
		writes := 0
		td := taildriveMock(t, func(method, body string) (int, string) {
			switch method {
			case "GET":
				return 200, "[]"
			case "PUT":
				writes++
				return code, "private backend response"
			default:
				t.Fatalf("unexpected %s after failure", method)
				return 0, ""
			}
		})
		p := M{"name": "photos", "volume": v.ID, "path": "Photos", "operation": "add", "confirm": true, "revision": gs(s.nativeView(snap, td), "revision")}
		g, e := s.driveChange(p, snap, td, disks)
		if e != nil {
			t.Fatal(e)
		}
		_, e = s.commitDrive(M{"params": p, "drive_check": policyRevision(M{"change": g})}, snap, td, disks)
		taildriveError(t, e, driveUncertain, 409)
		_, ok := s.readDriveGrant(s.driveMarker(g.Realm, g.Name))
		if writes != 1 || ok != (code != 403) {
			t.Fatalf("PUT %d: writes=%d marker=%v", code, writes, ok)
		}
		if pending := nativeMaps(s.nativeView(snap, td)["pending"]); ok != (len(pending) == 1) {
			t.Fatalf("PUT %d: unexpected pending list %v", code, pending)
		}
	}
}

func TestTaildriveReconcile(t *testing.T) {
	s := &Service{state: t.TempDir()}
	v := usbFixture(t)
	usbTestWrite(t, v.root, "Photos/a.jpg", "ok")
	snap := taildriveSnap()
	g := driveGrant{Realm: lanPeerRealm(snap), Name: "photos", Volume: v.ID, Path: "Photos", Absolute: filepath.Join(v.root, "Photos")}
	marker := s.driveMarker(g.Realm, g.Name)
	save := func(grant driveGrant) {
		t.Helper()
		if err := writeJSON(marker, grant); err != nil {
			t.Fatal(err)
		}
	}
	save(g) // also handle markers from previous releases
	status, body := 200, "[]"
	td := taildriveMock(t, func(method, data string) (int, string) {
		if method != "GET" {
			t.Fatal("reconciliation must never modify daemon shares")
		}
		return status, body
	})
	view := s.nativeView(snap, td)
	rows := nativeMaps(view["pending"])
	if len(rows) != 1 || gs(rows[0], "name") != g.Name || gs(rows[0], "path") != g.Path || strings.Contains(string(jsonBytes(view)), v.root) {
		t.Fatal("wrong pending reservation", view)
	}
	p := M{"operation": "reconcile", "name": g.Name, "mark": gs(rows[0], "mark"), "revision": gs(view, "revision")}
	disks := func() ([]usbVolume, error) { return []usbVolume{v}, nil }
	candidate, err := s.driveChange(p, snap, td, disks)
	if err != nil || candidate != g {
		t.Fatal("unable to review old reservation", candidate, err)
	}
	plan := M{"params": p, "drive_check": policyRevision(M{"change": candidate})}
	refuse := func(reason string, find func() ([]usbVolume, error)) {
		t.Helper()
		if _, e := s.commitDrive(plan, snap, td, find); e == nil || !s.dropUSBConflict(v.ID, "Photos/a.jpg") {
			t.Fatal("lost reservation after "+reason, e)
		}
	}
	gm(snap, "self")["ID"] = "router-b"
	if other := nativeMaps(s.nativeView(snap, td)["pending"]); len(other) != 0 {
		t.Fatal("leaked another profile's reservation")
	}
	refuse("profile switch", disks)
	gm(snap, "self")["ID"] = "router-a"
	snap["online"] = false
	refuse("offline", disks)
	snap["online"] = true
	refuse("missing drive", func() ([]usbVolume, error) { return nil, nil })
	refuse("moved folder", func() ([]usbVolume, error) {
		other := usbFixture(t)
		usbTestWrite(t, other.root, "Photos/a.jpg", "another")
		return []usbVolume{other}, nil
	})
	reused := g
	reused.Attempt = randHex(12)
	save(reused)
	refuse("another attempt", disks)
	save(g)
	for _, status = range []int{0, 403, 404, 500} {
		refuse("unavailable daemon", disks)
	}
	status = 200
	refuse("late share", func() ([]usbVolume, error) {
		body = string(jsonBytes([]driveShare{{Name: g.Name, Path: g.Absolute}}))
		return disks()
	})
	if len(nativeMaps(s.nativeView(snap, td)["pending"])) != 0 {
		t.Fatal("still pending after share appeared")
	}
	for _, item := range []driveShare{{Name: "PHOTOS", Path: "/other"}, {Name: "external", Path: g.Absolute + "/nested"}} {
		body = string(jsonBytes([]driveShare{item}))
		p["revision"] = gs(s.nativeView(snap, td), "revision")
		refuse("overlapping share", disks)
	}
	body = "[]"
	p["revision"] = gs(view, "revision")
	if _, e := s.commitDrive(plan, snap, td, disks); e != nil || s.dropUSBConflict(v.ID, "Photos/a.jpg") {
		t.Fatal("matching orphan not released", e)
	}
	if data, err := os.ReadFile(filepath.Join(g.Absolute, "a.jpg")); err != nil || string(data) != "ok" {
		t.Fatal("reconciliation changed files", err)
	}
	if _, e := s.commitDrive(plan, snap, td, disks); e == nil {
		t.Fatal("duplicate reconciliation accepted")
	}
}
