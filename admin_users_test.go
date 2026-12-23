package main

import (
	"strings"
	"testing"
)

const (
	adminUserURI    = "/api/headscale/v0/users/3"
	adminUserData   = `{"id":"3","name":"Alice","provider":"local","displayName":"Al","email":"a@example.org","nodeCount":0,"nodes":[]}`
	adminExpected   = "1234567890abcdef"
	adminDeleteData = `{"nodes":[],"authKeyCount":0,"apiKeyCount":0,"expect":"1234567890abcdef"}`
)

func TestAdminUserListMapping(t *testing.T) {
	out, err := runAdminMock(t, adminRequest{Provider: "headscale", Action: "list"},
		adminTestReply{"GET", "/api/headscale/v0/nodes?pageSize=200", "", "", 200, `{"nodes":[` + providerNode + `]}`},
		adminTestReply{"GET", "/api/headscale/v0/users?pageSize=200", "", "", 200, `{"users":[{"id":"3","provider":"local","name":"Alice","nodeCount":1,"nodes":[{"id":"13"}]}]}`})
	if err != nil {
		t.Fatal(err)
	}
	h := out.(adminOverview)
	if h.Devices[0].UserID != "3" || h.Users[0].Provider != "local" || h.Users[0].DeviceCount != 1 {
		t.Errorf("unexpected links %+v", h)
	}
	out, err = runAdminMock(t, adminRequest{Provider: "tailscale", Action: "list"},
		adminTestReply{"GET", "/api/v2/tailnet/-/devices?fields=all", "", "", 200, `{"devices":[]}`},
		adminTestReply{"GET", "/api/v2/tailnet/-/users", "", "", 200, `{"users":[{"id":"12","displayName":"User","loginName":"bob@example.org","role":"admin","deviceCount":2}]}`})
	if err != nil {
		t.Fatal(err)
	}
	u := out.(adminOverview).Users[0]
	if u.DeviceCount != 2 || u.Email != "bob@example.org" || u.Provider != "tailscale" || u.Role != "admin" {
		t.Errorf("unexpected cloud user %+v", u)
	}
}

func TestAdminUpdateUser(t *testing.T) {
	read := adminTestReply{"GET", adminUserURI, "", "", 200, adminUserData}
	oldDisplay, email, display, blank := "Al", "a@example.org", "Алиса", ""
	r := adminRequest{Provider: "headscale", Action: "updateUser", UserID: "3", PreviousName: "Alice", PreviousDisplayName: &oldDisplay, PreviousEmail: &email,
		Name: "Alice", DisplayName: &display, Email: &email}
	write := adminTestReply{"PATCH", adminUserURI, `{"displayName":"Алиса"}`, "", 200, strings.Replace(adminUserData, `"Al"`, `"Алиса"`, 1)}
	if _, err := runAdminMock(t, r, read, write); err != nil {
		t.Fatal(err)
	}
	r.Name = "alice-2"
	r.Email = &blank
	write.body = `{"displayName":"Алиса","email":"","name":"alice-2"}`
	write.data = `{"id":"3","provider":"local","displayName":"Алиса","email":"","name":"alice-2"}`
	if _, err := runAdminMock(t, r, read, write); err != nil {
		t.Fatal(err)
	}
	write.data = adminUserData
	if _, err := runAdminMock(t, r, read, write); err != errAdminUnknown {
		t.Fatal("mismatched confirmation")
	}
	for _, name := range []string{"-alice", "A", "A@@bc", "A\nb", "A Bob", "A/b", "Alice\u202e"} {
		bad := r
		bad.Name = name
		if _, err := runAdminMock(t, bad, read); err == nil {
			t.Error("allowed invalid user name")
		}
	}
	for _, badmail := range []string{"Alice <a@example.org>", "\na@b.c", "a@b.c,b@a.c"} {
		bad := r
		bad.Email = &badmail
		if _, err := runAdminMock(t, bad, read); err == nil {
			t.Error("allowed invalid email")
		}
	}
	r.PreviousEmail = &blank
	if _, err := runAdminMock(t, r, read); err != errAdminConflict {
		t.Fatal("overwriting recent changes")
	}
	r.PreviousEmail = &email
	r.Email = nil
	if _, err := runAdminMock(t, r, read); err == nil {
		t.Fatal("implicit removal")
	}
}

