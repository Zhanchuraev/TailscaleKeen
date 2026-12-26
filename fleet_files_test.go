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
	for _, op := range []string{"create", "links", "revoke", "copy", "delete", "upload", "download", "setup"} {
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
