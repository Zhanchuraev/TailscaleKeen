package main

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSevenUnion(t *testing.T) {
	f := routeFeed{Kind: "url", URL: "https://example.org/a", Names: []string{"Video"}, Hours: 1, Format: "geosite", Group: "VIDEO",
		Extra:   []feedSource{{URL: "https://example.org/b", Format: "geoip", Group: "VIDEO"}},
		Exclude: []string{"m.example.org", "8.8.8.1"}}
	if !f.valid("") {
		t.Fatal("valid feed")
	}
	rows, e := collectFeeds(t.Context(), f, func(ctx context.Context, s routeFeed) ([]routeCopy, error) {
		values := []string{"video.example.org", "m.example.org", "sub.m.example.org"}
		if s.Format == "geoip" {
			values = []string{"8.8.8.0/24", "8.8.8.0/24"}
		}
		return []routeCopy{{Name: "Video", Entries: values}}, nil
	})
	if e != nil || len(rows) != 1 || len(rows[0].Entries) != 9 || rows[0].Entries[0] != "video.example.org" {
		t.Fatal(e, rows)
	}
	for i := 0; i < 256; i++ {
		ip := netip.AddrFrom4([4]byte{8, 8, 8, byte(i)})
		n := 0
		for _, v := range rows[0].Entries[1:] {
			if netip.MustParsePrefix(v).Contains(ip) {
				n++
			}
		}
		if i == 1 && n != 0 || i != 1 && n != 1 {
			t.Fatal(i, n)
		}
	}
	if _, e := mergeRouteValues([][]string{{"example.org"}}, f.Exclude); e == nil {
		t.Fatal("kept excluded subdomain")
	}
	if _, e := mergeRouteValues([][]string{{"video.example.org"}}, []string{"example.org"}); e == nil {
		t.Fatal("empty list")
	}
	row := M{"kind": "list", "enabled": true, "policy": "system", "name": "Video", "entries": []string{"example.org"}}
	pub := M{"catalog": []any{row}, "revision": "r"}
	draft := routeDraft{Spec: f, Bound: policyRevision(row), Lists: rows}
	if _, _, e := feedUpdate(pub, draft); e != nil {
		t.Fatal(e)
	}
	f.Extra[0].URL = "http://127.0.0.1/list"
	if f.valid("") {
		t.Fatal("local source")
	}
}
func TestSevenDraft(t *testing.T) {
	f := routeFeed{Kind: "url", URL: "https://example.org/a", Names: []string{"Video"}, Hours: 1}
	b := routeBook{Drafts: map[string]routeDraft{}}
	for i, s := range []string{"a", "b", "c", "d", "e"} {
		b.remember(f.id(), routeDraft{Spec: f, Changed: int64(i + 1), Lists: []routeCopy{{"Video", []string{s + ".example.org"}}}, Bound: "old"})
	}
	if len(b.Drafts[f.id()].History) != 3 || !b.Drafts[f.id()].historyValid() {
		t.Fatal("history")
	}
	if b.restoreFeed(f.id(), "3") == nil || b.restoreFeed(f.id(), "1") != nil {
		t.Fatal("restore")
	}
	d := b.Drafts[f.id()]
	if d.Spec.Hours != 0 || d.Bound != "" || d.Lists[0].Entries[0] != "c.example.org" {
		t.Fatal(d)
	}
	var u catalogUndo
	rows := []any{M{"kind": "list", "name": "Video", "enabled": false, "policy": "", "entries": []string{"example.org"}}}
	u.retain("a", rows, nil)
	if len(u.get("a")) != 1 || len(u.get("b")) != 0 {
		t.Fatal("scope")
	}
}
func TestSevenFlow(t *testing.T) {
	paths := []M{{}}
	raw := strings.Repeat("ipv4 2 tcp 6 50 ESTABLISHED src=192.168.1.1 dst=8.8.8.8 sport=1234 dport=443 src=8.8.8.8 dst=203.0.113.1 sport=443 dport=1234 [ASSURED]\n", 2) +
		"tcp 6 20 SYN_SENT src=192.168.1.1 dst=8.8.8.8 sport=1234 dport=443 [UNREPLIED] src=8.8.8.8 dst=203.0.113.1 sport=443 dport=1234\n" +
		"tcp 6 20 SYN_SENT src=192.168.1.11 dst=8.8.8.8 sport=1234 dport=443 [UNREPLIED]\n" +
		"tcp 6 80 ESTABLISHED src=203.0.113.2 dst=8.8.8.8 sport=1234 dport=443 src=192.168.1.1 dst=8.8.8.8 sport=1234 dport=443\n"
	observeTraffic(t.Context(), strings.NewReader(raw), trafficQuery{source: "192.168.1.1", protocol: "tcp", port: 443}, []netip.Addr{netip.MustParseAddr("8.8.8.8")}, paths)
	if !netEqual(paths[0]["observed"], M{"connections": 3, "replies": 2, "partial": false}) {
		t.Fatal(paths)
	}
}
func TestSevenDaily(t *testing.T) {
	h := monitorHistory{realm: "first"}
	h.archive.Revision = "v1"
	p := performanceSample{Temp: 410, CPU: 9000, RAM: 5200}
	for i := 1; i <= 95; i++ {
		h.daily.add(int64(i*86400), &p)
		h.daily.add(int64(i*86400), &p)
	}
	d := t.TempDir()
	if e := writeJSON(dailyPath(d), dailyFile{h.realm, h.archive.Revision, h.daily}); e != nil {
		t.Fatal(e)
	}
	h.daily = dailyWindow{}
	h.restoreDaily(d, time.Unix(95*86400, 0))
	v := h.daily.view(95 * 86400)
	if len(v) != 90 || v[0]["samples"] != int64(1) || v[0]["temp"] != int64(410) || v[89]["day"] != int64(6*86400) {
		t.Fatal(len(v))
	}
	var stats toolRuntime
	stats.observe("realm", "device", "test.example.org", "local", "Video", false)
	stats.observe("realm", "device", "test.example.org", "local", "Video", true)
	lookup := gm(stats.listUsage(time.Now().Unix()), "Video")
	if lookup["recent"] != uint64(2) || lookup["failed"] != uint64(1) {
		t.Fatal(lookup)
	}
	if gm(stats.listUsage(time.Now().Unix()+86401), "Video")["recent"] != uint64(0) {
		t.Fatal("expired")
	}
	var timeline ruleTimeline
	for i, text := range []string{"-P INPUT ACCEPT", "-P INPUT ACCEPT\n-A INPUT -j XKEEN_PROXY"} {
		scan := ruleScan{}
		scan.capture("mangle-4", text)
		timeline.record("r", int64(i+1), scan)
	}
	events := timeline.view("r")["events"].([]M)
	if len(events) != 1 || events[0]["components"].(map[string]int)["xkeen"] != 1 || slices.Contains(jsonBytes(events), byte('_')) {
		t.Fatal(events)
	}
}
