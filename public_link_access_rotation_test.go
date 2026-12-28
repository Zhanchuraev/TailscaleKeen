package main

import (
	"strings"
	"testing"
	"time"
)

func TestPublicDownloadCredentialsFailClosed(t *testing.T) {
	_, cfg, l := linkFixture(t)
	old := cfg.revision()
	edit := func(input M) (linkConfig, error) {
		t.Helper()
		patch := M{"action": "access", "id": l.ID, "confirm": true, "revision": cfg.revision()}
		for k, v := range input {
			patch[k] = v
		}
		out, _, err := cfg.change(patch, nil, nil, nil)
		return out, err
	}
	if _, e := edit(M{"access": M{"mode": "rename", "username": "someone"}}); e == nil {
		t.Fatal("username without password")
	}
	if _, e := edit(M{"access": M{"mode": "remove"}}); e == nil {
		t.Fatal("no password to remove")
	}
	var err error
	cfg, err = edit(M{"access": M{"mode": "set", "username": "file", "password": "fixture-password"}})
	if err != nil || cfg.Links[0].Username != "" || cfg.Links[0].loginName() != "file" || cfg.revision() == old {
		t.Fatal("default username", err)
	}
	rev := cfg.revision()
	remove := M{"mode": "remove"}
	for i, in := range []M{
		{}, {"access": nil}, {"access": true}, {"access": M{}}, {"access": M{"mode": "remove", "password": ""}},
		{"access": M{"mode": "set", "username": "user", "password": ""}},
		{"access": M{"mode": "set", "username": nil, "password": "fixture-password"}},
		{"access": M{"mode": "set", "username": "user", "password": "abc\nxyz789"}},
		{"access": M{"mode": "set", "username": "user", "password": strings.Repeat("x", 129)}},
		{"access": M{"mode": "rename", "username": "bad:name"}},
		{"access": M{"mode": "rename", "username": ""}}, {"access": M{"mode": "rename", "username": "user", "password": "ignored"}},
		{"access": remove, "revision": old}, {"access": remove, "confirm": false}, {"access": remove, "id": randHex(16)},
		{"action": "options", "limit": 1, "autoCheck": false, "access": nil},
		{"action": "options", "limit": 1, "autoCheck": false, "password": ""},
		{"action": "options", "limit": -1, "autoCheck": false, "access": remove},
	} {
		out, e := edit(in)
		if e == nil || out.revision() != rev || cfg.revision() != rev {
			t.Errorf("accepted or committed invalid input %d", i)
		}
	}
	out, e := edit(M{"action": "options", "limit": 1, "autoCheck": true})
	if e != nil || out.Links[0].Password != cfg.Links[0].Password || cfg.offlineEdit("options", out.Links[0]) {
		t.Fatal("options must preserve credentials and verify newly enabled checks")
	}
	other := cfg.Links[0]
	other.ID = randHex(16)
	if other.challenge() == cfg.Links[0].challenge() || strings.Contains(other.challenge(), other.ID) || strings.Contains(other.challenge(), l.Token) {
		t.Fatal("invalid HTTP protection space")
	}
	cfg.Links[0].Expires = time.Now().Unix() - 10
	if _, e := edit(M{"access": remove}); e == nil {
		t.Fatal("expired link")
	}
	cfg.Links[0].Expires = time.Now().Unix() + 300
	cfg.Links[0].UploadMiB = 1
	cfg.Links[0].Folder = true
	cfg.Links[0].DirectoryID = 1234
	cfg.Links[0].Limit = 1
	if cfg.validate() != nil {
		t.Fatal("invalid request fixture")
	}
	if _, e := edit(M{"access": remove}); e == nil {
		t.Fatal("cannot make an upload public")
	}
}

func TestPublicDownloadUsernameValidation(t *testing.T) {
	v, cfg, l := linkFixture(t)
	for _, s := range []string{"file", "Max+2@mail.ru", "Отдел-1", "A_9", strings.Repeat("я", 32)} {
		if !validLinkUsername(s) {
			t.Errorf("valid username rejected: %q", s)
		}
	}
	for _, s := range []string{"", ":", " user", "x y", "a/b", "a\nb", "x\x00", "<b>", "a\u202eb", strings.Repeat("я", 33), string([]byte{0xff})} {
		if validLinkUsername(s) {
			t.Errorf("invalid username accepted: %q", s)
		}
	}
	for _, name := range []any{true, 123, nil, "demo"} {
		_, _, e := cfg.change(M{"action": "create", "confirm": true, "revision": cfg.revision(), "mode": l.Mode, "peer": "", "bind": l.Bind, "domain": l.Domain, "port": l.Port, "volume": v.ID, "path": l.Path, "expires": 0, "password": "", "username": name}, nil, nil, []usbVolume{v})
		if e == nil {
			t.Fatal("username accepted without password")
		}
	}
	cfg.Links[0].Username = "demo"
	if cfg.validate() == nil {
		t.Fatal("orphaned username on disk")
	}
}
