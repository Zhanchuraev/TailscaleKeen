package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const rescueTestIndex = "Package: nano\nStatus: install ok installed\nVersion: 8.0-1\nDescription: private\n\nPackage: other\nVersion: 1.0\nStatus: deinstall ok not-installed\n\nPackage: htop\nVersion: 3.2\nStatus: install user installed"

func TestRescueInventory(t *testing.T) {
	index := rescuePackages(rescueTestIndex)
	if index != "htop\t3.2\nnano\t8.0-1\n" {
		t.Fatal(index)
	}
	if rescuePackages(strings.ReplaceAll(rescueTestIndex, "\n", "\r\n")) != index {
		t.Fatal("crlf")
	}
	for _, bad := range []string{"-f", "foo bar", ";cmd", "../path"} {
		if rescuePackages(strings.Replace(rescueTestIndex, "nano", bad, 1)) != "" {
			t.Fatal("unsafe package", bad)
		}
	}
	if rescuePackages(strings.Replace(rescueTestIndex, "8.0-1", "bad value", 1)) != "" {
		t.Fatal("unsafe version")
	}
	d := rescuePackageDiff(index, "nano\t7.9\n")
	if d["count"] != 2 || d["missing"] != 1 || d["changed"] != 1 || d["compared"] != true {
		t.Fatal(d)
	}
	d = rescuePackageDiff(index, "")
	if d["missing"] != 0 || d["compared"] != false {
		t.Fatal("unknown target claimed as missing", d)
	}
}

func TestRescueWizard(t *testing.T) {
	vol := usbFixture(t)
	src := t.TempDir()
	m := rescueInfo{Format: 1, Model: "router", Arch: "arm64", Firmware: "5.1", Created: 1}
	for _, p := range []string{"etc/demo/demo.conf", "etc/config/demo", "etc/tailscale-panel/auth.json", "etc/init.d/secret.json", "etc/ssh/key.conf", "etc/opkg.conf", "etc/bin.json", "bin/demo", "etc/app.sh", "etc/other/credentials"} {
		usbTestWrite(t, src, p, "secret")
	}
	for _, p := range []string{"bin/demo", "etc/bin.json"} {
		if e := os.Chmod(filepath.Join(src, p), 0700); e != nil {
			t.Fatal(e)
		}
	}
	if e := os.Symlink("/opt/etc/demo/demo.conf", filepath.Join(src, "etc/link.conf")); e != nil {
		t.Fatal(e)
	}
	usbTestWrite(t, src, "lib/opkg/status", rescueTestIndex)
	write := func(dst io.Writer) error { return rescueCreate(src, m, []byte(strings.Repeat("startup", 20)), dst) }
	var report rescueStats
	file, e := rescueArchive(vol, m, false, write, &report)
	if e != nil {
		t.Fatal(e)
	}
	first, e := rescueWizard(vol, m, file, "", rescuePreview, &report)
	if e != nil || first["compatible"] != true || first["settings"] != 2 || first["programs"] != 1 || first["packages"].(M)["count"] != 2 {
		t.Fatal(e, first)
	}
	entries := rescueIndex(report)
	if len(entries) != 2 || entries[0].Name != "opt/etc/config/demo" || entries[1].Name != "opt/etc/demo/demo.conf" {
		t.Fatalf("catalog: %v", entries)
	}
	if bytes.Contains(jsonBytes(first), []byte("secret")) || bytes.Contains(jsonBytes(first), []byte("private")) {
		t.Fatal("status disclosed archive contents")
	}
	other := m
	other.Model = "different"
	plan, e := rescueWizard(vol, other, file, "", rescuePreview, nil)
	if e != nil {
		t.Fatal(e)
	}
	chosen, e := rescueStage(vol, other, file, gs(plan, "revision"), rescuePortable, nil, []string{"2"})
	if e != nil || chosen["selected"] != 1 || chosen["readback"] != true {
		t.Fatal(e, chosen)
	}
	dir := filepath.Join(vol.root, gs(chosen, "destination"))
	if _, e = os.Stat(filepath.Join(dir, entries[0].Name)); !os.IsNotExist(e) {
		t.Fatal("unselected config written", e)
	}
	if b, e := os.ReadFile(filepath.Join(dir, entries[1].Name)); e != nil || string(b) != "secret" {
		t.Fatal("selected config", e)
	}
	for _, bad := range [][]string{{}, {"0"}, {"1", "1"}, {"3"}, {"01"}, {"../demo"}} {
		if _, e := rescueStage(vol, other, file, gs(plan, "revision"), rescuePortable, nil, bad); e == nil {
			t.Fatal("accepted invalid selection", bad)
		}
	}
	next := m
	next.Created++
	fresh, e := rescueWizard(vol, next, file, "", rescuePreview, nil)
	if e != nil || gs(first, "revision") != gs(fresh, "revision") {
		t.Fatal("changing clock invalidated revision", e)
	}
	for _, key := range []string{"model", "arch", "firmware"} {
		t.Run(key, func(t *testing.T) {
			target := m
			switch key {
			case "model":
				target.Model = "new router"
			case "arch":
				target.Arch = "mipsle"
			case "firmware":
				target.Firmware = "5.2"
			}
			plan, e := rescueWizard(vol, target, file, "", rescuePreview, nil)
			if e != nil || plan["compatible"] != false || plan["ready"] != false || plan["portable"] != true || plan["source"].(M)[key] == plan[key] {
				t.Fatal(e, plan)
			}
			rev := gs(plan, "revision")
			if _, e := rescueProcess(vol, target, file, rev); !errors.Is(e, errRescueIncompatible) {
				t.Fatal("accepted full restore", e)
			}
			if _, e := rescueWizard(vol, target, file, gs(first, "revision"), rescuePortable, nil); e == nil {
				t.Fatal("revision not bound to target")
			}
			migrated, e := rescueWizard(vol, target, file, rev, rescuePortable, nil)
			if e != nil || migrated["readback"] != true || migrated["configsOnly"] != true {
				t.Fatal(e, migrated)
			}
			dir := filepath.Join(vol.root, gs(migrated, "destination"))
			for _, p := range []string{"opt/etc/demo/demo.conf", "opt/etc/config/demo", "entware-packages.tsv"} {
				s, e := os.Stat(filepath.Join(dir, p))
				if e != nil || s.Mode().Perm() != 0600 {
					t.Fatal(e, p)
				}
			}
			for _, p := range []string{"opt/bin", "opt/lib", "startup-config.txt", "router.json", "opt/etc/ssh", "opt/etc/init.d", "opt/etc/opkg.conf", "opt/etc/bin.json", "opt/etc/tailscale-panel", "opt/etc/link.conf", "opt/etc/app.sh", "opt/etc/other"} {
				if _, e := os.Lstat(filepath.Join(dir, p)); !os.IsNotExist(e) {
					t.Fatal("unexpected portable material", p)
				}
			}
			if b, e := os.ReadFile(filepath.Join(dir, "entware-packages.tsv")); e != nil || string(b) != rescuePackages(rescueTestIndex) {
				t.Fatal("manifest", e)
			}
		})
	}
	restored, e := rescueProcess(vol, m, file, gs(first, "revision"))
	if e != nil || restored["readback"] != true || restored["configsOnly"] != false {
		t.Fatal(e, restored)
	}
	dir = filepath.Join(vol.root, gs(restored, "destination"))
	for _, p := range []string{"opt/bin/demo", "opt/lib/opkg/status", "opt/etc/demo/demo.conf", "entware-packages.tsv", "startup-config.txt"} {
		if _, e := os.Stat(filepath.Join(dir, p)); e != nil {
			t.Fatal(e)
		}
	}
}

