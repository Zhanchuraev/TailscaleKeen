package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFleetDriveInventoryAndUSBSearch(t *testing.T) {
	v := usbFixture(t)
	volumes := []usbVolume{v}
	var s Service
	disks := func() ([]usbVolume, error) { return volumes, nil }
	call := func(p M) (M, error) {
		return s.fleetFileRequest(t.Context(), [2]string{"realm", "home"}, p, false, disks, nil)
	}
	state, err := call(M{"action": "storage"})
	if err != nil {
		t.Fatal(err)
	}
	row := state["volumes"].([]M)[0]
	if !gb(row, "readable") || gs(row, "id") != v.ID || row["total"].(uint64) == 0 || row["used"].(uint64)+row["free"].(uint64) > row["total"].(uint64) || strings.Contains(string(jsonBytes(row)), v.root) {
		t.Fatal("wrong capacity or exposed USB root")
	}
	for _, args := range []M{
		{"action": "storage", "confirm": true},
		{"action": "search", "volume": v.ID, "query": "a", "path": ".."},
		{"action": "search", "volume": v.ID, "query": "x\\.."},
		{"action": "search", "volume": v.ID, "query": "x/y"},
		{"action": "search", "volume": v.ID, "query": strings.Repeat("x", 256)},
		{"action": "search", "volume": v.ID, "query": ""},
		{"action": "search", "volume": v.ID, "query": "x", "cursor": "stale/"},
		{"action": "search", "volume": strings.Repeat("b", 64), "query": "x"},
	} {
		if _, err := call(args); err == nil {
			t.Fatalf("accepted malformed %s", args["action"])
		}
	}
	for _, p := range []string{"etc/report.txt", "report.key", ".report.txt", "id_rsa", "reports/.test.pem", "share/tsk-public/report.txt", "doc.txt", "report.txt"} {
		usbTestWrite(t, v.root, p, "report")
	}
	if err := os.Link(filepath.Join(v.root, "report.txt"), filepath.Join(v.root, "report2.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(v.root, "doc.txt"), filepath.Join(v.root, "report3.txt")); err != nil {
		t.Fatal(err)
	}
	const count = usbPageSize + 15
	for i := 0; i < count; i++ {
		usbTestWrite(t, v.root, fmt.Sprintf("reports/team/Report%03d.txt", i), "x")
	}
	args := M{"action": "search", "volume": v.ID, "query": "rePORT"}
	seen := map[string]bool{}
	pages := map[int]map[string]bool{}
	for rounds := 0; ; rounds++ {
		if rounds > count+2 {
			t.Fatal("cursor did not advance")
		}
		result, err := call(args)
		if err != nil || gb(result, "partial") {
			t.Fatal("search failed", err)
		}
		matches := result["matches"].([]fleetFileHit)
		if len(matches) > fleetFileBatch {
			t.Fatal("unbounded search")
		}
		for _, hit := range matches {
			if !strings.HasPrefix(hit.Path, "reports/team/Report") || seen[hit.Path] || hit.Size != 1 {
				t.Fatal("unexpected hit", hit.Path)
			}
			if pages[hit.Offset] == nil {
				list, e := usbManagerList(volumes, M{"volume": v.ID, "path": "reports/team", "offset": float64(hit.Offset)})
				if e != nil {
					t.Fatal(e)
				}
				pages[hit.Offset] = map[string]bool{}
				for _, file := range list["entries"].([]usbManagerItem) {
					pages[hit.Offset][file.Stamp] = true
				}
			}
			if !pages[hit.Offset][hit.Stamp] {
				t.Fatal("search hit does not match the manager page")
			}
			seen[hit.Path] = true
		}
		if gs(result, "cursor") == "" {
			break
		}
		args["cursor"] = result["cursor"]
		if _, e := call(M{"action": "search", "volume": v.ID, "query": "other", "cursor": result["cursor"]}); e == nil {
			t.Fatal("cursor crossed queries")
		}
	}
	if len(seen) != count || len(pages) != 2 {
		t.Fatal("pagination mismatch", len(seen), len(pages))
	}
	changed := time.Now().Add(-1 * time.Hour)
	if err := os.Chtimes(v.root, changed, changed); err != nil {
		t.Fatal(err)
	}
	if _, err := call(args); err == nil {
		t.Fatal("accepted cursor after directory changed")
	}
	v.Base = "share/tsk-public"
	volumes[0] = v
	delete(args, "cursor")
	result, err := call(args)
	if err != nil {
		t.Fatal(err)
	}
	if hits := result["matches"].([]fleetFileHit); len(hits) != 1 || hits[0].Path != v.Base+"/report.txt" {
		t.Fatal("searched outside the Entware share")
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := fleetFileSearch(cancelled, volumes, args); err == nil {
		t.Fatal("ignored cancelled search")
	}
	volumes[0].mountID = "missing"
	state, err = call(M{"action": "storage"})
	if err != nil || gb(state["volumes"].([]M)[0], "readable") {
		t.Fatal("bad mount reported as readable")
	}
	if _, err := call(args); err == nil {
		t.Fatal("searched replacement mount")
	}
}

func TestFleetLargeInboundRequiresDedicatedGrant(t *testing.T) {
	for _, arg := range []M{{"uploadMiB": 65536}, {"uploadMiB": float64(65536)}, {"uploadBatch": true}, {"uploadMiB": "invalid"}} {
		if !fleetInbound(arg) {
			t.Fatal("inbound grant misclassified")
		}
	}
	for _, arg := range []M{{}, {"uploadMiB": 0}, {"uploadMiB": float64(0)}} {
		if fleetInbound(arg) {
			t.Fatal("download misclassified")
		}
	}
	id := randHex(16)
	links := func(p M) (M, error) {
		if p != nil {
			t.Fatal("request mutated with download capability")
		}
		return M{"revision": "rev", "links": []M{{"id": id, "uploadMiB": 65536, "uploadBatch": true, "available": true, "active": true, "url": "secret-url", "domain": "example.test"}}}, nil
	}
	ctx := t.Context()
	normal, err := fleetLinkRows(ctx, M{"action": "links"}, nil, links, false)
	if err != nil || len(normal["links"].([]M)) != 0 || strings.Contains(string(jsonBytes(normal)), id) {
		t.Fatal("upload ID exposed in downloads")
	}
	for _, op := range []string{"copy", "revoke", "access", "view"} {
		p := M{"action": op, "id": id, "revision": "rev"}
		if op == "view" {
			if _, err := fleetLinkOptions(ctx, p, links); err == nil {
				t.Fatal("upload in download settings")
			}
			continue
		}
		if op != "copy" {
			p["confirm"] = true
		}
		if op == "access" {
			p["access"] = M{}
		}
		if _, err := fleetLinkRows(ctx, p, nil, links, false); err == nil {
			t.Fatal("mixed grants", op)
		}
	}
	inbound, err := fleetLinkRows(ctx, M{"action": "links"}, nil, links, true)
	if err != nil || len(inbound["links"].([]M)) != 1 || !gb(inbound["links"].([]M)[0], "uploadBatch") || strings.Contains(string(jsonBytes(inbound)), "secret-url") {
		t.Fatal("unexpected inbound metadata")
	}
}
