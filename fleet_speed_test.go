package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFleetSpeedSession(t *testing.T) {
	a := testPanel(t)
	writeTestJSON(t, a.acc.path, M{"username": "fixture", "password_hash": "fixture"})
	token, session := a.createSession("fixture")
	cookie := &http.Cookie{Name: "ts_panel", Value: token}
	const path = "/api/fleet-speed"
	p := M{"realm": strings.Repeat("a", 64), "source": "node9", "confirm": true}
	if r := panelRequest(a, "POST", path, p, nil, ""); r.Code != 401 {
		t.Fatal("guest", r.Code)
	}
	if r := panelRequest(a, "POST", path, p, cookie, ""); r.Code != 403 {
		t.Fatal("csrf", r.Code)
	}
	for _, bad := range []M{
		{"realm": p["realm"], "source": "node9"},
		{"realm": p["realm"], "source": "node9", "confirm": false},
		{"realm": p["realm"], "source": "node9", "confirm": "true"},
		{"realm": p["realm"], "source": "node9", "confirm": true, "bytes": 42},
		{"realm": p["realm"], "source": "node9", "confirm": true, "url": "http://127.0.0.1"},
		{"realm": p["realm"], "source": "127.0.0.1", "confirm": true},
	} {
		if r := panelRequest(a, "POST", path, bad, cookie, session.csrf); r.Code != 409 {
			t.Fatalf("invalid input %v returned %d", bad, r.Code)
		}
	}
}

func TestFleetSpeedGate(t *testing.T) {
	var g fleetSpeedGate
	now := time.Now()
	if !g.start(now, "one") || g.start(now.Add(2*time.Minute), "two") {
		t.Fatal("concurrent test")
	}
	g.stop()
	if g.start(now.Add(time.Second), "two") || g.start(now.Add(time.Minute), "one") || !g.start(now.Add(time.Minute), "two") {
		t.Fatal("cooldown or replay")
	}
	g.stop()
}

func speedFixtureRequest(t *testing.T, host string) (*http.Request, fleetRequest) {
	t.Helper()
	q := fleetRequest{Protocol: fleetProtocol, Source: "node9", Target: "123", Nonce: randHex(16), Op: "summary"}
	r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, host+fleetSpeedEndpoint, fleetSpeedData())
	if err != nil {
		t.Fatal(err)
	}
	r.ContentLength = fleetSpeedSize
	r.Header.Set("Expect", "100-continue")
	r.Header.Set("Content-Type", fleetSpeedType)
	r.Header.Set("X-TailscaleKeen", q.Protocol)
	r.Header.Set("X-Fleet-Nonce", q.Nonce)
	r.Header.Set("X-Fleet-From", q.Source)
	r.Header.Set("X-Fleet-To", q.Target)
	return r, q
}

func TestFleetSpeedRejectInvalidRequest(t *testing.T) {
	r, _ := speedFixtureRequest(t, "")
	if _, ok := speedPeerRequest(r); !ok {
		t.Fatal("well-formed request")
	}
	for _, change := range []func(*http.Request){
		func(r *http.Request) { r.Method = "GET" },
		func(r *http.Request) { r.ContentLength++ },
		func(r *http.Request) { r.URL.RawQuery = "route=office" },
		func(r *http.Request) { r.Header.Del("Expect") },
		func(r *http.Request) { r.Header.Add("X-Fleet-Nonce", randHex(16)) },
		func(r *http.Request) { r.Header.Set("X-Fleet-To", "node9") },
		func(r *http.Request) { r.Header.Set("X-Forwarded-For", "100.65.0.18") },
		func(r *http.Request) { r.Header.Set("Cookie", "fixture=1") },
		func(r *http.Request) { r.Header.Set("Content-Encoding", "gzip") },
		func(r *http.Request) { r.TransferEncoding = []string{"chunked"} },
	} {
		r, _ := speedFixtureRequest(t, "")
		change(r)
		if _, ok := speedPeerRequest(r); ok {
			t.Fatal("invalid speed request accepted")
		}
	}
}

