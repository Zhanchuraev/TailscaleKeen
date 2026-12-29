package main

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"tailscalekeen/internal/deployment"
	"testing"
)

func TestLifecycleOwnContainerAndSite(t *testing.T) {
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	p := deployment.Plan{Name: "office", Domain: "office.example.org", Port: l.Addr().(*net.TCPAddr).Port, Slot: 257, Version: "beta"}
	l.Close()
	s := worker{dir: t.TempDir(), manage: true}
	s.caddy = filepath.Join(s.dir, "Caddyfile")
	if !createOnly(s.caddy, "import tsk-sites/*.caddy\n") || os.Mkdir(filepath.Join(s.dir, "tsk-sites"), 0700) != nil {
		t.Fatal("setup")
	}
	id := strings.Repeat("a", 64)
	project := p.Project()
	state := "running healthy"
	changes, reloads := 0, 0
	s.exec = func(_ context.Context, _ string, args ...string) (string, error) {
		switch args[0] {
		case "ps":
			if args[1] == "--no-trunc" {
				return id, nil
			}
		case "container":
			if args[len(args)-1] != id {
				t.Fatal("not exact id")
			}
			switch args[1] {
			case "inspect":
				return id + " " + project + " headscale " + state, nil
			case "stop":
				state = "exited unhealthy"
			case "start", "restart":
				state = "running starting"
			default:
				t.Fatal("misdirected")
			}
			changes++
		}
		return "", nil
	}
	s.reload = func(_ context.Context, dir string, args ...string) (string, error) {
		if len(args) != 5 || args[2] != s.caddy || dir != s.dir {
			t.Fatal("wrong caddy")
		}
		if args[0] == "reload" {
			reloads++
			if reloads == 1 {
				return "", errors.New("fail once")
			}
		}
		return "", nil
	}
	ctx := t.Context()
	rev := ""
	run := func(action, want string) {
		t.Helper()
		result := map[string]string{}
		s.lifecycle(ctx, p, action, rev, result)
		if result["state"] != want {
			t.Fatalf("%v expected %v: %v", action, want, result)
		}
		if result["revision"] != "" {
			rev = result["revision"]
		}
	}
	run("check", "inspect")
	if got := s.run(ctx, p, true); got != "healthy" {
		t.Fatal(got)
	}
	run("check", "online")
	bad := rev
	rev = strings.Repeat("0", 64)
	run("stop", "changed")
	rev = bad
	run("https", "proxy-error")
	if s.proxy(p) != "off" || reloads != 2 {
		t.Fatal("rollback")
	}
	run("https", "online")
	if s.proxy(p) != "on" {
		t.Fatal("site")
	}
	run("stop", "inspect")
	if changes != 0 {
		t.Fatal("stopped with site still active")
	}
	run("unpublish", "online")
	run("stop", "offline")
	run("start", "pending")
	run("https", "inspect")
	run("restart", "pending")
	project = "foreign"
	run("stop", "inspect")
	project = p.Project()
	os.WriteFile(filepath.Join(s.dir, project, "compose.yaml"), []byte("altered"), 0600)
	run("stop", "inspect")
	if changes != 3 {
		t.Fatal("unapproved change")
	}
}
