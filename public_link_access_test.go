package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPublicDownloadLinkAccessRotation(t *testing.T) {
	const oldPassword, newPassword = "fixture-only-A", "fixture-only-B"
	v, cfg, legacy := linkFixture(t)
	disks := []usbVolume{v}
	s := NewService(t.TempDir())
	// Supply a server record without starting any listeners. installLinks
	// must update the grants on that same socket for both publications.
	h := &linkServer{origin: legacy.linkOrigin}
	a := &s.shares.public
	a.servers = map[int]*linkServer{legacy.Port: h}
	a.slots = make(chan struct{}, 2)
	a.auth = make(chan struct{}, 1)
	cfg.Links[0].Password = passwordHash(oldPassword)
	if err := writeJSON(s.linkPath(), cfg); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(s.linkPath())
	if err != nil || strings.Contains(strings.ToLower(string(raw)), "username") {
		t.Fatal("legacy link must not require a new field", err)
	}
	cfg, err = s.readLinks()
	if err != nil {
		t.Fatal(err)
	}
	s.syncPublicLinks(cfg, nil, nil, nil)
	t.Cleanup(func() {
		if grants := h.grants.Load(); grants != nil {
			for _, grant := range *grants {
				grant.cancel()
			}
		}
	})
	other := h.grant(legacy.Token)
	if other == nil {
		t.Fatal("missing legacy grant")
	}
	send := func(uri, username, password string, want int, beforeOpen func()) {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, uri, nil)
		r.RemoteAddr = "127.0.0.1:19000"
		if username != "" {
			r.SetBasicAuth(username, password)
		}
		w := httptest.NewRecorder()
		s.handlePublicDownload(h, w, r, s.linkCaller, func() ([]usbVolume, error) {
			if beforeOpen != nil {
				beforeOpen()
			}
			return disks, nil
		})
		if w.Code != want || want == http.StatusOK && w.Body.String() != "alpha" ||
			want != http.StatusOK && strings.Contains(w.Body.String(), "alpha") {
			t.Fatalf("download status %d, want %d with matching body access", w.Code, want)
		}
		if want == http.StatusUnauthorized && !strings.HasPrefix(w.Header().Get("WWW-Authenticate"), "Basic ") {
			t.Fatal("missing Basic challenge")
		}
	}
	send("/d/"+legacy.Token, "file", oldPassword, 200, nil)
	a.merge(&cfg)
	cfg, initial, err := cfg.change(M{
		"action": "create", "mode": legacy.Mode, "domain": legacy.Domain, "bind": legacy.Bind,
		"port": legacy.Port, "peer": "", "volume": v.ID, "path": legacy.Path,
		"username": "Отдел-1", "password": oldPassword, "expires": int(time.Now().Add(time.Hour).Unix()),
		"limit": 5, "folder": false, "autoCheck": false, "revision": cfg.revision(), "confirm": true,
	}, nil, nil, disks)
	if err != nil || initial == nil || initial.Username != "Отдел-1" || initial.linkOrigin != legacy.linkOrigin {
		t.Fatal("create with custom username", err)
	}
	if err := s.installLinks(cfg, initial, nil, nil); err != nil {
		t.Fatal(err)
	}
	uri := "/d/" + initial.Token
	send(uri, "file", oldPassword, 401, nil)
	send(uri, initial.Username, oldPassword, 200, nil)
	edit := func(action string, change M, username string, downloaded int64) {
		t.Helper()
		before := h.grant(initial.Token)
		a.merge(&cfg)
		request := M{"action": action, "id": initial.ID, "access": change, "confirm": true, "revision": cfg.revision()}
		if action == "options" {
			request["limit"], request["autoCheck"] = int(initial.Limit), initial.AutoCheck
		}
		next, _, err := cfg.change(request, nil, nil, disks)
		if err != nil || len(next.Links) != 2 || next.revision() == cfg.revision() {
			t.Fatal("access update must invalidate stale edits", err)
		}
		updated := next.Links[1]
		if updated.Username != username || (username == "") != (updated.Password == "") ||
			updated.ID != initial.ID || updated.url() != initial.url() || updated.Expires != initial.Expires ||
			updated.Limit != initial.Limit || updated.Downloads != downloaded || updated.Bytes != downloaded*initial.Size {
			t.Fatal("access, URL or quota changed unexpectedly")
		}
		if change["mode"] == "rename" && updated.Password != before.link.Password {
			t.Fatal("renaming must preserve the password hash")
		}
		if err := s.installLinks(next, &updated, nil, nil); err != nil {
			t.Fatal(err)
		}
		stored, err := os.ReadFile(s.linkPath())
		if err != nil || strings.Contains(string(stored), oldPassword) || strings.Contains(string(stored), newPassword) {
			t.Fatal("expected credentials to be persisted as hashes only", err)
		}
		cfg, err = s.readLinks()
		if err != nil || cfg.revision() != next.revision() {
			t.Fatal("access did not survive reloading", err)
		}
		after := h.grant(initial.Token)
		if before.ctx.Err() == nil || after == nil || after.ctx.Err() != nil ||
			after.count.Load() != downloaded || after.traffic.Load() != downloaded*initial.Size ||
			h.grant(legacy.Token) != other || other.ctx.Err() != nil {
			t.Fatal("credential change must revoke only the edited grant and retain statistics")
		}
	}
	edit("options", M{"mode": "rename", "username": "new.user"}, "new.user", 1)
	send(uri, initial.Username, oldPassword, 401, nil)
	send(uri, "new.user", oldPassword, 200, nil)
	edit("access", M{"mode": "set", "username": "new.user", "password": newPassword}, "new.user", 2)
	send(uri, "new.user", oldPassword, 401, nil)
	send(uri, "new.user", newPassword, 200, nil)
	edit("options", M{"mode": "remove"}, "", 3)
	send(uri, "", "", 200, nil)
	// Add a password after an anonymous request passes the initial check
	// but before it opens the file. The old request must not receive bytes.
	send(uri, "", "", 404, func() {
		edit("options", M{"mode": "set", "username": "private", "password": newPassword}, "private", 4)
	})
	send(uri, "", "", 401, nil)
	send(uri+"/page", "new.user", newPassword, 401, nil)
	send(uri, "private", newPassword, 200, nil)
	send(uri, "private", newPassword, 404, nil)
}
