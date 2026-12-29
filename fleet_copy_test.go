package main

import (
	"context"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFleetCopyChecksPeerAndBothIdentities(t *testing.T) {
	src, dst := usbFixture(t), usbFixture(t)
	usbTestWrite(t, src.root, "Library/clip.bin", "data")
	usbTestWrite(t, dst.root, "New/existing.bin", "keep")
	item := M{"volume": src.ID, "path": "Library/clip.bin", "stamp": usbManagerStamp(t, src, "Library/clip.bin"), "directory": false, "size": 4}
	ask := M{"action": "usb-copy-check", "item": item, "operator": "routerA"}
	granted := func(id string) bool { return id == "routerA" }
	check := func(f func(string) bool) error {
		_, e := fleetCheckCopySource([]usbVolume{src}, ask, f)
		return e
	}
	if e := check(granted); e != nil {
		t.Fatal(e)
	}
	if check(func(string) bool { return false }) == nil {
		t.Fatal("missing origin grant")
	}
	ask["operator"] = "routerB"
	if check(granted) == nil {
		t.Fatal("unapproved operator")
	}
	ask["operator"] = "routerA"
	for k, x := range (M{"volume": "invalid", "stamp": dst.ID, "directory": true, "size": 5, "path": "Library/wrong.bin", "url": "https://example.test/"}) {
		bad := maps.Clone(item)
		bad[k] = x
		ask["item"] = bad
		if check(granted) == nil {
			t.Fatal("invalid source", k)
		}
	}
	ask["item"] = item
	usbTestWrite(t, src.root, "Library/clip.bin", "replacement")
	if check(granted) == nil {
		t.Fatal("stale source")
	}
	folder := M{"directory": true, "size": 0, "volume": src.ID, "stamp": usbManagerStamp(t, src, "Library"), "path": "Library"}
	ask["item"] = folder
	if e := check(granted); e != nil {
		t.Fatal(e)
	}
	for _, size := range []float64{0, 1, 1 << 32, 64 << 30, 65 << 30, 1 << 40} {
		test := maps.Clone(item)
		test["size"] = size
		if !fleetCopyItem(test) {
			t.Fatal("size", size)
		}
	}
	for _, size := range []any{-1, 1.5, float64(usbPeerMax) + 1, "8192"} {
		test := maps.Clone(item)
		test["size"] = size
		if fleetCopyItem(test) {
			t.Fatal("accepted", size)
		}
	}
	req := M{"action": "usb-copy", "item": folder, "confirm": true, "source": "server", "volume": dst.ID, "path": "New", "stamp": usbManagerStamp(t, dst, "New")}
	pin, e := fleetCopyTarget(dst, req)
	if e != nil {
		t.Fatal(e)
	}
	pin.Close()
	for k, x := range (M{"confirm": false, "stamp": "expired", "source": "https://example.test/", "path": "../New", "item": M{}, "name": "different.bin", "volume": "other"}) {
		bad := maps.Clone(req)
		bad[k] = x
		if f, e := fleetCopyTarget(dst, bad); e == nil {
			f.Close()
			t.Fatal("invalid target", k)
		}
	}
	usbTestWrite(t, dst.root, "New/Library", "preserve")
	req["stamp"] = usbManagerStamp(t, dst, "New")
	if f, e := fleetCopyTarget(dst, req); e == nil {
		f.Close()
		t.Fatal("clobber")
	}
}

func TestFleetCopyNoClobberAndFinalGrant(t *testing.T) {
	a, dst, _, _ := usbManagerFixture(t)
	usbTestWrite(t, dst.root, "Inbox/existing.bin", "stay")
	pin, e := dst.open("Inbox")
	if e != nil {
		t.Fatal(e)
	}
	defer pin.Close()
	run := func(name, contents, stamp string, verify func() bool) error {
		open := func(context.Context, int64, int64, string) (io.ReadCloser, int64, string, error) {
			return io.NopCloser(strings.NewReader(contents)), 4, stamp, nil
		}
		return a.fleetCopyFile(t.Context(), dst, "Inbox/"+name, pin, 4, "expected", open, verify)
	}
	allow := func() bool { return true }
	if run("existing.bin", "data", "expected", allow) == nil {
		t.Fatal("overwritten")
	}
	if run("stale.bin", "data", "wrong", allow) == nil {
		t.Fatal("wrong stamp")
	}
	if run("truncated.bin", "dat", "expected", allow) == nil {
		t.Fatal("short body")
	}
	if run("revoked.bin", "data", "expected", func() bool { return false }) == nil {
		t.Fatal("grant revoked")
	}
	if run("race.bin", "data", "expected", func() bool { usbTestWrite(t, dst.root, "Inbox/race.bin", "keep"); return true }) == nil {
		t.Fatal("late overwrite")
	}
	if e = run("new.bin", "data", "expected", allow); e != nil {
		t.Fatal(e)
	}
	entries, e := os.ReadDir(filepath.Join(dst.root, "Inbox"))
	if e != nil || len(entries) != 3 {
		t.Fatal("staging residue", entries, e)
	}
	for file, want := range map[string]string{"new.bin": "data", "existing.bin": "stay", "race.bin": "keep"} {
		got, e := os.ReadFile(filepath.Join(dst.root, "Inbox", file))
		if e != nil || string(got) != want {
			t.Fatal(file, e)
		}
	}
}

func TestFleetCopyStatusAndStopBoundToOwner(t *testing.T) {
	var slot fleetCopySlot
	owner := [2]string{"scope", "requester"}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	run := func(n *atomic.Int64) error { n.Add(3 << 30); <-ctx.Done(); return ctx.Err() }
	state, e := slot.start(ctx, cancel, owner, 4<<30, run)
	if e != nil {
		t.Fatal(e)
	}
	q := M{"action": "usb-copy-status", "id": state["id"]}
	if _, e = slot.start(ctx, cancel, owner, 1, run); e == nil {
		t.Fatal("concurrent job")
	}
	for _, other := range [][2]string{{"scope", "someone"}, {"other", "requester"}} {
		if _, e = slot.control(other, q); e == nil || slot.active(other) != nil {
			t.Fatal("scope")
		}
	}
	q["action"] = "usb-copy-stop"
	if _, e = slot.control(owner, q); e == nil {
		t.Fatal("no confirmation")
	}
	q["confirm"] = true
	if _, e = slot.control(owner, q); e != nil {
		t.Fatal(e)
	}
	delete(q, "confirm")
	q["action"] = "usb-copy-status"
	for until := time.Now().Add(2 * time.Second); time.Now().Before(until); {
		v, e := slot.control(owner, q)
		if e != nil {
			t.Fatal(e)
		}
		if v["status"] == "stopped" {
			if len(v) != 4 || v["received"] != int64(3<<30) || slot.active(owner) != nil {
				t.Fatal(v)
			}
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("missing final status")
}