func TestFleetSpeedPeer(t *testing.T) {
	for _, tc := range []struct {
		name, role, identity string
		revoke               bool
		code                 int
	}{
		{"not connected", "view", "node9", false, 404},
		{"insufficient", "manage", "node9", false, 404},
		{"wrong caller", "admin", "other", false, 404},
		{"revoked during upload", "admin", "node9", true, 404},
		{"valid", "admin", "node9", false, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testPanel(t)
			writeTestJSON(t, a.acc.path, M{"username": "fixture", "password_hash": "fixture"})
			s := a.svc
			snap := shareTestCLI(t, s)
			acl := fleetAccess{lanPeerRealm(snap), []fleetGrant{{ID: "node9", Role: tc.role}}}
			if err := writeJSON(s.fleetPath(acl.Realm), acl); err != nil {
				t.Fatal(err)
			}
			local := &net.TCPAddr{IP: net.ParseIP("100.65.0.17"), Port: fleetPort}
			// Only the socket addresses and LocalAPI lookup are simulated. Exercise
			// real HTTP/1.1 framing, 100 Continue, streaming and connection deadlines.
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.RemoteAddr = "100.65.0.18:5599"
				r.Host = local.String()
				r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, local))
				count := 0
				a.serveFleetSpeed(w, r, func(ctx context.Context, src string) string {
					if src != r.RemoteAddr {
						return ""
					}
					count++
					if tc.revoke && count == 2 {
						if err := writeJSON(s.fleetPath(acl.Realm), fleetAccess{acl.Realm, []fleetGrant{}}); err != nil {
							t.Error(err)
						}
					}
					return tc.identity
				})
			}))
			defer srv.Close()
			tr := &http.Transport{DisableCompression: true, DisableKeepAlives: true, ExpectContinueTimeout: fleetSpeedTimeout}
			defer tr.CloseIdleConnections()
			r, q := speedFixtureRequest(t, srv.URL)
			resp, err := tr.RoundTrip(r)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tc.code {
				t.Fatal("status", resp.StatusCode)
			}
			if tc.code != 200 {
				if resp.Header.Get("X-Fleet-Nonce") != "" {
					t.Fatal("disclosed probe metadata")
				}
				return
			}
			result, err := fleetSpeedResult(t.Context(), q, resp)
			if err != nil || result["bytes"] != int64(fleetSpeedSize) || result["download_us"].(int64) < 1 || result["upload_us"].(int64) < 1 {
				t.Fatal(result, err)
			}
			r, _ = speedFixtureRequest(t, srv.URL)
			busy, err := tr.RoundTrip(r)
			if err != nil {
				t.Fatal(err)
			}
			defer busy.Body.Close()
			if busy.StatusCode != 429 {
				t.Fatal("back-to-back transfer", busy.StatusCode)
			}
		})
	}
}

func TestFleetSpeedRejectInvalidResult(t *testing.T) {
	_, q := speedFixtureRequest(t, "")
	for _, change := range []func(*http.Response){
		func(r *http.Response) { r.StatusCode = 307 },
		func(r *http.Response) { r.ContentLength-- },
		func(r *http.Response) { r.Header.Set("X-Fleet-Upload-US", "0") },
		func(r *http.Response) { r.Header.Set("X-Fleet-Upload-US", "21000000") },
		func(r *http.Response) { r.Header.Set("X-Fleet-Nonce", randHex(16)) },
		func(r *http.Response) { r.Header.Set("X-Fleet-From", "other") },
		func(r *http.Response) { r.Header.Set("X-Fleet-To", "other") },
		func(r *http.Response) { r.Header.Add("X-Fleet-To", q.Source) },
		func(r *http.Response) { r.Header.Set("Content-Encoding", "gzip") },
		func(r *http.Response) { r.Body = io.NopCloser(strings.NewReader("short")) },
	} {
		r := &http.Response{StatusCode: 200, ContentLength: fleetSpeedSize, Body: io.NopCloser(fleetSpeedData()), Header: make(http.Header)}
		r.Header.Set("Content-Type", fleetSpeedType)
		r.Header.Set("X-Fleet-Nonce", q.Nonce)
		r.Header.Set("X-Fleet-From", q.Target)
		r.Header.Set("X-Fleet-To", q.Source)
		r.Header.Set("X-Fleet-Upload-US", "250000")
		change(r)
		if _, e := fleetSpeedResult(t.Context(), q, r); e == nil {
			t.Fatal("invalid speed measurement accepted")
		}
	}
}

func TestFleetSpeedPath(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	p := peersOf(snap)[0]
	p["Relay"] = "fra"
	if fleetSpeedPath(snap, "node9") != "unknown" {
		t.Fatal("idle DERP region")
	}
	p["Active"] = true
	if fleetSpeedPath(snap, "node9") != "derp" {
		t.Fatal("DERP")
	}
	p["PeerRelay"] = "peer"
	if fleetSpeedPath(snap, "node9") != "relay" {
		t.Fatal("Peer Relay")
	}
	p["CurAddr"] = "192.0.2.1:41461"
	if fleetSpeedPath(snap, "node9") != "direct" {
		t.Fatal("direct")
	}
}
