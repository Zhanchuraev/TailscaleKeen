package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

const (
	providerTestToken = "fake-api-key-for-tests"
	providerNode      = `{"id":"13","name":"lab","hostname":"Laptop","connectedToControl":true,"addresses":["100.64.0.13"],"enabledRoutes":["10.4.0.0/16"],"advertisedRoutes":["10.4.0.0/16","10.5.0.0/16","0.0.0.0/0","::/0"],"approved":true,"owner":{"user":{"id":"3","name":"Alice"}},"revision":"r4","created":"2026-03-01T10:11:12Z","nodeKey":"PRIVATE","machineKey":"PRIVATE"}`
	providerTSNode    = `{"nodeId":"n123CNTRL","id":"23","name":"lab.example.ts.net.","hostname":"Laptop","user":"bob@example.org","connectedToControl":true,"authorized":true,"keyExpiryDisabled":true,"expires":"2028-01-02T03:04:05Z","tags":["tag:lab"],"nodeKey":"PRIVATE"}`
)

type adminTestRoundTrip func(*http.Request) (*http.Response, error)

func TestAdminApprovalOverlapSeparatesAggregatesFromExactAndExit(t *testing.T) {
	n := adminNode{Expired: true, adminRouteFields: adminRouteFields{
		Advertised: []string{"0.0.0.0/0", "::/0", "10.1.1.0/24", "2001:db8:1::/48"},
		Enabled:    []string{"::/0", "10.1.1.0/24", "10.1.1.9/32", "10.1.0.0/16", "10.2.0.0/16", "2001:db8::/32", "2001:db9::/32", "0.0.0.0/0"},
	}}
	d := n.public(false)
	if !d.Expired || !slices.Equal(d.overlapApprovals(), []int{2, 3, 5}) {
		t.Fatal("expected only non-identical overlapping approvals")
	}
	d.RoutesUnavailable = true
	if d.overlapApprovals() != nil || n.public(true).Expired {
		t.Fatal("incomplete or cloud observations must not use Headscale findings")
	}
}

func (fn adminTestRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

type adminTestReply struct {
	method, uri, body, match string
	code                     int
	data                     string
}

func runAdminMock(t *testing.T, req adminRequest, steps ...adminTestReply) (any, error) {
	t.Helper()
	req.Token = providerTestToken
	if req.Server == "" {
		req.Server = "https://control.example"
		if req.Provider == "tailscale" {
			req.Server = "https://api.tailscale.com"
		}
	}
	var index int
	c := http.Client{Transport: adminTestRoundTrip(func(r *http.Request) (*http.Response, error) {
		if index >= len(steps) {
			t.Fatalf("unexpected call %s", r.Method)
		}
		s := steps[index]
		index++
		if r.Header.Get("Authorization") != "Bearer "+providerTestToken || r.Header.Get("If-Match") != s.match || r.Header.Get("Cookie") != "" {
			t.Errorf("bad headers on call %d", index)
		}
		if r.Method != s.method || r.URL.String() != req.Server+s.uri {
			t.Errorf("call %d got %s %s, expected %s %s", index, r.Method, r.URL.RequestURI(), s.method, s.uri)
		}
		var body []byte
		if r.Body != nil {
			defer r.Body.Close()
			body, _ = io.ReadAll(r.Body)
			if r.Header.Get("Content-Type") != "application/json" {
				t.Error("wrong request content type")
			}
		}
		if string(body) != s.body {
			t.Errorf("call %d got %s, expected %s", index, body, s.body)
		}
		if s.code == 0 {
			return nil, errors.New("PRIVATE")
		}
		h := http.Header{}
		if s.code == 307 {
			h.Set("Location", "https://untrusted.example/")
		}
		return &http.Response{StatusCode: s.code, Header: h, Body: io.NopCloser(strings.NewReader(s.data))}, nil
	})}
	got, err := adminProvider(context.Background(), &c, req)
	if index != len(steps) {
		t.Fatalf("got %d calls, expected %d: %v", index, len(steps), err)
	}
	raw, marshalErr := json.Marshal(got)
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}
	for _, secret := range []string{"PRIVATE", providerTestToken, "hskey-authreq-"} {
		if strings.Contains(string(raw), secret) || err != nil && strings.Contains(err.Error(), secret) {
			t.Error("exposed credentials or raw response")
		}
	}
	return got, err
}

