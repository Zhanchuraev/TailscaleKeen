package main

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestHomeCloudAccessContract(t *testing.T) {
	rev, id := strings.Repeat("a", 64), strings.Repeat("b", 32)
	for _, p := range []M{
		{"action": "rights", "access": "write", "shareLinks": false, "dav": true, "quotaGiB": 5.0},
		{"action": "remove-user", "match": "guest"},
		{"action": "share-create", "name": "Работа 1", "quotaGiB": 0.0},
		{"action": "share-grant", "id": id, "access": "read"},
		{"action": "share-revoke", "id": id},
	} {
		p["confirm"], p["revision"], p["username"] = true, rev, "guest"
		if err := checkCloudUserAction(p); err != nil {
			t.Fatalf("%v: %v", p["action"], err)
		}
		for key, bad := range (M{"confirm": false, "username": "../", "revision": "x", "id": "../", "match": "guest2", "name": "test/../x", "access": "*", "shareLinks": 1.0, "dav": "false", "quotaGiB": 1.5, "dir": "/"}) {
			q := maps.Clone(p)
			q[key] = bad
			if checkCloudUserAction(q) == nil {
				t.Errorf("%v accepted bad %s", p["action"], key)
			}
		}
		for key := range p {
			q := maps.Clone(p)
			delete(q, key)
			if checkCloudUserAction(q) == nil {
				t.Errorf("%v accepted missing %s", p["action"], key)
			}
		}
	}
	if checkCloudUserAction(M{"action": "activity"}) != nil || checkCloudUserAction(M{"action": "activity", "username": "guest"}) == nil {
		t.Fatal("activity schema")
	}
	for _, n := range []string{"", "..", "hello.", "/tmp", "Home\n", " abc", strings.Repeat("x", 49)} {
		if validShareName(n) {
			t.Error("allowed name", n)
		}
	}
}

func TestHomeCloudRightsPreserveRestrictions(t *testing.T) {
	a := cloudUserAPI{cfg: cloudFixture()}
	row := cloudAccountRecord{Name: "guest", Permissions: map[string][]string{"/": {"*"}, "/Shared-Files": {"list", "download"}}}
	row.Filters.Denied = []string{"DAV", "SSH"}
	row.Filters.Web = []string{"shares-disabled", "publickey-change-disabled"}
	p := M{"action": "rights", "access": "write", "shareLinks": true, "dav": true, "quotaGiB": 2.0}
	user := M{"filters": M{"allowed_ip": []string{"127.0.0.1/32"}}}
	if err := a.updateRights(p, row, user); err != nil {
		t.Fatal(err)
	}
	f := user["filters"].(M)
	if !slices.Equal(f["denied_protocols"].([]string), []string{"SSH"}) || !slices.Equal(f["web_client"].([]string), []string{"publickey-change-disabled"}) || f["allowed_ip"] == nil || user["quota_size"] != int64(2<<30) {
		t.Fatal("filters or quota")
	}
	perms := user["permissions"].(map[string][]string)
	if !slices.Equal(perms["/Shared-Files"], cloudPermissions("read")) || cloudAccessMode(perms["/"]) != "write" || slices.Contains(perms["/"], "delete") || slices.Contains(perms["/"], "rename") {
		t.Fatal("unsafe rights")
	}
	row.Name = a.cfg.Owner
	if a.updateRights(p, row, user) == nil {
		t.Fatal("owner downgraded")
	}
	f = M{}
	cloudSetFilters(f, nil, nil, M{})
	if !slices.Equal(f["denied_protocols"].([]string), []string{"DAV"}) || !slices.Equal(f["web_client"].([]string), []string{"shares-disabled"}) {
		t.Fatal("new account must opt in")
	}
}

func TestHomeCloudGrantsAndRevision(t *testing.T) {
	cfg, id := cloudFixture(), strings.Repeat("1", 32)
	f := cloudVirtualFolder{Name: "tsk-team-" + id, Mapped: filepath.Join(cfg.UsersDir, "team-"+id), Virtual: "/Shared-Work"}
	r := cloudAccountRecord{Name: cfg.Owner, Dir: cfg.Root, ID: 8, Permissions: map[string][]string{"/": {"*"}, f.Virtual: cloudPermissions("full")}, Virtual: []cloudVirtualFolder{f}}
	if !cfg.managedAccount(r) {
		t.Fatal("valid share rejected")
	}
	u := projectCloudAccount(r, true)
	if len(u.Grants) != 1 || u.Grants[0].ID != id || u.Grants[0].Name != "Work" || !cloudAccessApplied(M{"action": "share-grant", "id": id, "access": "full"}, u) || cloudAccessApplied(M{"action": "share-revoke", "id": id}, u) {
		t.Fatal("incorrect grants")
	}
	b, _ := json.Marshal(u)
	if strings.Contains(string(b), cfg.UsersDir) {
		t.Fatal("private path returned")
	}
	r.LastLogin++
	r.Used++
	if projectCloudAccount(r, true).Revision != u.Revision {
		t.Fatal("usage invalidated edit")
	}
	r.Permissions[f.Virtual] = cloudPermissions("read")
	if projectCloudAccount(r, true).Revision == u.Revision {
		t.Fatal("grant change undetected")
	}
	r.Virtual = append(r.Virtual, f)
	if cfg.managedAccount(r) {
		t.Fatal("duplicate mount accepted")
	}
	r.Virtual = r.Virtual[:1]
	r.Virtual[0].Mapped = cfg.Root
	if cfg.managedAccount(r) {
		t.Fatal("foreign directory accepted")
	}
}

