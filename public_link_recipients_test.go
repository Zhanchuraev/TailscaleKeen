package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPublicDownloadRecipientAllowanceIsolation(t *testing.T) {
	v, c, l := linkFixture(t)
	s := NewService(t.TempDir())
	const secret = "fixture-recipient-pass"
	c.Links[0].Password = passwordHash("fixture-login-only")
	edit := func(command string, patch M, accept bool) {
		t.Helper()
		rev := c.revision()
		next, _, e := c.change(M{"action": command, "id": l.ID, command: patch, "confirm": true, "revision": rev}, nil, nil, nil)
		if (e == nil) != accept || c.revision() != rev {
			t.Fatal("unexpected recipient edit outcome", command, accept, e)
		}
		if accept {
			c = next
		}
	}
	add := M{"mode": "add", "name": "Аня", "password": secret, "limit": 1}
	edit("recipient", add, true)
	edit("recipient", add, false)
	edit("recipient", M{"mode": "quota", "name": "file", "limit": 2}, true)
	edit("recipient", M{"mode": "quota", "name": "missing", "limit": 1}, false)
	edit("recipient", M{"mode": "remove", "name": "file"}, false)
	edit("recipient", M{"mode": "add", "name": "x:admin", "limit": 1, "password": secret}, false)
	edit("access", M{"mode": "rename", "username": "Аня"}, false)
	edit("access", M{"mode": "remove"}, false)
	a := &s.shares.public
	h := &linkServer{origin: l.linkOrigin}
	a.servers = map[int]*linkServer{l.Port: h}
	a.auth = make(chan struct{}, 1)
	a.slots = make(chan struct{}, 2)
	rev := c.revision()
	if e := s.installLinks(c, &c.Links[0], nil, nil); e != nil {
		t.Fatal(e)
	}
	g := h.grant(l.Token)
	defer g.cancel()
	request := func(user, pwd string, status int) {
		t.Helper()
		r := httptest.NewRequest("GET", "/d/"+l.Token, nil)
		r.RemoteAddr = "127.0.0.1:9900"
		r.Header.Set("X-Forwarded-For", "192.0.2.123")
		r.Header.Set("Range", "bytes=0-1")
		r.SetBasicAuth(user, pwd)
		w := httptest.NewRecorder()
		s.handlePublicDownload(h, w, r, s.linkCaller, func() ([]usbVolume, error) { return []usbVolume{v}, nil })
		if w.Code != status || (w.Body.String() == "alpha") != (status == 200) {
			t.Fatalf("expected %d, got %d", status, w.Code)
		}
	}
	request("file", secret, 401)
	viewer := httptest.NewRequest("GET", "/d/"+l.Token+"/page", nil)
	viewer.SetBasicAuth("Аня", secret)
	if view, used := g.pageQuota(viewer); view.Limit != 1 || used != 0 {
		t.Fatal("incorrect personal allowance")
	}
	request("Аня", secret, 200)
	if view, used := g.pageQuota(viewer); !view.spent(used) {
		t.Fatal("page not exhausted")
	}
	request("Аня", secret, 404)
	events := a.journal.rows(l.ID)
	if len(events) != 1 || events[0].Peer != "127.0.0.1" || events[0].Login != "Аня" || !events[0].Complete || events[0].Bytes != 5 {
		t.Fatal("wrong download event")
	}
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if s.reserveLinkDownload(g, "file") {
				accepted.Add(1)
			}
		}()
	}
	wg.Wait()
	if accepted.Load() != 2 || g.count.Load() != 3 {
		t.Fatal("quota race", accepted.Load(), g.count.Load())
	}
	cfg, e := s.readLinks()
	if e != nil || cfg.revision() != rev {
		t.Fatal("counters changed edit revision", e)
	}
	c = cfg
	record := c.Links[0]
	if record.Downloads != 3 || record.Primary.Used != 2 || record.Guests[0].Allowance.Used != 1 {
		t.Fatal("lost reservations")
	}
	raw, _ := json.Marshal(record.recipientRows())
	if strings.Contains(string(raw), "pbkdf2") || strings.Contains(string(raw), secret) {
		t.Fatal("secret in response")
	}
	edit("recipient", M{"mode": "update", "name": "Аня", "limit": 3, "password": "fixture-next-only"}, true)
	if c.Links[0].Guests[0].Allowance.Used != 1 {
		t.Fatal("counter reset")
	}
	edit("recipient", M{"mode": "remove", "name": "Аня"}, true)
	edit("access", M{"mode": "remove"}, true)
	if c.Links[0].url() != l.url() || c.Links[0].Downloads != 3 {
		t.Fatal("URL or totals lost")
	}
}

func TestPublicDownloadDeliveryWindowAndPacing(t *testing.T) {
	_, cfg, l := linkFixture(t)
	delivery := func(p M, want bool) {
		t.Helper()
		c, entry, e := cfg.change(M{"action": "delivery", "id": l.ID, "delivery": p, "confirm": true, "revision": cfg.revision()}, nil, nil, nil)
		if (e == nil) != want {
			t.Fatal("delivery validation", e)
		}
		if want {
			if entry.url() != l.url() || entry.Paused != p["paused"] {
				t.Fatal("wrong grant")
			}
			cfg = c
		}
	}
	delivery(M{"expires": 0, "paused": true, "speedKiB": 1024}, true)
	delivery(M{"expires": 0, "paused": false, "speedKiB": -1}, false)
	delivery(M{"expires": 0, "paused": false, "speedKiB": 1, "unrelated": true}, false)
	delivery(M{"expires": 1, "paused": false, "speedKiB": 1}, false)
	cfg.Links[0].Expires = 1
	delivery(M{"expires": int(time.Now().Unix()) + 3600, "paused": false, "speedKiB": 128}, true)
	var pace linkPacer
	ctx, cancel := context.WithCancel(context.Background())
	start := time.Now()
	if !pace.wait(ctx, ctx, 64, 1) || time.Since(start) < 50*time.Millisecond {
		t.Fatal("rate not enforced")
	}
	cancel()
	if pace.wait(ctx, ctx, 2048, 1) {
		t.Fatal("cancelled grant continued")
	}
	var log downloadJournal
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "100.64.0.10:1111"
	req.Header.Set("X-TSK-Viewer", "203.0.113.8")
	proxy := l
	proxy.Mode, proxy.Peer = "vps", "100.64.0.10"
	log.record(&proxy, req, &linkWriter{}, "", true)
	if log.rows(l.ID)[0].Client != "" {
		t.Fatal("unconfigured client header")
	}
	proxy.ProxyAddress = true
	log.record(&proxy, req, &linkWriter{}, "", true)
	if log.rows(l.ID)[0].Client != "203.0.113.8" {
		t.Fatal("opt-in client address missing")
	}
	req.Header.Add("X-TSK-Viewer", "203.0.113.9")
	log.record(&proxy, req, &linkWriter{}, "", true)
	if log.rows(l.ID)[0].Client != "" {
		t.Fatal("ambiguous client address")
	}
	for i := 0; i < 145; i++ {
		log.record(&l, &http.Request{}, &linkWriter{written: int64(i)}, "file", true)
	}
	if len(log.rows(l.ID)) != 128 || log.rows(l.ID)[0].Bytes != 144 || len(log.rows("other")) != 0 {
		t.Fatal("journal bounds")
	}
}
