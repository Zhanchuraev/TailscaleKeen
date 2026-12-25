package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"tailscalekeen/internal/peerfeed"
)

const (
	modelMACA = "02:00:00:00:00:01"
	modelMACB = "02:00:00:00:00:02"
	modelAway = "02:00:00:00:00:af"
)

func modelGroup(name, scope string, macs ...string) M {
	return M{"name": name, "scope": scope, "members": append([]string{}, macs...), "sources": []string{"home"}, "lists": M{}}
}

func modelLAN() M {
	p := nativeLANFixture()
	p["device_modes"] = M{testHostA: "manual", testHostB: "all"}
	return p
}

func TestLANGroupsModelPriorityAndRollback(t *testing.T) {
	const denied = "192.0.2.67 02:00:00:00:00:03"
	p := modelLAN()
	p["devices"] = []string{testHostA, testHostB, denied}
	p["device_modes"] = M{testHostA: "mixed", testHostB: "all", denied: "deny"}
	gm(p, "grants")[denied] = []string{}
	p["peer_grants"] = M{testHostA: []string{"phone"}}
	p["limits"] = M{testHostA: M{"protocol": "tcp", "ports": "443"}}
	p["public_sources"] = M{testHostA: []string{"old"}, testHostB: []string{"old"}}
	old := M{"old": []string{peerfeed.Key("Old")}}
	p["public_lists"] = M{testHostA: old, testHostB: old}
	p["public_dns"] = []string{testHostA, testHostB}
	key := peerfeed.Key("News")
	p["peer_routes"] = M{
		"phone": []string{"10.44.0.0/24", "9.9.9.9/32"},
		"*":     []string{"10.11.0.0/24", "9.9.9.9/32"},
		"@home": []string{"8.8.8.8/32"}, listRouteKey("home", key): []string{"1.1.1.1/32"},
	}
	block := modelGroup("Без подписок", "except", modelMACB)
	block["sources"] = []string{}
	news := modelGroup("Новости", "selected", modelMACA, modelMACB)
	news["lists"], news["dns"] = M{"home": []string{key}}, true
	p["public_groups"] = []M{block, news, modelGroup("Остальные", "all")}
	before := string(jsonBytes(p))
	if err := lanApplyGroups(p); err != nil {
		t.Fatal(err)
	}
	if !netEqual(p["group_matches"], M{testHostA: "Без подписок", testHostB: "Новости"}) ||
		!netEqual(p["public_sources"], M{testHostA: []string{}, testHostB: []string{"home"}}) ||
		!netEqual(p["public_lists"], M{testHostB: M{"home": []string{key}}}) ||
		!netEqual(p["public_dns"], []string{testHostB}) {
		t.Fatal("wrong precedence, explicit block, DNS or denied row", p)
	}
	if !slices.Equal(lanPeerDestinations(p, testHostA), []string{"10.44.0.0/24"}) ||
		!slices.Equal(lanPeerDestinations(p, testHostB), []string{"1.1.1.1/32", "10.11.0.0/24"}) {
		t.Fatal("inherited public routes escaped a group filter or private routes were lost", p)
	}
	if string(jsonBytes(lanGroupBase(p))) != before {
		t.Fatal("base LAN grants, limits or individual subscriptions changed")
	}
	var reloaded M
	if err := json.Unmarshal(jsonBytes(p), &reloaded); err != nil {
		t.Fatal(err)
	}
	if err := lanApplyGroups(reloaded); err != nil || !netEqual(reloaded, p) {
		t.Fatal("applying twice changed the stored policy", err, reloaded)
	}
	reloaded["public_groups"] = []any{}
	if err := lanApplyGroups(reloaded); err != nil {
		t.Fatal(err)
	}
	expected := lanGroupBase(p)
	delete(expected, "public_groups")
	if !netEqual(reloaded, expected) {
		t.Fatal("removing all groups did not restore original choices", reloaded)
	}
	// No expanded slice may alias an individual choice or a group definition.
	p["devices"].([]string)[0] = "changed"
	gm(p, "device_modes")[testHostA] = "deny"
	gm(p, "grants")[testHostA].([]string)[0] = "changed"
	gm(p, "public_sources")[testHostB].([]string)[0] = "changed"
	gm(gm(p, "public_lists"), testHostB)["home"].([]string)[0] = "changed"
	p["public_dns"].([]string)[0] = "changed"
	if string(jsonBytes(lanGroupBase(p))) != before {
		t.Fatal("expanded devices share mutable state with the base or group definitions")
	}
}

