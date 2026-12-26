package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestFleetAccessFormat(t *testing.T) {
	realm := lanPeerRealm(lanTestSnapshot())
	grants := make([]fleetGrant, fleetLimit+1)
	for i := range grants {
		grants[i] = fleetGrant{ID: fmt.Sprintf("node-%03d", i), Role: "view"}
	}
	cfg := fleetAccess{realm, grants[:fleetLimit]}
	empty := fleetAccess{realm, []fleetGrant{}}
	if !cfg.valid("123") || cfg.role(grants[0].ID) != "view" || cfg.role(grants[fleetLimit].ID) != "none" || !empty.valid("123") {
		t.Fatal("valid access list rejected or unexpected default role")
	}
	for name, bad := range map[string]fleetAccess{
		"realm":           {"../bad", []fleetGrant{}},
		"null":            {realm, nil},
		"over limit":      {realm, grants},
		"invalid node":    {realm, []fleetGrant{{ID: "100.65.0.18", Role: "wake"}}},
		"self":            {realm, []fleetGrant{{ID: "123", Role: "view"}}},
		"duplicate":       {realm, []fleetGrant{{ID: "a", Role: "view"}, {ID: "a", Role: "wake"}}},
		"order":           {realm, []fleetGrant{{ID: "z", Role: "view"}, {ID: "a", Role: "wake"}}},
		"role":            {realm, []fleetGrant{{ID: "a", Role: "root"}}},
		"implicit denial": {realm, []fleetGrant{{ID: "a", Role: "none"}}},
	} {
		if bad.valid("123") {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestFleetAccessChange(t *testing.T) {
	s, snap := NewService(t.TempDir()), lanTestSnapshot()
	initial, err := s.fleetAccess(snap)
	if err != nil || len(initial.Grants) != 0 || !initial.valid("123") {
		t.Fatal("initial access", err)
	}
	rev := initial.revision()
	want := []fleetGrant{{ID: "node9", Role: "view"}, {ID: "nodeZ", Role: "wake"}}
	p := M{"revision": rev, "grants": []fleetGrant{want[1], want[0]}}
	old, next, err := s.fleetChange(p, snap)
	if err != nil || old.revision() != rev || next.revision() == rev || !slices.Equal(next.Grants, want) {
		t.Fatal("canonical grants", next, err)
	}
	for _, bad := range []M{
		{"revision": rev, "grants": nil},
		{"revision": rev, "grants": []fleetGrant{}},
		{"revision": rev, "grants": want, "force": true},
		{"revision": rev, "grants": []M{{"id": "node9", "role": "view", "admin": true}}},
		{"revision": rev, "grants": []fleetGrant{{ID: "absent", Role: "wake"}}},
		{"revision": rev, "grants": []fleetGrant{{ID: "expired", Role: "view"}}},
		{"revision": rev, "grants": []fleetGrant{{ID: "foreign", Role: "view"}}},
		{"revision": rev, "grants": []fleetGrant{{ID: "node9", Role: "wake"}, {ID: "node9", Role: "view"}}},
		{"revision": next.revision(), "grants": want},
	} {
		if _, _, e := s.fleetChange(bad, snap); e == nil {
			t.Errorf("accepted invalid request %v", bad)
		}
	}
	gm(snap, "prefs")["ShieldsUp"] = true
	if _, _, e := s.fleetChange(p, snap); e == nil {
		t.Fatal("granted access with incoming connections blocked")
	}
}

func TestFleetAccessRealmAndRevocation(t *testing.T) {
	s, snap := NewService(t.TempDir()), lanTestSnapshot()
	cfg := fleetAccess{lanPeerRealm(snap), []fleetGrant{{ID: "missing", Role: "wake"}, {ID: "node9", Role: "view"}}}
	if err := writeJSON(s.fleetPath(cfg.Realm), cfg); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"self", "prefs"} {
		other := lanTestSnapshot()
		if field == "self" {
			gm(other, "self")["ID"] = "456"
		} else {
			gm(other, "prefs")["ControlURL"] = "https://other.example.test"
		}
		current, err := s.fleetAccess(other)
		if err != nil || current.revision() == cfg.revision() || current.role("node9") != "none" {
			t.Fatalf("grants leaked across %s: %v", field, err)
		}
	}
	snap["online"], snap["peers"] = false, []M{}
	p := M{"revision": cfg.revision(), "grants": []fleetGrant{{ID: "missing", Role: "view"}, {ID: "node9", Role: "wake"}}}
	if _, _, err := s.fleetChange(p, snap); err == nil {
		t.Fatal("escalation while offline")
	}
	p["grants"] = []fleetGrant{{ID: "missing", Role: "view"}}
	preview := M{}
	if err := s.planFleetAccess(p, snap, preview); err != nil {
		t.Fatal("cannot revoke and downgrade absent peers", err)
	}
	changes := nativeMaps(preview["changes"])
	if len(changes) != 2 || gs(changes[0], "name") != "missing" || gs(changes[0], "before") != "Просмотр и пробуждение" || gs(changes[0], "after") != "Просмотр" || gs(changes[1], "after") != "Нет доступа" {
		t.Fatal("wrong preview", preview)
	}
	if current, err := s.fleetAccess(snap); err != nil || current.revision() != cfg.revision() {
		t.Fatal("preview mutated grants", err)
	}
}

func TestFleetAccessCorruption(t *testing.T) {
	s, snap := NewService(t.TempDir()), lanTestSnapshot()
	realm := lanPeerRealm(snap)
	path := s.fleetPath(realm)
	cfg := fleetAccess{realm, []fleetGrant{{ID: "node9", Role: "wake"}}}
	check := func(name string) {
		t.Helper()
		got, err := s.fleetAccess(snap)
		if err == nil || err.Error() != fleetDamaged || got.role("node9") != "none" {
			t.Fatalf("%s: unsafe read %v, %v", name, got, err)
		}
		if _, _, err = s.fleetChange(M{"revision": cfg.revision(), "grants": []fleetGrant{}}, snap); err == nil || err.Error() != fleetDamaged {
			t.Fatal("ignored damaged state", name, err)
		}
	}
	data := string(jsonBytes(cfg))
	for name, bad := range map[string]string{
		"partial":       data[:len(data)-1],
		"trailing":      data + "{}",
		"wrong scope":   strings.Replace(data, realm, strings.Repeat("b", 64), 1),
		"unknown field": strings.Replace(data, "{", `{"extra":true,`, 1),
		"invalid role":  strings.Replace(data, "wake", "root", 1),
		"oversize":      data + strings.Repeat(" ", 16<<10),
	} {
		if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		check(name)
	}
	if err := writeJSON(path, cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	check("world readable")
	if err := os.Rename(path, path+".target"); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path+".target", 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path+".target", path); err != nil {
		t.Fatal(err)
	}
	check("symlink")
}

func TestFleetAccessApply(t *testing.T) {
	s := NewService(t.TempDir())
	snap := shareTestCLI(t, s)
	old, err := s.fleetAccess(snap)
	if err != nil {
		t.Fatal(err)
	}
	path := s.fleetPath(old.Realm)
	for _, role := range []string{"view", "wake", "view", "none"} {
		grants := []fleetGrant{}
		notice := fleetGrantStop
		if role != "none" {
			grants = append(grants, fleetGrant{ID: "node9", Role: role})
			notice = fleetGrantNotice
		}
		p := M{"revision": old.revision(), "grants": grants}
		preview := M{}
		if err := s.planFleetAccess(p, snap, preview); err != nil {
			t.Fatal(err)
		}
		rows := nativeMaps(preview["changes"])
		if gs(preview, "message") != notice || len(rows) != 1 || !strings.Contains(gs(rows[0], "name"), "Phone") || gs(rows[0], "before") == gs(rows[0], "after") {
			t.Fatal("unexpected preview", preview)
		}
		record := M{"realm": "different", "params": p}
		if _, err := s.applyFleetAccess(record); err == nil {
			t.Fatal("accepted wrong realm")
		}
		record["realm"] = old.Realm
		result, err := s.applyFleetAccess(record)
		if err != nil {
			t.Fatal("apply", role, err)
		}
		saved, err := s.fleetAccess(snap)
		reply, ok := result.(M)
		if err != nil || saved.role("node9") != role || saved.revision() == old.revision() || !ok || !gb(reply, "ok") || gs(reply, "revision") != saved.revision() {
			t.Fatal("wrong persisted grants", saved, err)
		}
		if _, err := s.applyFleetAccess(record); err == nil || err.Error() != fleetStale {
			t.Fatal("replayed change", err)
		}
		old = saved
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("last grant removal left a file", err)
	}
}
