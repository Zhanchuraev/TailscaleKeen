package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// All paths stay inside the fake transport, including background jobs.
type careTest struct {
	t               *testing.T
	q               adminRequest
	a               *adminAPI
	now             time.Time
	policy, rev     string
	nodes           []M
	writes          int
	serverDate      string
	wantEphemeral   bool
	ignoreEphemeral bool
}

func newCareTest(t *testing.T) *careTest {
	f := roomFixture(t)
	c := &careTest{t: t, now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), policy: policyAPIOld, rev: f.revision, q: f.q, nodes: f.roomNodes}
	c.q.Policy = ""
	c.q.ID = "42"
	c.q.ownerName = "fixture"
	c.q.ownerRevision = "owner-rev"
	c.a = &adminAPI{client: &http.Client{Transport: adminTestRoundTrip(c.round)}, base: c.q.Server + "/api/headscale/v0", ctx: t.Context(), remaining: adminMaxBytes, token: c.q.Token}
	for _, n := range c.nodes {
		n["advertisedRoutes"] = []string{}
		n["enabledRoutes"] = []string{}
		n["revision"] = "revision"
		n["name"] = "device"
		n["created"] = "2026-01-01T00:00:00Z"
		n["approved"] = true
		n["connectedToControl"] = true
	}
	c.nodes[0]["enabledRoutes"] = []string{"9.9.9.0/24"}
	c.nodes[1]["advertisedRoutes"] = []string{"8.8.4.4/32"}
	c.nodes[2]["enabledRoutes"] = []string{"8.8.8.8/32", "9.9.9.9/32", "8.8.4.4/32", "192.168.3.8/32", "100.64.1.1/32", "10.0.0.0/8", "0.0.0.0/0", "::/0", "2606:4700:4700::1111/128"}
	return c
}
func (c *careTest) round(r *http.Request) (*http.Response, error) {
	t := c.t
	header := http.Header{}
	if c.serverDate != "" {
		header.Set("Date", c.serverDate)
	}
	reply := func(v M) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: header, Body: io.NopCloser(bytes.NewReader(jsonBytes(v)))}, nil
	}
	check := func(rev string) {
		if r.Header.Get("If-Match") != "\""+rev+"\"" {
			t.Fatal("unguarded write")
		}
	}
	if r.Header.Get("Authorization") != "Bearer "+c.q.Token {
		t.Fatal("unexpected auth")
	}
	switch r.Method + " " + r.URL.Path {
	case "GET " + policyAPIPath:
		header.Set("ETag", "\""+c.rev+"\"")
		return reply(M{"mode": "database", "policy": c.policy})
	case "PUT " + policyAPIPath:
		check(c.rev)
		var data struct{ Policy string }
		if json.NewDecoder(r.Body).Decode(&data) != nil {
			t.Fatal("missing policy")
		}
		if r.URL.Query().Get("dryRun") != "true" {
			c.policy = data.Policy
			c.writes++
			if c.rev == policyAPIRev {
				c.rev = policyAPINext
			} else {
				c.rev = policyAPIRev
			}
			header.Set("ETag", "\""+c.rev+"\"")
		}
		return reply(M{"mode": "database", "policy": data.Policy})
	case "GET /api/headscale/v0/nodes":
		return reply(M{"nodes": c.nodes})
	case "GET /api/headscale/v0/nodes/42":
		return reply(c.nodes[2])
	case "PUT /api/headscale/v0/nodes/42/routes":
		check("revision")
		var in struct{ Routes []string }
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Routes == nil {
			t.Fatal("missing route replacement")
		}
		saved := c.read()
		if saved.Token != "" || saved.Phase != "review" && saved.Phase != "done" || len(saved.Before) == 0 {
			t.Fatal("no recovery copy before PUT")
		}
		c.nodes[2]["enabledRoutes"] = in.Routes
		c.writes++
		return reply(M{})
	case "GET /api/headscale/v0/users/7":
		return reply(M{"id": "7", "name": "alice", "provider": "local"})
	case "POST /api/headscale/v0/auth-keys":
		var in M
		if json.NewDecoder(r.Body).Decode(&in) != nil || in["userId"] != "7" || in["reusable"] != false || in["preapproved"] != false || in["ephemeral"] != c.wantEphemeral || in["expiry"] == nil || in["tags"] != nil {
			t.Fatal("unsafe invitation")
		}
		c.writes++
		in["owner"] = M{"user": M{"id": "7"}}
		if c.ignoreEphemeral {
			in["ephemeral"] = false
		}
		in["key"] = "hskey-auth-demo"
		in["id"] = "99"
		return reply(in)
	case "DELETE /api/headscale/v0/auth-keys/99":
		c.writes++
		return reply(M{})
	}
	t.Fatal("unexpected method or path", r.Method, r.URL.Path)
	return nil, nil
}
func (c *careTest) read() adminCare {
	job, e := readAdminPrivate[adminCare](careStore(c.q.policyCtx.state))
	if e != nil {
		c.t.Fatal(e)
	}
	return job
}
func (c *careTest) call(action string) M {
	c.t.Helper()
	c.q.Action = action
	result, e := c.a.care(c.q, c.now)
	if e != nil {
		c.t.Fatal(action, e)
	}
	m := result.(M)
	if strings.Contains(string(jsonBytes(m)), c.q.Token) {
		c.t.Fatal("token leak")
	}
	c.q.Expect = gs(m, "expect")
	return m
}
func (c *careTest) tick(now time.Time) {
	c.a.remaining = adminMaxBytes
	c.a.advanceCare(c.q.policyCtx, careStore(c.q.policyCtx.state), c.read(), now)
}
func TestCareApprovalLifecycle(t *testing.T) {
	c := newCareTest(t)
	preview := c.call("carePreview")
	if !slices.Equal(preview["removed"].([]string), []string{"8.8.8.8/32"}) || c.writes != 0 || c.read().Kind != "" {
		t.Fatal("scope or preview")
	}
	c.call("careEnable")
	raw, e := os.ReadFile(careStore(c.q.policyCtx.state).path())
	if e != nil || bytes.Contains(raw, []byte(c.q.Token)) || bytes.Contains(raw, []byte("8.8.8.8")) {
		t.Fatal("plaintext job")
	}
	for hour := 1; hour <= 168; hour++ {
		if c.writes != 0 {
			t.Fatal("premature cleanup")
		}
		c.tick(c.now.Add(time.Duration(hour) * time.Hour))
	}
	if c.writes != 1 || c.read().Phase != "done" || len(c.nodes[2]["enabledRoutes"].([]string)) != 8 {
		t.Fatal("did not preserve other routes")
	}
	c.call("careView")
	c.q.Action = "careRestore"
	if _, e := c.a.care(c.q, c.now); e == nil || c.writes != 1 {
		t.Fatal("restored a withdrawn route")
	}
	c.nodes[2]["advertisedRoutes"] = []string{"8.8.8.8/32"}
	c.call("careRestore")
	if c.writes != 2 || c.read().Kind != "" || len(c.nodes[2]["enabledRoutes"].([]string)) != 9 {
		t.Fatal("restore failed")
	}
}
func TestCareRejectsStalePreviewAndFinalNodeChange(t *testing.T) {
	c := newCareTest(t)
	c.call("carePreview")
	c.q.Action = "careEnable"
	c.nodes[2]["name"] = "renamed"
	if _, e := c.a.care(c.q, c.now); e != errAdminConflict || c.read().Kind != "" {
		t.Fatal("enabled a changed plan", e)
	}
	job, d, e := c.a.careSnapshot("42", false)
	if e != nil {
		t.Fatal(e)
	}
	c.nodes[2]["connectedToControl"] = false
	e = c.a.update(adminRequest{Action: "revokeUnused", ID: d.ID, Revision: d.Revision, PreviousName: d.Name, Previous: job.Before, Approved: job.After, careIdentity: job.Identity})
	if e != errAdminConflict || c.writes != 0 {
		t.Fatal("session changed immediately before write", e)
	}
}
func TestCareSafety(t *testing.T) {
	for _, change := range []string{"offline", "gap", "identity", "approval", "new-offer", "policy", "standby", "automatic"} {
		t.Run(change, func(t *testing.T) {
			c := newCareTest(t)
			c.call("carePreview")
			c.call("careEnable")
			at := c.now.Add(time.Hour)
			switch change {
			case "gap":
				at = at.Add(time.Hour * 4)
			case "offline":
				c.nodes[2]["connectedToControl"] = false
			case "identity":
				c.nodes[2]["addresses"] = []string{"100.64.1.66"}
			case "approval":
				c.nodes[2]["enabledRoutes"] = []string{"8.8.8.8/32"}
			case "new-offer":
				c.nodes[2]["advertisedRoutes"] = []string{"8.8.8.0/24"}
			case "policy":
				c.rev = policyAPINext
			case "standby":
				c.nodes[0]["enabledRoutes"] = []string{"8.8.8.0/24"}
			case "automatic":
				c.policy = `{/*ignored*/"autoApprovers":{"routes":{"8.8.8.0/24":["alice@"],},},}`
			}
			c.tick(at)
			if c.writes != 0 || c.read().Phase != "cancelled" || c.read().Token != "" {
				t.Fatal("unexpected maintenance action")
			}
		})
	}
	for _, s := range []string{`{"autoApprovers":{"routes":{"x":[]}}}`, `{"autoApprovers":{},"autoApprovers":{}}`, `{/*`, `null`} {
		if _, e := careProtected(s); e == nil {
			t.Fatal("ambiguous policy")
		}
	}
}
func TestCareOwnerAndInvite(t *testing.T) {
	c := newCareTest(t)
	q := c.q
	q.ownerName = ""
	q.Action = "invite"
	q.Minutes = 5
	q.PreviousName = "alice"
	q.UserID = "7"
	if _, e := adminProvider(t.Context(), c.a.client, q); e == nil {
		t.Fatal("non-owner")
	}
	q.ownerName = "fixture"
	result, e := adminProvider(t.Context(), c.a.client, q)
	if e != nil || gs(result.(M), "key") != "hskey-auth-demo" {
		t.Fatal("missing invitation", e)
	}
	q.Action = "inviteRevoke"
	q.Expect = gs(result.(M), "expect")
	if _, e = adminProvider(t.Context(), c.a.client, q); e == nil {
		t.Fatal("mismatched id")
	}
	q.ID = "99"
	if _, e = adminProvider(t.Context(), c.a.client, q); e != nil || c.writes != 2 {
		t.Fatal("revocation", e)
	}
}
func TestCareWindow(t *testing.T) {
	for _, test := range []string{"roundtrip", "conflict", "missed", "drift"} {
		t.Run(test, func(t *testing.T) {
			c := newCareTest(t)
			c.policy = roomDraft
			c.q.FromRoom = 1
			c.q.ToRoom = 0
			c.q.Minutes = 15
			start := c.now.Add(time.Hour)
			c.q.StartAt = start.Unix()
			if _, _, e := addRoomWindow(roomDraft, 0, 1); e == nil {
				t.Fatal("existing access")
			}
			c.call("roomPreview")
			c.call("roomSchedule")
			if c.writes != 0 {
				t.Fatal("early grant")
			}
			if test == "missed" {
				c.tick(start.Add(8 * time.Minute))
				if c.writes != 0 || c.read().Phase != "cancelled" {
					t.Fatal("late start")
				}
				return
			}
			if test == "drift" {
				c.nodes[0]["addresses"] = []string{"100.64.1.66"}
				c.tick(start)
				if c.writes != 0 {
					t.Fatal("address drift")
				}
				return
			}
			c.tick(start)
			p, e := readAdminRooms(c.policy)
			if e != nil || p == nil || !slices.Equal(p.Allow[1], []int{0}) || c.writes != 1 || c.read().Phase != "open" {
				t.Fatal("window not activated", e)
			}
			if test == "conflict" {
				c.policy = policyAPINew
			}
			c.tick(start.Add(15 * time.Minute))
			if test == "conflict" {
				if c.writes != 1 || c.read().Phase != "review" || c.policy != policyAPINew {
					t.Fatal("overwrote intervening change")
				}
				return
			}
			if c.policy != roomDraft || c.writes != 2 || c.read().Phase != "closed" || c.read().Token != "" {
				t.Fatal("did not close")
			}
		})
	}
}

