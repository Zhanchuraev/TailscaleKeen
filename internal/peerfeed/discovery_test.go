package peerfeed

import (
	"fmt"
	"testing"
)

func TestDiscoveryIsolationAndCapacity(t *testing.T) {
	var d Discoveries
	if MaxDiscoveries < 1024 {
		t.Fatal(MaxDiscoveries)
	}
	for j := 0; j < MaxDiscoveries; j++ {
		if !d.Learn("a", "list", fmt.Sprintf("v%d.example.org", j)) {
			t.Fatal(j)
		}
	}
	if d.Learn("a", "list", "extra.example.org") || d.Learn("a", "list", "v1.example.org") || len(d.For("a", "list")) != MaxDiscoveries || len(d.For("b", "list")) != 0 {
		t.Fatal("expired scope or bad limit")
	}
	if !d.Learn("b", "list", "v1.example.org") || len(d.For("a", "list")) != 0 || len(d.For("b", "list")) != 1 {
		t.Fatal("profile switch")
	}
}
