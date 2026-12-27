package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// All v0 requests stay within this transport. Include extra data deliberately
// to detect accidental collection of API secrets and user identity fields.
func directoryFixture(t *testing.T) (*careTest, M, *bool) {
	c := newCareTest(t)
	user := M{"id": "7", "name": "alice", "displayName": "", "email": "alice@example.org", "provider": "local", "providerId": "PRIVATE"}
	refuse := false
	c.nodes[0]["name"] = "office"
	c.nodes[1]["name"] = "printer"
	c.nodes[2]["name"] = "home"
	c.nodes[2]["nodeKey"] = "PRIVATE"
	c.a.client.Transport = adminTestRoundTrip(func(r *http.Request) (*http.Response, error) {
		reply := func(code int, v M) (*http.Response, error) {
			return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(jsonBytes(v)))}, nil
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/headscale/v0/users":
			return reply(200, M{"users": []M{user}})
		case "GET /api/headscale/v0/users/7":
			return reply(200, user)
		case "PATCH /api/headscale/v0/users/7":
			var u M
			if json.NewDecoder(r.Body).Decode(&u) != nil || len(u) != 1 || u["displayName"] == nil {
				t.Fatal("unexpected user fields")
			}
			user["displayName"] = u["displayName"]
			c.writes++
			return reply(200, user)
		case "PATCH /api/headscale/v0/nodes/42":
			var d M
			if r.Header.Get("If-Match") != "\""+gs(c.nodes[2], "revision")+"\"" || json.NewDecoder(r.Body).Decode(&d) != nil || len(d) != 1 || d["name"] == nil {
				t.Fatal("unguarded node change")
			}
			if refuse {
				return reply(412, M{})
			}
			c.nodes[2]["name"] = d["name"]
			c.nodes[2]["revision"] = gs(c.nodes[2], "revision") + "x"
			c.writes++
			return reply(200, c.nodes[2])
		case "GET /api/headscale/v0/api-keys":
			if refuse {
				return reply(403, M{})
			}
			if r.URL.Query().Get("pageToken") == "next" {
				return reply(200, M{"apiKeys": []M{{"id": "3", "state": "revoked", "prefix": "PRIVATE"}}})
			}
			return reply(200, M{"apiKeys": []M{{"id": "1", "state": "valid", "key": "PRIVATE", "expiry": c.now.Add(time.Hour)}, {"id": "2", "state": "valid", "expiry": nil}}, "nextPageToken": "next"})
		case "GET /api/headscale/v0/auth-keys":
			return reply(200, M{"authKeys": []M{{"id": "1", "state": "used", "key": "PRIVATE"}}})
		}
		return c.round(r)
	})
	return c, user, &refuse
}

