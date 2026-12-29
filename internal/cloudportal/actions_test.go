package cloudportal

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"testing"
)

// All requests stay in-process. This transport deliberately allows overwrites,
// so a missing client-side check cannot be masked by a lenient mock.
type actionStore struct {
	t                    *testing.T
	files                map[string]string
	moves, puts, deletes int
	fail, recoverCode    int
	competing            bool
	lookupFailed         bool
	interrupted          bool
}

func (m *actionStore) RoundTrip(req *http.Request) (*http.Response, error) {
	m.t.Helper()
	reply := func(code int, v any) (*http.Response, error) {
		data, _ := json.Marshal(v)
		return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(data))}, nil
	}
	if req.Header.Get("Authorization") != "Bearer mock" {
		m.t.Fatal("wrong session")
	}
	q := req.URL.Query()
	name := strings.TrimPrefix(q.Get("path"), "/")
	switch req.Method + " " + req.URL.Path {
	case "GET /api/v2/user/dirs":
		if m.lookupFailed && m.moves == 2 {
			return reply(403, nil)
		}
		var rows []obj
		for n, v := range m.files {
			if parent(n) != name {
				continue
			}
			var mode fs.FileMode
			if n == vault {
				mode = fs.ModeDir
			}
			if v == "link" {
				mode = fs.ModeSymlink
			}
			rows = append(rows, obj{"name": path.Base(n), "size": len(v), "mode": mode})
		}
		return reply(200, rows)
	case "POST /api/v2/user/files/upload":
		m.puts++
		if req.Header.Get("If-None-Match") != "*" {
			m.t.Fatal("upload missing precondition")
		}
		if m.interrupted {
			return reply(412, nil)
		}
		b, err := io.ReadAll(req.Body)
		if err != nil {
			m.t.Fatal(err)
		}
		m.files[name] = string(b)
		return reply(201, nil)
	case "DELETE /api/v2/user/files":
		m.deletes++
		delete(m.files, name)
		return reply(200, nil)
	case "POST /api/v2/user/file-actions/move":
		m.moves++
		dst := strings.TrimPrefix(q.Get("target"), "/")
		if m.moves == 2 && m.fail != 0 {
			if m.competing {
				m.files[dst] = "external"
			}
			return reply(m.fail, nil)
		}
		if m.moves == 3 && m.recoverCode != 0 {
			return reply(m.recoverCode, nil)
		}
		content, ok := m.files[name]
		if !ok {
			return reply(404, nil)
		}
		if _, exists := m.files[dst]; exists {
			m.t.Fatalf("unexpected overwrite %q", dst)
		}
		m.files[dst] = content
		delete(m.files, name)
		return reply(200, nil)
	}
	m.t.Fatalf("unexpected %s %s", req.Method, req.URL)
	return nil, nil
}

func actionFixture(t *testing.T) (*portal, session, *saved, *actionStore) {
	t.Helper()
	m := &actionStore{t: t, files: map[string]string{vault: "dir"}}
	p := &portal{client: &http.Client{Transport: m}, storage: t.TempDir()}
	s := session{Identity: "test", Token: "mock"}
	v, c := p.metadata(s)
	if c != 0 {
		t.Fatal(c)
	}
	return p, s, v, m
}
func uploadRequest() *http.Request {
	return httptest.NewRequest(http.MethodPost, "/drive-api/upload", strings.NewReader("new"))
}

