package main

import (
	"fmt"
	"testing"

	"tailscalekeen/internal/peerfeed"
)

func TestLANListDNSRequiresCompleteSelection(t *testing.T) {
	snap := peerLANSnapshot("home")
	work := M{"ID": "work", "Online": true, "TailscaleIPs": []string{"100.64.0.9"}}
	snap["peers"] = append(snap["peers"].([]M), work)
	base := peerfeed.List{Key: peerfeed.Key("base"), Domains: []string{"example.test"}}
	for i := 0; i < 2048; i++ {
		base.Domains = append(base.Domains, fmt.Sprintf("site%d.test", i))
	}
	video := peerfeed.List{Key: peerfeed.Key("video"), Domains: []string{"video.example.test"}}
	c := M{"public_lists": M{
		"both":   M{"home": []string{base.Key}, "work": []string{video.Key}},
		"single": M{"home": []string{base.Key}},
	}}
	lists := map[string][]peerfeed.List{"home": {base}, "work": {video}}
	const host = "cdn.video.example.test"
	if got := clientTable(c, snap, "both", lists).Match(host); got == nil || got.Peer != "work" {
		t.Fatal("expected the more specific peer")
	}
	work["Online"] = false
	if !clientTable(c, snap, "both", lists).Empty() {
		t.Fatal("offline source left a partial table")
	}
	work["Online"] = true
	lists["work"] = []peerfeed.List{{Key: peerfeed.Key("unrelated")}}
	if !clientTable(c, snap, "both", lists).Empty() {
		t.Fatal("missing list allowed fallback to another peer")
	}
	if got := clientTable(c, snap, "single", lists).Match(host); got == nil || got.Peer != "home" {
		t.Fatal("another client's missing list disabled a complete selection")
	}
}