func TestRescueWizardForeignStaging(t *testing.T) {
	vol := usbFixture(t)
	src := t.TempDir()
	m := rescueInfo{Format: 1, Model: "router", Arch: "arm64", Firmware: "5.1"}
	foreign := m
	foreign.Model = "other"
	usbTestWrite(t, src, "bin/program", "contents")
	write := func(dst io.Writer) error {
		return rescueCreate(src, foreign, []byte(strings.Repeat("startup", 20)), dst)
	}
	if _, e := rescueStore(vol, m, write); e == nil {
		t.Fatal("foreign archive recorded as native")
	}
	file, e := rescueArchive(vol, m, true, write, nil)
	if e != nil {
		t.Fatal(e)
	}
	plan, e := rescueWizard(vol, m, file, "", rescuePreview, nil)
	if e != nil || plan["portable"] != false || plan["compatible"] != false {
		t.Fatal(e, plan)
	}
	if _, e := rescueWizard(vol, m, file, gs(plan, "revision"), rescuePortable, nil); e == nil {
		t.Fatal("empty migration")
	}
	if e := os.Truncate(filepath.Join(vol.root, rescueFolder, file), 60); e != nil {
		t.Fatal(e)
	}
	if _, e := rescueWizard(vol, m, file, "", rescuePreview, nil); e == nil {
		t.Fatal("incomplete stream accepted")
	}
	if rows, e := os.ReadDir(filepath.Join(vol.root, rescueFolder)); e != nil || len(rows) != 1 {
		t.Fatal("partial staging", e)
	}
}