func TestCarePersistentOwnerNotice(t *testing.T) {
	c := newCareTest(t)
	var s adminCareAlert
	b := careStore(c.q.policyCtx.state)
	job := adminCare{Kind: "window", Phase: "open", End: c.now.Add(time.Second)}
	if e := saveAdminPrivate(b, job); e != nil {
		t.Fatal(e)
	}
	if s.due(b.state, "owner", c.now) || !s.due(b.state, "owner", job.End) || s.due(b.state, "admin", job.End) || s.due(b.state, "viewer", job.End) {
		t.Fatal("wrong deadline or role")
	}
	for _, phase := range []string{"closing", "review", "closed", "cancelled", "waiting"} {
		job.Phase = phase
		if e := saveAdminPrivate(b, job); e != nil {
			t.Fatal(e)
		}
		c.now = c.now.Add(time.Minute)
		if s.due(b.state, "owner", c.now) != (phase == "review" || phase == "closing") {
			t.Fatal("wrong alert", phase)
		}
	}
}
func TestCareDeadlineQueue(t *testing.T) {
	now := time.Now().UTC()
	var signals [adminCareLimit]adminCareSignal
	var retry [adminCareLimit]time.Time
	for i := range signals {
		signals[i] = adminCareSignal{next: now.Add(-time.Hour), order: 2}
	}
	signals[7] = adminCareSignal{next: now.Add(4 * time.Second), order: 0}
	if i, d := nextCare(signals, retry, now); i != -1 || d != 4*time.Second {
		t.Fatalf("started background work before close %d, %v", i, d)
	}
	if i, _ := nextCare(signals, retry, now.Add(4*time.Second)); i != 7 {
		t.Fatal("missed priority", i)
	}
	for i := range signals {
		signals[i] = adminCareSignal{next: now.Add(-time.Duration(i) * time.Minute), order: 0}
	}
	for i := len(signals) - 1; i >= 0; i-- {
		if slot, _ := nextCare(signals, retry, now); slot != i {
			t.Fatalf("deadline order got %d want %d", slot, i)
		}
		if careCloseBudget(signals, now) != 5*time.Second {
			t.Fatal("queue blocked by one server")
		}
		now = now.Add(6 * time.Second)
		retry[i] = now.Add(30 * time.Second)
	}
}

