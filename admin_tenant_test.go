package main

import (
	"strings"
	"testing"
)

func tenantRevision(t *testing.T, q adminRequest, r adminTestReply) string {
	t.Helper()
	v, e := runAdminMock(t, q, r)
	if e != nil {
		t.Fatal(e)
	}
	rev := gs(v.(M), "revision")
	if rev == "" {
		t.Fatal("empty revision")
	}
	return rev
}

func TestAdminSessionTenantMembership(t *testing.T) {
	q := adminCloudFixture(t)
	q.Action, q.ID = "memberView", "abc123"
	profile := adminTestReply{method: "GET", uri: "/api/v2/users/abc123", code: 200, data: `{"id":"abc123","loginName":"alice@example.org","status":"active","type":"member","role":"member","profilePicUrl":"PRIVATE"}`}
	q.Revision = tenantRevision(t, q, profile)
	q.Name, q.Action, q.Expect = "auditor", "memberRole", "memberRole"
	if _, e := runAdminMock(t, q, profile, adminTestReply{method: "POST", uri: profile.uri + "/role", body: `{"role":"auditor"}`, code: 200}); e != nil {
		t.Fatal(e)
	}
	q.Name = "owner"
	if _, e := runAdminMock(t, q, profile); e == nil {
		t.Fatal("allowed ownership transfer")
	}
	q.Name = "auditor"
	profile.data = strings.Replace(profile.data, `"role":"member"`, `"role":"owner"`, 1)
	if _, e := runAdminMock(t, q, profile); e != errAdminConflict {
		t.Fatal("changed user")
	}
	q.ownerName = ""
	if _, e := runAdminMock(t, q); e == nil {
		t.Fatal("non-owner")
	}
}

func TestAdminSessionTenantSingleDevice(t *testing.T) {
	q := adminCloudFixture(t)
	q.Action, q.ID = "shareList", "node42"
	get := adminTestReply{method: "GET", uri: "/api/v2/device/node42/device-invites", code: 200, data: `[{"id":"63","accepted":true,"inviteUrl":"PRIVATE"},{"id":"67","email":"a@example.org","multiUse":false}]`}
	q.Revision = tenantRevision(t, q, get)
	email := "guest@example.org"
	q.Email = &email
	q.Action, q.Expect = "shareInvite", "shareInvite"
	if _, e := runAdminMock(t, q, get, adminTestReply{method: "POST", uri: get.uri, body: `[{"allowExitNode":false,"email":"guest@example.org","multiUse":false}]`, code: 200, data: `[{"inviteUrl":"PRIVATE"}]`}); e != nil {
		t.Fatal(e)
	}
	q.Action, q.Expect, q.UserID = "shareCancel", "shareCancel", "63"
	if _, e := runAdminMock(t, q, get); e != errAdminConflict {
		t.Fatal("accepted invite cancelled")
	}
	q.UserID = "67"
	if _, e := runAdminMock(t, q, get, adminTestReply{method: "DELETE", uri: "/api/v2/device-invites/67", code: 200}); e != nil {
		t.Fatal(e)
	}
	q.ID = "node43"
	get.uri = "/api/v2/device/node43/device-invites"
	if _, e := runAdminMock(t, q, get); e != errAdminConflict {
		t.Fatal("cross-device invite")
	}
}

func TestAdminSessionTenantAuthRotation(t *testing.T) {
	q := adminCloudFixture(t)
	q.Action = "authKeys"
	get := adminTestReply{method: "GET", uri: "/api/v2/tailnet/-/keys?all=false", code: 200, data: `{"keys":[{"id":"abc","keyType":"auth","key":"PRIVATE"},{"id":"def","keyType":"api","description":"PRIVATE"}]}`}
	q.Revision = tenantRevision(t, q, get)
	q.Action, q.Expect, q.ID, q.Days = "authIssue", "authIssue", "abc", 1
	post := adminTestReply{method: "POST", uri: "/api/v2/tailnet/-/keys", body: `{"capabilities":{"devices":{"create":{"ephemeral":false,"preauthorized":false,"reusable":false}}},"description":"TailscaleKeen","expirySeconds":86400,"keyType":"auth"}`, code: 200, data: `{"id":"ghi","key":"tskey-auth-fixture"}`}
	if v, e := runAdminMock(t, q, get, post); e != nil || gs(v.(M), "issued") != "tskey-auth-fixture" {
		t.Fatal(e)
	}
	q.Days = 91
	if _, e := runAdminMock(t, q, get); e == nil {
		t.Fatal("key lifetime exceeded")
	}
	q.Action, q.Expect, q.ID = "authRevoke", "authRevoke", "def"
	if _, e := runAdminMock(t, q, get); e == nil {
		t.Fatal("allowed revoking API key")
	}
	q.ID = "abc"
	if _, e := runAdminMock(t, q, get, adminTestReply{method: "DELETE", uri: "/api/v2/tailnet/-/keys/abc", code: 200}); e != nil {
		t.Fatal(e)
	}
}

