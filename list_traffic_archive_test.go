package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestListTrafficArchiveConsent(t *testing.T) {
	s := testPanel(t).svc
	snap := shareTestCLI(t, s)
	realm := monitorRealm(snap)
	dir := s.monitorArchiveDir(realm)
	h := s.bindMonitor(realm)
	now := time.Now().Truncate(time.Second)
	id := listSeriesID("Private name", "system", "", []string{"hidden.example.org"})
	for i := 0; i <= 1; i++ {
		at := now.Add(time.Duration(i-1) * time.Minute)
		h.add(at, monitorPoint{up: true}, monitorCounters{})
		h.lists.add(at.Unix(), &listObservation{flows: map[uint64]listFlow{7: {id, uint64(7 + i), uint64(9 + i)}}})
	}
	change := func(args M) {
		t.Helper()
		args["confirm"] = true
		args["revision"] = h.archive.uiRevision()
		args["epoch"] = monitorEpoch(snap)
		if _, err := s.setMonitorArchive(args); err != nil || h.archive.fault {
			t.Fatal(err, h.archive)
		}
	}
	file := listTrafficSlot(dir, now.Unix()/86400)
	change(M{"enabled": true})
	if _, err := os.Lstat(file); !os.IsNotExist(err) {
		t.Fatal("unexpected list archive", err)
	}
	change(M{"enabled": true, "lists": true})
	raw, err := os.ReadFile(file)
	if err != nil || strings.Contains(string(raw), "Private name") || strings.Contains(string(raw), "hidden.example.org") {
		t.Fatal("list checkpoint", err)
	}
	change(M{"enabled": true, "devices": true})
	fresh := NewService(s.state).bindMonitor(realm)
	if !fresh.archive.Lists || !fresh.archive.Devices || fresh.lists.stamp != now.Unix() || len(fresh.lists.prev) != 0 {
		t.Fatal(fresh.archive, fresh.lists.stamp)
	}
	foreign := filepath.Join(dir, "lists-not-ours.json")
	if err := os.WriteFile(foreign, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	change(M{"enabled": true, "lists": false})
	if !h.archive.Devices || h.lists.stamp != now.Unix() {
		t.Fatal("unexpected loss of device consent or RAM totals")
	}
	if _, err := os.Lstat(file); !os.IsNotExist(err) {
		t.Fatal("list archive not removed", err)
	}
	change(M{"enabled": true, "lists": true})
	change(M{"enabled": false})
	if _, err := os.Lstat(file); !os.IsNotExist(err) {
		t.Fatal("stale list archive", err)
	}
	if _, err := os.Lstat(foreign); err != nil {
		t.Fatal("removed unrelated file")
	}
}