func TestCareDiscardChecksEffectiveGrant(t *testing.T) {
	c := newCareTest(t)
	c.policy = roomDraft
	c.q.FromRoom, c.q.ToRoom, c.q.Minutes = 1, 0, 15
	start := c.now.Add(time.Hour)
	c.q.StartAt = start.Unix()
	c.call("roomPreview")
	c.call("roomSchedule")
	c.tick(start)
	c.policy += "  \n"
	c.tick(start.Add(15 * time.Minute))
	if c.read().Phase != "review" {
		t.Fatal("expected a changed policy")
	}
	c.call("careView")
	c.q.Action = "careDiscard"
	for _, text := range []string{c.policy, policyAPINew, strings.Replace(roomDraft, "42", "45", 1)} {
		c.policy = text
		if _, e := c.a.care(c.q, c.now); e == nil || c.read().Phase != "review" {
			t.Fatal("discarded with an unresolved or unverifiable grant")
		}
	}
	c.policy = roomDraft + "  \n"
	c.call("careDiscard")
	if c.read().Kind != "" || c.writes != 1 {
		t.Fatal("could not clear the confirmed revocation")
	}
}

func TestCareOptInIPv6(t *testing.T) {
	c := newCareTest(t)
	c.call("carePreview")
	c.q.IncludeIPv6 = true
	c.q.Action = "careEnable"
	if _, e := c.a.care(c.q, c.now); e != errAdminConflict {
		t.Fatal("broadened previous scope", e)
	}
	view := c.call("carePreview")
	if !slices.Contains(view["removed"].([]string), "2606:4700:4700::1111/128") {
		t.Fatal("missing public IPv6 address")
	}
	c.nodes[2]["enabledRoutes"] = append(c.nodes[2]["enabledRoutes"].([]string), "2606:4700:4700::/64", "fd00::1/128", "2001:db8::1/128")
	view = c.call("carePreview")
	if !slices.Equal(view["removed"].([]string), []string{"8.8.8.8/32"}) {
		t.Fatal("overlap, documentation or private route")
	}
}

