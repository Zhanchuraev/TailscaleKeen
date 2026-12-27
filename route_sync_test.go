package main

import (
	"net/http"
	"os"
	"slices"
	"testing"
	"time"
)

func TestRouteSyncOwnersOnly(t *testing.T) {
	r, _ := http.NewRequest("POST", "http://router.test/api/route-sync", nil)
	for _, role := range []string{"owner", "admin", "viewer", ""} {
		if (&Session{role: role}).allowed(r) != (role == "owner") {
			t.Fatal("role", role)
		}
	}
	if (fleetExtras{}).allows("route-sync", "wake") {
		t.Fatal("viewer may not access inbox")
	}
}

func TestRouteSyncValidation(t *testing.T) {
	valid := routeFeed{Kind: "url", URL: "https://example.org/feed.txt", Names: []string{"News"}, Hours: 1}
	if !valid.valid("123") {
		t.Fatal("public feed rejected")
	}
	other := valid
	other.URL = "https://example.org/another.txt"
	if other.id() == valid.id() {
		t.Fatal("different URLs share inbox slot")
	}
	for _, bad := range []string{"http://example.org", "https://localhost/a", "https://[::1]/a", "https://10.0.0.1/", "https://100.64.10.1/", "https://169.254.169.254/", "https://user:secret@example.org", "https://example.org/admin?key=a", "https://example.org:8092/"} {
		f := valid
		f.URL = bad
		if f.valid("123") {
			t.Error("allowed non-public or authenticated URL", bad)
		}
	}
	rows, e := parseRouteText([]byte("\uFEFF# comment\r\nDocs.Example.Org\n8.8.8.8\n8.8.8.8/32\n1.1.1.0/24\n2606:4700::/32\n"))
	if e != nil || !slices.Equal(rows, []string{"docs.example.org", "8.8.8.8/32", "1.1.1.0/24", "2606:4700::/32"}) {
		t.Fatal(rows, e)
	}
	for _, bad := range []string{"", "host.test\n192.168.10.10", "8.8.8.8/24", "0.0.0.0/0", "*.example.org", "example.org\n\xff", "<html>"} {
		if _, e := parseRouteText([]byte(bad)); e == nil {
			t.Error("malformed feed accepted", bad)
		}
	}
	peer := routeFeed{Kind: "pull", Peer: "123", Names: []string{"a", "b"}}
	if peer.valid("123") || !peer.valid("9") {
		t.Fatal("self grant")
	}
	peer.Hours = 4
	if peer.valid("9") {
		t.Fatal("unsupported schedule")
	}
}

