package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRecoveryClientScript(t *testing.T) {
	const tun = "opkgtun0"
	const state = "/opt/var/tailscaled.state"
	script := freshInitScript(tun)
	if got := recoveryStatePath(script, tun); got != state {
		t.Fatalf("fresh install state %q", got)
	}
	for _, bad := range []string{
		strings.Replace(script, "ENABLED=yes", "ENABLED=no", 1),
		strings.Replace(script, "ENABLED=yes", "# ENABLED=yes", 1),
		strings.Replace(script, "PROCS=tailscaled", "PROCS=other", 1),
		strings.Replace(script, state, "/tmp/test.state", 1),
		script + "ENABLED=no\n", script + "--state=" + state + "\n",
		script + "--tun=opkgtun1\n", freshInitScript("opkgtun1"),
	} {
		if got := recoveryStatePath(bad, tun); got != "" {
			t.Fatalf("unsafe service armed %q for %q", got, bad)
		}
	}
}

func TestRecoveryClientIntent(t *testing.T) {
	s := NewService(t.TempDir())
	fresh := func() M {
		return M{"backend_state": "Running", "online": true, "self": M{"ID": "123"}, "prefs": M{"WantRunning": true, "ControlURL": "https://controller.example.test"}}
	}
	if !recoveryRunning(fresh()) {
		t.Fatal("valid intent rejected")
	}
	for _, update := range []func(M){
		func(m M) { m["backend_state"] = "Stopped" },
		func(m M) { m["backend_state"] = "Starting" },
		func(m M) { m["backend_state"] = "NeedsLogin" },
		func(m M) { m["backend_state"] = "NeedsMachineAuth" },
		func(m M) { m["online"] = false },
		func(m M) { gm(m, "prefs")["WantRunning"] = false },
		func(m M) { delete(m, "prefs") },
		func(m M) { delete(m, "self") },
		func(m M) { gm(m, "self")["Expired"] = true },
		func(m M) { m["auth_url"] = "https://example.test/" },
	} {
		m := fresh()
		update(m)
		s.recoveryClient.set(&clientWitness{realm: "old"})
		if s.recoveryClientCheck(m) != "offline" || s.recoveryClient.get() != nil {
			t.Fatalf("retained intent after %v", m)
		}
	}
	s.recoveryClient.set(&clientWitness{realm: "old"})
	s.clearRecoveryClient()
	if s.recoveryClient.get() != nil || s.recoveryClientCheck(nil) != "unavailable" || s.recoveryClientRepair(nil) == nil {
		t.Fatal("watchdog armed without a recent sample")
	}
	if s.recoveryClientCheck(fresh()) != "unavailable" || s.recoveryClientRepair(fresh()) == nil {
		t.Fatal("armed outside live installation")
	}
}

func TestRecoveryClientEvidence(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state")
	write := func() {
		t.Helper()
		if e := os.WriteFile(p, []byte("example"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	write()
	fi, e := os.Lstat(p)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now()
	w := &clientWitness{realm: "example", pid: "23-123", at: now, files: map[string]os.FileInfo{p: fi}}
	if !w.unchanged(now) || w.unchanged(now.Add(16*time.Minute)) || w.unchanged(now.Add(-time.Second)) {
		t.Fatal("invalid freshness guard")
	}
	w.expires = now.Add(time.Second)
	if !w.unchanged(now) || w.unchanged(w.expires) {
		t.Fatal("expired client accepted")
	}
	if e := os.Rename(p, p+".old"); e != nil {
		t.Fatal(e)
	}
	if w.unchanged(now) {
		t.Fatal("missing state accepted")
	}
	write()
	if e := os.Chtimes(p, fi.ModTime(), fi.ModTime()); e != nil {
		t.Fatal(e)
	}
	if w.unchanged(now) {
		t.Fatal("replacement state accepted")
	}
}

func TestRecoveryClientSocket(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s")
	listen := func() *net.UnixListener {
		t.Helper()
		l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = l.Close() })
		return l
	}
	l := listen()
	l.SetUnlinkOnClose(false)
	const pid = "34-123"
	timeout := recoverySocket(path, 50*time.Millisecond)
	if !errors.Is(timeout, context.DeadlineExceeded) || recoveryServiceAction(pid, pid, true, timeout) != "restart" {
		t.Fatalf("timeout was not identified: %v", timeout)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	refused := recoverySocket(path, time.Second)
	if !errors.Is(refused, syscall.ECONNREFUSED) || recoveryServiceAction(pid, "", true, refused) != "start" {
		t.Fatalf("stale socket was not identified: %v", refused)
	}
	for _, tc := range []struct {
		current string
		known   bool
		err     error
	}{
		{"", false, refused}, {"", true, timeout}, {pid, false, timeout}, {"34-124", true, timeout},
		{pid, true, refused}, {pid, true, nil}, {"", true, syscall.ENOENT}, {"", true, syscall.EACCES},
	} {
		if got := recoveryServiceAction(pid, tc.current, tc.known, tc.err); got != "" {
			t.Fatalf("unsafe %q for %v", got, tc)
		}
	}
	w := &clientWitness{pid: pid, socket: path, control: "https://controller.example.test"}
	if got := w.action("", true, func(string) bool { return false }); got != "" {
		t.Fatalf("attempted %s when controller was unavailable", got)
	}
	if got := w.action("", true, func(target string) bool { return target == w.control }); got != "start" {
		t.Fatalf("missed confirmed crash: %s", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := recoveryServiceAction(pid, "", true, recoverySocket(path, time.Second)); got != "" {
		t.Fatalf("clean service stop triggered %s", got)
	}
	l = listen()
	srv := &http.Server{Handler: http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.WriteHeader(http.StatusForbidden)
	})}
	go func() { _ = srv.Serve(l) }()
	defer srv.Close()
	if err := recoverySocket(path, 2*time.Second); err != nil {
		t.Fatalf("responsive local API returned %v", err)
	}
}