func TestPortalWriteAccess(t *testing.T) {
	u := userInfo{Permissions: map[string][]string{
		"/":             {"list", "download"},
		"/inbox":        {"list", "download", "upload", "overwrite", "create_dirs", "copy", "chtimes"},
		"/inbox/locked": {"list", "download"},
		"/limited":      {"list", "upload", "rename_files", "delete_files"},
	}}
	for _, tc := range []struct {
		path, existing string
		replace        bool
		want, puts     int
	}{
		{"inbox/nested/new.txt", "", false, 0, 1},
		{"inbox/a.txt", "old", false, 403, 0},
		{"inbox/a.txt", "old", true, 403, 0},
		{"inbox/a.txt", "link", false, 403, 0},
		{"inbox/locked/a.txt", "", false, 403, 0},
		{"inbox2/test", "", false, 403, 0},
		{"limited/test", "old", true, 403, 0},
		{"limited/test", "old", false, 403, 0},
	} {
		t.Run(tc.path, func(t *testing.T) {
			p, s, v, m := actionFixture(t)
			if tc.existing != "" {
				m.files[tc.path] = tc.existing
			}
			code := p.upload(uploadRequest(), s, v, u, tc.path, tc.replace)
			if code != tc.want || m.puts != tc.puts || m.moves != 0 || m.deletes != 0 {
				t.Fatalf("code %d, puts %d moves %d deletes %d", code, m.puts, m.moves, m.deletes)
			}
			want := tc.existing
			if code == 0 {
				want = "new"
			}
			if m.files[tc.path] != want {
				t.Fatalf("wrong file %q", m.files[tc.path])
			}
		})
	}
	p, s, v, m := actionFixture(t)
	m.interrupted = true
	if c := p.upload(uploadRequest(), s, v, u, "inbox/a", false); c != 409 || m.puts != 1 || m.deletes != 0 {
		t.Fatalf("expected precondition conflict, got %d", c)
	}
}

func TestPortalRecovery(t *testing.T) {
	const dst = "report.txt"
	id := strings.Repeat("a", 48)
	user := userInfo{Permissions: map[string][]string{"/": {"*"}}}
	for _, op := range []string{"restore-version", "upload"} {
		for _, tc := range []struct {
			name              string
			fail              int
			collision, denied bool
			recoverCode       int
			want              string
			moves             int
		}{
			{"ok", 0, false, false, 0, "new", 2},
			{"failed promotion", 403, false, false, 0, "old", 3},
			{"quota", 507, false, false, 0, "old", 3},
			{"storage error", 500, false, false, 0, "old", 3},
			{"concurrent write", 409, true, false, 0, "external", 2},
			{"failed lookup", 403, false, true, 0, "", 2},
			{"failed recovery", 403, false, false, 403, "", 3},
			{"ambiguous failure", 503, false, false, 0, "", 2},
		} {
			t.Run(op+"/"+tc.name, func(t *testing.T) {
				p, s, v, m := actionFixture(t)
				m.fail, m.competing, m.lookupFailed, m.recoverCode = tc.fail, tc.collision, tc.denied, tc.recoverCode
				m.files[dst] = "old"
				var code int
				if op == "restore-version" {
					m.files[vault+"/"+id] = "new"
					v.Versions[id] = entry{ID: id, Path: dst, Name: dst, Size: 3}
					code = p.modify(context.Background(), s, v, op, action{ID: id, Path: dst})
				} else {
					code = p.upload(uploadRequest(), s, v, user, dst, true)
				}
				if code != tc.fail || m.files[dst] != tc.want || m.moves != tc.moves {
					t.Fatalf("code=%d file=%q moves=%d", code, m.files[dst], m.moves)
				}
				persisted, c := p.metadata(s)
				if c != 0 {
					t.Fatal(c)
				}
				found := map[string]bool{}
				for key, entry := range persisted.Versions {
					if entry.Path != dst || m.files[vault+"/"+key] == "" {
						t.Fatal("stale recovery record")
					}
					found[m.files[vault+"/"+key]] = true
				}
				if found["old"] != (tc.want != "old") || found["new"] != (op == "restore-version" && code != 0) {
					t.Fatalf("wrong recoverable versions %v", found)
				}
				for n := range m.files {
					if strings.HasPrefix(n, staging) {
						t.Fatal("staging leak")
					}
				}
			})
		}
	}
}

func TestPortalConcurrentName(t *testing.T) {
	unlock, ok := reserveName("mount-a/File")
	if !ok {
		t.Fatal("name busy")
	}
	defer unlock()
	p, s, v, m := actionFixture(t)
	u := userInfo{Permissions: map[string][]string{"/mount-b": {"upload"}}}
	if c := p.upload(uploadRequest(), s, v, u, "mount-b/file", false); c != 503 || m.puts != 0 {
		t.Fatalf("concurrent write returned %d", c)
	}
}
