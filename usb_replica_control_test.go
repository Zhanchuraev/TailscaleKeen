package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestReplicaWireSizeAndReuse(t *testing.T) {
	s, v, l, _ := setupLinkBrowser(t, true, 0)
	usbTestWrite(t, v.root, "out/payload.bin", strings.Repeat("a", 4096))
	get := func() ([]usbVolume, error) { return []usbVolume{v}, nil }
	disks, _ := get()
	cp, e := s.folderPlan(t.Context(), l, disks)
	if e != nil {
		t.Fatal(e)
	}
	for _, ref := range []bool{false, true} {
		cp.refs = make(map[string]bool)
		if ref {
			for _, f := range cp.plan.entries {
				if !f.dir {
					cp.refs[f.stamp] = true
				}
			}
		}
		var dst bytes.Buffer
		if !cp.deltaSize() {
			t.Fatal("plan")
		}
		if e = cp.write(t.Context(), &dst, get); e != nil || cp.size != int64(dst.Len()) {
			t.Fatal(e, cp.size, dst.Len())
		}
		z, e := zip.NewReader(bytes.NewReader(dst.Bytes()), cp.size)
		if e != nil {
			t.Fatal(e)
		}
		for _, item := range z.File {
			if !item.FileInfo().IsDir() && (strings.HasPrefix(item.Comment, "ref:") != ref || ref && item.UncompressedSize64 != 0) {
				t.Fatal(item.Name)
			}
		}
	}
}
func TestReplicaIndefiniteAndPendingExpiry(t *testing.T) {
	s := NewService(t.TempDir())
	pending := usbCopyReceipt{ID: strings.Repeat("b", 48), Base: "https://files.example.org", Until: 1, Pending: true, Verified: true}
	other := pending
	other.ID = strings.Repeat("a", 48)
	other.Pending = false
	other.Until = 0
	if writeJSON(filepath.Join(s.state, "usb-replicas.json"), []usbCopyReceipt{pending, other}) != nil {
		t.Fatal("write")
	}
	view, e := s.usbReplica(t.Context(), M{"action": "view"})
	if e != nil || len(view["copies"].([]usbCopyReceipt)) != 2 {
		t.Fatal("lost revocation handle", e)
	}
	if json.Unmarshal([]byte(`{"until":null}`), &pending) == nil || json.Unmarshal([]byte(`{}`), &pending) == nil {
		t.Fatal("missing expiry")
	}
}
