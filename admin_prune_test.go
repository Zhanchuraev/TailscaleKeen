package main

import (
	"strings"
	"testing"
)

func TestAdminPrune(t *testing.T) {
	path := "/api/headscale/v0/nodes/13"
	before := adminTestReply{"GET", path, "", "", 200, strings.Replace(providerNode, `"enabledRoutes":[`, `"enabledRoutes":["192.168.10.0/24","192.168.11.0/24",`, 1)}
	req := adminRequest{Provider: "headscale", Action: "revokeUnused", ID: "13", PreviousName: "lab", Revision: "r4", Previous: []string{"192.168.10.0/24", "192.168.11.0/24", "10.4.0.0/16"}, Approved: []string{"10.4.0.0/16"}}
	change := adminTestReply{"PUT", path + "/routes", `{"routes":["10.4.0.0/16"]}`, `"r4"`, 200, ""}
	after := adminTestReply{"GET", path, "", "", 200, providerNode}
	if _, err := runAdminMock(t, req, before, change, after); err != nil {
		t.Fatal(err)
	}
	if _, err := runAdminMock(t, req, before, change, before); err != errAdminUnknown {
		t.Fatal("unconfirmed change", err)
	}
	for _, chosen := range [][]string{{}, {"10.4.0.0/16", "10.5.0.0/16"}, req.Previous} {
		req.Approved = chosen
		if _, err := runAdminMock(t, req, before); err == nil {
			t.Fatal("unsafe choice", chosen)
		}
	}
	req.Approved = []string{"10.4.0.0/16"}
	for _, protected := range []string{"192.168.10.0/25", "192.168.10.0/24", "192.168.0.0/16", "invalid"} {
		fresh := before
		fresh.data = strings.Replace(before.data, `"advertisedRoutes":[`, `"advertisedRoutes":["`+protected+`",`, 1)
		if _, err := runAdminMock(t, req, fresh); err == nil {
			t.Fatal("changed advertisements", protected)
		}
	}
	req.Provider = "tailscale"
	if _, err := runAdminMock(t, req); err == nil {
		t.Fatal("cloud unsupported")
	}
}
