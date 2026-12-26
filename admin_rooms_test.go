package main

import (
	"strings"
	"testing"
)

const roomDraft = adminRoomHeader + `{"groups":["A","B"],"peers":[{"id":"42","ips":["100.64.1.1","fd7a:115c:a1e0::abcd"],"room":0},{"id":"43","ips":["100.64.1.2"],"room":1},{"id":"44","ips":["100.64.1.3"],"room":-1}],"allow":[[1],[]]}
{
 "groups": {"group:office":["alice@example.org"]},
 "grants":[
  {"src":["100.64.1.1/32","fd7a:115c:a1e0::abcd/128"],"dst":["100.64.1.1/32","fd7a:115c:a1e0::abcd/128","100.64.1.2/32"],"ip":["*"]},
  {"src":["100.64.1.2/32"],"dst":["100.64.1.2/32"],"ip":["*"]}
 ]
}`

func roomFixture(t *testing.T) *policyAPIFixture {
	f := newPolicyAPIFixture(t)
	f.q.Policy, f.q.Revision = roomDraft, f.revision
	f.roomNodes = []M{
		{"id": "43", "addresses": []string{"100.64.1.2"}},
		{"id": "44", "addresses": []string{"100.64.1.3"}},
		{"id": "42", "addresses": []string{"fd7a:115c:a1e0::abcd", "100.64.1.1"}},
	}
	return f
}

func TestAdminRoomsReviewApplyRestore(t *testing.T) {
	f := roomFixture(t)
	f.q.Ticket = gs(f.must(t, "checkPolicy"), "ticket")
	if f.calls != "GDN" || f.puts != 0 || f.q.Ticket == "" {
		t.Fatal("missing roster preflight", f.calls)
	}
	if !gb(f.must(t, "applyPolicy"), "ok") || f.calls != "GDNWG" || f.policy != roomDraft || f.puts != 1 {
		t.Fatal("missing roster recheck or readback", f.calls)
	}
	f.q.Policy, f.q.Ticket, f.q.Revision = "", "", f.revision
	if f.must(t, "getPolicyBackup")["policy"] != policyAPIOld {
		t.Fatal("missing original policy")
	}
	f.review(t, policyAPIOld)
	f.apply(t)
	if f.policy != policyAPIOld {
		t.Fatal("could not restore policy")
	}
}

func TestAdminRoomsTransformedOnDryRun(t *testing.T) {
	f := roomFixture(t)
	f.transformRoomComment = true
	if _, err := f.call(t, "checkPolicy"); err != errRoomCheck || f.calls != "GD" || f.puts != 0 {
		t.Fatal("controller removed the marker without blocking save", err, f.calls)
	}
}

func TestAdminRoomsRejectStaleMembers(t *testing.T) {
	for _, mutate := range []func(*policyAPIFixture){
		func(f *policyAPIFixture) { f.roomNodes[0]["id"] = "99" },
		func(f *policyAPIFixture) { f.roomNodes[1]["addresses"] = []string{"100.64.1.4"} },
		func(f *policyAPIFixture) { f.roomNodes = f.roomNodes[:2] },
		func(f *policyAPIFixture) {
			f.roomNodes = append(f.roomNodes, M{"id": "45", "addresses": []string{"100.64.1.4"}})
		},
	} {
		f := roomFixture(t)
		f.q.Ticket = gs(f.must(t, "checkPolicy"), "ticket")
		mutate(f)
		if _, err := f.call(t, "applyPolicy"); err != errRoomRoster || f.puts != 0 || f.calls != "GDN" {
			t.Fatal("applied stale assignment", err, f.calls)
		}
	}
}

func TestAdminRoomsStrictHostGrants(t *testing.T) {
	for _, pair := range [][2]string{
		{`"B"`, `"a"`}, {`"room":1`, `"room":-1`}, {`"id":"43"`, `"id":"42"`},
		{`"id":"43"`, `"id":"-1"`}, {`"allow":[[1],[]]`, `"allow":[[1],[0]]`},
		{`"grants":`, `"acls":[],"grants":`}, {`"grants":`, `"ssh":[],"grants":`},
		{`"grants":`, `"grants":[],"grants":`},
		{`"ip":["*"]`, `"ip":["*"],"via":["tag:r"]`},
		{`/32`, `/24`}, {`/128`, `/64`}, {`"100.64.1.3"`, `"100.64.1.1"`},
	} {
		if _, err := readAdminRooms(strings.Replace(roomDraft, pair[0], pair[1], 1)); err != errRoomPolicy {
			t.Errorf("accepted modified room model %v", pair)
		}
	}
}
