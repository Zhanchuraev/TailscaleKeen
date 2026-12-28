package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestUSBPlanRateAndScope(t *testing.T) {
	s := usbPlanSpec{Kind: "backup", Label: "VPS", Volume: strings.Repeat("a", 64), Source: usbSnapshotSource{Volume: strings.Repeat("a", 64), Path: "doc.txt"}}
	if !s.valid() {
		t.Fatal("legacy plan")
	}
	s.VPSResume = true
	if s.valid() {
		t.Fatal("no WebDAV target")
	}
	s.VPS = true
	for _, rate := range []int{-1, 0, 1, 1048576, 1048577} {
		s.VPSRateKiB = rate
		if s.valid() != (rate >= 0 && rate <= 1048576) {
			t.Fatal("bad limit", rate)
		}
	}
	ctx, cancel := context.WithCancel(usbPlanRateContext(t.Context(), 32))
	defer cancel()
	start := time.Now()
	for range 2 {
		n, e := io.Copy(io.Discard, usbPlanReader(ctx, bytes.NewReader(make([]byte, 2048))))
		if e != nil || n != 2048 {
			t.Fatal(n, e)
		}
	}
	if time.Since(start) < 120*time.Millisecond {
		t.Fatal("limit not applied across chunks")
	}
	cancel()
	if _, e := usbPlanReader(ctx, strings.NewReader("a")).Read(make([]byte, 1)); e != context.Canceled {
		t.Fatal("not stopped")
	}
}

