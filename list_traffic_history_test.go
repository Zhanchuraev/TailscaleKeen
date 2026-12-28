package main

import (
	"fmt"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"
)

func TestListTrafficContinuousFlowsOnly(t *testing.T) {
	id := listSeriesID("Video", "system", "", []string{"video.example.org"})
	catalog := &listMeter{rows: []*trafficList{{Name: "Video", series: id}}}
	var log listTrafficLog
	at := int64(20000 * 86400)
	scan := func(up, down int, kind string) {
		t.Helper()
		o := &listObservation{}
		m := listMeter{history: o}
		row := m.add("Video", "", []string{"8.8.8.0/24", "8.8.8.8/32"})
		row.series = id
		other := m.add("Other", "", []string{"8.8.8.9/32"})
		m.sources = trafficSources{netip.MustParseAddr("192.168.10.3"): {row: true, other: true}}
		line := fmt.Sprintf("ipv4 2 tcp 6 300 ESTABLISHED src=192.168.10.3 dst=8.8.8.8 sport=123 dport=443 packets=4 bytes=%d src=8.8.8.8 dst=192.168.10.3 sport=443 dport=123 packets=5 bytes=%d [ASSURED]\n", up, down)
		switch kind {
		case "overlap":
			line = strings.Replace(line, "dst=8.8.8.8", "dst=8.8.8.9", 1)
		case "duplicate":
			line += line
		case "closed":
			line = ""
		case "unknown":
			line = strings.Replace(line, "bytes=", "packets=", 1)
		}
		if result := m.scan(t.Context(), strings.NewReader(line)); gb(result, "partial") {
			t.Fatal(result)
		}
		at += 60
		log.add(at, o)
	}
	scan(100, 300, "")
	scan(112, 349, "")
	scan(113, 350, "overlap")
	scan(222, 444, "")
	scan(1, 2, "") // both counters reset
	scan(3, 3, "")
	scan(5, 8, "duplicate")
	scan(10, 11, "")
	scan(10, 12, "unknown")
	scan(30, 40, "")
	scan(0, 0, "closed")
	scan(90, 110, "")
	at += 120
	scan(400, 800, "")
	log.add(at+30, &listObservation{unavailable: true})
	scan(410, 900, "")
	view := log.view(at, 24, catalog, monitorArchive{})
	rows := view["rows"].([]*trafficList)
	if len(rows) != 1 || rows[0].Up != 14 || rows[0].Down != 50 || view["ambiguous"] != 1 || view["skipped"] != 1 || view["unmetered"] != 1 || view["resets"] != 1 || view["unavailable"] != 1 {
		t.Fatal(view, rows)
	}
}

func TestListTrafficVersionsAndWindows(t *testing.T) {
	entries := []string{"b.example.org", "a.example.org"}
	id := listSeriesID("Web", "wan", "", entries)
	if id != listSeriesID("Web", "wan", "", []string{entries[1], entries[0]}) || entries[0] != "b.example.org" {
		t.Fatal("order changed identity or mutated source")
	}
	catalog := &listMeter{rows: []*trafficList{{Name: "Web", series: id}}}
	obs := func(key string, n uint64) *listObservation {
		return &listObservation{flows: map[uint64]listFlow{7: {key, n, n}}}
	}
	var log listTrafficLog
	if early := log.view(60, 720, catalog, monitorArchive{}); early["start"] != int64(0) {
		t.Fatal("negative clock index", early)
	}
	now := int64(20000*86400 + 120)
	for _, hours := range []int64{720, 719, 168, 167, 24, 23, 0} {
		at := now - hours*3600
		log.add(at-60, obs(id, 1))
		log.add(at, obs(id, 2))
	}
	for hours, want := range map[int64]uint64{24: 2, 168: 4, 720: 6} {
		v := log.view(now, hours, catalog, monitorArchive{})
		rows := v["rows"].([]*trafficList)
		if len(rows) != 1 || rows[0].Up != want || len(v["points"].([]M)) != int(want) {
			t.Fatal(hours, want, v)
		}
	}
	for _, other := range []string{
		listSeriesID("Renamed", "wan", "", entries), listSeriesID("Web", "wan", "", entries[:1]),
		listSeriesID("Web", "other", "", entries), listSeriesID("Web", "wan", "peer", entries),
	} {
		now += 60
		log.add(now, obs(other, 99))
		catalog.rows[0].series = other
		rows := log.view(now, 720, catalog, monitorArchive{})["rows"].([]*trafficList)
		if len(rows) != 0 {
			t.Fatal("crossed list versions", rows)
		}
	}
}

func TestListTrafficBudgetsAndStorage(t *testing.T) {
	var o listObservation
	id := listSeriesID("Private name", "system", "", []string{"hidden.example.org"})
	for i := 1; i <= listFlowLimit+1; i++ {
		o.capture(id, "udp 17", netip.MustParseAddr("192.168.10.4"), netip.MustParseAddr("8.8.8.8"), fmt.Sprintf("sport=%d dport=53", i), 10, 20)
	}
	if len(o.flows) != listFlowLimit || o.skipped != 1 {
		t.Fatal(len(o.flows), o.skipped)
	}
	dir := t.TempDir()
	realm, rev := strings.Repeat("a", 64), strings.Repeat("b", 64)
	now := int64(20000*86400 + 120)
	var log listTrafficLog
	obs := func(n uint64) *listObservation {
		p := &listObservation{flows: map[uint64]listFlow{}}
		for i := 0; i <= listSeriesLimit; i++ {
			p.flows[uint64(i)] = listFlow{listSeriesID(fmt.Sprint(i), "", id, nil), n, n}
		}
		return p
	}
	log.add(now-60, obs(100))
	log.add(now, obs(119))
	d := log.days[20000%listDaySlots]
	if len(d.Lists) != listSeriesLimit || d.Hours[0].Skipped != 1 {
		t.Fatal(len(d.Lists), d.Hours[0])
	}
	if err := log.persist(dir, realm, rev, true); err != nil {
		t.Fatal(err)
	}
	path := listTrafficSlot(dir, 20000)
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) > 192<<10 || strings.Contains(string(raw), "Private name") || strings.Contains(string(raw), "8.8.8.8") {
		t.Fatal(err, len(raw))
	}
	for _, scope := range [][2]string{{rev, realm}, {realm, realm}, {realm, rev}} {
		var reopened listTrafficLog
		if skipped := reopened.restore(dir, scope[0], scope[1], time.Unix(now, 0)); skipped != 0 || (reopened.stamp > 0) != (scope == [2]string{realm, rev}) || len(reopened.prev) > 0 {
			t.Fatal(scope, skipped, reopened.stamp)
		}
	}
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	var damaged listTrafficLog
	if damaged.restore(dir, realm, rev, time.Unix(now, 0)) != 1 || damaged.stamp != 0 || !removeListArchive(dir) {
		t.Fatal("bad checkpoint accepted")
	}
}
