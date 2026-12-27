package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPublicDownloadURL(t *testing.T) {
	for _, raw := range []string{"http://example.org/file", "file:///etc/issue", "https://bad:pass@example.org", "https://bad.example.org:8080", "https://user@example.org", "https://[::1]/", "https://127.0.0.1/", "https://169.254.169.254/", "https://100.64.0.1/", "https://168.63.129.16/", "https://example.local/", "https://host.lan/", "https://example.org/#x"} {
		if publicDownloadURL(raw) {
			t.Fatal(raw)
		}
	}
	for _, raw := range []string{"https://example.org", "https://EXAMPLE.ORG:443/file?q=1", "https://cdn.example.org/file.zip"} {
		if !publicDownloadURL(raw) {
			t.Fatal(raw)
		}
	}
	c := publicDownloadClient()
	if c.CheckRedirect(nil, nil) != http.ErrUseLastResponse || c.Transport.(*http.Transport).Proxy != nil {
		t.Fatal("untrusted redirect or proxy")
	}
}

func TestUSBFetchResponse(t *testing.T) {
	const raw = "https://example.org/file"
	const tag = "\"original\""
	for _, tc := range []struct {
		status     int
		span, etag string
		size       int64
		ok         bool
	}{
		{206, "bytes 2-4/5", tag, 3, true},
		{206, "bytes 2-4/5", "\"changed\"", 3, false},
		{206, "bytes 2-4/5", "W/" + tag, 3, false},
		{206, "bytes 1-3/5", tag, 3, false},
		{200, "bytes 2-4/5", tag, 3, false},
		{206, "bytes 2-4/5", tag, -1, false},
		{206, "bytes 2-4/5", tag, 4, false},
	} {
		c := &http.Client{Transport: dropRoundTrip(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get("Range") != "bytes=2-" || r.Header.Get("If-Range") != tag || r.Header.Get("Accept-Encoding") != "identity" {
				t.Fatal("missing validator")
			}
			h := http.Header{}
			h.Set("ETag", tc.etag)
			h.Set("Content-Range", tc.span)
			return &http.Response{StatusCode: tc.status, Header: h, ContentLength: tc.size, Body: io.NopCloser(strings.NewReader("abc"))}, nil
		})}
		stream, _, _, e := usbFetchHTTPS(c, raw)(t.Context(), 2, 5, tag)
		if (e == nil) != tc.ok {
			t.Fatal(tc, e)
		}
		if stream != nil {
			stream.Close()
		}
	}
}

func TestUSBFetchPauseResume(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	j := &usbFetchJob{id: "1", owner: "one", total: -1, phase: "connecting", wake: make(chan struct{}, 1), cancel: cancel}
	s := &usbFetchState{job: j}
	data := "abcdef"
	open := func(ctx context.Context, start, total int64, tag string) (io.ReadCloser, int64, string, error) {
		if total >= 0 && (tag != "same" || start != 2 || total != 6) {
			t.Fatal("wrong offset", start)
		}
		return io.NopCloser(strings.NewReader(data[start:])), 6, "same", nil
	}
	b := usbFetchBody{ctx: ctx, job: j, open: open}
	if err := b.connect(); err != nil {
		t.Fatal(err)
	}
	defer b.close()
	part := make([]byte, 2)
	if _, e := io.ReadFull(&b, part); e != nil {
		t.Fatal(e)
	}
	if x, _ := s.state("two", nil); x != nil {
		t.Fatal("other session")
	}
	for _, p := range []M{{"id": "2", "action": "fetch-stop"}, {"id": "1", "action": "fetch-resume"}} {
		if _, e := s.state("one", p); e == nil {
			t.Fatal("invalid transition")
		}
	}
	if _, e := s.state("one", M{"id": "1", "action": "fetch-pause"}); e != nil {
		t.Fatal(e)
	}
	if _, e := s.state("one", M{"id": "1", "action": "fetch-resume"}); e != nil {
		t.Fatal(e)
	}
	rest, e := io.ReadAll(&b)
	if e != nil || string(part)+string(rest) != data || j.received != 6 || j.phase != "checking" {
		t.Fatal(string(rest), e)
	}
}

