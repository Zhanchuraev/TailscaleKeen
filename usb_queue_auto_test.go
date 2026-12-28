package main

import (
	"context"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUSBQueueAutoRecoveryGrant(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	user, realm := "fixture", strings.Repeat("c", 64)
	rev, _ := a.acc.userRevision(user)
	file := usbQueueFile(a.svc.state, user, realm)
	peer := M{"realm": realm, "source": "peer", "volume": v.ID, "path": "archive.zip", "size": float64(usbPeerMax), "stamp": strings.Repeat("d", 64)}
	usbTestWrite(t, v.root, "out/note", "abc")
	item := usbQueueRecord(M{"action": "fetch", "volume": v.ID, "path": "out", "name": "backup.zip", "peer": peer}, "peer", true)
	if item.bootEligible(rev, realm) {
		t.Fatal("old records require manual recovery")
	}
	bad := usbQueueAdmission{entries: []usbQueueEntry{{Kind: "https", Input: M{"restart": true}}}}
	if bad.arm(v, rev) == nil {
		t.Fatal("automatic HTTPS")
	}
	s := usbQueueAdmission{entries: []usbQueueEntry{item}}
	if e := s.arm(v, rev); e != nil {
		t.Fatal(e)
	}
	item = s.entries[0]
	if item.bootEligible(rev, realm) {
		t.Fatal("new job ran again in the same process")
	}
	item.Auto.Run = "previous"
	if !item.bootEligible(rev, realm) || item.bootEligible("changed", realm) || item.bootEligible(rev, "other") || !a.usbQueueOwnerOK(item.Auto, user) {
		t.Fatal("job escaped owner or profile")
	}
	if _, blocked := item.check([]usbVolume{v}); blocked != "" {
		t.Fatal(blocked)
	}
	if err := usbWriteQueue(file, []usbQueueEntry{item}); err != nil {
		t.Fatal(err)
	}
	j := &usbFetchJob{auto: item.Auto, saved: &usbQueueRef{file, item.ID}}
	if e := j.setUSBQueuePause(true); e != nil {
		t.Fatal(e)
	}
	rows, e := usbReadQueue(file)
	if e != nil || len(rows) != 1 || rows[0].bootEligible(rev, realm) {
		t.Fatal("pause lost", e)
	}
	if e = j.setUSBQueuePause(false); e != nil {
		t.Fatal(e)
	}
	rows, e = usbReadQueue(file)
	if e != nil || !rows[0].bootEligible(rev, realm) {
		t.Fatal("grant lost", e)
	}
	usbTestWrite(t, v.root, "out/backup.zip", "existing")
	if _, blocked := item.check([]usbVolume{v}); blocked != "exists" {
		t.Fatal("existing destination", blocked)
	}
	if err := os.Rename(filepath.Join(v.root, "out"), filepath.Join(v.root, "previous")); err != nil {
		t.Fatal(err)
	}
	usbTestWrite(t, v.root, "out/note", "new")
	if _, blocked := item.check([]usbVolume{v}); blocked != "folder" {
		t.Fatal("destination substituted", blocked)
	}
	writeTestJSON(t, a.acc.path, M{"username": user, "password_hash": "changed"})
	if a.usbQueueOwnerOK(item.Auto, user) {
		t.Fatal("credentials changed")
	}
}

func TestUSBPeerArchiveRecoveryReadsSuffixOnly(t *testing.T) {
	a, v, _, _ := usbManagerFixture(t)
	data := strings.Repeat("zip", 1<<20)
	stamp := strings.Repeat("c", 64)
	p := M{"peer": M{"stamp": stamp, "size": len(data)}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	first := &usbFetchBody{ctx: ctx, job: &usbFetchJob{total: -1, phase: "connecting"}}
	first.open = func(context.Context, int64, int64, string) (io.ReadCloser, int64, string, error) {
		return io.NopCloser(&usbInterruptReader{r: strings.NewReader(data), cancel: cancel}), int64(len(data)), stamp, nil
	}
	if e := a.usbResumeFile(v, "", "archive.zip", "owner", "scope", p, first); e == nil {
		t.Fatal("truncated archive published")
	}
	first.close()
	attempts := 0
	second := &usbFetchBody{ctx: t.Context(), job: &usbFetchJob{total: -1, phase: "connecting"}}
	second.open = func(ctx context.Context, start, total int64, tag string) (io.ReadCloser, int64, string, error) {
		attempts++
		if start != 1<<20 || tag != stamp || total != int64(len(data)) {
			t.Fatal("not a verified suffix", start, total, tag)
		}
		return io.NopCloser(strings.NewReader(data[start:])), total, tag, nil
	}
	defer second.close()
	if err := a.usbResumeFile(v, "", "archive.zip", "owner", "scope", p, second); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(filepath.Join(v.root, "archive.zip"))
	if err != nil || attempts != 1 || string(out) != data {
		t.Fatal("incomplete archive", err)
	}
}

func TestUSBPeerLargePullLimits(t *testing.T) {
	p := M{"action": "pull", "volume": strings.Repeat("d", 64), "path": "archive.zip", "size": usbPeerMax, "offset": usbPeerMax - 1, "stamp": strings.Repeat("c", 64)}
	q := fleetRequest{Protocol: fleetProtocol, Source: "home", Target: "remote", Nonce: strings.Repeat("a", 32), Op: "extra", Extra: &fleetExtraCommand{Kind: "files", Params: p}}
	valid := func() bool {
		r := httptest.NewRequest("POST", usbPeerEndpoint, strings.NewReader(string(jsonBytes(q))))
		r.Header.Set("X-TailscaleKeen", fleetProtocol)
		r.Header.Set("Content-Type", "application/json")
		_, ok := usbPeerRequest(r)
		return ok
	}
	if !valid() {
		t.Fatal("64 GiB suffix rejected")
	}
	p["size"] = usbPeerMax + 1
	if valid() {
		t.Fatal("accepted oversized pull")
	}
	p["size"] = usbPeerMax
	p["offset"] = usbPeerMax
	if valid() {
		t.Fatal("accepted offset at EOF")
	}
}