func TestHomeCloudRejectChangedUserBeforeWriting(t *testing.T) {
	cfg := cloudFixture()
	for _, p := range []M{
		{"action": "remove-user", "match": "guest", "username": "guest"},
		{"action": "remove-user", "match": "owner", "username": "owner"},
		{"action": "rights", "username": "guest", "access": "read", "dav": false, "shareLinks": false, "quotaGiB": 0.0},
	} {
		p["revision"], p["confirm"] = strings.Repeat("a", 64), true
		guest := M{"username": "guest", "home_dir": cfg.UsersDir + "/tsk-guest-" + strings.Repeat("a", 32), "status": 1}
		_, err := cfg.cloudAccounts(context.Background(), p, cloudMockTransport(func(r *http.Request) *http.Response {
			if s := cloudTokenMock(t, cfg, r); s != nil {
				return s
			}
			if r.Method != "GET" {
				t.Fatal("unexpected write")
			}
			switch r.URL.Path {
			case "/api/v2/users":
				return cloudMockResponse(200, []M{{"username": "owner", "home_dir": cfg.Root, "status": 1}, guest})
			case "/api/v2/users/guest":
				return cloudMockResponse(200, guest)
			default:
				t.Fatalf("unexpected path %v", r.URL.Path)
			}
			return nil
		}))
		if err == nil {
			t.Fatal("stale or forbidden change accepted")
		}
	}
}

func TestHomeCloudActivityDoesNotReturnPrivateData(t *testing.T) {
	cfg := cloudFixture()
	list, err := cfg.cloudAccounts(context.Background(), M{"action": "activity"}, cloudMockTransport(func(r *http.Request) *http.Response {
		if s := cloudTokenMock(t, cfg, r); s != nil {
			return s
		}
		if r.Method != "GET" {
			t.Fatal("unexpected write")
		}
		if r.URL.Path == "/api/v2/users" {
			return cloudMockResponse(200, []M{{"username": "owner", "home_dir": cfg.Root, "status": 1, "private_key": "hidden"}})
		}
		if r.URL.Path != "/api/v2/connections" {
			t.Fatal("unexpected endpoint")
		}
		return cloudMockResponse(200, []M{
			{"username": "owner", "protocol": "DAV", "active_transfers": []M{{"path": "hidden"}}, "remote_address": "192.0.2.1:123", "connection_id": "hidden"},
			{"username": "owner", "protocol": "HTTP", "remote_address": "hidden"},
			{"username": "owner", "protocol": "hidden"},
			{"username": "unmanaged", "protocol": "DAV"},
		})
	}))
	if err != nil || len(list) != 1 || len(list[0].Connections) != 2 {
		t.Fatal(err)
	}
	c := list[0].Connections
	b, _ := json.Marshal(list)
	if c[0].Remote != "192.0.2.1" || c[0].Transfers != 1 || c[1].Remote != "" || strings.Contains(string(b), "hidden") {
		t.Fatal("unsafe activity")
	}
}

func TestHomeCloudLoginLogBounded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history")
	id := uint32(os.Geteuid())
	now := time.Now().Unix()
	u := &homeCloudUser{createdAt: (now - 10) * 1000}
	users := map[string]*homeCloudUser{"guest": u}
	for i := 1100; i >= 0; i-- {
		saveCloudLogin(path, id, "guest", "HTTP", now-int64(i))
	}
	saveCloudLogin(path, id, "guest", "DAV", now)
	saveCloudLogin(path, id, "guest", "unknown", now)
	saveCloudLogin(path, id, "guest", "HTTP", now+86400)
	saveCloudLogin(path, id, "guest\n", "HTTP", now)
	readCloudHistory(path, id, users)
	if !u.History || len(u.Recent) != 12 || u.Recent[0].Protocol != "DAV" || u.Recent[1].Protocol != "HTTP" {
		t.Fatalf("history length %d", len(u.Recent))
	}
	if si, e := os.Stat(path); e != nil || si.Size() > cloudHistorySize || si.Mode().Perm() != 0600 {
		t.Fatal("unsafe log")
	}
	if e := os.Symlink(path, path+"-link"); e != nil {
		t.Fatal(e)
	}
	if _, e := openLoginLog(path+"-link", id, true); e == nil {
		t.Fatal("symlink accepted")
	}
	if e := os.Chmod(path, 0644); e != nil {
		t.Fatal(e)
	}
	if _, e := openLoginLog(path, id, false); e == nil {
		t.Fatal("permissions ignored")
	}
}
