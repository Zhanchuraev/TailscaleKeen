package main

import (
	"testing"
	"time"
)

func TestDeviceRenewalEligibility(t *testing.T) {
	allowed := true
	candidate := adminNode{ID: "10", NodeID: "n-a", OS: "Linux", Authorized: &allowed, Tags: []string{"tag:worker"}, Expires: time.Now().UTC().Add(time.Hour).Format(time.RFC3339)}
	if v := candidate.public(true); v.CanRenew || !v.RenewCheck {
		t.Fatal("missing route information needs local verification")
	}
	candidate.Advertised = []string{}
	if !candidate.public(true).CanRenew || candidate.public(false).CanRenew {
		t.Fatal("wrong controller")
	}
	for _, mutate := range []func(*adminNode){
		func(n *adminNode) { n.OS = "iOS" },
		func(n *adminNode) { n.Tags = nil },
		func(n *adminNode) { n.Tags = []string{"tag:bad$"} },
		func(n *adminNode) { n.KeyExpiryDisabled = true },
		func(n *adminNode) { n.Expires = "2000-01-01T10:00:00Z" },
		func(n *adminNode) { n.Advertised = []string{"192.168.10.0/24"} },
		func(n *adminNode) { n.Authorized = nil },
		func(n *adminNode) { n.NodeID = "" },
		func(n *adminNode) { n.NodeID = "n invalid" },
		func(n *adminNode) { n.Expired = true },
	} {
		n := candidate
		mutate(&n)
		if d := n.public(true); d.CanRenew || d.RenewCheck {
			t.Errorf("ineligible client received an automatic plan: %+v", n)
		}
	}
}
