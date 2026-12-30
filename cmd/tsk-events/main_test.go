package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestFilteredSessions(t *testing.T) {
	const now = 1731000000
	line := func(m string) string {
		return fmt.Sprintf(`{"_SYSTEMD_UNIT":"headscale.service","__REALTIME_TIMESTAMP":"1731000000000000","MESSAGE":%q}`+"\n", m)
	}
	good := line("2026-01-02T10:01:47Z INF node connected machine.key=private node.id=17 node.name=secret")
	out, e := collect(strings.NewReader(good+line("INF http request path=node connected node.id=9 ")+line("INF > node has connected node.id=1 ")+line("INF node disconnected node.id=9 name=x")+line("INF node connected node.id=5x ")), now)
	if e != nil || len(out.Events) != 2 || out.Events[0] != (event{now, "17", "connected"}) || out.Events[1].ID != "9" {
		t.Fatal(e, out)
	}
	v, e := collect(strings.NewReader(strings.Repeat(good, 1025)), now)
	if e != nil || len(v.Events) != maxEvents || !v.Limited {
		t.Fatal("unbounded")
	}
	if _, ok := parse([]byte(good), now+86401); ok {
		t.Fatal("stale")
	}
	if _, ok := parse([]byte(strings.Replace(good, "headscale.service", "other.service", 1)), now); ok {
		t.Fatal("source")
	}
}

func TestPrivateSocket(t *testing.T) {
	key := strings.Repeat("a", 64)
	sum := sha256.Sum256([]byte(key))
	now := time.Now().Unix()
	reads := 0
	h := handler(netip.MustParseAddr("100.100.10.1"), sum[:], func() ([]byte, error) {
		reads++
		return fmt.Appendf(nil, `{"at":%d,"events":[],"raw":"private"}`, now), nil
	})
	for _, v := range []struct {
		remote, key, address string
		status               int
	}{
		{"100.100.10.2:1", key, path, 403}, {"100.100.10.1:1", "wrong", path, 403}, {"100.100.10.1:1", key, path + "?x", 403},
		{"100.100.10.1:1", key, path, 200}, {"100.100.10.1:1", key, path, 503}} {
		r := httptest.NewRequest("GET", v.address, nil)
		r.RemoteAddr = v.remote
		r.Header.Set("Authorization", "Bearer "+v.key)
		w := httptest.NewRecorder()
		h(w, r)
		if w.Code != v.status || strings.Contains(w.Body.String(), "private") {
			t.Fatal(w.Code)
		}
		if w.Code == 200 {
			now -= 1000
		}
	}
	if reads != 2 {
		t.Fatal(reads)
	}
}

func TestNewestEntriesSurviveReverseJournal(t *testing.T) {
	var buf strings.Builder
	for i := 0; i <= maxEvents; i++ {
		fmt.Fprintf(&buf, `{"_SYSTEMD_UNIT":"headscale.service","__REALTIME_TIMESTAMP":"%d000000","MESSAGE":"INF node connected node.id=5 "}`+"\n", 1731000000-i)
	}
	out, e := scanEvents(strings.NewReader(buf.String()), 1731000000, true)
	if e != nil || len(out.Events) != maxEvents || !out.Limited || out.Events[0].At != 1731000000-maxEvents+1 || out.Events[maxEvents-1].At != 1731000000 {
		t.Fatal("newest entries were truncated")
	}
}

func TestRecentAndLongWindows(t *testing.T) {
	now := time.Now().Unix()
	old := record{At: now - 60, Events: []event{{now - 30*day - 1, "1", "connected"}, {now - 20*day, "2", "connected"}, {now - day*3, "3", "connected"}, {now - 100, "4", "disconnected"}}}
	latest := record{At: now, Events: []event{{now - 100, "4", "disconnected"}, {now - 2, "4", "connected"}}}
	month, recent := mergeWindow(old, latest)
	if len(month.Events) != 4 || len(recent.Events) != 2 || month.Events[0].ID != "2" {
		t.Fatalf("invalid merge: %+v", month)
	}
	key := strings.Repeat("f", 64)
	hash := sha256.Sum256([]byte(key))
	h := histories(netip.MustParseAddr("100.64.1.1"), hash[:], func() ([]byte, error) { return json.Marshal(recent) }, func() ([]byte, error) { return json.Marshal(month) })
	for endpoint, want := range map[string]int{path: 2, path + "/7d": 3, path + "/30d": 4, path + "/31d": 0, path + "/30d?all": 0} {
		r := httptest.NewRequest("GET", endpoint, nil)
		r.RemoteAddr = "100.64.1.1:123"
		r.Header.Set("Authorization", "Bearer "+key)
		w := httptest.NewRecorder()
		h(w, r)
		var out record
		if want == 0 {
			if w.Code != 403 {
				t.Fatal(w.Code)
			}
		} else if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Events) != want {
			t.Fatal(endpoint, w.Code, len(out.Events))
		}
	}
	lots := record{At: now, Events: make([]event, longLimit+5)}
	for i := range lots.Events {
		lots.Events[i] = event{now - int64(len(lots.Events)-i), "5", "connected"}
	}
	m, d := mergeWindow(record{}, lots)
	if !m.Limited || !d.Limited || len(m.Events) != longLimit || len(d.Events) != maxEvents || m.Events[0].At != now-longLimit {
		t.Fatal("truncation")
	}
}