func TestLANGroupsModelAbsentMembersAndAddressChange(t *testing.T) {
	p := modelLAN()
	before := string(jsonBytes(p))
	if err := lanGroups(p, []any{}); err != nil || string(jsonBytes(p)) != before {
		t.Fatal("legacy policy changed", err)
	}
	g := modelGroup("  Дом  ", "selected", "02-00-00-00-00-AF", modelAway)
	g["sources"] = []any{"work", "home", "work"}
	g["dns"] = false
	p["public_groups"] = []any{g}
	if err := lanApplyGroups(p); err != nil {
		t.Fatal(err)
	}
	if len(gm(p, "group_matches")) != 0 || p["public_sources"] != nil || len(strList(p["devices"])) != 2 {
		t.Fatal("offline member created a device or a grant", p)
	}
	want := modelGroup("Дом", "selected", modelAway)
	want["sources"] = []string{"home", "work"}
	if !netEqual(p["public_groups"], []M{want}) {
		t.Fatal("group normalization", p)
	}
	for _, ip := range []string{"192.0.2.3", "192.0.2.11"} {
		row := ip + " " + modelAway
		base := lanGroupBase(p)
		base["devices"] = []string{row}
		base["device_modes"] = M{row: "manual"}
		base["grants"] = M{row: []string{}}
		if err := lanApplyGroups(base); err != nil || !netEqual(base["group_matches"], M{row: "Дом"}) ||
			!netEqual(base["public_sources"], M{row: []string{"home", "work"}}) {
			t.Fatal("membership did not follow the MAC", err, base)
		}
		for _, k := range []string{"public_sources", "public_lists", "public_dns", "group_matches", "group_base"} {
			if _, present := lanGroupBase(base)[k]; present {
				t.Fatal("restored a previously absent field", k)
			}
		}
	}
}

func TestLANGroupsModelStrictInput(t *testing.T) {
	valid := modelGroup("Группа", "selected", modelMACA)
	bad := map[string]any{
		"null": nil, "object": M{}, "typed nil": []M(nil), "invalid entry": []any{valid, false},
		"duplicate name":   []M{valid, modelGroup("  гРУППа ", "all")},
		"empty exception":  []M{modelGroup("Тест", "except")},
		"empty selection":  []M{modelGroup("Тест", "selected")},
		"all with members": []M{modelGroup("Тест", "all", modelMACA)},
	}
	for key := range valid {
		g := maps.Clone(valid)
		delete(g, key)
		bad["missing "+key] = []M{g}
	}
	for field, values := range map[string][]any{
		"name":    {" ", "x\ny", strings.Repeat("я", 49), true},
		"scope":   {"", "unknown", nil},
		"members": {nil, []string(nil), []any{modelMACA, 5}, []string{"bad"}, slices.Repeat([]string{modelMACA}, 65)},
		"sources": {nil, []string(nil), []any{"home", false}, []string{"@peer"}, slices.Repeat([]string{"node"}, 65)},
		"lists":   {nil, []any{}, M{"home": []string{}}, M{"unknown": []string{peerfeed.Key("News")}}, M{"home": []string{"bad"}}},
		"dns":     {true, nil, "false"},
		"extra":   {true},
	} {
		for i, value := range values {
			g := maps.Clone(valid)
			g[field] = value
			bad[fmt.Sprintf("%s %d", field, i)] = []M{g}
		}
	}
	for name, raw := range bad {
		t.Run(name, func(t *testing.T) {
			p := modelLAN()
			p["public_groups"] = raw
			before := string(jsonBytes(p))
			if err := lanApplyGroups(p); err == nil || string(jsonBytes(p)) != before {
				t.Fatal("accepted malformed input or partly expanded the policy", raw)
			}
		})
	}
	for _, key := range []string{"bridges", "grants", "device_modes", "mode"} {
		p := modelLAN()
		delete(p, key)
		if err := lanGroups(p, []M{valid}); err == nil {
			t.Fatal("missing prerequisite", key)
		}
	}
}

