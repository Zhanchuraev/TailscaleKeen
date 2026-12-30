package main

import (
	"context"
	"encoding/json"
	"testing"
)

func TestAgentRequiresAllowedPeerAndStableIdentity(t *testing.T) {
	var s status
	if json.Unmarshal([]byte(`{"BackendState":"Running","Self":{"ID":"src","Online":true,"TailscaleIPs":["100.64.1.1"]},"Peer":{"k":{"ID":"dst","Online":true,"TailscaleIPs":["100.64.1.2"]},"l":{"ID":"local","Online":true,"TailscaleIPs":["192.168.10.1"]}}}`), &s) != nil {
		t.Fatal()
	}
	changed := false
	pings := 0
	api := func(c context.Context, method, path string, dst any) error {
		switch {
		case method == "GET" && path == "status":
			*dst.(*status) = s
			return nil
		case method == "POST" && path == "ping?ip=100.64.1.2&size=0&type=TSMP":
			pings++
			if changed {
				s.Self.ID = "changed"
			}
			return json.Unmarshal([]byte(`{"IP":"100.64.1.2","LatencySeconds":0.009,"DERPRegionID":1}`), dst)
		}
		t.Fatal("unexpected LocalAPI")
		return nil
	}
	for _, bad := range []string{"dst/../", "src", "local", "100.64.1.2", "unknown", ""} {
		if _, e := probe(context.Background(), "src", bad, api); e == nil {
			t.Fatal(bad)
		}
	}
	if pings != 0 {
		t.Fatal("unauthorized ping")
	}
	v, e := probe(context.Background(), "src", "dst", api)
	if e != nil || v.Path != "derp" || v.Micros != 9000 || pings != 1 {
		t.Fatal(v, e)
	}
	changed = true
	if _, e = probe(context.Background(), "src", "dst", api); e == nil {
		t.Fatal("source changed")
	}
}

func TestLocalTargetList(t *testing.T) {
	for _, ids := range [][]string{nil, {"a"}, {"b", "b"}, {"*"}, {"a", "b"}, {"10.0.0.1"}} {
		if (agentKey{Source: "a", Targets: ids}).valid() {
			t.Fatal(ids)
		}
	}
	if !(agentKey{Source: "a", Targets: []string{"b", "c"}}).valid() {
		t.Fatal("valid targets rejected")
	}
}