func TestRouteSyncScopedExchange(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	acl := fleetAccess{lanPeerRealm(snap), []fleetGrant{{ID: "node9", Role: "admin"}}}
	if err := writeJSON(s.fleetPath(acl.Realm), acl); err != nil {
		t.Fatal(err)
	}
	lists := []routeCopy{{"Office", []string{"example.org", "8.8.8.0/24"}}, {"Video", []string{"1.1.1.1/32"}}}
	names := []string{"Office", "Video"}
	msg := M{"action": "stage", "names": names, "lists": lists}
	if _, e := s.acceptRouteExchange(snap, "node9", msg); e == nil {
		t.Fatal("management alone must not grant access")
	}
	view := func() M {
		v, e := s.routeSync(t.Context(), M{"op": "view"})
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	before := view()
	grant := M{"op": "access", "allow": []string{"node9"}, "revision": before["revision"], "confirm": true}
	if _, err := s.routeSync(t.Context(), grant); err != nil {
		t.Fatal(err)
	}
	if _, err := s.routeSync(t.Context(), grant); err == nil {
		t.Fatal("stale revision accepted")
	}
	if _, err := s.acceptRouteExchange(snap, "other", msg); err == nil {
		t.Fatal("wrong node accepted")
	}
	if _, err := s.acceptRouteExchange(snap, "node9", M{"action": "stage", "names": names, "lists": []M{{"name": "Office", "enabled": true, "entries": []string{"example.org"}}}}); err == nil {
		t.Fatal("extra fields accepted")
	}
	if _, err := s.acceptRouteExchange(snap, "node9", msg); err != nil {
		t.Fatal(err)
	}
	book, e := s.readRouteBook(snap)
	if e != nil || len(book.Drafts) != 1 {
		t.Fatal("missing inbox", e)
	}
	for _, d := range book.Drafts {
		if !netEqual(d.Lists, lists) || d.Spec.Kind != "inbox" || d.Spec.Hours != 0 {
			t.Fatal("incorrect draft")
		}
	}
	if _, e := os.Stat(s.publicPath(snap)); !os.IsNotExist(e) {
		t.Fatal("changed published catalogue")
	}
	acl.Grants[0].Role = "wake"
	if err := writeJSON(s.fleetPath(acl.Realm), acl); err != nil {
		t.Fatal(err)
	}
	if _, err := s.acceptRouteExchange(snap, "node9", msg); err == nil {
		t.Fatal("revoked admin accepted")
	}
	if len(strList(view()["allow"])) > 0 {
		t.Fatal("still authorized")
	}
	acl.Grants[0].Role = "admin"
	if err := writeJSON(s.fleetPath(acl.Realm), acl); err != nil {
		t.Fatal(err)
	}
	if _, err := s.acceptRouteExchange(snap, "node9", msg); err == nil {
		t.Fatal("old opt-in revived after regrant")
	}
}

func TestRouteSyncPreviewAndRefresh(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	names := []string{"Home"}
	c := M{"realm": lanPeerRealm(snap), "owned": []string{}, "enabled": false, "entries": []string{}, "catalog": []M{
		{"name": "Home", "kind": "list", "entries": []string{"8.8.8.0/24"}, "policy": "system", "enabled": false},
	}}
	if e := writeJSON(s.publicPath(snap), c); e != nil {
		t.Fatal(e)
	}
	before := readJSON(s.publicPath(snap))
	v, e := s.routeSync(t.Context(), M{"op": "view"})
	if e != nil {
		t.Fatal(e)
	}
	spec := routeFeed{Kind: "push", Peer: "node9", Names: names, Hours: 1}
	p := M{"op": "preview", "spec": spec, "revision": v["revision"]}
	preview, e := s.routeSync(t.Context(), p)
	if e != nil || !serviceScopeRE.MatchString(gs(preview, "receipt")) {
		t.Fatal(preview, e)
	}
	b, e := s.readRouteBook(snap)
	if e != nil || len(b.Drafts) != 0 {
		t.Fatal("preview was not read only")
	}
	p["op"], p["receipt"], p["confirm"] = "save", policyRevision(M{"bad": true}), true
	if _, e = s.routeSync(t.Context(), p); e == nil || e.Error() != publicStale {
		t.Fatal("stale receipt", e)
	}
	// Removed list: the worker records a failure but never silently sends a substitute.
	spec.Names = []string{"Gone"}
	key := spec.id()
	b.Drafts[key] = routeDraft{Spec: spec, Lists: []routeCopy{{"Gone", []string{"example.org"}}}, Changed: 100}
	if e := s.writeRouteBook(snap, b); e != nil {
		t.Fatal(e)
	}
	due := map[string]time.Time{}
	s.checkRouteSync(t.Context(), time.Unix(110, 0), due)
	if len(due) != 0 {
		t.Fatal("ran early")
	}
	s.checkRouteSync(t.Context(), time.Unix(4000, 0), due)
	book, err := s.readRouteBook(snap)
	if err != nil || !book.Drafts[key].Failed || !netEqual(book.Drafts[key].Lists, b.Drafts[key].Lists) || !netEqual(before, readJSON(s.publicPath(snap))) {
		t.Fatal("lost prior payload", err)
	}
}

func TestRouteSyncDynamicGroup(t *testing.T) {
	const ip = "192.168.1.5"
	g := modelGroup("Home", "subnet", "192.168.1.0/24")
	c := modelLAN()
	if e := lanGroups(c, []M{g}); e != nil {
		t.Fatal(e)
	}
	if lanMatchedGroup([]M{g}, modelMACA, ip) == nil || lanMatchedGroup([]M{g}, modelMACA, "192.168.2.1") != nil {
		t.Fatal("wrong membership")
	}
	for _, bad := range []string{"192.168.1.5/24", "10.0.0.0/8", "8.8.8.0/24"} {
		g["members"] = []string{bad}
		if e := lanGroups(c, []M{g}); e == nil {
			t.Fatal("accepted", bad)
		}
	}
}
