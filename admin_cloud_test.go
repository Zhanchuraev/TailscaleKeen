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
	"time"
)

func adminCloudFixture(t *testing.T) adminRequest {
	t.Helper()
	return adminRequest{Provider: "tailscale", Server: "https://api.tailscale.com", Token: providerTestToken, ownerName: "owner", ownerRevision: "snapshot", policyCtx: adminPolicyContext{runtime: &adminPolicyRuntime{}, session: "fixture", state: t.TempDir()}}
}

func TestAdminCloudPolicyTransaction(t *testing.T) {
	q := adminCloudFixture(t)
	const old = `// Preserve this
{"acls":[]}`
	const draft = `/* a cloud policy */ {"grants":[]}`
	current, etag, validation := old, `"abc01"`, "{}"
	writes := 0
	backend := adminTestRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.tailscale.com" || r.Header.Get("Authorization") != "Bearer "+providerTestToken {
			t.Fatal("unexpected target")
		}
		response := func(h http.Header, b string) *http.Response {
			return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(strings.NewReader(b))}
		}
		if r.Method == "GET" && r.URL.Path == "/api/v2/tailnet/-/acl" {
			if r.Header.Get("Accept") != "application/hujson" {
				t.Fatal("expected raw policy")
			}
			h := http.Header{}
			h.Set("ETag", etag)
			return response(h, current), nil
		}
		body, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || string(body) != draft || r.Header.Get("Content-Type") != "application/hujson" {
			t.Fatal("unexpected draft")
		}
		if r.URL.Path == "/api/v2/tailnet/-/acl/validate" {
			return response(nil, validation), nil
		}
		if r.URL.Path != "/api/v2/tailnet/-/acl" || r.Header.Get("If-Match") != etag {
			t.Fatal("unconditional write")
		}
		writes++
		current = draft
		etag = `"abc02"`
		return response(nil, current), nil
	})
	call := func(action string) (M, error) {
		q.Action = action
		v, e := adminProvider(context.Background(), &http.Client{Transport: backend}, q)
		m, _ := v.(M)
		return m, e
	}
	must := func(action string) M {
		v, e := call(action)
		if e != nil {
			t.Fatal(action, e)
		}
		return v
	}
	q.Revision = gs(must("cloudRead"), "revision")
	q.Policy = "// tests\n[]"
	if _, e := call("cloudCheck"); e == nil {
		t.Fatal("accepted tests array as a new document")
	}
	q.Policy = draft
	validation = `{"message":"test failed","data":[{"errors":["private"]}]}`
	if x := must("cloudCheck"); gb(x, "valid") || gs(x, "ticket") != "" {
		t.Fatal("200 with validation errors permitted")
	}
	validation = "{}"
	q.Ticket = gs(must("cloudCheck"), "ticket")
	if q.Ticket == "" {
		t.Fatal("no ticket")
	}
	etag = `"changed"`
	if _, e := call("cloudApply"); e != errPolicyMismatch || writes != 0 {
		t.Fatal("unexpected cloud overwrite", e)
	}
	etag = `"abc01"`
	if _, e := call("cloudApply"); e != errPolicyCheck {
		t.Fatal("ticket replayed")
	}
	q.Ticket = ""
	validation = ""
	q.Ticket = gs(must("cloudCheck"), "ticket")
	if !gb(must("cloudApply"), "ok") || writes != 1 {
		t.Fatal("cloud apply failed")
	}
	q.Policy, q.Ticket, q.Revision = "", "", ""
	doc := must("cloudRead")
	if !gb(doc, "canRestore") || gs(doc, "policy") != draft {
		t.Fatal("bad readback")
	}
	q.Revision = gs(doc, "revision")
	if gs(must("cloudBackup"), "policy") != old {
		t.Fatal("cloud backup missing")
	}
	q.Revision = ""
	etag = `W/"weak"`
	if _, e := call("cloudRead"); e == nil {
		t.Fatal("accepted weak tag")
	}
}
func TestAdminCloudScopesAndWebhooks(t *testing.T) {
	for _, action := range []string{"cloudRead", "cloudCheck", "cloudApply", "cloudTraffic", "cloudAudit", "cloudStatus", "cloudHooks", "cloudTest", "cloudDelete", "cloudUpdate", "cloudCreate"} {
		q := adminCloudFixture(t)
		q.Action = action
		q.Provider = "headscale"
		q.Server = ""
		if _, e := runAdminMock(t, q); e == nil {
			t.Fatal(action, "accepted wrong controller")
		}
		q.Provider = "tailscale"
		q.ownerName = ""
		if _, e := runAdminMock(t, q); e == nil {
			t.Fatal(action, "accepted non-owner")
		}
	}
	const item = `{"endpointId":"test1","endpointUrl":"https://events.example/PRIVATE","secret":"PRIVATE","subscriptions":["nodeCreated"],"lastModified":"2024-06-11T00:00:00Z"}`
	q := adminCloudFixture(t)
	q.Action = "cloudHooks"
	view, e := runAdminMock(t, q, adminTestReply{method: "GET", uri: "/api/v2/tailnet/-/webhooks", code: 200, data: `{"webhooks":[` + item + `]}`})
	if e != nil {
		t.Fatal(e)
	}
	row := view.(M)["hooks"].([]M)[0]
	if gs(row, "host") != "events.example" {
		t.Fatal("not redacted")
	}
	q.ID = gs(row, "id")
	q.Revision = gs(row, "revision")
	q.Action = "cloudUpdate"
	q.Expect = q.Action
	q.Events = []string{"policyUpdate"}
	first := adminTestReply{method: "GET", uri: "/api/v2/webhooks/test1", code: 200, data: item}
	patch := adminTestReply{method: "PATCH", uri: first.uri, code: 200, data: item, body: `{"subscriptions":["policyUpdate"]}`}
	if _, e = runAdminMock(t, q, first, patch); e != nil {
		t.Fatal(e)
	}
	q.Revision = strings.Repeat("a", 32)
	if _, e = runAdminMock(t, q, first); e != errAdminConflict {
		t.Fatal("stale edit", e)
	}
	q.Action = "cloudCreate"
	q.Expect = q.Action
	q.Endpoint = "http://127.0.0.1"
	if _, e = runAdminMock(t, q); e == nil {
		t.Fatal("permitted insecure webhook")
	}
	q.Endpoint = "https://events.example/hook"
	q.Events = []string{"unexpectedEvent"}
	if _, e = runAdminMock(t, q); e == nil {
		t.Fatal("accepted unknown event")
	}
	q.Events = []string{"nodeCreated"}
	x, e := runAdminMock(t, q, adminTestReply{method: "POST", uri: "/api/v2/tailnet/-/webhooks", body: `{"endpointUrl":"https://events.example/hook","subscriptions":["nodeCreated"]}`, code: 200, data: `{"endpointId":"123","secret":"demo-signing-fixture"}`})
	if e != nil || gs(x.(M), "signing") != "demo-signing-fixture" {
		t.Fatal("missing one-time signing secret", e)
	}
}
func TestAdminCloudAudits(t *testing.T) {
	for _, kind := range []string{"cloudAudit", "cloudTraffic"} {
		q := adminCloudFixture(t)
		q.Action, q.Minutes = kind, 60
		c := &http.Client{Transport: adminTestRoundTrip(func(r *http.Request) (*http.Response, error) {
			if r.Method != "GET" || !strings.HasPrefix(r.URL.Path, "/api/v2/tailnet/-/logging/") {
				t.Fatal("bad log request")
			}
			from, e := time.Parse(time.RFC3339, r.URL.Query().Get("start"))
			end, e2 := time.Parse(time.RFC3339, r.URL.Query().Get("end"))
			if e != nil || e2 != nil || end.Sub(from) != time.Hour {
				t.Fatal("bad period")
			}
			raw := `{"logs":[{"actor":{"loginName":"alice"},"action":"EDIT","new":{"secret":"PRIVATE"},"target":{"name":"PRIVATE","id":"123"}}]}`
			if kind == "cloudTraffic" {
				raw = `{"logs":[{"nodeId":"node1","virtualTraffic":[{"src":"100.64.1.1:123","dst":"100.64.1.2:443","proto":"tcp","txBytes":122}]}]}`
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(raw))}, nil
		})}
		result, e := adminProvider(context.Background(), c, q)
		if e != nil {
			t.Fatal(e)
		}
		data, _ := json.Marshal(result)
		if strings.Contains(string(data), "PRIVATE") || len(result.(M)["rows"].([]M)) != 1 {
			t.Fatal("bad records")
		}
	}
}
func TestAdminCertificateScope(t *testing.T) {
	snap := M{"backend_state": "Running", "online": true, "prefs": M{"ControlURL": "https://login.tailscale.com"}, "self": M{"ID": "123", "DNSName": "test.example.ts.net."}, "cert_domains": []string{"test.example.ts.net"}}
	domain, scope := localCertIdentity(snap)
	if domain != "test.example.ts.net" || scope == "" {
		t.Fatal("missing domain")
	}
	gm(snap, "self")["ID"] = "321"
	if _, id := localCertIdentity(snap); id == scope {
		t.Fatal("profile swapped")
	}
	gm(snap, "prefs")["ControlURL"] = "https://headscale.example"
	if _, id := localCertIdentity(snap); id != "" {
		t.Fatal("wrong controller")
	}
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink("../pair-123", filepath.Join(dir, "current")); e != nil {
		t.Fatal(e)
	}
	if _, _, e := certCurrent(dir, domain); e == nil {
		t.Fatal("path traversal")
	}
}

func TestAdminSessionControllerJournal(t *testing.T) {
	app, _, s := accessFixture(t)
	fields := M{"action": "applyPolicy", "server": "https://controller.example.org", "provider": "headscale", "token": "PRIVATE", "policy": "PRIVATE", "endpoint": "https://events.example/PRIVATE"}
	app.accessAudit(s, "127.0.0.1", "/api/admin", fields, 200)
	fields["action"] = "PRIVATE"
	app.accessAudit(s, "127.0.0.1", "/api/admin", fields, 400)
	app.accessAudit(s, "127.0.0.1", "/api/admin", M{"action": "cloudUpdate", "provider": "tailscale", "endpoint": "https://events.example/PRIVATE"}, 400)
	rows := app.controllerJournal()
	if len(rows) != 2 || gs(rows[0], "action") != "cloudUpdate" || gs(rows[1], "action") != "applyPolicy" || gs(rows[1], "target") == "" {
		t.Fatal("incomplete audit history", rows)
	}
	data, e := os.ReadFile(app.svc.audit)
	if e != nil || strings.Contains(string(data), "PRIVATE") || strings.Contains(string(data), "controller.example.org") {
		t.Fatal("admin field in log")
	}
}
