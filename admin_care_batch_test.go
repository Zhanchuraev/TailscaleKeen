package main

import (
	"slices"
	"testing"
)

func TestCareMultiPreview(t *testing.T) {
	c := newCareTest(t)
	c.q.ID = ""
	c.q.CareNodes = []string{"42", "43"}
	c.nodes[0]["enabledRoutes"] = []string{"9.9.9.0/24", "1.1.1.1/32"}
	m := c.call("carePreview")
	if m["total"] != 2 || c.read().Kind != "" || c.writes != 0 || c.q.Expect == "" {
		t.Fatal("preview was not scoped or read-only")
	}
	c.q.Action = "careEnable"
	if _, err := c.a.care(c.q, c.now); err == nil {
		t.Fatal("no consent")
	}
	c.q.CareConsent = true
	c.nodes[0]["revision"] = "changed"
	if _, err := c.a.care(c.q, c.now); err == nil || c.read().Kind != "" {
		t.Fatal("accepted stale preview")
	}
	c.nodes[0]["revision"] = "revision"
	c.q.CareNodes = []string{"42", "42"}
	if _, err := c.a.care(c.q, c.now); err == nil {
		t.Fatal("duplicated id")
	}
	c.q.CareNodes = []string{"42", "43"}
	c.call("careEnable")
	jobs, err := loadCareSlots(c.q.policyCtx.state)
	if err != nil || jobs[0].ID != "42" || jobs[1].ID != "43" || jobs[0].Phase != "waiting" || jobs[1].Phase != "waiting" || c.writes != 0 || !slices.Equal(jobs[1].Removed, []string{"1.1.1.1/32"}) {
		t.Fatal("independent deferred checks")
	}
	if _, err := c.a.care(c.q, c.now); err == nil {
		t.Fatal("duplicate scheduling")
	}
}

func TestAdminAuthReplacementProof(t *testing.T) {
	q := adminCloudFixture(t)
	q.Action = "authKeys"
	get := adminTestReply{method: "GET", uri: "/api/v2/tailnet/-/keys?all=false", code: 200, data: `{"keys":[{"id":"abc","keyType":"auth"}]}`}
	q.Revision = tenantRevision(t, q, get)
	q.Action, q.Expect, q.ID, q.Days = "authIssue", "authIssue", "abc", 1
	post := adminTestReply{method: "POST", uri: "/api/v2/tailnet/-/keys", body: `{"capabilities":{"devices":{"create":{"ephemeral":false,"preauthorized":false,"reusable":false}}},"description":"TailscaleKeen","expirySeconds":86400,"keyType":"auth"}`, code: 200, data: `{"id":"ghi","key":"tskey-auth-fixture"}`}
	out, err := runAdminMock(t, q, get, post)
	if err != nil {
		t.Fatal(err)
	}
	q.RotationProof = gs(out.(M), "rotationProof")
	q.ReplacementID = "ghi"
	q.Action, q.Expect = "authRevoke", "authRevoke"
	if _, err := runAdminMock(t, q, get); err == nil {
		t.Fatal("missing replacement")
	}
	get.data = `{"keys":[{"id":"abc","keyType":"auth"},{"id":"ghi","keyType":"auth","expires":"2099-01-01T00:00:00Z"}]}`
	query := adminCloudFixture(t)
	query.Action = "authKeys"
	q.Revision = tenantRevision(t, query, get)
	forged := q
	forged.RotationProof = "tampered"
	if _, err := runAdminMock(t, forged, get); err == nil {
		t.Fatal("unbound proof")
	}
	if _, err := runAdminMock(t, q, get, adminTestReply{method: "DELETE", uri: "/api/v2/tailnet/-/keys/abc", code: 200}); err != nil {
		t.Fatal(err)
	}
}
