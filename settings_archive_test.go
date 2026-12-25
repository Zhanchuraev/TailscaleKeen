package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSettingsArchiveIsolatesCorruption(t *testing.T) {
	s := &Service{state: t.TempDir()}
	dir := filepath.Join(s.state, "backups")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	id := func(n int) string { return fmt.Sprintf("%024x", n) }
	file := func(n int) string { return filepath.Join(dir, id(n)+".json") }
	for i := 0; i < 30; i++ {
		entry := M{"id": id(i), "schema": 1, "created_at": 1700000000, "settings": M{"hostname": "router", "routes": []string{"192.168.1.0/24"}}}
		switch i {
		case 0:
			entry["id"] = id(22)
		case 1:
			entry["settings"] = nil
		case 2:
			entry["settings"] = M{"hostname": true}
		case 3:
			entry["schema"] = 2
		case 4:
			entry["created_at"] = nil
		}
		if e := writeJSON(file(i), entry); e != nil {
			t.Fatal(e)
		}
	}
	if e := os.WriteFile(file(5), []byte("{"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(file(29), file(30)); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(file(31), make([]byte, (2<<20)+1), 0600); e != nil {
		t.Fatal(e)
	}
	when := time.Unix(1600000000, 0)
	for n := 0; n < 30; n++ {
		if e := os.Chtimes(file(n), when, when); e != nil {
			t.Fatal(e)
		}
	}
	p := s.backupPage(1)
	if p["total"] != 32 || p["pages"] != 2 || len(p["items"].([]M)) != 25 {
		t.Fatal(p)
	}
	q := s.backupPage(99999999)
	if q["page"] != 2 || len(q["items"].([]M)) != 7 {
		t.Fatal(q)
	}
	all := append(p["items"].([]M), q["items"].([]M)...)
	bad := 0
	for _, row := range all {
		k := gs(row, "id")
		if gb(row, "damaged") {
			bad++
			if _, err := s.getBackup(k); err == nil || s.deleteBackup(k) == nil {
				t.Fatal("damaged archive allowed", k)
			}
		} else if gs(gm(row, "settings"), "hostname") != "router" || gm(row, "settings")["routes"] != nil {
			t.Fatal(row)
		}
	}
	if bad != 8 || gs(all[31], "id") != id(29) {
		t.Fatal(bad, all[31])
	}
	if len(s.backups()) != 32 {
		t.Fatal("legacy index")
	}
	if m, e := s.getBackup(id(29)); e != nil || len(strList(gm(m, "settings")["routes"])) != 1 {
		t.Fatal(m, e)
	}
	if err := s.deleteBackup(id(29)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.getBackup("../" + id(28)); err == nil {
		t.Fatal("invalid id")
	}
}
