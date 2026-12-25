package main

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"testing"

	"tailscalekeen/internal/peerfeed"
)

func TestListCatalogPagingLANAndDNS(t *testing.T) {
	s, snap, cfg := publicFixture(t)
	rows := []any{sampleList("Disabled", "", "skipped.example")}
	var keys []string
	for i := range 257 {
		name := fmt.Sprintf("list%d", i)
		keys = append(keys, peerfeed.Key(name))
		rows = append(rows, sampleList(name, "system", name+".example", "8.8.8.8/32", "9.9.9.9/32"))
	}
	cfg["catalog"] = rows
	scope := listScope(cfg, nil)
	lists, err := s.listCatalog(snap, cfg, scope, "")
	if err != nil || len(lists) != 257 || peerfeed.Validate(lists, listPrefix, listDomain) != nil {
		t.Fatal(len(lists), err)
	}
	last := keys[256]
	single, err := s.listCatalog(snap, cfg, scope, last)
	if err != nil || len(single) != 1 || single[0].Key != last || !slices.Equal(single[0].Routes, []string{"8.8.8.8/32"}) {
		t.Fatal("looked up wrong list, or routed an unadvertised destination", single, err)
	}
	in := externalLANParams("manual", "home")
	in["public_lists"] = M{testHostA: M{"home": keys}}
	in["public_dns"] = []string{testHostA}
	c, err := lanNormalize(in)
	if err != nil {
		t.Fatal(err)
	}
	owners := map[netip.Prefix]string{netip.MustParsePrefix("8.8.8.8/32"): "home"}
	out := M{}
	lanListRoutes(c, out, owners, nil, nil, func(context.Context, string) ([]peerfeed.List, error) { return lists, nil })
	if len(out) != 257 || !slices.Equal(strList(out[listRouteKey("home", last)]), []string{"8.8.8.8/32"}) {
		t.Fatal("missing route from page 2", len(out))
	}
	c["peer_routes"] = out
	table := clientTable(c, peerLANSnapshot("home"), testHostA, map[string][]peerfeed.List{"home": lists})
	if binding := table.Match("cdn.list256.example"); binding == nil || binding.List.Key != last || len(binding.Allowed) != 1 {
		t.Fatal("missing DNS selection from page 2")
	}
}

func TestListCatalogBudgetLeavesPublicationIntact(t *testing.T) {
	s, snap, cfg := publicFixture(t)
	var rows []any
	for i := range peerfeed.MaxLists + 1 {
		rows = append(rows, sampleList(fmt.Sprintf("list%d", i), "system", "8.8.8.8/32"))
	}
	cfg["catalog"] = rows
	cfg["entries"] = []string{"8.8.8.8/32"}
	if _, err := catalogEntries(cfg); err != nil {
		t.Fatal("exchange budget leaked into IP publication", err)
	}
	scope := listScope(cfg, nil)
	if lists, err := s.listCatalog(snap, cfg, scope, ""); err == nil || len(lists) != 0 {
		t.Fatal("partial catalog")
	}
	view := M{}
	s.accessView(snap, view)
	if view["reader_page_size"] != 256 || view["reader_list_limit"] != 2048 || view["reader_byte_limit"] != 1<<20 {
		t.Fatal("UI limits drifted")
	}
}
