package main

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func newPeerCare(t *testing.T) *careTest {
	c := newCareTest(t)
	c.policy = roomDraft
	c.q.Pair = &adminPeerPair{From: "43", To: "42", FromIPs: []string{"100.64.1.2"}, ToIPs: []string{"100.64.1.1", "fd7a:115c:a1e0::abcd"}, Protocol: "tcp", Port: 443}
	c.q.Minutes = 5
	c.q.StartAt = c.now.Add(10 * time.Minute).Unix()
	c.q.ClientTime = c.now.Unix()
	c.q.policyCtx.runtime.alert.heartbeat(time.Now())
	c.serverDate = time.Now().UTC().Format(http.TimeFormat)
	return c
}

func TestAdminPeerAccessRestoresExactPolicyAfterRestart(t *testing.T) {
	for _, parent := range []string{roomDraft, `{ /*keep*/ "acls": [], "hosts":{"example": "10.0.0.1"}, }`, `{"acls":[], "grants" : [/* kept */{"src":["tag:old"],"dst":["tag:other"],"ip":["*"]},],}`, `{"grants":[  ]}`} {
		c := newPeerCare(t)
		c.policy = parent
		r := c.call("peerPreview")
		if c.read().Kind != "" || c.writes != 0 || !strings.Contains(gs(r, "name"), "tcp:443") {
			t.Fatal("preview was not scoped")
		}
		c.call("peerSchedule")
		job := c.read()
		if c.writes != 0 || job.Phase != "waiting" || job.Pair == nil || job.Original != parent {
			t.Fatal("armed incorrectly")
		}
		if !strings.Contains(job.Temporary, `{"src":["100.64.1.2/32"],"dst":["100.64.1.1/32","fd7a:115c:a1e0::abcd/128"],"ip":["tcp:443"]}`) {
			t.Fatal("grant was broadened")
		}
		if strings.Contains(parent, "/* kept */") && !strings.Contains(job.Temporary, "/* kept */") {
			t.Fatal("removed comments")
		}
		c.tick(job.Start)
		if c.read().Phase != "open" || c.writes != 1 || c.policy != job.Temporary {
			t.Fatal("did not apply")
		}
		// A new scheduler has only the local sealed record. The original browser
		// is gone. It must still find the deadline and close the window.
		c.q.policyCtx.runtime = &adminPolicyRuntime{}
		sig := c.q.policyCtx.runtime.alert.signals(c.q.policyCtx.state, job.End, true)
		if i, delay := nextCare(sig, [adminCareLimit]time.Time{}, job.End); i != 0 || delay != 0 {
			t.Fatal("revocation not due")
		}
		c.tick(job.End.Add(-time.Second))
		if c.writes != 1 {
			t.Fatal("closed early")
		}
		c.tick(job.End)
		if c.policy != parent || c.read().Phase != "closed" || c.read().Token != "" || c.writes != 2 {
			t.Fatal("did not roll back")
		}
	}
}

func TestAdminPeerWindowGuards(t *testing.T) {
	for _, name := range []string{"same", "ip-drift", "subnet", "wrong-port", "wrong-protocol", "duplicate-ip", "unconfirmed", "expired", "clock", "disabled", "server-clock", "missing-date", "open-policy", "implicit-policy", "duplicate-field", "already-granted"} {
		t.Run(name, func(t *testing.T) {
			c := newPeerCare(t)
			switch name {
			case "same":
				c.q.Pair.To = c.q.Pair.From
			case "ip-drift":
				c.nodes[2]["addresses"] = []string{"100.64.1.22"}
			case "subnet":
				c.q.Pair.FromIPs = []string{"100.64.1.0/24"}
			case "wrong-port":
				c.q.Pair.Port = 0
			case "wrong-protocol":
				c.q.Pair.Protocol = "*"
			case "duplicate-ip":
				c.nodes[1]["addresses"] = []string{"100.64.1.2"}
			case "unconfirmed":
				c.nodes[0]["approved"] = false
			case "expired":
				c.nodes[2]["expired"] = true
			case "clock":
				c.q.ClientTime -= 61
			case "disabled":
				c.q.policyCtx.runtime.alert.heartbeat(time.Time{})
			case "server-clock":
				c.serverDate = time.Now().UTC().Add(-5 * time.Minute).Format(http.TimeFormat)
			case "missing-date":
				c.serverDate = ""
			case "open-policy":
				c.policy = `{"acls":[{"action":"accept","src":["*"],"dst":["*:*"]}]}`
			case "implicit-policy":
				c.policy = `{"groups":{}}`
			case "duplicate-field":
				c.policy = `{"grants":[],"grants":[]}`
			case "already-granted":
				p := c.q.Pair
				p.From, p.To, p.FromIPs, p.ToIPs = p.To, p.From, p.ToIPs, p.FromIPs
			}
			c.q.Action = "peerPreview"
			if _, err := c.a.care(c.q, c.now); err == nil || c.writes != 0 || c.read().Kind != "" {
				t.Fatal("unsafe preview", name)
			}
		})
	}
}

func TestAdminPeerWindowAfterChecks(t *testing.T) {
	c := newPeerCare(t)
	c.call("peerPreview")
	c.q.Pair.Port = 80
	c.q.Action = "peerSchedule"
	if _, err := c.a.care(c.q, c.now); err == nil || c.read().Kind != "" {
		t.Fatal("changed plan")
	}
	c.q.Pair.Port = 443
	c.call("peerSchedule")
	c.nodes[0]["addresses"] = []string{"100.64.1.22"}
	c.tick(c.read().Start)
	if c.writes != 0 || c.read().Phase != "closed" {
		t.Fatal("used stale address")
	}
	c = newPeerCare(t)
	c.call("peerPreview")
	c.call("peerSchedule")
	c.tick(c.read().Start)
	c.policy += " // changed elsewhere"
	c.tick(c.read().End)
	if c.writes != 1 || c.read().Phase != "review" || careGrantRemoved(c.read(), c.policy) {
		t.Fatal("overwrote manual amendment")
	}
	c = newPeerCare(t)
	c.call("peerPreview")
	c.call("peerSchedule")
	c.tick(c.read().Start)
	c.nodes = append(c.nodes, M{"id": "45", "addresses": []string{"100.64.1.4"}})
	c.tick(c.read().End)
	if c.writes != 2 || c.read().Phase != "closed" || c.policy != roomDraft {
		t.Fatal("new unrelated peer blocked revocation")
	}
}

func TestAdminEphemeralInvitation(t *testing.T) {
	c := newCareTest(t)
	c.q.Action, c.q.UserID, c.q.PreviousName, c.q.Minutes = "invite", "7", "alice", 15
	c.wantEphemeral, c.q.Ephemeral = true, true
	result, err := adminProvider(t.Context(), c.a.client, c.q)
	if err != nil || !gb(result.(M), "ephemeral") || c.writes != 1 {
		t.Fatal("ephemeral registration", err)
	}
	c.ignoreEphemeral = true
	if _, err := adminProvider(t.Context(), c.a.client, c.q); err != errAdminUnknown {
		t.Fatal("ignored mode")
	}
}