func TestCareMultiPreservesOldAndBlocksConflict(t *testing.T) {
	c, _, _ := directoryFixture(t)
	c.call("carePreview")
	c.call("careEnable")
	b := careStore(c.q.policyCtx.state)
	// Round-trip a v4 file without new fields.
	old := c.read()
	var legacy M
	if json.Unmarshal(jsonBytes(old), &legacy) != nil {
		t.Fatal("bad fixture")
	}
	delete(legacy, "Slot")
	delete(legacy, "Archives")
	if e := saveAdminPrivate(b, legacy); e != nil {
		t.Fatal(e)
	}
	previous, _ := os.ReadFile(b.path())
	c.q.Action = "carePreview"
	if _, e := c.a.care(c.q, c.now); e != errCareBusy {
		t.Fatal("duplicate accepted", e)
	}
	c.nodes[0]["enabledRoutes"] = []string{"9.9.9.0/24", "1.1.1.1/32"}
	c.q.ID = "43"
	preview := c.call("carePreview")
	if preview["slot"] != 1 {
		t.Fatal("wrong slot")
	}
	second := c.call("careEnable")
	if len(c.call("careView")["jobs"].([]M)) != 2 {
		t.Fatal("missing tasks")
	}
	c.q.Expect = gs(second, "expect")
	c.q.Action = "careStop"
	if _, e := c.a.care(c.q, c.now); e != errAdminConflict {
		t.Fatal("stale or cross-slot cancellation", e)
	}
	c.q.Slot = 1
	c.call("careStop")
	after, _ := os.ReadFile(b.path())
	if !bytes.Equal(previous, after) || c.writes != 0 {
		t.Fatal("legacy record overwritten")
	}
	if !old.conflicts(adminCare{Kind: "window", Server: c.q.Server + ":443"}) {
		t.Fatal("same policy")
	}
	old.Slot = 6
	old.Kind = "window"
	old.Phase = "review"
	if saveAdminPrivate(careSlotStore(c.q.policyCtx.state, 6), old) != nil {
		t.Fatal("extra slot")
	}
	var alert adminCareAlert
	if !alert.due(c.q.policyCtx.state, "owner", c.now) {
		t.Fatal("missing secondary alert")
	}
}
func TestCareArchiveLifecycle(t *testing.T) {
	c, _, _ := directoryFixture(t)
	preview := c.call("archivePreview")
	if c.read().Kind != "" || c.writes != 0 || strings.Contains(string(jsonBytes(preview)), "alice@example.org") {
		t.Fatal("preview exposed backup or persisted it")
	}
	c.call("archiveEnable")
	if c.read().Kind != "archive" || len(c.read().Archives) != 1 {
		t.Fatal("missing first backup")
	}
	b := careStore(c.q.policyCtx.state)
	for i := 1; i < 5; i++ {
		c.tick(c.now.Add(time.Duration(i) * 24 * time.Hour))
	}
	job := c.read()
	if len(job.Archives) != 3 || job.Archives[2].At != c.now.Add(48*time.Hour) {
		t.Fatal("wrong retention")
	}
	c.q.ID = job.Archives[0].digest()
	c.call("careView")
	snapshot := string(jsonBytes(c.call("archiveRead")))
	if strings.Contains(snapshot, "PRIVATE") || !strings.Contains(snapshot, "alice@example.org") || !strings.Contains(snapshot, "enabledRoutes") {
		t.Fatal("wrong export scope")
	}
	raw, e := os.ReadFile(b.path())
	if e != nil || bytes.Contains(raw, []byte("alice")) || bytes.Contains(raw, []byte(c.q.Token)) {
		t.Fatal("plaintext copy")
	}
	c.call("careView")
	c.call("archivePause")
	if c.read().Token != "" || len(c.read().Archives) != 3 {
		t.Fatal("pause did not erase token")
	}
	c.call("archiveResume")
	if c.read().Token == "" {
		t.Fatal("cannot resume")
	}
	c.call("archivePause")
	c.call("archiveErase")
	if c.read().Kind != "" || c.writes != 0 {
		t.Fatal("unexpected mutation")
	}
}
func TestCareArchiveRejectsPartialOrTemporary(t *testing.T) {
	c, _, _ := directoryFixture(t)
	c.call("archivePreview")
	c.nodes[1]["enabledRoutes"] = nil
	c.q.Action = "archiveEnable"
	if _, e := c.a.care(c.q, c.now); e == nil {
		t.Fatal("saved partial data")
	}
	c.nodes[1]["enabledRoutes"] = []string{}
	c.call("archiveEnable")
	if e := saveAdminPrivate(careSlotStore(c.q.policyCtx.state, 2), adminCare{Kind: "window", Slot: 2, Server: c.q.Server, Phase: "open"}); e != nil {
		t.Fatal(e)
	}
	c.tick(c.now.Add(25 * time.Hour))
	if c.read().Phase != "retry" || len(c.read().Archives) != 1 {
		t.Fatal("captured a temporary grant")
	}
}
func TestCareKeyMetadataOnly(t *testing.T) {
	c, _, fail := directoryFixture(t)
	r, e := c.a.keyExpiry(c.now)
	if e != nil || strings.Contains(string(jsonBytes(r)), "PRIVATE") {
		t.Fatal("unfiltered keys", e)
	}
	keys := r["keys"].([]M)
	if len(keys) != 4 || keys[0]["state"] != "soon" || keys[1]["state"] != "unlimited" {
		t.Fatal("lifetimes", keys)
	}
	*fail = true
	r, e = c.a.keyExpiry(c.now)
	if e != nil || !gb(r, "apiUnavailable") || len(r["keys"].([]M)) != 1 {
		t.Fatal("failed to report incomplete scope")
	}
}
func TestCareBatchHistoryUndoAndStaleChecks(t *testing.T) {
	for _, test := range []string{"normal", "partial", "stale", "revision", "expired", "dup", "wrong-session"} {
		t.Run(test, func(t *testing.T) {
			c, user, fail := directoryFixture(t)
			q := c.q
			q.ID = ""
			q.Changes = []adminBatchChange{{Kind: "user", ID: "7", After: "Alice test"}, {Kind: "node", ID: "42", Before: "home", After: "house"}}
			call := func(action string) (M, error) {
				q.Action = action
				raw, e := c.a.batch(q, c.now)
				if e != nil {
					return nil, e
				}
				return raw.(M), nil
			}
			if test == "dup" {
				q.Changes[1].After = "office"
				if _, e := call("batchPreview"); e == nil {
					t.Fatal("collision")
				}
				return
			}
			p, e := call("batchPreview")
			if e != nil || c.writes != 0 {
				t.Fatal("preview", e)
			}
			q.Ticket = gs(p, "ticket")
			switch test {
			case "partial":
				*fail = true
			case "stale":
				user["displayName"] = "interleaved"
			case "expired":
				c.now = c.now.Add(4 * time.Minute)
			case "wrong-session":
				q.policyCtx.session = "different"
			}
			result, e := call("batchCommit")
			if test == "stale" || test == "expired" || test == "wrong-session" {
				if e == nil || c.writes != 0 {
					t.Fatal("unsafe commit")
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			if test == "partial" && result["done"] != 1 || test != "partial" && result["done"] != 2 {
				t.Fatal("wrong prefix", result)
			}
			if _, e := call("batchCommit"); e == nil {
				t.Fatal("replayed ticket")
			}
			q.Changes = nil
			q.Ticket = ""
			hist, e := call("batchHistory")
			if e != nil || len(hist["history"].([]M)) != 1 {
				t.Fatal("history", e)
			}
			q.ID = gs(result, "id")
			if test == "revision" {
				c.nodes[2]["revision"] = "changed"
				if _, e := call("batchUndoPreview"); e == nil {
					t.Fatal("changed revision")
				}
				return
			}
			undo, e := call("batchUndoPreview")
			if e != nil {
				t.Fatal(e)
			}
			q.Ticket = gs(undo, "ticket")
			if _, e := call("batchUndo"); e != nil {
				t.Fatal(e)
			}
			if user["displayName"] != "" || c.nodes[2]["name"] != "home" {
				t.Fatal("wrong rollback")
			}
			if _, e := call("batchUndo"); e == nil {
				t.Fatal("undo replay")
			}
		})
	}
}

func TestCareMixedScheduleSignalsAndBrokenSlot(t *testing.T) {
	c, _, _ := directoryFixture(t)
	c.call("carePreview")
	c.call("careEnable")
	b := careSlotStore(c.q.policyCtx.state, 3)
	if e := saveAdminPrivate(b, adminCare{Kind: "window", Slot: 3, Phase: "open", Server: c.q.Server, Token: "fixture", End: c.now.Add(time.Minute)}); e != nil {
		t.Fatal(e)
	}
	signals := c.q.policyCtx.runtime.alert.signals(c.q.policyCtx.state, c.now, true)
	if signals[0].order != 2 || signals[3].order != 0 || !signals[0].next.Equal(c.now.Add(time.Hour)) || !signals[3].next.Equal(c.now.Add(time.Minute)) {
		t.Fatal("priority or deadlines")
	}
	if e := os.WriteFile(b.path(), []byte("broken"), 0600); e != nil {
		t.Fatal(e)
	}
	s := c.q.policyCtx.runtime.alert.signals(c.q.policyCtx.state, c.now, true)
	if s[3].warning.IsZero() {
		t.Fatal("broken task not visible")
	}
	if !gb(c.call("careView"), "damaged") {
		t.Fatal("failed slot not reported")
	}
	c.q.Action = "archivePreview"
	if _, e := c.a.care(c.q, c.now); e != errPolicyBackup {
		t.Fatal("allowed new plan")
	}
	c.call("careStop")
	if c.read().Kind != "" {
		t.Fatal("healthy task locked")
	}
}
