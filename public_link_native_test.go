package main

import (
	"strings"
	"testing"
	"time"
)

const linkBaseConfig = "hostname test\nip http ssl enable\nip http ssl port 8443\nip http proxy other\n    upstream http 127.0.0.1 9000\n    domain ndns\n    allow public"
const linkProxyBlock = "\nip http proxy files\n    upstream http 127.0.0.1 18100\n    domain ndns\n    allow public"

func TestPublicLinkProxyScope(t *testing.T) {
	_, _, l := linkFixture(t)
	n := linkNative{l.Domain, linkBaseConfig}
	if n.status(l) != "ready" {
		t.Fatal("expected offer")
	}
	for _, extra := range []string{"\nip http proxy files", "\nip http proxy Files\n    domain ndns", linkProxyBlock + "\n    preserve-host", linkProxyBlock + "\n    upstream http 127.0.0.1 2222", "\nip http proxy other2\n    upstream http 127.0.0.1 18100"} {
		n.config = linkBaseConfig + extra
		if n.status(l) != "conflict" || n.filesPort() != 0 {
			t.Fatalf("missed conflict %q", extra)
		}
	}
	n.config = linkBaseConfig + linkProxyBlock
	if n.status(l) != "configured" || n.filesPort() != l.Port {
		t.Fatal("configured")
	}
	for _, mutate := range []func(*publicLink){
		func(x *publicLink) { x.Domain = "other.example" },
		func(x *publicLink) { x.Mode = "vps" },
		func(x *publicLink) { x.Port = 8092 },
		func(x *publicLink) { x.Bind = "192.168.10.1" },
		func(x *publicLink) { x.Expires = 1 },
	} {
		c := l
		mutate(&c)
		if n.status(c) != "" {
			t.Fatal("unexpected offer")
		}
	}
}

func TestPublicLinkProxyTransaction(t *testing.T) {
	_, _, l := linkFixture(t)
	l.Domain = "files.router.example.net:8443"
	for _, mode := range []string{"ok", "dirty", "occupied", "rejected", "concurrent", "inactive", "reply lost"} {
		t.Run(mode, func(t *testing.T) {
			d := testPanel(t).svc.devicesExit()
			live, disk := linkBaseConfig, linkBaseConfig
			if mode == "dirty" {
				live += "\nunsaved edit"
			}
			if mode == "occupied" {
				live += linkProxyBlock
				disk = live
			}
			wrote, saved := 0, 0
			d.exec = func(a []string, _ time.Duration, _ bool, _ string) (*RunResult, error) {
				if len(a) != 3 || a[0] != "ndmc" || a[1] != "-c" {
					t.Fatal("unexpected invocation")
				}
				r := &RunResult{}
				switch a[2] {
				case "show running-config":
					r.Stdout = live
				case "more startup-config":
					r.Stdout = disk
				case "show ndns":
					r.Stdout = "name: router\ndomain: example.net\n"
				case filesProxy + " upstream http 127.0.0.1 18100":
					wrote++
					live += "\n" + filesProxy + "\n    upstream http 127.0.0.1 18100"
				case filesProxy + " domain ndns":
					if mode == "rejected" {
						r.Code = 1
						break
					}
					live += "\n    domain ndns"
				case filesProxy + " allow public":
					live += "\n    allow public"
					if mode == "concurrent" {
						live += "\nnew separate edit"
					}
				case "no " + filesProxy:
					live = linkBaseConfig
				case "system configuration save":
					saved++
					disk = live
					if mode == "reply lost" {
						r.Code = 1
					}
				default:
					t.Fatalf("unexpected command %s", a[2])
				}
				return r, nil
			}
			err := d.createFilesProxy(l, func() bool { return mode != "inactive" || wrote == 0 })
			if mode == "ok" || mode == "reply lost" {
				if err != nil || saved != 1 || disk != linkBaseConfig+linkProxyBlock || live != disk {
					t.Fatalf("setup failed %v", err)
				}
			} else {
				if saved != 0 || err == nil {
					t.Fatal("unsafe save")
				}
				if (mode == "dirty" || mode == "occupied") && wrote > 0 {
					t.Fatal("mutated preexisting configuration")
				}
				if (mode == "rejected" || mode == "inactive") && live != linkBaseConfig {
					t.Fatal("failed rollback")
				}
				if mode == "concurrent" && !strings.Contains(live, "new separate edit") {
					t.Fatal("lost concurrent changes")
				}
			}
		})
	}
}
