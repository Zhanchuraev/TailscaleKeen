package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func segmentModel(t *testing.T) (segmentHost, segmentMove, *[]string) {
	t.Helper()
	calls := []string{}
	h := segmentHost{root: t.TempDir(), uid: uint32(os.Geteuid())}
	write := func(name, value string, mode os.FileMode) {
		t.Helper()
		path := h.path(name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(segmentAdapter, "model launcher", 0700)
	write(segmentProgram, "model executable", 0700)
	a, _ := digestFile(h.path(segmentAdapter))
	b, _ := digestFile(h.path(segmentProgram))
	trust := segmentTrust{a, b, []string{"192.168.9.0/24"}}
	write(segmentTrustFile, string(jsonBytes(trust)), 0600)
	write(segmentWork+"/pid", "4321\n", 0600)
	write(segmentWork+"/lock", "", 0600)
	if err := os.MkdirAll(h.path("/proc/4321"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(segmentProgram, h.path("/proc/4321/exe")); err != nil {
		t.Fatal(err)
	}
	h.control = func(path, action string) error {
		calls = append(calls, action)
		switch {
		case path == segmentSavedLauncher && action == "stop":
			write(segmentWork+"/owned", "", 0600)
			return os.Remove(h.path(segmentWork + "/pid"))
		case path == segmentAdapter && action == "start":
			write(segmentWork+"/pid", "4321\n", 0600)
			return nil
		}
		t.Fatalf("unexpected call %s %s", path, action)
		return nil
	}
	return h, segmentMove{Trust: trust, PID: "4321"}, &calls
}

func TestSegmentHandoverRoundTrip(t *testing.T) {
	h, m, calls := segmentModel(t)
	if v := h.withTrust(segmentChecks{Transition: "ready"}); v.Trust != "verified" || !slices.Equal(v.Reserves, m.Trust.Exclusions) {
		t.Fatal(v)
	}
	idle := func() bool { return true }
	if err := h.execute(m, idle, func() error {
		if !h.absent(segmentAdapter) {
			t.Fatal("launcher left active")
		}
		*calls = append(*calls, "apply")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if v := h.withTrust(segmentChecks{Transition: "parked"}); v.Trust != "verified" {
		t.Fatal(v)
	}
	m.Restore, m.PID = true, ""
	if err := h.execute(m, idle, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.trusted(false); !ok || !slices.Equal(*calls, []string{"stop", "apply", "start"}) {
		t.Fatal(*calls)
	}
}

func TestSegmentHandoverFailClosed(t *testing.T) {
	for _, name := range []string{"busy", "launcher", "config", "trust", "program", "owner", "symlink", "journal", "pid", "collision", "pending", "startup"} {
		t.Run(name, func(t *testing.T) {
			h, m, calls := segmentModel(t)
			idle := true
			write := func(path, value string) {
				if e := os.WriteFile(h.path(path), []byte(value), 0600); e != nil {
					t.Fatal(e)
				}
			}
			switch name {
			case "busy":
				idle = false
			case "launcher":
				write(segmentAdapter, "other")
			case "config":
				write(segmentTrustFile, `{"program_sha256":"other"}`)
			case "trust":
				if e := os.Chmod(h.path(segmentTrustFile), 0644); e != nil {
					t.Fatal(e)
				}
			case "program":
				write(segmentProgram, "other")
			case "owner":
				h.uid++
			case "symlink":
				if e := os.Rename(h.path(segmentAdapter), h.path(segmentAdapter+".new")); e != nil {
					t.Fatal(e)
				}
				if e := os.Symlink(h.path(segmentAdapter+".new"), h.path(segmentAdapter)); e != nil {
					t.Fatal(e)
				}
			case "journal":
				write(segmentWork+"/owned", "192.168.7.0/24")
			case "pid":
				write(segmentWork+"/pid", "1")
			case "collision":
				write(segmentSavedLauncher, "backup")
			case "pending":
				m.PID = "1234"
			case "startup":
				m.Trust.Exclusions = []string{}
			}
			if err := h.execute(m, func() bool { return idle }, func() error { t.Fatal("applied unsafe plan"); return nil }); err == nil || len(*calls) != 0 {
				t.Fatal(err, *calls)
			}
		})
	}
}

func TestSegmentHandoverRollbackGuard(t *testing.T) {
	for _, undoOK := range []bool{false, true} {
		h, m, calls := segmentModel(t)
		idle := true
		err := h.execute(m, func() bool { return idle }, func() error { idle = undoOK; return errors.New("simulated failure") })
		if err == nil || !slices.Equal((*calls)[:1], []string{"stop"}) || slices.Contains(*calls, "start") != undoOK {
			t.Fatal(err, *calls)
		}
		if _, ok := h.trusted(!undoOK); !ok {
			t.Fatal("launcher not preserved")
		}
	}
}

func TestSegmentHandoverSelection(t *testing.T) {
	c, s, _, _ := segmentFixture()
	c["segment_exclusions"] = []string{"192.168.5.0/24"}
	rows := []segmentRouteCheck{{"p", "192.168.5.0/24", ""}, {"p", "192.168.6.0/24", "zerotier"}, {"other", "192.168.7.0/24", ""}, {"p", "192.168.10.0/24", ""}}
	m := segmentMove{LAN: "192.168.1.1/24", Prior: lanOff(), Realm: lanPeerRealm(s), Grants: segmentMoveGrants(c, rows)}
	if !netEqual(m.Grants, M{"p": []string{"192.168.10.0/24"}}) {
		t.Fatal(m.Grants)
	}
	c["peer_routes"] = m.Grants
	if err := m.verify(lanOff(), c, s); err != nil {
		t.Fatal(err)
	}
	c["peer_routes"] = M{}
	if err := m.verify(lanOff(), c, s); err == nil {
		t.Fatal("changed route set accepted")
	}
}

func TestSegmentHandoverTicketSingleOwner(t *testing.T) {
	s := &Service{plans: make(map[string]*Plan)}
	id := randHex(16)
	now := time.Now()
	if err := s.rememberPlan("lan-"+id, &Plan{record: M{"owner": "owner"}, expires: now.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if s.takeSegmentPlan(id, "other", now) != nil || s.takeSegmentPlan(id, "owner", now.Add(time.Minute)) != nil {
		t.Fatal("unreviewed or expired plan")
	}
	var count atomic.Int32
	var wg sync.WaitGroup
	for range 24 {
		wg.Go(func() {
			if s.takeSegmentPlan(id, "owner", now) != nil {
				count.Add(1)
			}
		})
	}
	wg.Wait()
	if count.Load() != 1 {
		t.Fatal(count.Load())
	}
}

func TestSegmentHandoverDaemonStillClearing(t *testing.T) {
	h, _, _ := segmentModel(t)
	if err := os.Remove(h.path(segmentWork + "/pid")); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(h.path(segmentWork + "/lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.daemon(false, nil); ok {
		t.Fatal("missing pidfile trusted despite lock")
	}
}