func TestAdminProviderHeadscaleV0(t *testing.T) {
	base := "/api/headscale/v0"
	got, err := runAdminMock(t, adminRequest{Provider: "headscale", Action: "list"},
		adminTestReply{"GET", base + "/nodes?pageSize=200", "", "", 200, `{"nodes":[` + providerNode + `],"nextPageToken":"a+?&/#"}`},
		adminTestReply{"GET", base + "/nodes?pageSize=200&pageToken=a%2B%3F%26%2F%23", "", "", 200, `{"nodes":[{"id":"14","owner":{"tags":["tag:desktop"],"user":null},"addresses":[],"enabledRoutes":[],"advertisedRoutes":[],"approved":false}]}`},
		adminTestReply{"GET", base + "/users?pageSize=200", "", "", 200, `{"users":[{"id":"3","name":"Alice","loginName":"alice@example.org"}],"nextPageToken":"b"}`},
		adminTestReply{"GET", base + "/users?pageSize=200&pageToken=b", "", "", 200, `{"users":[{"id":"7","loginName":"bob@example.org"}]}`})
	if err != nil {
		t.Fatal(err)
	}
	o := got.(adminOverview)
	if len(o.Users) != 2 || len(o.Devices) != 2 || o.Users[1].Name != "bob@example.org" || o.Users[0].Name != "Alice" || o.Warning != "" {
		t.Fatalf("bad list %+v", o)
	}
	d := o.Devices[0]
	if d.Name != "lab" || d.Hostname != "Laptop" || d.User != "Alice" || !d.Online || len(d.Advertised) != 4 || len(d.Approved) != 1 || len(d.IPs) != 1 || d.Revision != "r4" || d.Authorized == nil || !*d.Authorized {
		t.Errorf("wrong v0 mapping %+v", d)
	}
	raw, _ := json.Marshal(o.Devices[1])
	for _, want := range []string{`"approved":[]`, `"advertised":[]`, `"tags":["tag:desktop"]`, `"authorized":false`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("missing %s in %s", want, raw)
		}
	}
}

func TestAdminProviderTailscaleV2(t *testing.T) {
	req := adminRequest{Provider: "tailscale", Action: "list"}
	got, err := runAdminMock(t, req,
		adminTestReply{"GET", "/api/v2/tailnet/-/devices?fields=all", "", "", 200, `{"devices":[` + providerTSNode + `]}`},
		adminTestReply{"GET", "/api/v2/tailnet/-/users", "", "", 403, "PRIVATE"})
	if err != nil {
		t.Fatal(err)
	}
	o := got.(adminOverview)
	if len(o.Devices) != 1 || o.Warning == "" || len(o.Users) != 0 {
		t.Fatal("device view requires user scope")
	}
	d := o.Devices[0]
	if d.ID != "n123CNTRL" || d.Name != "lab" || d.User != "bob@example.org" || d.Expiry != "" || !d.RoutesUnavailable || !d.Online {
		t.Errorf("wrong TS mapping %+v", d)
	}
	req.Action, req.ID = "getRoutes", d.ID
	got, err = runAdminMock(t, req, adminTestReply{"GET", "/api/v2/device/n123CNTRL/routes", "", "", 200, `{"advertisedRoutes":["::/0"],"enabledRoutes":[]}`})
	if err != nil || len(got.(adminRoutes).Advertised) != 1 {
		t.Errorf("getRoutes %v %v", got, err)
	}
}

