package main

import (
	"context"
	"os"
	"reflect"
	"testing"
)

func haSetup() (M, M, subnetHARule, M) {
	snap := eventsFixture(M{"ID": "p1", "Online": true, "TailscaleIPs": []string{"100.64.0.2"}}, M{"ID": "p2", "Online": true, "TailscaleIPs": []string{"100.64.0.3"}})
	gm(snap, "prefs")["ControlURL"] = "https://test.invalid"
	r := subnetHARule{"10.12.0.0/24", "p1", "p2", "10.12.0.4", true, 0}
	row := M{"prefix": r.Prefix, "source": "peer", "via": "p1", "online": true, "primary": true, "installed": true}
	return snap, M{"complete": true, "routes": []M{row}}, r, row
}

func TestSubnetHATargets(t *testing.T) {
	_, _, r, _ := haSetup()
	for _, q := range []struct {
		prefix, target string
		auto, ok       bool
	}{
		{r.Prefix, "10.12.0.0", false, false}, {r.Prefix, "10.12.0.255", true, false},
		{r.Prefix, "10.12.1.1", true, false}, {r.Prefix, "", true, false},
		{r.Prefix, r.Target, true, true}, {r.Prefix, "", false, true},
		{"0.0.0.0/0", "", false, false}, {"10.12.0.2/24", "", false, false}, {"100.64.0.0/10", "", false, false},
		{"fd00:1::/64", "", false, true}, {"fd00:1::/64", "fd00:1::2", true, true},
		{"fd00:1::/64", "fd00:1::", true, false}, {"fd00:1::/64", "fd00:1::1%lo", true, false},
		{"fd00:1::/64", "fd00:2::1", true, false}, {"fd7a:115c:a1e0::/64", "fd7a:115c:a1e0::1", true, false},
	} {
		x := r
		x.Prefix = q.prefix
		x.Target = q.target
		x.Auto = q.auto
		if x.valid() != q.ok {
			t.Fatalf("validation %v", q)
		}
	}
}

func TestSubnetHAObservationPrerequisites(t *testing.T) {
	snap, routing, r, row := haSetup()
	check := func(want string) {
		t.Helper()
		v := r.inspect(snap, routing)
		if v.State != want || v.ready() != (want == "backup" || want == "primary") {
			t.Fatalf("want %s got %+v", want, v)
		}
		if !v.ready() && (&subnetHARuntime{}).probe(context.Background(), nil, snap, v) != "skipped" {
			t.Fatal("probe sent")
		}
	}
	check("primary")
	v := r.inspect(snap, routing)
	if !v.FirstSeen || v.SecondSeen {
		t.Fatal(v)
	}
	row["via"] = "p2"
	check("backup")
	row["via"] = "other"
	check("unexpected")
	row["via"] = "p1"
	row["primary"] = false
	check("missing")
	row["primary"] = true
	row["installed"] = false
	check("absent")
	delete(row, "installed")
	check("unavailable")
	row["installed"] = true
	row["online"] = false
	check("down")
	row["online"] = true
	routing["truncated"] = true
	check("unavailable")
	routing["truncated"] = false
	gm(snap, "prefs")["RouteAll"] = false
	check("disabled")
	gm(snap, "prefs")["RouteAll"] = true
	snap["online"] = false
	check("offline")
	snap["online"] = true
	extra := M{"prefix": r.Prefix, "via": "p2", "source": "peer", "primary": true}
	routing["routes"] = []M{row, extra}
	check("ambiguous")
	extra["prefix"] = "10.12.0.0/25"
	check("conflict")
	extra["prefix"] = "10.12.0.128/25"
	check("primary")
	extra["source"] = "local"
	extra["via"] = "br0"
	check("conflict")
	extra["via"] = "ztabc23"
	check("primary")
	if !reflect.DeepEqual(r.inspect(snap, routing).Issues, []string{"zerotier"}) {
		t.Fatal("missing ZT warning")
	}
	extra["source"] = "advertised"
	check("conflict")
}

func TestSubnetHAConfig(t *testing.T) {
	snap, routing, r, row := haSetup()
	s := &Service{state: t.TempDir()}
	realm := monitorRealm(snap)
	c, err := s.haConfig(realm)
	if err != nil {
		t.Fatal(err)
	}
	b := M{"action": "set", "epoch": monitorEpoch(snap), "revision": c.Revision, "primary": r.Primary, "backup": r.Backup, "prefix": r.Prefix, "target": r.Target, "auto": r.Auto, "same_site": true}
	for k, val := range (M{"epoch": "old", "revision": "old", "same_site": false, "backup": "p1", "primary": "p3", "auto": "true", "target": "10.12.0.255", "action": "add"}) {
		saved := b[k]
		b[k] = val
		if _, err := haEdit(c, b, snap, routing); err == nil {
			t.Fatal(k)
		}
		b[k] = saved
	}
	row["via"] = "p3"
	if _, err := haEdit(c, b, snap, routing); err == nil {
		t.Fatal("unknown subnet")
	}
	row["via"] = r.Primary
	out, err := haEdit(c, b, snap, routing)
	if err != nil || len(out.Rules) != 1 || out.Rules[0] != r || len(c.Rules) != 0 {
		t.Fatal(out, err)
	}
	if _, err = haEdit(out, b, snap, routing); err == nil {
		t.Fatal("stale revision")
	}
	if err = writeJSON(s.haPath(realm), out); err != nil {
		t.Fatal(err)
	}
	if reread, err := s.haConfig(realm); err != nil || !reflect.DeepEqual(out, reread) {
		t.Fatal(reread, err)
	}
	if other, err := s.haConfig("other"); err != nil || len(other.Rules) != 0 {
		t.Fatal("cross profile")
	}
	if err = os.WriteFile(s.haPath(realm), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.haConfig(realm); err == nil {
		t.Fatal("corrupt config")
	}
	del, err := haEdit(out, M{"action": "remove", "epoch": monitorEpoch(snap), "prefix": r.Prefix, "revision": out.Revision}, snap, nil)
	if err != nil || len(del.Rules) != 0 || len(out.Rules) != 1 {
		t.Fatal(del, err)
	}
}

func TestSubnetHASwitch(t *testing.T) {
	snap, routing, r, row := haSetup()
	var a subnetHARuntime
	a.bind("one")
	var e monitorEvents
	observe := func(i int, probe string) { a.observe(&e, eventsTime(i).Unix(), r.inspect(snap, routing), snap, probe) }
	observe(1, "unsupported")
	observe(2, "error")
	expectEventKinds(t, &e)
	observe(3, "timeout")
	observe(4, "timeout")
	expectEventKinds(t, &e, "ha_probe")
	observe(5, "echo")
	expectEventKinds(t, &e)
	row["via"] = "p2"
	observe(6, "")
	observe(7, "")
	expectEventKinds(t, &e, "ha_standby")
	row["via"] = "p1"
	observe(8, "")
	expectEventKinds(t, &e)
	_, history := e.lists(eventsTime(10))
	count := 0
	for _, event := range history {
		if event["kind"] == "ha_switch" && event["state"] == "changed" {
			count++
		}
	}
	if count != 2 {
		t.Fatal(history)
	}
	a.bind("other")
	if len(a.results)+len(a.owners) != 0 {
		t.Fatal("cross profile observations")
	}
}