func TestAdminSessionTenantStream(t *testing.T) {
	q := adminCloudFixture(t)
	q.Action, q.Name = "streamView", "configuration"
	get := adminTestReply{method: "GET", uri: "/api/v2/tailnet/-/logging/configuration/stream", code: 200, data: `{"url":"https://logs.example.org/PRIVATE","user":"PRIVATE","token":"PRIVATE","destinationType":"elastic"}`}
	q.Revision = tenantRevision(t, q, get)
	q.Action, q.Expect = "streamSet", "streamSet"
	q.Stream = &adminLogTarget{Destination: "splunk", URL: "https://logs.example.org/events", Token: "destination-test", Compression: "gzip", Period: 5}
	put := adminTestReply{method: "PUT", uri: get.uri, body: `{"destinationType":"splunk","url":"https://logs.example.org/events","token":"destination-test","compressionFormat":"gzip","uploadPeriodMinutes":5}`, code: 200}
	if _, e := runAdminMock(t, q, get, put); e != nil {
		t.Fatal(e)
	}
	q.Stream.Token = providerTestToken
	if _, e := runAdminMock(t, q, get); e == nil {
		t.Fatal("controller token forwarded")
	}
	q.Stream.Token = "token"
	q.Stream.URL = "http://localhost/"
	if _, e := runAdminMock(t, q, get); e == nil {
		t.Fatal("allowed insecure endpoint")
	}
	q.Action, q.Expect = "streamStop", "streamStop"
	get.data = strings.Replace(get.data, "logs.", "logs2.", 1)
	if _, e := runAdminMock(t, q, get); e != errAdminConflict {
		t.Fatal("removed changed stream")
	}
}

func TestAdminSessionTenantPosture(t *testing.T) {
	q := adminCloudFixture(t)
	q.Action, q.ID = "postureView", "peer"
	get := adminTestReply{method: "GET", uri: "/api/v2/device/peer/attributes", code: 200, data: `{"attributes":{"custom:ready":false},"expiries":{"custom:ready":"2020-05-01T10:00:00Z"},"token":"PRIVATE"}`}
	v, e := runAdminMock(t, q, get)
	if e != nil || !gb(v.(M)["rows"].([]M)[0], "expired") {
		t.Fatal("expired posture")
	}
}

func TestAdminSessionTailLockScope(t *testing.T) {
	node := "nodekey:" + strings.Repeat("a", 64)
	key := "tlpub:" + strings.Repeat("b", 64)
	raw := `{"enabled":true,"publicKey":"` + key + `","nodeKeySigned":true,"trustedKeys":[{"public":"` + key + `"}],"filteredPeers":[{"dnsName":"lab","nodeKey":"` + node + `","signature":"PRIVATE"}]}`
	v, e := lockReport(raw, "router", M{})
	if e != nil || !gb(v, "canSign") || strings.Contains(string(jsonBytes(v)), "PRIVATE") || strings.Contains(string(jsonBytes(v)), node) {
		t.Fatal("invalid lock status")
	}
	data := M{"node": node, "action": "tailLockSign", "revision": v["revision"], "rotation": key}
	if _, e = lockReport(raw, "router", data); e != nil {
		t.Fatal(e)
	}
	if _, e = lockReport(raw, "other", data); e == nil {
		t.Fatal("changed router")
	}
	data["rotation"] = "file:secret"
	if _, e = lockReport(raw, "router", data); e == nil {
		t.Fatal("allowed file argument")
	}
	data["rotation"] = key
	data["node"] = "nodekey:" + strings.Repeat("f", 64)
	if _, e = lockReport(raw, "router", data); e == nil {
		t.Fatal("allowed arbitrary node")
	}
}

func TestAdminAuthDetailsScoped(t *testing.T) {
	q := adminCloudFixture(t)
	q.Action = "authKeys"
	get := adminTestReply{method: "GET", uri: "/api/v2/tailnet/-/keys?all=false", code: 200, data: `{"keys":[{"id":"abc","keyType":"auth"},{"id":"def","keyType":"api"}]}`}
	q.Revision = tenantRevision(t, q, get)
	q.Action, q.ID = "authDetails", "abc"
	detail := adminTestReply{method: "GET", uri: "/api/v2/tailnet/-/keys/abc", code: 200, data: `{"id":"abc","keyType":"auth","key":"PRIVATE","description":"PRIVATE","capabilities":{"devices":{"create":{"tags":["PRIVATE"],"ephemeral":true,"reusable":false}}}}`}
	result, e := runAdminMock(t, q, get, detail)
	if e != nil || strings.Contains(string(jsonBytes(result)), "PRIVATE") || !strings.Contains(string(jsonBytes(result)), `"ephemeral":true`) || result.(M)["tagCount"] != 1 {
		t.Fatal("unexpected auth key metadata", e)
	}
	q.ID = "def"
	if _, e := runAdminMock(t, q, get); e != errAdminConflict {
		t.Fatal("queried API token details")
	}
	q.ID, q.Name, q.Days, q.Action, q.Expect = "", "tskey-auth-private", 1, "authIssue", "authIssue"
	if _, e := runAdminMock(t, q, get); e != errAdminRequest {
		t.Fatal("permitted key-like label")
	}
}

func TestAdminLockPublicActivityOnly(t *testing.T) {
	data := lockChanges(`{"Messages":[{"AUM":{"MessageKind":"add-key","State":{"DisablementValues":["PRIVATE"]}},"Raw":"PRIVATE"},{"AUM":{"MessageKind":"PRIVATE"}}]}`)
	if len(data) != 2 || data[0] != "add-key" || data[1] != "unknown" {
		t.Fatal("unfiltered messages")
	}
	if lockChanges(`{"Raw":"PRIVATE"}`) != nil {
		t.Fatal("unsupported message format")
	}
}