func TestAdminProviderHeadscaleWrites(t *testing.T) {
	base := "/api/headscale/v0"
	path := base + "/nodes/13"
	read := adminTestReply{"GET", path, "", "", 200, providerNode}
	allow := false
	for _, tc := range []struct {
		action, path, method, payload string
		status                        int
	}{
		{"routes", "/routes", "PUT", `{"routes":[]}`, 200},
		{"rename", "", "PATCH", `{"name":"new-name"}`, 200},
		{"authorize", "/approval", "PUT", `{"approved":false}`, 200},
		{"delete", "", "DELETE", "", 204},
	} {
		t.Run(tc.action, func(t *testing.T) {
			req := adminRequest{Provider: "headscale", Action: tc.action, ID: "13", Name: "new-name", PreviousName: "lab", Revision: "r4", Authorized: &allow, Previous: []string{"10.4.0.0/16"}, Approved: []string{}}
			_, err := runAdminMock(t, req, read, adminTestReply{tc.method, path + tc.path, tc.payload, `"r4"`, tc.status, ""})
			if err != nil {
				t.Error(err)
			}
		})
	}
	_, err := runAdminMock(t, adminRequest{Provider: "headscale", Action: "createUser", Name: "Alice"},
		adminTestReply{"POST", base + "/users", `{"name":"Alice"}`, "", 201, `{"id":"15"}`})
	if err != nil {
		t.Error(err)
	}
	req := adminRequest{Provider: "headscale", Action: "register", AuthID: "hskey-authreq-aaaaaaaaaaa_1234567890bB", UserID: "3"}
	register := adminTestReply{"POST", base + "/auth-requests/" + req.AuthID + "/register", `{"userId":"3"}`, "", 201, providerNode}
	if _, err := runAdminMock(t, req, register); err != nil {
		t.Error(err)
	}
	register.code = 0
	if _, err := runAdminMock(t, req, register); err != errAdminUnknown {
		t.Error("ambiguous action must be verified before retry")
	}
}

func TestAdminProviderTailscaleWrites(t *testing.T) {
	path := "/api/v2/device/n123CNTRL"
	read := adminTestReply{"GET", path + "?fields=all", "", "", 200, providerTSNode}
	allow := false
	req := adminRequest{Provider: "tailscale", ID: "n123CNTRL", Name: "new-name", PreviousName: "lab", Authorized: &allow}
	for _, tc := range []struct{ action, path, method, payload string }{
		{"rename", "/name", "POST", `{"name":"new-name"}`},
		{"authorize", "/authorized", "POST", `{"authorized":false}`},
		{"delete", "", "DELETE", ""},
	} {
		req.Action = tc.action
		if _, err := runAdminMock(t, req, read, adminTestReply{tc.method, path + tc.path, tc.payload, "", 200, ""}); err != nil {
			t.Error(err)
		}
	}
	req.Action = "routes"
	req.Previous = []string{}
	req.Approved = []string{"0.0.0.0/0", "::/0"}
	check := adminTestReply{"GET", path + "/routes", "", "", 200, `{"advertisedRoutes":["0.0.0.0/0","::/0"],"enabledRoutes":[]}`}
	if _, err := runAdminMock(t, req, read, check, adminTestReply{"POST", path + "/routes", `{"routes":["0.0.0.0/0","::/0"]}`, "", 200, "{}"}); err != nil {
		t.Fatal(err)
	}
	check.data = `{"advertisedRoutes":["0.0.0.0/0","::/0"],"enabledRoutes":["10.1.0.0/16"]}`
	if _, err := runAdminMock(t, req, read, check); err != errAdminConflict {
		t.Fatal("stale routes accepted")
	}
}

