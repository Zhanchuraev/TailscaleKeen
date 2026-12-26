package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	policyAPIOld = `{
    // retained in the original policy
    "groups": {"group:private-office": ["alice@example.org"]},
    "acls": [{"action":"accept","src":["group:private-office"],"dst":["*:443"]}],
}`
	policyAPINew  = `{"acls":[{"action":"accept","src":["*"],"proto":"tcp","dst":["*:80,443"]}]}`
	policyAPIRev  = "00112233445566778899aabbccddeeff"
	policyAPINext = "11223344556677889900aabbccddeeff"
	policyAPIPath = "/api/headscale/v0/policy"
)

// All requests, including rejected calls, stay inside this in-memory transport.
type policyAPIFixture struct {
	roomNodes                     []M
	transformRoomComment          bool
	q                             adminRequest
	mode, policy, revision, calls string
	invalid, race, omitETag, lost bool
	puts                          int
}

func newPolicyAPIFixture(t *testing.T) *policyAPIFixture {
	return &policyAPIFixture{
		q: adminRequest{Provider: "headscale", Server: "https://control.example", Token: providerTestToken,
			policyCtx: adminPolicyContext{state: t.TempDir(), runtime: &adminPolicyRuntime{}, session: "fixture"}},
		mode: "database", policy: policyAPIOld, revision: policyAPIRev,
	}
}

func (f *policyAPIFixture) call(t *testing.T, action string) (M, error) {
	t.Helper()
	f.calls = ""
	q := f.q
	q.Action = action
	client := &http.Client{Transport: adminTestRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Body != nil {
			defer r.Body.Close()
		}
		if r.URL.Scheme != "https" || r.URL.Host != "control.example" ||
			r.Header.Get("Authorization") != "Bearer "+providerTestToken || r.Header.Get("Cookie") != "" {
			t.Fatal("unexpected policy API request")
		}
		headers := http.Header{"Content-Type": {"application/json"}}
		reply := func(code int, data M) (*http.Response, error) {
			return &http.Response{StatusCode: code, Header: headers, Body: io.NopCloser(bytes.NewReader(jsonBytes(data)))}, nil
		}
		if f.roomNodes != nil && r.Method == "GET" && r.URL.RequestURI() == "/api/headscale/v0/nodes?pageSize=200" && r.Body == nil {
			f.calls += "N"
			return reply(200, M{"nodes": f.roomNodes})
		}
		if r.URL.Path != policyAPIPath {
			t.Fatal("unexpected policy endpoint")
		}
		result := M{"policy": f.policy, "mode": f.mode, "updated": "2026-11-01T10:15:30Z", "path": "/private/fixture-policy.hujson"}
		if f.mode == "file" {
			result["updated"] = nil
		}
		match := `"` + f.revision + `"`
		switch r.Method {
		case "GET":
			f.calls += "G"
			if r.URL.RequestURI() != policyAPIPath || r.Body != nil || r.Header.Get("If-Match") != "" {
				t.Fatal("unexpected GET query, body or precondition")
			}
		case "PUT":
			if r.Body == nil || r.Header.Get("If-Match") != match || r.Header.Get("Content-Type") != "application/json" {
				t.Fatal("missing policy or quoted version precondition")
			}
			data, err := io.ReadAll(r.Body)
			var submitted map[string]string
			if err != nil || json.Unmarshal(data, &submitted) != nil || len(submitted) != 1 || submitted["policy"] != q.Policy {
				t.Fatal("unexpected policy body")
			}
			switch r.URL.RequestURI() {
			case policyAPIPath + "?dryRun=true":
				f.calls += "D"
				if f.invalid {
					return reply(422, policyAPIInvalidReply())
				}
				result["policy"], result["updated"] = q.Policy, nil
				if f.transformRoomComment {
					_, result["policy"], _ = strings.Cut(q.Policy, "\n")
				}
				return reply(200, result) // Headscale omits the ETag for a dry run.
			case policyAPIPath:
				f.calls += "W"
				f.puts++
				if f.mode != "database" || action != "applyPolicy" {
					t.Fatal("unexpected policy write")
				}
				if f.race {
					return reply(412, M{"code": "precondition_failed", "message": "PRIVATE"})
				}
				f.policy = q.Policy
				if f.lost {
					f.revision = policyAPINext
					return nil, io.ErrUnexpectedEOF
				}
				if f.revision == policyAPIRev {
					f.revision = policyAPINext
				} else {
					f.revision = policyAPIRev
				}
				result["policy"] = f.policy
			default:
				t.Fatal("unexpected policy query")
			}
		default:
			t.Fatal("unexpected policy method")
		}
		if !f.omitETag {
			headers.Set("ETag", `"`+f.revision+`"`)
		}
		return reply(200, result)
	})}
	got, err := adminProvider(t.Context(), client, q)
	raw := jsonBytes(got)
	for _, s := range []string{providerTestToken, "PRIVATE", "/private/fixture-policy.hujson"} {
		if bytes.Contains(raw, []byte(s)) || err != nil && strings.Contains(err.Error(), s) {
			t.Fatal("upstream details escaped the policy API")
		}
	}
	if err != nil {
		return nil, err
	}
	var out M
	if json.Unmarshal(raw, &out) != nil || out == nil {
		t.Fatalf("missing %s response", action)
	}
	return out, nil
}

