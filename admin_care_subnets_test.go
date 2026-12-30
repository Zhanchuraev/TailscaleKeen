package main

import (
	"slices"
	"testing"
	"time"
)

func TestSubnetJobSelectionAndUndo(t *testing.T) {
	c := newCareTest(t)
	list := []string{"8.8.0.0/16", "9.9.9.0/24", "10.0.0.0/16", "0.0.0.0/0", "::/0", "2001:db8::/32", "2606:4700::/32", "1.1.1.0/24", "1.1.1.1/32", "23.0.0.0/14", "4.4.4.0/24"}
	c.nodes[2]["enabledRoutes"] = list
	c.q.CareSubnets = true
	preview := c.call("carePreview")
	if !slices.Equal(preview["removed"].([]string), []string{"23.0.0.0/14", "4.4.4.0/24"}) {
		t.Fatal(preview["removed"])
	}
	c.q.Action = "careEnable"
	if _, e := c.a.care(c.q, c.now); e == nil {
		t.Fatal("empty selection")
	}
	c.q.IncludeIPv6 = true
	if len(c.call("carePreview")["removed"].([]string)) != 3 {
		t.Fatal("missing ipv6")
	}
	c.q.CareRoutes = []string{"4.4.4.0/24"}
	c.call("carePreview")
	c.call("careEnable")
	for h := 1; h <= 168; h++ {
		c.tick(c.now.Add(time.Duration(h) * time.Hour))
	}
	if c.writes != 1 || c.read().Phase != "done" || len(c.nodes[2]["enabledRoutes"].([]string)) != len(list)-1 || slices.Contains(c.nodes[2]["enabledRoutes"].([]string), "4.4.4.0/24") {
		t.Fatal("cleanup failed", c.read().Phase)
	}
	c.call("careView")
	c.nodes[2]["advertisedRoutes"] = []string{"4.4.4.0/24"}
	c.call("careRestore")
	if c.writes != 2 || c.read().Kind != "" {
		t.Fatal("restore")
	}
}
func TestSubnetJobCancelOnOverlap(t *testing.T) {
	c := newCareTest(t)
	c.nodes[2]["enabledRoutes"] = []string{"4.4.4.0/24"}
	c.q.CareSubnets = true
	c.q.CareRoutes = []string{"4.4.4.0/24"}
	c.call("carePreview")
	c.call("careEnable")
	c.nodes[1]["advertisedRoutes"] = []string{"4.4.4.1/32"}
	c.tick(c.now.Add(time.Hour))
	if c.writes != 0 || c.read().Phase != "cancelled" {
		t.Fatal("unexpected mutation")
	}
}