func TestAdminUserRemoval(t *testing.T) {
	request := adminRequest{Provider: "headscale", Action: "reviewUserDelete", UserID: "3", PreviousName: "Alice"}
	read := adminTestReply{"GET", adminUserURI, "", "", 200, adminUserData}
	users := adminTestReply{"GET", "/api/headscale/v0/users?pageSize=1", "", "", 200, `{"users":[{"id":"1"}],"nextPageToken":"a"}`}
	probe := adminTestReply{"DELETE", adminUserURI + "?dryRun=true", "", "", 200, adminDeleteData}
	write := adminTestReply{"DELETE", adminUserURI + "?expect=" + adminExpected, "", "", 200, adminDeleteData}
	review, err := runAdminMock(t, request, read, users, probe)
	if err != nil || review.(adminDeleteReview).Expect != adminExpected {
		t.Fatalf("missing preview: %v", err)
	}
	remove := request
	remove.Action = "deleteUser"
	if _, err := runAdminMock(t, remove); err == nil {
		t.Error("missing confirmation")
	}
	remove.Expect = adminExpected
	if _, err := runAdminMock(t, remove, read, users, probe, write); err != nil {
		t.Error(err)
	}
	if _, err := runAdminMock(t, remove, read, users, probe, adminTestReply{"DELETE", write.uri, "", "", 409, "PRIVATE"}); err != errAdminConflict {
		t.Error("concurrent change accepted")
	}
	other := remove
	other.Expect = "ffffffffffffffff"
	if _, err := runAdminMock(t, other, read, users, probe); err != errAdminConflict {
		t.Error("ignored mismatched confirmation")
	}
	for _, action := range []string{"deleteUser", "reviewUserDelete", "updateUser"} {
		r := remove
		r.Action = action
		oidc := read
		oidc.data = strings.Replace(adminUserData, "local", "oidc", 1)
		if _, err := runAdminMock(t, r, oidc); err == nil {
			t.Error("modified OIDC user")
		}
		r.Provider = "tailscale"
		if _, err := runAdminMock(t, r); err == nil {
			t.Error("allowed cloud user change")
		}
		r.Provider = "headscale"
		r.PreviousName = "stale"
		if _, err := runAdminMock(t, r, read); err != errAdminConflict {
			t.Error("wrong name")
		}
	}
	for _, data := range []string{
		strings.Replace(adminUserData, `"nodeCount":0`, `"nodeCount":1`, 1),
		strings.Replace(adminUserData, "[]", `[{"id":"12"}]`, 1),
		strings.Replace(adminUserData, "[]", "null", 1),
		strings.Replace(adminUserData, `"nodeCount":0,`, "", 1),
	} {
		n := read
		n.data = data
		if _, err := runAdminMock(t, remove, n); err == nil {
			t.Error("ignored dependencies")
		}
	}
	last := users
	last.data = `{"users":[{"id":"3"}]}`
	if _, err := runAdminMock(t, remove, read, last); err != errAdminLastUser {
		t.Error("last user")
	}
	full := users
	full.data = `{"users":[{"id":"1"},{"id":"3"}]}`
	if _, err := runAdminMock(t, remove, read, full); err != errAdminInvalid {
		t.Error("ignored stripped query parameters")
	}
	for _, field := range []string{"authKeyCount", "apiKeyCount"} {
		p := probe
		p.data = strings.Replace(adminDeleteData, field+`":0`, field+`":1`, 1)
		review, err := runAdminMock(t, request, read, users, p)
		if err != nil || review.(adminDeleteReview).Expect != "" {
			t.Error("preview allowed removal of a key owner")
		}
		if _, err := runAdminMock(t, remove, read, users, p); err != errAdminUserKeys {
			t.Error("cascaded key deletion")
		}
	}
	for _, bad := range []string{"{}", `{"nodes":[],"expect":"1234567890abcdef"}`, strings.Replace(adminDeleteData, "[]", `[{"id":"3"}]`, 1)} {
		p := probe
		p.data = bad
		if _, err := runAdminMock(t, remove, read, users, p); err == nil {
			t.Error("unsafe preview")
		}
	}
}

func TestAdminExpireAndTags(t *testing.T) {
	path := "/api/headscale/v0/nodes/13"
	read := adminTestReply{"GET", path, "", "", 200, providerNode}
	req := adminRequest{Provider: "headscale", Action: "expire", ID: "13", PreviousName: "lab", Revision: "r4"}
	if _, err := runAdminMock(t, req, read, adminTestReply{"POST", path + "/expire", "", `"r4"`, 200, providerNode}); err != nil {
		t.Error(err)
	}
	req.Action = "tags"
	req.Tags = []string{"tag:router"}
	if _, err := runAdminMock(t, req, read); err == nil {
		t.Error("allowed irreversible conversion")
	}
	read.data = `{"id":"13","name":"lab","revision":"r4","owner":{"user":null,"tags":["tag:lab"]}}`
	req.PreviousTags = []string{"tag:lab"}
	if _, err := runAdminMock(t, req, read, adminTestReply{"PUT", path + "/tags", `{"tags":["tag:router"]}`, `"r4"`, 200, "{}"}); err != nil {
		t.Error(err)
	}
	for _, tags := range [][]string{nil, {}, {"tag:Uppercase"}, {"tag:lab", "tag:lab"}, {"unknown"}, {"tag:test/../path"}} {
		r := req
		r.Tags = tags
		if _, err := runAdminMock(t, r, read); err == nil {
			t.Error("invalid tag set")
		}
	}
	req.Provider = "tailscale"
	req.ID = "n123CNTRL"
	req.Revision = ""
	path = "/api/v2/device/n123CNTRL"
	read = adminTestReply{"GET", path + "?fields=all", "", "", 200, providerTSNode}
	if _, err := runAdminMock(t, req, read, adminTestReply{"POST", path + "/tags", `{"tags":["tag:router"]}`, "", 200, ""}); err != nil {
		t.Error(err)
	}
	req.PreviousTags = []string{"tag:changed"}
	if _, err := runAdminMock(t, req, read); err != errAdminConflict {
		t.Error("stale tag list")
	}
	req.Action = "expire"
	if _, err := runAdminMock(t, req, read, adminTestReply{"POST", path + "/expire", "", "", 200, ""}); err != nil {
		t.Error(err)
	}
}