func TestUSBDAVUploadResumeAndFallback(t *testing.T) {
	a, disk, _, _ := usbManagerFixture(t)
	disks := func() ([]usbVolume, error) { return []usbVolume{disk}, nil }
	usbTestWrite(t, disk.root, "Inbox/private-name.txt", strings.Repeat("private text", 205000))
	p := usbPlan{ID: randHex(16), usbPlanSpec: usbPlanSpec{Volume: disk.ID, Label: "Archive", Kind: "backup", Source: usbSnapshotSource{Volume: disk.ID, Path: "Inbox", Directory: true}}}
	if e := a.runUSBPlan(t.Context(), disks, &p, "", nil, time.Now()); e != nil {
		t.Fatal(e)
	}
	v := p.Versions[0]
	v.Remote = "tsk-usb-" + randHex(16) + ".tskf"
	reader := usbSnapshotReader{disk: disk, usbSnapshotSource: usbSnapshotSource{Volume: disk.ID, Path: v.Name, Directory: true}}
	const pass = "test archive password"
	var partial, final []byte
	var puts, patches, moves, full int
	fail, capable, damage, loseMove := true, true, false, false
	dav := &backupDAV{ctx: t.Context(), base: "https://dav.example.test/", user: "fake", password: "test"}
	dav.client = &http.Client{Transport: dropRoundTrip(func(r *http.Request) (*http.Response, error) {
		response := &http.Response{StatusCode: 200, Body: http.NoBody, Header: make(http.Header)}
		if r.Method == "OPTIONS" {
			if capable {
				response.Header.Set("DAV", "1, 2, sabredav-partialupdate")
				response.Header.Set("Allow", "PUT, PATCH, MOVE, GET")
			}
			return response, nil
		}
		isPart := r.URL.Path == "/"+v.Remote+".part"
		if !isPart && r.URL.Path != "/"+v.Remote || r.URL.Host != "dav.example.test" {
			t.Fatal("unexpected target")
		}
		data := final
		if isPart {
			data = partial
		}
		tag := fmt.Sprintf("\"%d\"", len(data))
		switch r.Method {
		case "GET", "HEAD":
			if len(data) == 0 {
				response.StatusCode = 404
				return response, nil
			}
			if m := r.Header.Get("If-Match"); m != "" && m != tag {
				t.Fatal("read validator mismatch")
			}
			response.ContentLength = int64(len(data))
			response.Header.Set("ETag", tag)
			if r.Method == "GET" {
				response.Body = io.NopCloser(bytes.NewReader(data))
			}
		case "PUT", "PATCH":
			buf, e := io.ReadAll(r.Body)
			r.Body.Close()
			if e != nil || int64(len(buf)) != r.ContentLength || bytes.Contains(buf, []byte("private text")) || bytes.Contains(buf, []byte("private-name.txt")) {
				t.Fatal("body", e)
			}
			if r.Method == "PUT" {
				if len(data) > 0 || r.Header.Get("If-None-Match") != "*" {
					t.Fatal("overwrite")
				}
				if isPart {
					puts++
					partial = buf
				} else {
					full++
					final = buf
				}
				response.StatusCode = 201
			} else {
				if !isPart || r.Header.Get("If-Match") != tag || r.Header.Get("X-Update-Range") != "append" || r.Header.Get("Content-Type") != "application/x-sabredav-partialupdate" {
					t.Fatal("unconditional append")
				}
				patches++
				partial = append(partial, buf...)
				if fail {
					fail = false
					return nil, io.ErrUnexpectedEOF
				}
				if damage {
					partial[len(partial)-1] ^= 1
				}
				response.StatusCode = 204
			}
		case "MOVE":
			if !isPart || r.Header.Get("Overwrite") != "F" || r.Header.Get("If-Match") != tag || r.Header.Get("Destination") != dav.base+v.Remote || len(final) > 0 {
				t.Fatal("unsafe publication")
			}
			moves++
			final, partial = partial, nil
			if loseMove {
				return nil, io.ErrUnexpectedEOF
			}
			response.StatusCode = 201
		default:
			t.Fatal("unexpected method", r.Method)
		}
		return response, nil
	})}
	run := func() error {
		method, e := usbDAVUpload(dav, pass, v, reader, true)
		if capable && method != "patch" || !capable && method != "put" {
			t.Fatal(method, e)
		}
		return e
	}
	if run() == nil || puts != 1 || patches != 1 || moves != 0 || len(final) != 0 || len(partial) < 2<<20 {
		t.Fatal("failed transfer published")
	}
	original := bytes.Clone(partial)
	if _, e := usbDAVUpload(dav, "other password", v, reader, true); e == nil || errMsg(e) != "usb_vps_partial" || puts != 1 || patches != 1 || moves != 0 {
		t.Fatal("wrong password accepted", e)
	}
	stale := v
	stale.Output = strings.Repeat("0", 64)
	if _, e := usbDAVUpload(dav, pass, stale, reader, true); e == nil || errMsg(e) != "usb_changed" || puts != 1 || patches != 1 || moves != 0 {
		t.Fatal("changed source accepted", e)
	}
	partial[len(partial)-1] ^= 1
	if run() == nil || puts != 1 || patches != 1 || moves != 0 {
		t.Fatal("corrupt prefix reused")
	}
	partial = bytes.Clone(original[:len(original)-1])
	if run() == nil || puts != 1 || patches != 1 || moves != 0 {
		t.Fatal("partial frame reused")
	}
	partial = bytes.Clone(original)
	damage = true
	if run() == nil || moves != 0 || len(final) != 0 {
		t.Fatal("corrupted write published")
	}
	partial = bytes.Clone(original)
	damage = false
	loseMove = true
	if run() == nil || moves != 1 || len(final) == 0 || len(partial) != 0 {
		t.Fatal("lost reply acknowledged")
	}
	if e := run(); e != nil || puts != 1 || patches != 3 || moves != 1 || full != 0 || !bytes.HasPrefix(final, original) {
		t.Fatal("replayed upload", e, puts, patches, moves)
	}
	final[len(final)-1] ^= 1
	if run() == nil || moves != 1 || full != 0 {
		t.Fatal("invalid final archive accepted")
	}
	capable = false
	final = nil
	if e := run(); e != nil || full != 1 || len(final) == 0 || moves != 1 || puts != 1 {
		t.Fatal("single PUT fallback", e)
	}
}
