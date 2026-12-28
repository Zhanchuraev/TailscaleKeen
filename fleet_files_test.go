package main

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFleetFilesUSB(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	owner := [2]string{"realm", "home"}
	disks := func() ([]usbVolume, error) { return []usbVolume{v}, nil }
	usbTestWrite(t, v.root, "out/doc.pdf", "example")
	links := func(M) (M, error) { t.Fatal("publication invoked without permission"); return nil, nil }
	do := func(p M) (M, error) { return a.svc.fleetFileRequest(t.Context(), owner, p, false, disks, links) }
	if _, err := a.svc.fleetFilesAction(context.Background(), M{"action": "list", "volume": "", "path": ""}, true); err == nil {
		t.Fatal("no caller")
	}
	for _, op := range []string{"create", "links", "access", "revoke", "copy", "delete", "upload", "download", "setup"} {
		if _, err := do(M{"action": op, "confirm": true}); err == nil {
			t.Fatal(op)
		}
	}
	if _, err := do(M{"action": "list", "volume": v.ID, "path": "../private"}); err == nil {
		t.Fatal("traversal")
	}
	data, err := do(M{"action": "list", "volume": v.ID, "path": "out"})
	if err != nil || strings.Contains(string(jsonBytes(data)), v.root) {
		t.Fatal("unsafe listing", err)
	}
	item := data["entries"].([]usbManagerItem)[0]
	mkdir := M{"action": "mkdir", "volume": v.ID, "path": "", "name": "archive"}
	if _, err := do(mkdir); err == nil {
		t.Fatal("no review")
	}
	mkdir["confirm"] = true
	if _, err := do(mkdir); err != nil {
		t.Fatal(err)
	}
	move := M{"action": "move", "volume": v.ID, "path": "out/doc.pdf", "stamp": item.Stamp, "destination": "archive/new.pdf", "confirm": true}
	usbTestWrite(t, v.root, "out/doc.pdf", "changed file")
	if _, err := do(move); err == nil {
		t.Fatal("replaced source")
	}
	move["stamp"] = usbManagerStamp(t, v, "out/doc.pdf")
	if _, err := do(move); err != nil {
		t.Fatal(err)
	}
	if d, err := os.ReadFile(filepath.Join(v.root, "archive/new.pdf")); err != nil || string(d) != "changed file" {
		t.Fatal("move", err)
	}
}

func TestFleetFilesPublication(t *testing.T) {
	v, c, l := linkFixture(t)
	disks := func() ([]usbVolume, error) { return []usbVolume{v}, nil }
	count := 0
	links := func(p M) (M, error) {
		if p != nil {
			count++
			next, _, err := c.change(p, nil, nil, []usbVolume{v})
			if err != nil {
				return nil, err
			}
			c = next
		}
		rows := []M{}
		for _, x := range c.Links {
			rows = append(rows, M{"id": x.ID, "name": "demo.txt", "url": x.url(), "domain": x.Domain, "active": true, "available": true,
				"mode": x.Mode, "bind": x.Bind, "peer": x.Peer, "port": x.Port, "password": "private test", "path": x.Path})
		}
		return M{"revision": c.revision(), "links": rows, "peers": []M{{"name": "private test"}}}, nil
	}
	do := func(p M) (M, error) { return fleetFileLinks(t.Context(), p, disks, links) }
	data, err := do(M{"action": "links"})
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"private test", l.Token, l.Path, l.Bind} {
		if strings.Contains(string(jsonBytes(data)), secret) {
			t.Fatal("private link details exposed")
		}
	}
	copied, err := do(M{"action": "copy", "id": l.ID, "revision": c.revision()})
	if err != nil || gs(copied, "url") != l.url() {
		t.Fatal("explicit copy", err)
	}
	usbTestWrite(t, v.root, "out/other.txt", "second")
	p := M{"action": "create", "revision": c.revision(), "volume": v.ID, "path": "out/other.txt", "stamp": usbManagerStamp(t, v, "out/other.txt"), "confirm": true,
		"password": "", "limit": float64(2), "expires": float64(0), "folder": false, "domain": l.Domain, "port": float64(l.Port)}
	for k, value := range (M{"domain": "bad.example", "port": float64(18101), "revision": "expired", "stamp": "changed", "folder": true, "confirm": false, "bind": "0.0.0.0"}) {
		q := maps.Clone(p)
		q[k] = value
		if _, err := do(q); err == nil || count != 0 {
			t.Fatal(k)
		}
	}
	result, err := do(p)
	if err != nil || len(c.Links) != 2 || c.Links[1].Limit != 2 || c.Links[1].ID != gs(result, "id") {
		t.Fatal("create", err)
	}
	if strings.Contains(string(jsonBytes(result)), c.Links[1].Token) {
		t.Fatal("URL returned before copy")
	}
	revoke := M{"action": "revoke", "id": gs(result, "id"), "confirm": true, "revision": gs(p, "revision")}
	if _, err := do(revoke); err == nil || count != 1 {
		t.Fatal("stale revoke")
	}
	revoke["revision"] = c.revision()
	if _, err := do(revoke); err != nil || len(c.Links) != 1 || c.Links[0].ID != l.ID {
		t.Fatal("revoke", err)
	}
}