func TestLANGroupsModelBudgets(t *testing.T) {
	p := modelLAN()
	groups := make([]M, 17)
	for i := range groups {
		groups[i] = modelGroup(strings.Repeat("я", 46)+fmt.Sprintf("%02d", i), "all")
	}
	if lanGroups(p, groups[:16]) != nil || lanGroups(p, groups) == nil {
		t.Fatal("wrong group count or Unicode name limit")
	}
	keys := make([]string, 1025)
	for i := range keys {
		keys[i] = fmt.Sprintf("%032x", i)
	}
	g := modelGroup("Общие", "all")
	g["lists"] = M{"home": keys}
	other := modelGroup("Временно отсутствуют", "selected", modelAway)
	other["lists"] = g["lists"]
	if err := lanGroups(p, []M{g, other}); err == nil {
		t.Fatal("saved group budget ignored unmatched members")
	}
	p["public_groups"] = []M{g}
	before := string(jsonBytes(p))
	if err := lanApplyGroups(p); err == nil || string(jsonBytes(p)) != before {
		t.Fatal("expanded list budget was ignored or partial state committed")
	}
	g["lists"] = M{"home": keys[:1024]}
	if err := lanApplyGroups(p); err != nil || len(gm(p, "public_lists")) != 2 {
		t.Fatal("exactly 2048 effective selections should fit", err)
	}
	// Each layer fits individually. Together they exceed the unique
	// filtered-peer limit even though the number of keys is small.
	p = modelLAN()
	ids, filters := []string{}, M{}
	for i := range 8 {
		id := fmt.Sprintf("node%d", i)
		ids = append(ids, id)
		filters[id] = keys[:1]
	}
	p["public_sources"] = M{testHostB: ids}
	p["public_lists"] = M{testHostB: filters}
	g = modelGroup("DNS", "selected", modelMACA)
	g["lists"], g["dns"] = M{"home": keys[:1]}, true
	p["public_groups"] = []M{g}
	if err := lanApplyGroups(p); err == nil {
		t.Fatal("accepted nine distinct filtered peers")
	}
	delete(filters, ids[0])
	if err := lanApplyGroups(p); err != nil || !netEqual(p["public_dns"], []string{testHostA}) {
		t.Fatal("group DNS opt-in was lost", err)
	}
	if _, ok := lanGroupBase(p)["public_dns"]; ok {
		t.Fatal("group DNS leaked into base choices")
	}
}

func TestLANGroupsModelSharedSelectors(t *testing.T) {
	p := modelLAN()
	g := modelGroup("Устройства", "selected", modelMACA)
	keys := []string{strings.Repeat("b", 32), strings.Repeat("a", 32)}
	g["lists"] = M{"home": keys}
	p["public_groups"] = []M{g}
	p["public_sources"] = M{testHostB: []string{"home"}}
	p["public_lists"] = M{testHostB: g["lists"]}
	p["public_dns"] = []string{testHostB}
	before := string(jsonBytes(p))
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			copy := maps.Clone(p)
			if err := lanApplyGroups(copy); err != nil || !netEqual(copy["public_dns"], []string{testHostB}) ||
				!slices.IsSorted(strList(gm(gm(copy, "public_lists"), testHostA)["home"])) {
				t.Error("unmatched DNS or group list changed", err)
			}
		})
	}
	wg.Wait()
	if string(jsonBytes(p)) != before {
		t.Fatal("sorting shared selectors changed caller-owned data")
	}
}
