package main

import (
	"strings"
	"testing"
	"time"
)

const linkBaseConfig = "hostname test\nip http ssl enable\nip http ssl port 8443\nip http proxy other\n    upstream http 127.0.0.1 9000\n    domain ndns\n    security-level public"
const linkProxyBlock = "\nip http proxy files\n    upstream http 127.0.0.1 18100\n    domain ndns\n    ssl redirect\n    security-level public"

func TestPublicLinkCloudAccess(t *testing.T) {
	_, _, l := linkFixture(t)
	for _, mode := range []string{"direct", "cloud", "auto", ""} {
		status := " name: box\n domain: example.net\n access: " + mode + "\n access6: cloud\n direct: no"
		for _, port := range []string{"443", "5083", "5443", "8083", "8443", "65083", "9443", "8080"} {
			config := "ip http ssl enable\nip http ssl port " + port
			n := linkNative{hint: linkDomainHint(status, config), access: linkAccess(status), config: config}
			blocked := mode == "cloud" && (port == "9443" || port == "8080")
			l.Domain = n.hint
			if n.hint == "" || (mode != "auto" && n.access != mode) || (mode == "auto" && n.access != "") || n.blocked(l) != blocked || (n.status(l) == "ready") == blocked {
				t.Fatalf("access=%q port=%s %+v", mode, port, n)
			}
			l.Domain = strings.Replace(n.hint, "files.", "other.", 1)
			if n.blocked(l) != blocked {
				t.Fatal("sibling subdomain")
			}
			l.Domain = "downloads.example.net:9443"
			if n.blocked(l) {
				t.Fatal("unrelated name")
			}
			other := l
			other.Domain, other.Mode = n.hint, "vps"
			if n.blocked(other) {
				t.Fatal("VPS must be independent")
			}
		}
	}
}

func TestPublicLinkProxyScope(t *testing.T) {
	_, _, l := linkFixture(t)
	n := linkNative{hint: l.Domain, config: linkBaseConfig}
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
	for _, block := range []string{strings.Replace(linkProxyBlock, "security-level public", "security-level private", 1),
		strings.Replace(linkProxyBlock, "ssl redirect", "no ssl redirect", 1), linkProxyBlock + "\n    auth", linkProxyBlock + "\n    ssl redirect"} {
		alt := n
		alt.config = linkBaseConfig + block
		if alt.status(l) != "conflict" || alt.filesPort() != 0 {
			t.Fatalf("unrecognized proxy accepted %q", block)
		}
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
	for _, mode := range []string{"ok", "dirty", "occupied", "create rejected", "upstream rejected", "rejected", "redirect rejected", "public rejected", "missing domain", "concurrent", "inactive", "reply lost"} {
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
				case filesProxy:
					wrote++
					if mode == "create rejected" {
						r.Code = 123
						break
					}
					live += "\n" + filesProxy + "\n    ssl redirect\n    security-level private"
				case filesProxy + " upstream http 127.0.0.1 18100":
					if mode == "upstream rejected" || !strings.Contains(live, "\n"+filesProxy+"\n") {
						r.Code = 123
						break
					}
					live = strings.Replace(live, filesProxy+"\n", filesProxy+"\n    upstream http 127.0.0.1 18100\n", 1)
				case filesProxy + " domain ndns":
					if mode == "rejected" {
						r.Code = 1
						break
					}
					if mode != "missing domain" {
						live = strings.Replace(live, "\n    ssl redirect", "\n    domain ndns\n    ssl redirect", 1)
					}
				case filesProxy + " ssl redirect":
					if mode == "redirect rejected" {
						r.Code = 1
						break
					}
				case filesProxy + " security-level public":
					if !strings.HasSuffix(live, "domain ndns\n    ssl redirect\n    security-level private") {
						t.Fatal("public grant out of order")
					}
					if mode == "public rejected" {
						r.Code = 1
						break
					}
					live = strings.Replace(live, "security-level private", "security-level public", 1)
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
				if (strings.HasSuffix(mode, "rejected") || mode == "inactive" || mode == "missing domain") && live != linkBaseConfig {
					t.Fatal("failed rollback")
				}
				if mode == "concurrent" && !strings.Contains(live, "new separate edit") {
					t.Fatal("lost concurrent changes")
				}
			}
		})
	}
}