func TestAdminProviderValidation(t *testing.T) {
	for _, req := range []adminRequest{
		{Provider: "tailscale", Server: "https://control.example", Action: "list"},
		{Provider: "tailscale", Action: "getRoutes", ID: "../list"},
		{Provider: "headscale", Action: "delete", ID: "13/../14"},
		{Provider: "headscale", Action: "register", AuthID: "hskey-authreq-abc#123", UserID: "3"},
		{Provider: "headscale", Action: "createUser", Name: "user\n"},
		{Provider: "headscale", Server: "http://control.example", Action: "list"},
		{Provider: "headscale", Server: "https://a@control.example", Action: "list"},
		{Provider: "headscale", Server: "https://control.example/other", Action: "list"},
		{Provider: "headscale", Action: "getRoutes", ID: "13"},
		{Provider: "tailscale", Action: "createUser", Name: "Alice"},
		{Provider: "other", Action: "list"},
		{Provider: "headscale", Action: "post"},
	} {
		if _, err := runAdminMock(t, req); err == nil {
			t.Errorf("accepted %q", req.Action)
		}
	}
	path := "/api/headscale/v0/nodes/13"
	read := adminTestReply{"GET", path, "", "", 200, providerNode}
	req := adminRequest{Provider: "headscale", ID: "13", Action: "rename", Name: "node", PreviousName: "lab", Revision: "r3"}
	if _, err := runAdminMock(t, req, read); err != errAdminConflict {
		t.Error("stale revision accepted")
	}
	req.Revision = "r4"
	if _, err := runAdminMock(t, req, read, adminTestReply{"PATCH", path, `{"name":"node"}`, `"r4"`, 412, "PRIVATE"}); err != errAdminConflict {
		t.Error("revision conflict ignored")
	}
	req.PreviousName = "stale"
	if _, err := runAdminMock(t, req, read); err != errAdminConflict {
		t.Error("name conflict ignored")
	}
}

func TestAdminProviderRouteGuards(t *testing.T) {
	r := adminRoutes{Advertised: []string{"0.0.0.0/0", "::/0", "10.5.0.0/16"}, Approved: []string{"10.4.0.0/16", "10.3.0.0/16"}}
	p := slices.Clone(r.Approved)
	slices.Reverse(p)
	for _, bad := range [][]string{nil, {"10.5.0.1/16"}, {"10.5.0.0/16", "10.5.0.0/16"}, {"0.0.0.0/0"}, {"::/0"}, {"1.1.1.1/32"}, {"0.0.0.0/1"}, {"bad"}} {
		if err := r.check(adminRequest{Previous: p, Approved: bad}); err == nil {
			t.Errorf("allowed %v", bad)
		}
	}
	if err := r.check(adminRequest{Previous: p, Approved: []string{"10.4.0.0/16", "10.5.0.0/16"}}); err != nil {
		t.Error(err)
	}
	if err := r.check(adminRequest{Previous: []string{}, Approved: []string{}}); err != errAdminConflict {
		t.Error("stale state")
	}
}

func TestAdminProviderErrors(t *testing.T) {
	path := "/api/headscale/v0/nodes?pageSize=200"
	req := adminRequest{Provider: "headscale", Action: "list"}
	for _, s := range []adminTestReply{
		{"GET", path, "", "", 307, "PRIVATE"},
		{"GET", path, "", "", 400, "PRIVATE"},
		{"GET", path, "", "", 401, "PRIVATE"},
		{"GET", path, "", "", 429, "PRIVATE"},
		{"GET", path, "", "", 500, "PRIVATE"},
		{"GET", path, "", "", 0, ""},
		{"GET", path, "", "", 200, "<html>PRIVATE</html>"},
		{"GET", path, "", "", 200, `{"nodes":[{"id":"1","name":"` + providerTestToken + `"}]}`},
		{"GET", path, "", "", 200, `{"nodes":[{"id":"1"},{"id":"1"}]}`},
		{"GET", path, "", "", 200, `{"unexpected":"PRIVATE"}`},
		{"GET", path, "", "", 200, strings.Repeat("x", adminMaxBytes+1)},
	} {
		if _, err := runAdminMock(t, req, s); err == nil {
			t.Error("did not reject upstream response")
		}
	}
	if _, err := runAdminMock(t, req,
		adminTestReply{"GET", path, "", "", 200, `{"nodes":[],"nextPageToken":"a"}`},
		adminTestReply{"GET", path + "&pageToken=a", "", "", 200, `{"nodes":[],"nextPageToken":"a"}`}); err != errAdminInvalid {
		t.Error("accepted a repeating cursor")
	}
}