func TestCarePeriodicFrozenScope(t *testing.T) {
	for _, finish := range []string{"complete", "stop", "changed", "policy", "gap"} {
		t.Run(finish, func(t *testing.T) {
			c := newCareTest(t)
			c.q.IncludeIPv6 = true
			c.q.CareWeeks = 2
			preview := c.call("carePreview")
			if preview["kind"] != "periodic" || preview["weeks"] != 2 {
				t.Fatal("missing periodic review")
			}
			c.q.Action = "careEnable"
			if _, err := c.a.care(c.q, c.now); err == nil {
				t.Fatal("missing consent")
			}
			c.q.CareWeeks = 0
			if _, err := c.a.care(c.q, c.now); err != errAdminConflict {
				t.Fatal("preview not bound to frequency")
			}
			c.q.CareWeeks, c.q.CareConsent = 2, true
			c.call("careEnable")
			for hour := 2; hour <= 168; hour += 2 {
				if c.writes != 0 {
					t.Fatal("early write")
				}
				c.tick(c.now.Add(time.Duration(hour) * time.Hour))
			}
			mid := c.read()
			if mid.Completed != 1 || mid.Token == "" || mid.Phase != "waiting" || c.writes != 1 || len(c.nodes[2]["enabledRoutes"].([]string)) != 8 {
				t.Fatal("first batch")
			}
			c.now = c.now.Add(careDelay)
			switch finish {
			case "complete":
				for hour := 2; hour <= 168; hour += 2 {
					if c.writes != 1 {
						t.Fatal("early second write")
					}
					c.tick(c.now.Add(time.Duration(hour) * time.Hour))
				}
			case "stop":
				c.call("careView")
				c.call("careStop")
			case "changed":
				c.nodes[2]["enabledRoutes"] = append(c.nodes[2]["enabledRoutes"].([]string), "1.1.1.1/32")
				c.tick(c.now.Add(time.Hour))
			case "policy":
				c.rev = policyAPINext
				if c.rev == mid.Policy {
					c.rev = policyAPIRev
				}
				c.tick(c.now.Add(time.Hour))
			case "gap":
				c.tick(c.now.Add(3 * time.Hour))
			}
			job := c.read()
			if job.Token != "" || len(job.Removed) != c.writes || len(job.Before) != 9 || len(job.After) != 9-c.writes {
				t.Fatal("invalid recovery")
			}
			if finish == "complete" {
				if c.writes != 2 || job.Phase != "done" {
					t.Fatal("last batch")
				}
				c.nodes[2]["advertisedRoutes"] = job.Removed
				c.call("careView")
				c.call("careRestore")
				if len(c.nodes[2]["enabledRoutes"].([]string)) != 9 {
					t.Fatal("cumulative recovery")
				}
			} else if c.writes != 1 || job.Phase != "review" {
				t.Fatal("unexpected second batch")
			} else if finish == "stop" {
				c.nodes[2]["advertisedRoutes"] = job.Removed
				c.call("careView")
				c.call("careRestore")
				if len(c.nodes[2]["enabledRoutes"].([]string)) != 9 || c.read().Kind != "" {
					t.Fatal("partial recovery after stop")
				}
			}
		})
	}
}

func TestCarePeriodicScheduleBounds(t *testing.T) {
	c := newCareTest(t)
	c.q.Action = "carePreview"
	for _, weeks := range []int{-1, 1, 2, 3, 4, 8, 9} {
		c.q.CareWeeks = weeks
		if _, err := c.a.care(c.q, c.now); err == nil {
			t.Fatal("too few addresses or unsupported period", weeks)
		}
	}
	if c.read().Kind != "" || c.writes != 0 {
		t.Fatal("preview was persisted")
	}
	for _, weeks := range []int{2, 4, 8} {
		item := adminCare{Kind: "periodic", Weeks: weeks, Removed: make([]string, 19)}
		for step := 1; step <= weeks; step++ {
			if item.progress(step) <= item.progress(step-1) {
				t.Fatal("empty stage")
			}
		}
		if item.progress(weeks) != len(item.Removed) {
			t.Fatal("unreviewed remainder")
		}
	}
}
