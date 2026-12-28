package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestFleetHubOptIn(t *testing.T) {
	c := hubConfig{Realm: strings.Repeat("e", 64), Self: "n123", Targets: []string{"n456"}, Fields: []string{"snat"}}
	if !c.valid() || c.Auto {
		t.Fatal("default off")
	}
	c.Fields = []string{"exit_node"}
	if c.valid() {
		t.Fatal("cannot switch exit")
	}
	c.Fields = []string{"snat"}
	if hubSettings(M{"prefs": M{}}, c.Fields) != nil || hubSettings(M{"prefs": M{"NoSNAT": "false"}}, c.Fields) != nil || hubSettings(M{"prefs": M{"NoSNAT": false}}, c.Fields)["snat"] != true {
		t.Fatal("missing or non-boolean prefs must not become a baseline")
	}
	c.Targets = []string{"n123"}
	if c.valid() {
		t.Fatal("cannot target self")
	}
	c.Targets = []string{"n456", "n456"}
	if c.valid() {
		t.Fatal("duplicates")
	}
	c.Targets = []string{"n456"}
	if hubMatches(c.Fields, M{"snat": false}, M{}) || hubMatches(c.Fields, M{"snat": true}, M{"snat": false}) {
		t.Fatal("incomplete or drifted settings")
	}
	if !hubMatches(c.Fields, M{"snat": true}, M{"snat": true, "other": true}) {
		t.Fatal("ignore unrelated flags")
	}
	p := &fleetControlResponse{Pending: &fleetTrialStatus{ID: strings.Repeat("a", 32), Action: "settings", Owner: true, Seconds: 99}}
	if !hubPending(p, p.Pending.ID) {
		t.Fatal("valid pending")
	}
	p.Pending.Owner = false
	if hubPending(p, p.Pending.ID) {
		t.Fatal("other administrator")
	}
	var rows []hubNotice
	now := time.Now().Unix()
	for i := range 1060 {
		rows = append(rows, hubNotice{"n456", now - int64(i), "sync_drift", false})
	}
	state := hubRecord{Config: c}
	state.remember(rows, now)
	state.remember(rows, now)
	if len(state.History) != 1024 || state.History[0].At != now {
		t.Fatal("archive bounds")
	}
	state.remember(nil, now+31*86400)
	if len(state.History) != 0 {
		t.Fatal("retention")
	}
}
func TestFleetLocalEntwareObserver(t *testing.T) {
	if (fleetExtras{}).allows("packages", "admin") || (fleetExtras{Packages: true}).allows("packages", "view") {
		t.Fatal("default access")
	}
	if !(fleetExtras{Packages: true}).allows("packages", "admin") || (fleetExtras{}).covers(fleetExtras{Packages: true}) {
		t.Fatal("separate permission")
	}
	b, _ := json.Marshal(fleetExtras{})
	if string(b) != "{}" {
		t.Fatal("legacy")
	}
	items := packageRows("tree - 1.0 - 1.1\nlibc - 2 - 3\ninvalid\n")
	if len(items) != 2 || items[1]["allowed"] != false || items[0]["allowed"] != true {
		t.Fatal("upgradeable")
	}
	p := M{"action": "upgrade", "confirm": true, "name": "tree", "revision": items[0]["revision"]}
	if !hubPackageRequest(p) {
		t.Fatal("catalog")
	}
	for _, name := range []string{"", "libc", "opkg", "openssh", "tailscale", "xray", "-v"} {
		p["name"] = name
		if hubPackageRequest(p) {
			t.Fatal("not an explicit utility")
		}
	}
}
func TestPublicDownloadReplica(t *testing.T) {
	l := publicLink{Size: 5}
	if !replicaAllowed(l) {
		t.Fatal("single file")
	}
	l.Primary.Limit = 1
	if replicaAllowed(l) {
		t.Fatal("quota")
	}
	l.Primary = linkAllowance{}
	l.Guests[0].Name = "guest"
	if replicaAllowed(l) {
		t.Fatal("multiple recipients")
	}
	store := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, _ := r.BasicAuth()
		switch r.Method {
		case "PUT":
			data, _ := io.ReadAll(r.Body)
			if string(data) != "abc" || u != "publisher" || p != "publish" || len(r.Header.Get("X-Replica-Access")) != 64 {
				w.WriteHeader(400)
				return
			}
			w.Header().Set("X-Replica-Until", strconv.FormatInt(time.Now().Unix()+86400, 10))
			w.Header().Set("X-Replica-Digest", fmt.Sprintf("%x", sha256.Sum256(data)))
			w.WriteHeader(201)
		case "HEAD":
			if u != "file" || p != "read" {
				w.WriteHeader(401)
				return
			}
			w.Header().Set("Content-Length", "3")
			w.Header().Set("ETag", fmt.Sprintf("\"%x\"", sha256.Sum256([]byte("abc"))))
			w.WriteHeader(200)
		default:
			w.WriteHeader(405)
		}
	}))
	defer store.Close()
	row := usbCopyReceipt{Base: store.URL, ID: strings.Repeat("a", 48)}
	if !replicateFile(context.Background(), store.Client(), &row, strings.NewReader("abc"), 3, 1, "publish", "read") || !row.Verified {
		t.Fatal("verify")
	}
}