func TestEightFleetLinkAccess(t *testing.T) {
	v, c, initial := linkFixture(t)
	disks := func() ([]usbVolume, error) { return []usbVolume{v}, nil }
	uploadID := randHex(16)
	writes := 0
	links := func(p M) (M, error) {
		if p != nil {
			writes++
			next, _, err := c.change(p, nil, nil, []usbVolume{v})
			if err != nil {
				return nil, err
			}
			c = next
		}
		rows := []M{{"id": uploadID, "username": "private-sender", "uploadMiB": 256, "protected": true}}
		for _, x := range c.Links {
			rows = append(rows, M{"id": x.ID, "name": "item", "url": x.url(), "domain": x.Domain, "active": true,
				"mode": x.Mode, "bind": x.Bind, "peer": x.Peer, "port": x.Port, "protected": x.Password != "", "username": x.loginName(),
				"password": x.Password, "path": x.Path})
		}
		return M{"revision": c.revision(), "links": rows}, nil
	}
	do := func(p M) (M, error) { return fleetFileLinks(t.Context(), p, disks, links) }
	usbTestWrite(t, v.root, "out/named.txt", "second")
	data, err := do(M{"action": "create", "revision": c.revision(), "volume": v.ID, "path": "out/named.txt", "stamp": usbManagerStamp(t, v, "out/named.txt"), "confirm": true,
		"username": "Мария.2", "password": "example123", "limit": 4, "expires": 0, "folder": false, "domain": initial.Domain, "port": initial.Port})
	if err != nil || len(c.Links) != 2 || c.Links[1].loginName() != "Мария.2" || c.Links[1].Password == "" || gs(data, "id") != c.Links[1].ID {
		t.Fatal("named publication", err)
	}
	l := c.Links[1]
	view, err := do(M{"action": "links"})
	if err != nil || !gb(view, "linkAccess") {
		t.Fatal("missing capability", err)
	}
	rows := view["links"].([]M)
	if len(rows) != 2 || rows[0]["username"] != nil || gs(rows[1], "username") != "Мария.2" {
		t.Fatal("download logins")
	}
	for _, secret := range []string{"private-sender", uploadID, l.Token, l.Password, "example123"} {
		if strings.Contains(string(jsonBytes(view)), secret) || strings.Contains(string(jsonBytes(data)), secret) {
			t.Fatal("link details leaked")
		}
	}
	p := M{"action": "access", "id": l.ID, "revision": c.revision(), "confirm": true, "access": M{"mode": "rename", "username": "new-user"}}
	for k, value := range (M{"revision": "stale", "id": uploadID, "confirm": false, "limit": 1, "access": nil}) {
		q := maps.Clone(p)
		q[k] = value
		if _, err := do(q); err == nil || writes != 1 {
			t.Fatal("unsafe access patch", k)
		}
	}
	result, err := do(p)
	if err != nil || !netEqual(result, M{"ok": true}) || c.Links[1].loginName() != "new-user" || c.Links[1].Password != l.Password {
		t.Fatal("rename only", err)
	}
	p["access"] = M{"mode": "remove"}
	if _, err := do(p); err == nil || writes != 2 {
		t.Fatal("stale removal")
	}
	p["revision"] = c.revision()
	if _, err := do(p); err != nil || c.Links[1].Password != "" || c.Links[1].Username != "" {
		t.Fatal("remove", err)
	}
	p["access"] = M{"mode": "set", "username": "file", "password": "different456"}
	p["revision"] = c.revision()
	if _, err := do(p); err != nil || c.Links[1].Password == "" || c.Links[1].Password == l.Password || c.Links[1].loginName() != "file" {
		t.Fatal("set", err)
	}
	if c.Links[1].url() != l.url() || c.Links[1].Limit != 4 || c.Links[0] != initial {
		t.Fatal("unrelated changes")
	}
}

