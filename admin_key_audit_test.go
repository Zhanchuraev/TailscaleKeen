package main

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCareKeyAuditRequiresConsentAndStopsOnPartialData(t *testing.T) {
	c, _, fail := directoryFixture(t)
	c.q.Days = 30
	preview := c.call("keyAuditPreview")
	if c.read().Kind != "" || strings.Contains(string(jsonBytes(preview)), "PRIVATE") {
		t.Fatal("preview was persisted or unfiltered")
	}
	c.q.Action = "keyAuditEnable"
	if _, e := c.a.care(c.q, c.now); e == nil {
		t.Fatal("consent missing")
	}
	c.q.CareConsent = true
	c.call("keyAuditEnable")
	first := c.read()
	var alerts adminCareAlert
	if !alerts.keyWarning(c.q.policyCtx.state, "owner", c.now) || alerts.keyWarning(c.q.policyCtx.state, "admin", c.now) || alerts.due(c.q.policyCtx.state, "owner", c.now) {
		t.Fatal("wrong warning or audience")
	}
	if first.Kind != "key-audit" || first.Audit == nil || first.Audit.Soon != 1 || first.Audit.API != 3 || first.Audit.Enrollment != 1 || first.Completed != 1 {
		t.Fatal("incorrect initial result")
	}
	c.tick(c.now.Add(time.Hour))
	if c.read().Completed != 1 {
		t.Fatal("ran early")
	}
	c.tick(c.now.Add(24 * time.Hour))
	if got := c.read(); got.Completed != 2 || got.Audit.Expired != 1 || got.Audit.Soon != 0 {
		t.Fatal("daily update missing")
	}
	*fail = true
	c.tick(c.now.Add(48 * time.Hour))
	if got := c.read(); got.Token != "" || got.Phase != "review" || got.Audit.Expired != 1 || c.writes != 0 {
		t.Fatal("partial result overwrote snapshot or retained credential")
	}
}

func TestCareKeyAuditExpiresWithoutNetwork(t *testing.T) {
	c, _, fail := directoryFixture(t)
	c.q.Days = 7
	c.call("keyAuditPreview")
	c.q.CareConsent = true
	c.call("keyAuditEnable")
	*fail = true
	c.tick(c.now.Add(7 * 24 * time.Hour))
	if got := c.read(); got.Token != "" || got.Phase != "done" || got.Completed != 1 {
		t.Fatal("deadline missed")
	}
}

func TestCareNarrowedAddressesPreserveOtherApprovals(t *testing.T) {
	c := newCareTest(t)
	c.q.IncludeIPv6 = true
	c.q.Action = "carePreview"
	for _, invalid := range [][]string{{}, {"0.0.0.0/0"}, {"8.8.8.8/32", "8.8.8.8/32"}, {"100.64.1.1/32"}} {
		c.q.CareRoutes = invalid
		if _, e := c.a.care(c.q, c.now); e == nil {
			t.Fatal("unsafe or empty scope", invalid)
		}
	}
	c.q.CareRoutes = []string{"8.8.8.8/32"}
	c.call("carePreview")
	c.q.Action = "careEnable"
	c.q.CareRoutes = nil
	if _, e := c.a.care(c.q, c.now); e == nil {
		t.Fatal("scope widened after preview")
	}
	c.q.CareRoutes = []string{"8.8.8.8/32"}
	c.call("careEnable")
	for i := 1; i <= 7*24; i++ {
		c.tick(c.now.Add(time.Duration(i) * time.Hour))
	}
	got := c.read()
	if got.Phase != "done" || got.Token != "" || c.writes != 1 || !slices.Equal(got.Removed, c.q.CareRoutes) || !slices.Contains(got.After, "2606:4700:4700::1111/128") || slices.Contains(got.After, "8.8.8.8/32") {
		t.Fatal("subset not honored", got.Phase)
	}
}