func TestUSBPeerSource(t *testing.T) {
	v := usbFixture(t)
	file := "folder/item.txt"
	usbTestWrite(t, v.root, file, "abcdef")
	stamp := usbManagerStamp(t, v, file)
	p := M{"action": "pull", "volume": v.ID, "path": file, "size": 6, "offset": 2, "stamp": stamp}
	req := fleetRequest{Protocol: fleetProtocol, Source: "home", Target: "remote", Nonce: strings.Repeat("a", 32), Op: "extra", Extra: &fleetExtraCommand{Kind: "files", Params: p}}
	request := func() *http.Request {
		r := httptest.NewRequest("POST", usbPeerEndpoint, strings.NewReader(string(jsonBytes(req))))
		r.Header.Set("X-TailscaleKeen", fleetProtocol)
		r.Header.Set("Content-Type", "application/json")
		return r
	}
	if _, ok := usbPeerRequest(request()); !ok {
		t.Fatal("invalid request")
	}
	r := request()
	r.Header.Set("Origin", "http://example.org")
	if _, ok := usbPeerRequest(r); ok {
		t.Fatal("accepted browser")
	}
	for _, path := range []string{"../item", "/private", ".backup", "secret.key"} {
		p["path"] = path
		if _, ok := usbPeerRequest(request()); ok {
			t.Fatal(path)
		}
	}
	p["path"] = file
	count := 0
	w := httptest.NewRecorder()
	usbPeerSend(t.Context(), w, v, req, func() bool { count++; return count == 1 })
	if count != 2 || w.Body.Len() != 0 {
		t.Fatal("grant revoked before final block")
	}
	w = httptest.NewRecorder()
	usbPeerSend(t.Context(), w, v, req, func() bool { return true })
	if w.Body.String() != "cdef" || !usbPeerReply(w.Result(), req, stamp, 4) {
		t.Fatal(w.Code, w.Header())
	}
	if usbPeerReply(w.Result(), req, "changed", 4) {
		t.Fatal("stale stamp")
	}
	p["stamp"] = strings.Repeat("0", 64)
	w = httptest.NewRecorder()
	usbPeerSend(t.Context(), w, v, req, func() bool { return true })
	if w.Code != 404 {
		t.Fatal("stale source")
	}
}

func TestUSBFetchProfileScope(t *testing.T) {
	s := &Service{}
	ctx, stop, e := s.usbSubscribe(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	defer stop()
	peer, closePeer, e := s.usbSubscribe(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	defer closePeer()
	if !s.profileGate.TryLock() {
		t.Fatal("transfer blocked recovery")
	}
	if _, _, e := s.usbSubscribe(t.Context()); e == nil {
		t.Fatal("subscribed during profile change")
	}
	s.profileGate.Unlock()
	if ctx.Err() != nil || !s.usbCommitGuard(ctx) {
		t.Fatal("unrelated writer interrupted transfer")
	}
	if s.profileGate.TryLock() {
		t.Fatal("writer overlapped local commit")
	}
	s.profileGate.RUnlock()
	b := usbFetchBody{ctx: ctx, job: &usbFetchJob{phase: "paused"}}
	closed := make(chan error, 1)
	go func() { _, err := b.Read(make([]byte, 1)); closed <- err }()
	s.profileGate.Lock()
	s.usbTransfers.abort()
	s.profileGate.Unlock()
	if ctx.Err() == nil || peer.Err() == nil || s.usbCommitGuard(ctx) {
		t.Fatal("old profile retained access")
	}
	select {
	case err := <-closed:
		if err != context.Canceled {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("paused transfer failed to stop")
	}
}

func TestUSBFetchDifferentRealm(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	go watchUSBRealm(ctx, "one", func() string { return "two" }, cancel, time.Millisecond)
	<-ctx.Done()
	if ctx.Err() != context.Canceled {
		t.Fatal("failed to notice external profile switch")
	}
	j := &usbFetchJob{phase: "running", total: 3}
	b := usbFetchBody{ctx: t.Context(), job: j, stream: io.NopCloser(strings.NewReader("abc")), verify: func() bool { return false }}
	if _, e := io.ReadAll(&b); e == nil || b.complete {
		t.Fatal("commit under different profile")
	}
}
