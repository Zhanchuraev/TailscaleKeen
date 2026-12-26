package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPublicLinkInternetBinding(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	name := filepath.Join(s.state, "link-probe.json")
	if _, ok := s.probePeer(snap); ok {
		t.Fatal("enabled without binding")
	}
	right := linkProbeBinding{"https://controller.example.test", "123", "node9", "100.65.0.18"}
	for _, change := range []func(*linkProbeBinding){
		func(b *linkProbeBinding) { b.Control = "https://another.example" },
		func(b *linkProbeBinding) { b.Self = "other" },
		func(b *linkProbeBinding) { b.Peer = b.Self },
		func(b *linkProbeBinding) { b.IP = "127.0.0.1" },
		func(b *linkProbeBinding) { b.IP = "100.65.0.19" },
	} {
		b := right
		change(&b)
		if err := os.WriteFile(name, jsonBytes(b), 0600); err != nil {
			t.Fatal(err)
		}
		if _, ok := s.probePeer(snap); ok {
			t.Fatal("unbound peer accepted")
		}
	}
	if err := os.WriteFile(name, jsonBytes(right), 0600); err != nil {
		t.Fatal(err)
	}
	if b, ok := s.probePeer(snap); !ok || b != right {
		t.Fatal("pinned peer not found")
	}
	_, _, l := linkFixture(t)
	l.Mode = "vps"
	l.Peer = right.IP
	l.PeerID = right.Peer
	if result := s.checkFromInternet(&linkChallenge{ctx: t.Context()}, l); result != "same" {
		t.Fatal(result)
	}
	if err := os.Chmod(name, 0666); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.probePeer(snap); ok {
		t.Fatal("writable binding")
	}
}

func TestPublicLinkInternetProof(t *testing.T) {
	_, _, l := linkFixture(t)
	s := NewService(t.TempDir())
	h := &linkServer{origin: l.linkOrigin}
	p := s.shares.public.external.start(t.Context(), h)
	defer s.shares.public.external.finish()
	sample := func(target *linkServer, method, uri, part string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, uri, nil)
		r.RemoteAddr = "127.0.0.1:33777"
		if part != "" {
			r.Header.Set("Range", part)
		}
		w := httptest.NewRecorder()
		s.downloadLink(target, w, r)
		return w
	}
	uri := "/d/check/" + p.path
	for _, arg := range [][3]string{
		{"GET", uri + "?q=1", ""}, {"HEAD", uri, ""}, {"GET", "/d/check/" + l.Token, ""},
		{"GET", uri, "bytes=0-8"}, {"GET", "/d/" + p.path, ""},
	} {
		if w := sample(h, arg[0], arg[1], arg[2]); w.Code != 404 {
			t.Fatal("unexpected response", w.Code)
		}
	}
	if w := sample(&linkServer{origin: l.linkOrigin}, "GET", uri, ""); w.Code != 404 {
		t.Fatal("wrong listener")
	}
	tr := adminTestRoundTrip(func(req *http.Request) (*http.Response, error) {
		var got map[string]string
		if req.URL.String() != "http://100.65.0.18:19843/v1/check" || req.Method != "POST" || req.Header.Get("Content-Type") != "application/json" || json.NewDecoder(req.Body).Decode(&got) != nil || len(got) != 2 || got["domain"] != l.Domain || got["challenge"] != p.path {
			t.Fatal("wrong request or excess data")
		}
		w := sample(h, "GET", "/d/check/"+got["challenge"], "bytes=0-42")
		if w.Code != 206 || w.Header().Get("Content-Range") != "bytes 0-42/64" || w.Header().Get("X-TSK-Probe") != "1" || w.Body.String() != p.answer || w.Header().Get("Content-Disposition") != "" {
			t.Fatal("wrong fragment", w.Code)
		}
		data := httptest.NewRecorder()
		_ = json.NewEncoder(data).Encode(M{"result": "ok", "proof": w.Body.String()})
		return data.Result(), nil
	})
	if got := p.requestProof(tr, "100.65.0.18", l.Domain); got != "ok" {
		t.Fatal(got)
	}
	if w := sample(h, "GET", uri, ""); w.Code != 404 {
		t.Fatal("replay")
	}
}

func TestPublicLinkInternetFailures(t *testing.T) {
	p := &linkChallenge{ctx: t.Context(), path: b64Token(), answer: b64Token()}
	for _, tc := range []struct {
		code       int
		body, want string
	}{
		{200, `{"result":"ok"}`, "other"},
		{200, `{"result":"ok","proof":"` + p.path + `"}`, "other"},
		{200, `{"result":"range"}`, "range"},
		{200, `{"result":"dns"}`, "dns"},
		{200, `{"result":"denied"}`, "denied"},
		{200, `{"result":"unexpected server details"}`, "unavailable"},
		{200, strings.Repeat(" ", 513) + `{"result":"ok"}`, "unavailable"},
		{302, `{"result":"ok"}`, "unavailable"},
	} {
		tr := adminTestRoundTrip(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: tc.code, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})
		if got := p.requestProof(tr, "100.65.0.18", "files.router.example"); got != tc.want {
			t.Fatal(tc.code, got)
		}
	}
	s := NewService(t.TempDir())
	_, cfg, l := linkFixture(t)
	if err := writeJSON(s.linkPath(), cfg); err != nil {
		t.Fatal(err)
	}
	data := M{"action": "external-check", "revision": cfg.revision(), "id": l.ID}
	if m, err := s.publicLinks(data); err != nil || m["result"] != "inactive" {
		t.Fatal("inactive link", err)
	}
	data["domain"] = "arbitrary.example"
	if _, err := s.publicLinks(data); err == nil {
		t.Fatal("accepted injected target")
	}
	ctx, cancel := context.WithCancel(t.Context())
	p = s.shares.public.external.start(ctx, &linkServer{origin: l.linkOrigin})
	cancel()
	if s.shares.public.external.consume(p.server, p.path) != nil {
		t.Fatal("cancelled probe")
	}
}
