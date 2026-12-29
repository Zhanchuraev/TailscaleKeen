package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type cloudMockTransport func(*http.Request) *http.Response

func (rt cloudMockTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		defer r.Body.Close()
	}
	return rt(r), nil
}
func cloudMockResponse(code int, v any) *http.Response {
	buf, _ := json.Marshal(v)
	return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(buf)))}
}
func cloudFixture() homeCloudConfig {
	return homeCloudConfig{Admin: "loopback", Password: "test-admin", Owner: "owner", Root: "/disk/Cloud", UsersDir: "/disk/CloudUsers"}
}
func cloudTokenMock(t *testing.T, cfg homeCloudConfig, r *http.Request) *http.Response {
	t.Helper()
	if r.URL.Scheme != "https" || r.URL.Host != "127.0.0.1:18442" || !strings.HasPrefix(r.URL.Path, "/api/v2/") {
		t.Fatal("unexpected target")
	}
	if r.URL.Path == "/api/v2/token" {
		name, pass, ok := r.BasicAuth()
		if !ok || name != cfg.Admin || pass != cfg.Password || r.Method != "GET" {
			t.Fatal("incorrect token request")
		}
		return cloudMockResponse(200, M{"access_token": "fake-token"})
	}
	if r.Header.Get("Authorization") != "Bearer fake-token" {
		t.Fatal("incorrect bearer header")
	}
	return nil
}

func TestHomeCloudUserValidation(t *testing.T) {
	for _, p := range []M{
		{"action": "create", "username": "user", "password": "example-pass"},
		{"action": "create", "username": "user", "password": "example-pass", "confirm": true, "home_dir": "/"},
		{"action": "create", "username": "user", "password": "example-pass", "confirm": true, "quotaGiB": -1.0},
		{"action": "create", "username": "user", "password": "example-pass", "confirm": true, "quotaGiB": 1.5},
		{"action": "password", "username": "user", "password": "example-pass", "confirm": true, "quotaGiB": 2.0},
		{"action": "password", "username": "user", "password": strings.Repeat("ж", 37), "confirm": true},
		{"action": "password", "username": "user", "password": "{MD5}hashattempt", "confirm": true},
		{"action": "password", "username": "user", "password": "$2a$hashattempt", "confirm": true},
		{"action": "password", "username": "user", "password": "123456789", "confirm": true},
		{"action": "password", "username": "user", "password": "more\x00chars", "confirm": true},
		{"action": "enable", "username": "../admin", "confirm": true},
		{"action": "disable", "username": "user", "password": "not-allowed", "confirm": true},
		{"action": "delete", "username": "user", "confirm": true},
		{"action": "view", "username": "user"},
	} {
		if checkCloudUserAction(p) == nil {
			t.Error("accepted invalid request", p["action"])
		}
	}
	for _, p := range []M{
		{"action": "view"},
		{"action": "create", "username": "a_2", "password": "example-pass", "confirm": true},
		{"action": "create", "username": "a_b-2", "password": "example-pass", "confirm": true, "quotaGiB": 5.0},
		{"action": "password", "username": "owner", "password": strings.Repeat("ж", 36), "confirm": true},
		{"action": "enable", "username": "a-2", "confirm": true},
		{"action": "disable", "username": "a_2", "confirm": true},
	} {
		if err := checkCloudUserAction(p); err != nil {
			t.Error(err)
		}
	}
}

func TestHomeCloudUsersVisibilityAndDisable(t *testing.T) {
	cfg := cloudFixture()
	managed := M{"username": "guest", "status": 1, "home_dir": filepath.Join(cfg.UsersDir, "tsk-guest-"+strings.Repeat("a", 32)), "used_quota_size": 123, "quota_size": 2048, "password": "never-echo", "filters": M{"allow_api_key_auth": false}}
	rows := []M{
		managed,
		{"username": "cloud", "status": 0, "home_dir": cfg.Root},
		{"username": "alien", "status": 1, "home_dir": filepath.Join(cfg.UsersDir, "tsk-guest-"+strings.Repeat("a", 32))},
		{"username": "owner", "status": 1, "home_dir": cfg.Root},
		{"username": "shared", "status": 1, "home_dir": filepath.Join(cfg.UsersDir, "tsk-shared-"+strings.Repeat("b", 32)), "virtual_folders": []M{{"name": "test"}}},
	}
	writes := 0
	rt := cloudMockTransport(func(r *http.Request) *http.Response {
		if v := cloudTokenMock(t, cfg, r); v != nil {
			return v
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v2/users":
			return cloudMockResponse(200, rows)
		case "GET /api/v2/users/guest":
			return cloudMockResponse(200, managed)
		case "GET /api/v2/users/cloud":
			return cloudMockResponse(200, rows[1])
		case "PUT /api/v2/users/guest":
			writes++
			var req M
			if json.NewDecoder(r.Body).Decode(&req) != nil || req["password"] != nil || req["status"] != float64(0) || req["filters"] == nil || req["quota_size"] != float64(2048) || r.URL.Query().Get("disconnect") != "1" {
				t.Fatal("settings not preserved or disconnect missing")
			}
			managed["status"] = 0
			return cloudMockResponse(200, M{})
		default:
			t.Fatalf("unexpected route %s %s", r.Method, r.URL.Path)
			return nil
		}
	})
	users, err := cfg.cloudAccounts(context.Background(), M{"action": "view"}, rt)
	if err != nil || len(users) != 2 || !users[0].Owner || users[1].Username != "guest" || !users[1].Enabled || users[1].Used != 123 {
		t.Fatal("wrong visible users", err)
	}
	data, _ := json.Marshal(users)
	for _, forbidden := range []string{"password", "home_dir", "/disk", "fake-token", "never-echo", "filters"} {
		if strings.Contains(string(data), forbidden) {
			t.Error("non-public field leaked")
		}
	}
	for _, p := range []M{
		{"action": "disable", "username": "owner", "confirm": true},
		{"action": "enable", "username": "cloud", "confirm": true},
		{"action": "create", "username": "cloud", "password": "test-duplicate", "confirm": true},
	} {
		if _, err := cfg.cloudAccounts(context.Background(), p, rt); err == nil || err.Error() != cloudUserConflict {
			t.Fatal("unexpected access to protected user")
		}
	}
	users, err = cfg.cloudAccounts(context.Background(), M{"action": "disable", "username": "guest", "confirm": true}, rt)
	if err != nil || writes != 1 || len(users) != 2 || users[1].Enabled {
		t.Fatal("disable failed", err)
	}
}

