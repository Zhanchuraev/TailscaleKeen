package main

import (
	"bytes"
	"context"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
)

type storeTestPair map[string][]byte

func (v storeTestPair) get(k string) ([]byte, error) { return v[k], nil }
func (v storeTestPair) list() ([]string, error)      { panic("not a list operation") }
func (v storeTestPair) put(string, []byte) error     { panic("must not update external archives") }
func (v storeTestPair) close()                       {}

func TestStoreCompareDifferentPasswords(t *testing.T) {
	first, second := storeTestFile, strings.Replace(storeTestFile, "120000", "130000", 1)
	passA, passB := "testing first archive", "testing second archive"
	store := storeTestPair{}
	var err error
	store[first], err = storeSeal(passA, first, storeItem(M{"hostname": "after", "routes": []string{"10.12.0.0/24"}}, 1, true))
	if err != nil {
		t.Fatal(err)
	}
	store[second], err = storeSeal(passB, second, M{"schema": 1, "settings": M{"hostname": "before", "routes": []string{"10.12.0.0/24"}}})
	if err != nil {
		t.Fatal(err)
	}
	s := NewService(t.TempDir())
	q := M{"op": "compare", "file": first, "other": second, "passphrase": passA, "other_passphrase": passB}
	reply, err := s.storeOperation(t.Context(), store, q)
	if err != nil || !netEqual(reply["changes"], []M{{"name": "hostname", "before": "before", "after": "after"}}) {
		t.Fatal(reply, err)
	}
	if bytes.Contains(jsonBytes(reply), []byte("testing")) {
		t.Fatal("password exposed")
	}
	q["op"], q["confirmed"] = "import", true
	if _, err = s.storeOperation(t.Context(), store, q); err == nil || err.Error() != storeMergeRequired {
		t.Fatal("unsafe blind import", err)
	}
}

func TestStorePartialRoutesRequireNewReader(t *testing.T) {
	if storeItem(M{"routes": []string{}}, 1, false)["schema"] != 1 || storeItem(M{"accept_dns": true}, 1, true)["schema"] != 1 {
		t.Fatal("ordinary or legacy snapshots lost compatibility")
	}
	const pass = "archive test secret"
	partial := storeItem(M{"routes": []string{}}, 1, true)
	if partial["schema"] != 2 {
		t.Fatal("empty partial list must never reach old restore")
	}
	buf, err := storeSeal(pass, storeTestFile, partial)
	if err != nil {
		t.Fatal(err)
	}
	item, err := storeOpen(pass, storeTestFile, buf)
	if err != nil || item["schema"] != float64(2) || !gb(item, "remote") {
		t.Fatal("schema 2 round trip", err)
	}
	for _, bad := range []M{
		{"schema": float64(2), "settings": M{"routes": []any{}}},
		{"schema": float64(2), "remote": false, "settings": M{"routes": []any{}}},
		{"schema": float64(2), "remote": true, "settings": M{"accept_dns": true}},
		{"schema": float64(2), "remote": true, "settings": M{"routes": []any{"8.8.8.8/32"}}},
		{"schema": float64(1), "remote": true, "settings": M{"routes": []any{}}},
	} {
		if storeSchemaValid(bad) {
			t.Fatal("accepted inconsistent route metadata", bad)
		}
	}
}

func TestStoreRemoteNegotiation(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	realm := lanPeerRealm(snap)
	ask := func(role string, negotiate bool) fleetReply {
		t.Helper()
		if err := writeJSON(s.fleetPath(realm), fleetAccess{realm, []fleetGrant{{ID: "node9", Role: role}}}); err != nil {
			t.Fatal(err)
		}
		q := fleetRequest{Protocol: fleetProtocol, Source: "node9", Target: "123", Op: "control", Nonce: randHex(16), Control: &fleetControlCommand{Step: "read"}}
		ctx := t.Context()
		if negotiate {
			ctx = context.WithValue(ctx, storeSourceKey{}, true)
		}
		res := s.answerFleet(ctx, q, netip.MustParseAddrPort("100.65.0.18:43001"), netip.MustParseAddrPort("100.65.0.17:8092"), func(context.Context, string) string { return "node9" })
		var reply fleetReply
		if !catalogDecode(bytes.NewReader(res.body), fleetMaxReply, &reply) || !reply.valid(q) {
			t.Fatal("invalid reply", res.status)
		}
		return reply
	}
	if ask("view", true).Control != nil {
		t.Fatal("viewer may not export settings")
	}
	if v := ask("admin", false).Control; v == nil || v.Portable != nil {
		t.Fatal("changed legacy read")
	}
	v := ask("admin", true).Control
	if v == nil || !validPortableExtras(v.Portable) {
		t.Fatal("missing export extension", v)
	}
	v.Network["routes"] = []any{"192.168.3.0/24"}
	v.Network["routes_locked"] = false
	extra := portableExtras(M{"prefs": M{"ControlURL": "sensitive", "Hostname": "Branch", "NetfilterMode": float64(1), "RunSSH": true, "AuthKey": "sensitive", "ExitNodeID": "node9"}})
	view := M{"network": v.Network, "portable": extra}
	data, err := remoteStoreSettings(view)
	if err != nil || len(data) != 10 || !gb(data, "ssh") || data["hostname"] != "Branch" || data["netfilter"] != "nodivert" || !netEqual(data["routes"], v.Network["routes"]) || bytes.Contains(jsonBytes(data), []byte("sensitive")) || !backupSettingsValid(data) {
		t.Fatal("invalid export", data, err)
	}
	v.Network["routes_locked"] = true
	if data, err = remoteStoreSettings(view); err != nil || data["routes"] != nil {
		t.Fatal("locked routes included")
	}
	extra["exit_node"] = "node9"
	if _, err = remoteStoreSettings(view); err == nil {
		t.Fatal("out-of-scope field accepted")
	}
	delete(view, "portable")
	if data, err = remoteStoreSettings(view); err != nil || len(data) != 4 {
		t.Fatal("legacy fallback", err)
	}
	view["pending"] = &fleetTrialStatus{}
	if _, err = remoteStoreSettings(view); err == nil {
		t.Fatal("pending trial accepted")
	}
}

