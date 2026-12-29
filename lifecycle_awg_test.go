package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAWGInstallerPinnedPair(t *testing.T) {
	dir := t.TempDir()
	calls := 0
	err := stageAWGClient(awgBuild{Tag: awgTag, Base: awgBase, Long: awgLong, Files: awgFiles}, dir, func(url, target, want string, limit int64) error {
		b := awgFiles[calls]
		if url != "https://github.com/LiuTangLei/tailscale/releases/download/v1.106.7/"+b.name+"-linux-arm64" || want != b.sum || limit != b.size || target != filepath.Join(dir, b.name) {
			t.Fatal("untrusted asset selection")
		}
		calls++
		if err := os.WriteFile(target, nil, 0600); err != nil {
			return err
		}
		return os.Truncate(target, limit)
	})
	if err != nil || calls != 2 {
		t.Fatal(calls, err)
	}
	s := NewService(t.TempDir())
	s.ts.bin = filepath.Join(dir, "tailscale")
	if awgClientInstalled(s) {
		t.Fatal("file sizes must never substitute for the two checksums")
	}
	if currentAWG(s) != awgUnknown {
		t.Fatal("an invalid pair fell back to the stock channel")
	}
	if _, err = clientReleaseInfo(s); err == nil {
		t.Fatal("corrupt pair accepted for updates")
	}
	if _, err = updateClient(s, false); err == nil {
		t.Fatal("stock installer accepted a corrupt AWG pair")
	}
}

func TestAWGReceiptAndTransportCannotAuthorizeAReplacement(t *testing.T) {
	s := NewService(t.TempDir())
	s.ts.bin = filepath.Join(t.TempDir(), "tailscale")
	if currentAWG(s) != "" {
		t.Fatal("missing stock client misclassified")
	}
	s.ts.cache = M{"awg_capable": true}
	if currentAWG(s) != awgUnknown || awgClientInstalled(s) {
		t.Fatal("unrecognized fork escaped the guard")
	}
	s.ts.invalidate()
	writeTestJSON(t, filepath.Join(s.state, "client-update", "receipt.json"), M{"channel": "awg", "version": awgTag})
	if currentAWG(s) != awgUnknown || awgClientInstalled(s) {
		t.Fatal("receipt substituted for the binary checksums")
	}
	if _, err := s.executePlan(M{"action": "update_client"}, func(string) {}); err == nil {
		t.Fatal("stock action bypassed channel guard")
	}
	if _, err := updateClient(s, true); err == nil {
		t.Fatal("fresh install bypassed channel guard")
	}
}

func TestAWGUpdatePreservesTransportAndNode(t *testing.T) {
	before := awgState{profile: M{"random_trailers": true}, node: "example", editable: true}
	plan := M{"awg_node": before.node, "awg_revision": policyRevision(before.profile)}
	if !sameAWGState(before, plan) {
		t.Fatal("identical transport rejected")
	}
	for _, different := range []awgState{
		{profile: M{}, node: before.node, editable: true},
		{profile: before.profile, node: "other", editable: true},
		{profile: before.profile, node: before.node, editable: false},
		{profile: before.profile, node: before.node, editable: true, pending: true},
	} {
		if sameAWGState(different, plan) {
			t.Fatal("changed transport accepted")
		}
	}
}

func TestAWGInstallerFailsBeforeActivation(t *testing.T) {
	dir := t.TempDir()
	want := errors.New("checksum failed")
	calls := 0
	err := stageAWGClient(awgBuild{Tag: awgTag, Base: awgBase, Long: awgLong, Files: awgFiles}, dir, func(url, target, sum string, n int64) error { calls++; return want })
	if !errors.Is(err, want) || calls != 1 {
		t.Fatal("continued after failed download", err)
	}
	err = stageAWGClient(awgBuild{Tag: awgTag, Base: awgBase, Long: awgLong, Files: awgFiles}, dir, func(url, target, sum string, n int64) error { return os.WriteFile(target, []byte("short"), 0600) })
	if err == nil {
		t.Fatal("accepted a truncated client")
	}
}

func TestAWGFutureReleasePlanAndRestart(t *testing.T) {
	build := awgBuild{Tag: "v1.108.0-fix.1", Base: "1.108.0", Long: "1.108.0-fix.1-t123456789", Files: awgFiles}
	s := NewService(t.TempDir())
	dir := t.TempDir()
	s.ts.bin = filepath.Join(dir, "tailscale")
	for i, f := range build.Files {
		p := filepath.Join(dir, f.name)
		if err := os.WriteFile(p, []byte(f.name), 0600); err != nil {
			t.Fatal(err)
		}
		build.Files[i].size = 1 << 20
		if err := os.Truncate(p, build.Files[i].size); err != nil {
			t.Fatal(err)
		}
		var err error
		if build.Files[i].sum, err = digestFile(p); err != nil {
			t.Fatal(err)
		}
	}
	plan := M{}
	build.pin(plan)
	if !build.matches(plan) {
		t.Fatal("failed to bind future release to plan")
	}
	other := build
	other.Files[0].size++
	if other.matches(plan) || build.matches(M{"awg_target": build.Tag}) {
		t.Fatal("tag alone accepted")
	}
	if from, err := awgTransition("1.106.6", "1.106.6", "1.106.6", build.Base, func() bool { t.Fatal("spurious downgrade"); return false }); err != nil || from != "" {
		t.Fatal(from, err)
	}
	if checkAWGAck("1.110.0", build.Tag, M{"downgrade_from": "1.110.0", "downgrade_to": awgTag}) == nil {
		t.Fatal("old consent reused for a different build")
	}
	if tag := currentAWG(s); tag != "" {
		t.Fatal("unexpected identity without receipt", tag)
	}
	receipt := M{"channel": "awg", "version": build.Tag, "verified_build": build, "cli_sha256": build.Files[0].sum, "daemon_sha256": build.Files[1].sum}
	file := filepath.Join(s.state, "client-update", "receipt.json")
	writeTestJSON(t, file, receipt)
	restarted := NewService(s.state)
	restarted.ts.bin = s.ts.bin
	if tag := currentAWG(restarted); tag != build.Tag || restarted.awgVersion(tag) != build.Long || !awgClientInstalled(restarted) {
		t.Fatal("cannot identify verified release", tag)
	}
	receipt["verified_build"] = other
	writeTestJSON(t, file, receipt)
	if currentAWG(s) != awgUnknown {
		t.Fatal("accepted inconsistent receipt")
	}
	receipt["verified_build"] = build
	writeTestJSON(t, file, receipt)
	if err := os.Truncate(s.ts.bin, 5); err != nil {
		t.Fatal(err)
	}
	if currentAWG(s) != awgUnknown {
		t.Fatal("receipt authorized a truncated binary")
	}
}

func TestAWGSpaceAfterStagingAndBackup(t *testing.T) {
	var old clientFileState
	old[0].size, old[1].size = awgFiles[0].size, awgFiles[1].size
	future := awgBuild{Files: awgFiles}
	future.Files[0].size, future.Files[1].size = 52<<20, 70<<20
	if n := awgSwapSpaceMiB(future, old, nil); n != 206 {
		t.Fatalf("future pair and rollback require 206 MiB, got %d", n)
	}
	old[0].size, old[1].size = 32<<20, 45<<20
	if n := awgSwapSpaceMiB(future, old, []savedFile{{data: []byte("x")}}); n != 208 {
		t.Fatalf("must round up and account for state, got %d", n)
	}
}
