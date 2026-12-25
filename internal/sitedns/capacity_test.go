package sitedns

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"tailscalekeen/internal/peerfeed"
)

func TestSuffixCapacityAndOrder(t *testing.T) {
	const root = "example.test"
	const child = "video.example.test"
	for _, size := range []int{1024, 1025, 8192} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			names := []string{root}
			for j := size - 2; j > 0; j-- {
				names = append(names, fmt.Sprintf("host%d.test", j))
			}
			original := slices.Clone(names)
			parent := Binding{Peer: "home", List: peerfeed.List{Key: peerfeed.Key("base"), Domains: names}}
			specific := Binding{Peer: "work", List: peerfeed.List{Key: peerfeed.Key("video"), Domains: []string{child}}}
			for _, order := range [][]Binding{{parent, specific}, {specific, parent}} {
				table := &Table{Until: time.Now().Add(time.Minute)}
				for _, b := range order {
					table.Add(b)
				}
				if got := table.Domains(); len(got) != size || !slices.IsSorted(got) {
					t.Fatalf("got %d names, want %d sorted", len(got), size)
				}
				for host, peer := range map[string]string{
					"cdn.video.example.test": "work", child: "work", root: "home",
					"notvideo.example.test": "home", "host1.test": "home",
				} {
					if got := table.Match(host); got == nil || got.Peer != peer {
						t.Fatalf("wrong source for %s, expected %s", host, peer)
					}
				}
				// Competing peers must not cause a fallback to the parent.
				clash := specific
				clash.Peer = "other"
				table.Add(clash)
				table.Add(specific)
				if table.Match("cdn."+child) != nil || slices.Contains(table.Domains(), child) {
					t.Fatal("duplicate suffix selected an arbitrary source")
				}
			}
			if !slices.Equal(names, original) {
				t.Fatal("adding a binding reordered the input")
			}
		})
	}
}

func TestLargeOnlyTable(t *testing.T) {
	var table *Table
	if !table.Empty() {
		t.Fatal("missing table is not empty")
	}
	table = &Table{Until: time.Now().Add(time.Minute)}
	names := make([]string, 4096)
	for i := range names {
		names[i] = fmt.Sprintf("item%04d.test", i)
	}
	b := Binding{Peer: "base", List: peerfeed.List{Key: peerfeed.Key("data"), Domains: names}}
	table.Add(b)
	if table.Empty() || table.Match("item4095.test") == nil || table.Match("missing.test") != nil {
		t.Fatal("large lists must work without any small bindings")
	}
	if got := table.Match("item0000.test"); got == nil || &got.List.Domains[0] != &names[0] {
		t.Fatal("pre-sorted domains should be shared")
	}
	b.List.Key = peerfeed.Key("second")
	b.List.Domains = []string{"item4095.test"}
	table.Add(b)
	if table.Match("item4095.test") != nil || len(table.Domains()) != len(names)-1 {
		t.Fatal("conflict between large and small list did not block the name")
	}
	table.Until = time.Now().Add(-time.Second)
	if table.Match("item0000.test") != nil {
		t.Fatal("expired large binding remained active")
	}
}