func TestStoreTransferMerge(t *testing.T) {
	snap := M{"self": M{"ID": "target"}, "prefs": M{"AdvertiseRoutes": []any{"192.168.1.0/24", "8.8.8.8/32", "0.0.0.0/0", "::/0"}}}
	item := M{"settings": M{"routes": []any{"192.168.1.0/24", "192.168.2.0/24", "9.9.9.9/32"}, "hostname": "new", "accept_dns": true}}
	view, want := transferPreview(snap, item)
	if view["skipped"] != 1 || gb(view, "conflict") || !netEqual(want["routes"], []string{"192.168.1.0/24", "192.168.2.0/24", "8.8.8.8/32"}) {
		t.Fatal(view, want)
	}
	q := M{"revision": view["revision"], "fields": []string{"accept_dns"}, "confirmed": true}
	if out, e := transferSelection(q, view, want); e != nil || len(out) != 1 || !gb(out, "accept_dns") {
		t.Fatal("wrong selection", out, e)
	}
	for _, bad := range [][]string{{}, {"hostname", "hostname"}, {"exit_node"}} {
		q["fields"] = bad
		if _, e := transferSelection(q, view, want); e == nil {
			t.Fatal("bad selection", bad)
		}
	}
	q["fields"] = []string{"routes"}
	gm(snap, "self")["ID"] = "other"
	newView, _ := transferPreview(snap, item)
	if _, e := transferSelection(q, newView, want); e == nil {
		t.Fatal("changed destination")
	}
	gm(item, "settings")["routes"] = []any{"192.168.1.0/25"}
	if view, want = transferPreview(snap, item); !gb(view, "conflict") || want["routes"] != nil || want["hostname"] != "new" {
		t.Fatal("overlap was not isolated")
	}
}

func TestStoreTransferPrepare(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	item := M{"schema": float64(1), "settings": M{"accept_dns": true, "ssh": true}}
	q := M{"op": "transfer"}
	view, err := s.storeTransfer(t.Context(), q, item)
	if err != nil || len(s.backups()) != 0 || !gb(view, "verified") {
		t.Fatal("preview mutated state", err)
	}
	q = M{"op": "prepare", "fields": []any{"accept_dns"}, "revision": view["revision"]}
	if _, err = s.storeTransfer(t.Context(), q, item); err == nil || len(s.backups()) > 0 {
		t.Fatal("accepted without consent")
	}
	q["confirmed"] = true
	result, err := s.storeTransfer(t.Context(), q, item)
	if err != nil || len(s.backups()) != 2 {
		t.Fatal("prepare", err)
	}
	safety, err := s.getBackup(gs(result, "safety"))
	if err != nil || !netEqual(safety["settings"], backupPreferences(snap)) {
		t.Fatal("safety copy", err)
	}
	prepared, err := s.getBackup(gs(result, "backup"))
	if err != nil || !netEqual(prepared["settings"], M{"accept_dns": true}) {
		t.Fatal("unselected settings included", err)
	}
	body := M{"action": "restore", "params": M{"backup": result["backup"]}}
	if _, err = s.plan(body); err != nil {
		t.Fatal("restore preview", err)
	}
	prepared["prepared_for"] = "changed"
	if err = writeJSON(filepath.Join(s.state, "backups", gs(result, "backup")+".json"), prepared); err != nil {
		t.Fatal(err)
	}
	if _, err = s.plan(body); err == nil {
		t.Fatal("reused prepared backup after destination changed")
	}
}