func TestHomeCloudUsersFailClosed(t *testing.T) {
	for _, code := range []int{200, 302, 403, 500} {
		calls := 0
		tr := cloudMockTransport(func(r *http.Request) *http.Response {
			calls++
			resp := cloudMockResponse(code, M{"access_token": strings.Repeat("X", 1<<20), "error": "sensitive"})
			resp.Header.Set("Location", "https://example.invalid/")
			return resp
		})
		_, err := cloudFixture().cloudAccounts(context.Background(), M{"action": "view"}, tr)
		if err == nil || err.Error() != cloudUserUnavailable || calls != 1 {
			t.Fatal("unsafe upstream response handling")
		}
	}
}

func TestHomeCloudCreateAndChange(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requires disposable UID/GID on test filesystem")
	}
	cfg := cloudFixture()
	disk := t.TempDir()
	cfg.Root = filepath.Join(disk, "Cloud")
	cfg.UsersDir = filepath.Join(disk, "CloudUsers")
	if os.Mkdir(cfg.Root, 0700) != nil || os.Mkdir(cfg.UsersDir, 0711) != nil || os.Chmod(cfg.UsersDir, 0711) != nil {
		t.Fatal("test setup")
	}
	if err := os.Chown(cfg.Root, cloudAccountID, cloudAccountID); err != nil {
		t.Skip("test filesystem cannot map cloud UID")
	}
	rows := []M{{"username": "owner", "home_dir": cfg.Root, "status": 1}}
	rt := cloudMockTransport(func(r *http.Request) *http.Response {
		if v := cloudTokenMock(t, cfg, r); v != nil {
			return v
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v2/users":
			return cloudMockResponse(200, rows)
		case "GET /api/v2/users/guest":
			return cloudMockResponse(200, rows[1])
		case "POST /api/v2/users":
			var u M
			if json.NewDecoder(r.Body).Decode(&u) != nil || u["username"] != "guest" || u["password"] != "test-initial" || u["quota_size"] != float64(3<<30) || !trustedCloudDir(gs(u, "home_dir"), cloudAccountID, 0700) {
				t.Fatal("invalid new user")
			}
			a, _ := json.Marshal(u["permissions"])
			b, _ := json.Marshal(u["filters"])
			if strings.Contains(string(a), "symlink") || !strings.Contains(string(b), "shares-disabled") {
				t.Fatal("permissions too broad")
			}
			delete(u, "password")
			rows = append(rows, u)
			return cloudMockResponse(201, M{})
		case "PUT /api/v2/users/guest":
			var u M
			if json.NewDecoder(r.Body).Decode(&u) != nil || u["password"] != "test-rotated" || u["home_dir"] != rows[1]["home_dir"] || r.URL.Query().Get("disconnect") != "1" {
				t.Fatal("unsafe update")
			}
			return cloudMockResponse(200, M{})
		default:
			t.Fatal("unexpected route")
			return nil
		}
	})
	p := M{"action": "create", "username": "guest", "confirm": true, "password": "test-initial", "quotaGiB": 3.0}
	if _, err := cfg.cloudAccounts(context.Background(), p, rt); err != nil {
		t.Fatal(err)
	}
	rot := M{"action": "password", "username": "guest", "password": "test-rotated", "confirm": true}
	if _, err := cfg.cloudAccounts(context.Background(), rot, rt); err != nil {
		t.Fatal(err)
	}
	dir := gs(rows[1], "home_dir")
	if os.Remove(dir) != nil || os.Symlink(cfg.Root, dir) != nil {
		t.Fatal("symlink fixture")
	}
	if _, err := cfg.cloudAccounts(context.Background(), rot, rt); err == nil || err.Error() != cloudUserStorage {
		t.Fatal("unsafe storage accepted")
	}
}