func (f *policyAPIFixture) must(t *testing.T, action string) M {
	t.Helper()
	out, err := f.call(t, action)
	if err != nil {
		t.Fatalf("%s: %v", action, err)
	}
	return out
}

func (f *policyAPIFixture) review(t *testing.T, draft string) {
	t.Helper()
	f.q.Policy, f.q.Revision, f.q.Ticket = draft, f.revision, ""
	checked := f.must(t, "checkPolicy")
	f.q.Ticket = gs(checked, "ticket")
	if !gb(checked, "valid") || f.q.Ticket == "" || f.calls != "GD" || f.policy == draft {
		t.Fatalf("expected a separate validation with a ticket, calls %s", f.calls)
	}
}

func (f *policyAPIFixture) apply(t *testing.T) {
	t.Helper()
	if !gb(f.must(t, "applyPolicy"), "ok") || f.calls != "GDWG" || f.policy != f.q.Policy {
		t.Fatalf("expected read, validate, write and verify, got %s", f.calls)
	}
	f.q.Ticket, f.q.Policy, f.q.Revision = "", "", ""
}

func TestAdminPolicyAPIReviewApplyRestore(t *testing.T) {
	f := newPolicyAPIFixture(t)
	current := f.must(t, "getPolicy")
	if f.calls != "G" || current["mode"] != "database" || current["policy"] != policyAPIOld ||
		current["revision"] != policyAPIRev || current["canRestore"] != false || gs(current, "updated") == "" {
		t.Fatal("bad initial policy")
	}
	f.review(t, policyAPINew)
	f.apply(t)
	// No plaintext policy, credential or private group name may be left in
	// the state directory, even when the backup is stored as escaped JSON.
	err := filepath.WalkDir(f.q.policyCtx.state, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || bytes.Contains(data, []byte("private-office")) || bytes.Contains(data, []byte(providerTestToken)) {
			t.Error("unprotected policy state")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	f.q.policyCtx.runtime = &adminPolicyRuntime{}
	next := f.must(t, "getPolicy")
	if next["policy"] != policyAPINew || next["revision"] != policyAPINext || next["canRestore"] != true || gs(next, "backupAt") == "" {
		t.Fatal("missing previous version after restart")
	}
	f.q.Revision = policyAPINext
	backup := f.must(t, "getPolicyBackup")
	if backup["policy"] != policyAPIOld || backup["backupAt"] != next["backupAt"] || f.puts != 1 {
		t.Fatal("expected a read-only copy retaining comments")
	}
	f.review(t, gs(backup, "policy"))
	f.apply(t)
	if f.puts != 2 || f.must(t, "getPolicy")["policy"] != policyAPIOld {
		t.Fatal("restore failed")
	}
}

func TestAdminPolicyAPITicketBinding(t *testing.T) {
	for _, tc := range []string{"different text", "different session", "stale read", "race on write", "replay"} {
		t.Run(tc, func(t *testing.T) {
			f := newPolicyAPIFixture(t)
			f.review(t, policyAPINew)
			switch tc {
			case "different text":
				f.q.Policy = `{"acls":[]}`
			case "different session":
				f.q.policyCtx.session = "other"
			case "stale read":
				f.revision = policyAPINext
			case "race on write":
				f.race = true
			case "replay":
				original := f.q
				f.apply(t)
				// Return to the same revision to test ticket consumption,
				// independently of the normal ETag mismatch guard.
				f.q, f.policy, f.revision = original, policyAPIOld, policyAPIRev
			}
			before := f.puts
			if tc == "race on write" {
				before++
			}
			if _, err := f.call(t, "applyPolicy"); err == nil || f.puts != before || f.policy != policyAPIOld {
				t.Fatalf("unauthorized or retried write, calls %s", f.calls)
			}
		})
	}
}
func policyAPIInvalidReply() M {
	return M{
		"code":    "policy_invalid",
		"message": "PRIVATE",
		"details": M{
			"policyErrors": []M{{"message": "unknown selector", "line": 2, "column": 7}},
			"failedTests":  []M{{"kind": "acl", "index": 1}},
		},
	}
}

func TestAdminPolicyAPIValidationDiagnostics(t *testing.T) {
	f := newPolicyAPIFixture(t)
	f.invalid = true
	f.q.Revision = policyAPIRev
	f.q.Policy = "{\n  \"acls\": []\n}"
	result := f.must(t, "checkPolicy")
	issues := nativeMaps(result["issues"])
	if f.calls != "GD" || result["valid"] != false || gs(result, "ticket") != "" || f.puts != 0 || len(issues) < 2 {
		t.Fatal("expected validation diagnostics including failed ACL tests")
	}
	for _, issue := range issues {
		if issue["line"] == float64(2) && issue["column"] == float64(7) && strings.Contains(gs(issue, "message"), "unknown selector") {
			return
		}
	}
	t.Fatal("missing validation error location")
}

func TestAdminPolicyAPIReadOnly(t *testing.T) {
	t.Run("file", func(t *testing.T) {
		f := newPolicyAPIFixture(t)
		f.mode = "file"
		out := f.must(t, "getPolicy")
		if out["mode"] != "file" || out["policy"] != policyAPIOld || gb(out, "canRestore") {
			t.Fatal("file mode not recognized")
		}
		f.q.Policy, f.q.Revision = policyAPINew, policyAPIRev
		v := f.must(t, "checkPolicy")
		if !gb(v, "valid") || gs(v, "ticket") != "" || f.puts != 0 {
			t.Fatal("file mode issued a write ticket")
		}
		f.q.Ticket = policyAPIRev
		if _, err := f.call(t, "applyPolicy"); err == nil || f.puts != 0 {
			t.Fatal("file mode cannot write")
		}
	})
	t.Run("unchanged", func(t *testing.T) {
		f := newPolicyAPIFixture(t)
		f.q.Policy, f.q.Revision = f.policy, f.revision
		v := f.must(t, "checkPolicy")
		if gs(v, "ticket") != "" || f.puts != 0 {
			t.Fatal("unchanged draft issued a write ticket")
		}
	})
	t.Run("missing ETag", func(t *testing.T) {
		f := newPolicyAPIFixture(t)
		f.omitETag = true
		f.q.Policy, f.q.Revision = policyAPINew, policyAPIRev
		if v, err := f.call(t, "checkPolicy"); (err == nil && gs(v, "ticket") != "") || f.puts != 0 {
			t.Fatal("cannot issue write ticket when revision is unknown")
		}
	})
	t.Run("unsupported cloud", func(t *testing.T) {
		f := newPolicyAPIFixture(t)
		f.q.Provider, f.q.Server = "tailscale", "https://api.tailscale.com"
		for _, action := range []string{"getPolicy", "getPolicyBackup", "checkPolicy", "applyPolicy"} {
			if _, err := f.call(t, action); err == nil || f.calls != "" {
				t.Fatalf("%s contacted cloud for Headscale policy", action)
			}
		}
	})
}

func TestAdminPolicyAPILostReplyAndRecovery(t *testing.T) {
	f := newPolicyAPIFixture(t)
	f.review(t, policyAPINew)
	f.lost = true
	if _, err := f.call(t, "applyPolicy"); err != errPolicyUnknown || f.puts != 1 {
		t.Fatal("write outcome", err)
	}
	if _, err := f.call(t, "applyPolicy"); err == nil || f.puts != 1 {
		t.Fatal("lost reply replayed a write")
	}
	f.q.Policy, f.q.Revision, f.q.Ticket = "", "", ""
	f.q.policyCtx.runtime = &adminPolicyRuntime{}
	live := f.must(t, "getPolicy")
	if !gb(live, "canRestore") || live["policy"] != policyAPINew {
		t.Fatal("pending copy not recovered")
	}
	f.q.Revision = gs(live, "revision")
	if f.must(t, "getPolicyBackup")["policy"] != policyAPIOld {
		t.Fatal("lost rollback")
	}
	f.policy = policyAPINew + " "
	f.q.Revision = ""
	if gb(f.must(t, "getPolicy"), "canRestore") {
		t.Fatal("an outside change must not activate a stale backup")
	}
}
func TestAdminPolicyAPIDamagedHistory(t *testing.T) {
	f := newPolicyAPIFixture(t)
	f.review(t, policyAPINew)
	f.apply(t)
	f.review(t, policyAPIOld)
	files, err := filepath.Glob(filepath.Join(f.q.policyCtx.state, "admin-policy-*.private.json"))
	if err != nil || len(files) != 1 {
		t.Fatal("expected a single backup", err)
	}
	if e := os.WriteFile(files[0], []byte("truncated"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, err := f.call(t, "applyPolicy"); err != errPolicyBackup || f.puts != 1 {
		t.Fatal("attempt to write with a corrupt backup", err)
	}
}