func TestFleetFilesTransferGrant(t *testing.T) {
	s := NewService(t.TempDir())
	s.tun = "opkgtun0"
	snap := shareTestCLI(t, s)
	owner := [2]string{lanPeerRealm(snap), "node9"}
	grant := fleetAccess{Realm: owner[0], Grants: []fleetGrant{{ID: "node9", Role: "admin"}}}
	assertAllowed := func(files bool) {
		t.Helper()
		grant.Grants[0].Extras.Files = files
		if err := writeJSON(s.fleetPath(grant.Realm), grant); err != nil {
			t.Fatal(err)
		}
		if s.fleetTransferAllowed(owner) != files {
			t.Fatal("unexpected permission", files)
		}
	}
	assertAllowed(false)
	assertAllowed(true)
	if !s.fleetTransferAllowed([2]string{owner[0], "123"}) || s.fleetTransferAllowed([2]string{"another", "123"}) {
		t.Fatal("incorrect local scope")
	}
	assertAllowed(false)
}

func TestFleetFilesTransferOwnerAndConcurrency(t *testing.T) {
	owner := [2]string{"realm", "source"}
	var q fleetTransfer
	done := make(chan struct{})
	result, err := q.run(owner, func() error { <-done; return nil })
	if err != nil {
		t.Fatal(err)
	}
	id := gs(result, "id")
	if !linkIDPattern.MatchString(id) || gs(q.view(owner, id), "status") != "sending" {
		t.Error("not running")
	}
	if _, err := q.run(owner, func() error { return nil }); err == nil {
		t.Error("concurrent job accepted")
	}
	for _, other := range [][2]string{{"other", "source"}, {"realm", "other"}} {
		if v := q.view(other, id); v["id"] != nil || gs(v, "status") != "unknown" {
			t.Error("cross-profile leak")
		}
	}
	close(done)
	for until := time.Now().Add(time.Second); time.Now().Before(until); {
		if gs(q.view(owner, id), "status") == "sent" {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("missing confirmation")
}

func TestFleetRemoteRequestsAndPresentation(t *testing.T) {
	v, c, l := linkFixture(t)
	usbTestWrite(t, v.root, "inbox/readme.txt", "sample")
	disks := func() ([]usbVolume, error) { return []usbVolume{v}, nil }
	writes := 0
	links := func(p M) (M, error) {
		if p != nil {
			next, _, e := c.change(p, nil, nil, []usbVolume{v})
			if e != nil {
				return nil, e
			}
			c = next
			writes++
		}
		rows := []M{}
		for _, x := range c.Links {
			rows = append(rows, M{"id": x.ID, "name": "doc", "active": true, "available": true, "url": x.url(), "domain": x.Domain, "port": x.Port, "mode": x.Mode, "bind": x.Bind, "peer": x.Peer, "uploadMiB": x.UploadMiB, "path": x.Path, "password": x.Password, "journal": "private journal", "presentation": x.Presentation, "paused": x.Paused})
		}
		return M{"links": rows, "revision": c.revision()}, nil
	}
	do := func(p M) (M, error) { return fleetLinkRows(t.Context(), p, disks, links, true) }
	q := M{"action": "request", "confirm": true, "revision": c.revision(), "domain": l.Domain, "port": l.Port, "path": "inbox", "stamp": usbManagerStamp(t, v, "inbox"), "volume": v.ID, "password": "test-remote-pass", "expires": int(time.Now().Unix()) + 3600, "uploadMiB": 12, "uploadCount": 2}
	if _, e := fleetFileLinks(t.Context(), q, disks, links); e == nil {
		t.Fatal("old permission created a request")
	}
	for k, val := range (M{"confirm": false, "stamp": "unbound", "uploadCount": 17, "uploadMiB": 4096, "password": "", "bind": "0.0.0.0", "domain": "other.test", "revision": "old"}) {
		bad := maps.Clone(q)
		bad[k] = val
		if _, e := do(bad); e == nil || writes != 0 {
			t.Fatal("invalid request", k)
		}
	}
	created, e := do(q)
	if e != nil || len(c.Links) != 2 || c.Links[1].Limit != 2 || c.Links[1].UploadMiB != 12 {
		t.Fatal("request", e)
	}
	req := c.Links[1]
	if gs(created, "id") != req.ID || strings.Contains(string(jsonBytes(created)), req.Token) {
		t.Fatal("unsafe receipt")
	}
	view, e := do(M{"action": "links"})
	if e != nil || len(view["links"].([]M)) != 1 || strings.Contains(string(jsonBytes(view)), req.Token) {
		t.Fatal("listing")
	}
	if _, e = do(M{"action": "copy", "id": l.ID, "revision": c.revision()}); e == nil {
		t.Fatal("request exposed download URL")
	}
	data, e := do(M{"action": "copy", "id": req.ID, "revision": c.revision()})
	if e != nil || data["url"] != req.url() {
		t.Fatal("copy request")
	}
	patch := func(p M) (M, error) { p["revision"] = c.revision(); return fleetLinkOptions(t.Context(), p, links) }
	if _, e = patch(M{"action": "view", "id": req.ID}); e == nil {
		t.Fatal("request visible through settings")
	}
	if _, e = patch(M{"action": "delivery", "id": l.ID, "confirm": true, "delivery": M{"paused": true, "speedKiB": 300, "expires": 0}}); e != nil {
		t.Fatal("pause", e)
	}
	if _, e = patch(M{"action": "presentation", "id": l.ID, "confirm": true, "presentation": M{"title": "Project", "preview": true, "logo": "", "archive": false, "resume": true}}); e != nil {
		t.Fatal("branding", e)
	}
	if _, e = patch(M{"action": "options", "id": l.ID, "confirm": true, "limit": 5, "autoCheck": false}); e != nil {
		t.Fatal("quota", e)
	}
	detail, e := patch(M{"action": "view", "id": l.ID})
	if e != nil || !gb(detail, "paused") || c.Links[0].Limit != 5 || c.Links[0].Presentation.Title != "Project" {
		t.Fatal("settings")
	}
	for _, k := range []string{"url", "path", "password", "journal"} {
		if _, present := detail[k]; present {
			t.Fatal("leaked", k)
		}
	}
	if _, e = patch(M{"action": "revoke", "id": l.ID, "confirm": true}); e == nil {
		t.Fatal("settings revoked publication")
	}
	if _, e = do(M{"action": "revoke", "id": l.ID, "revision": c.revision(), "confirm": true}); e == nil {
		t.Fatal("request grant revoked download")
	}
	if _, e = do(M{"action": "revoke", "id": req.ID, "revision": c.revision(), "confirm": true}); e != nil || len(c.Links) != 1 {
		t.Fatal("revoke", e)
	}
}

func TestFleetReplicaResultSingleUse(t *testing.T) {
	var jobs fleetReplicaRun
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	owner := [2]string{"realm", "source"}
	id := jobs.reserve(owner, cancel)
	if id == "" || jobs.reserve(owner, cancel) != "" {
		t.Fatal("slot")
	}
	if _, e := jobs.collect([2]string{"other", "source"}, id, true); e == nil || ctx.Err() != nil {
		t.Fatal("other realm cancelled")
	}
	if _, e := jobs.collect(owner, id, true); e != nil || ctx.Err() == nil {
		t.Fatal("cancel")
	}
	jobs.finish(id, M{"password": "example"})
	if _, e := jobs.collect([2]string{"realm", "other"}, id, false); e == nil {
		t.Fatal("other source")
	}
	got, e := jobs.collect(owner, id, false)
	if e != nil || got["password"] != "example" {
		t.Fatal("result")
	}
	if _, e = jobs.collect(owner, id, false); e == nil {
		t.Fatal("replay")
	}
	next := jobs.reserve(owner, cancel)
	jobs.finish(next, M{"password": "example"})
	jobs.mu.Lock()
	jobs.until = time.Now().Add(-time.Hour)
	jobs.mu.Unlock()
	if _, e = jobs.collect(owner, next, false); e == nil {
		t.Fatal("expired result")
	}
}
