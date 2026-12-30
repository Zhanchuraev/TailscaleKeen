package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSegmentTransitionPreview(t *testing.T) {
	_, snap, addrs, raw := segmentFixture()
	const cidr = "192.168.10.0/24"
	const first = "64: from 192.168.1.0/24 to 192.168.10.0/24 iif br0 lookup 52 suppress_prefixlength 23"
	const second = "65: from 192.168.1.0/24 to 192.168.10.0/24 iif br0 unreachable"
	priors := raw[1]
	raw[1] += "\n" + first + "\n" + second
	preview := segmentTransitionPreview(lanOff(), snap, addrs, "opkgtun0", raw)
	if !slices.Equal(preview.Active, []string{cidr}) || preview.Block != "adapter" || preview.PreviewBlock != "" || len(preview.Rows) != 1 || preview.Rows[0].Reason != "" || preview.Grants != nil {
		t.Fatal(preview)
	}
	moved := raw
	moved[1] = strings.ReplaceAll(moved[1], "192.168.1.0/24", "192.168.2.0/24")
	if s := segmentTransitionPreview(lanOff(), snap, addrs, "opkgtun0", moved); s.PreviewBlock != "busy" {
		t.Fatal("old LAN silently reused", s)
	}
	if live := evaluateSegmentRoutes(lanOff(), snap, addrs, "opkgtun0", raw); live.Rows[0].Reason != "policy" {
		t.Fatal("preview hid selectors from live check", live)
	}
	for _, rules := range []string{first, second, first + "\n" + second + "\n" + first, "67: from all lookup main", "66: from all lookup 101", "69: from all unreachable"} {
		raw[1] = priors + "\n" + rules
		preview = segmentTransitionPreview(lanOff(), snap, addrs, "opkgtun0", raw)
		if preview.PreviewBlock != "busy" || preview.Grants != nil || len(preview.Active) > 0 {
			t.Fatal(preview, rules)
		}
	}
	raw[1] = priors
	node := nativeMaps(snap["peers"])[0]
	node["Online"] = false
	preview = segmentTransitionPreview(lanOff(), snap, addrs, "opkgtun0", raw)
	if preview.PreviewBlock != "" || preview.Rows[0].Reason != "peer-offline" || len(preview.Active) > 0 {
		t.Fatal(preview)
	}
	if s := segmentTransitionPreview(M{"mode": "all"}, snap, addrs, "opkgtun0", raw); s.PreviewBlock != "existing" {
		t.Fatal(s)
	}
	gm(snap, "prefs")["ExitNodeID"] = "e"
	if s := segmentTransitionPreview(lanOff(), snap, addrs, "opkgtun0", raw); s.PreviewBlock != "exit" {
		t.Fatal(s)
	}
}

func TestSegmentLauncherStages(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{segmentAdapter, segmentProgram} {
		path := filepath.Join(root, p)
		if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(path, []byte("do not run"), 0700); e != nil {
			t.Fatal(e)
		}
	}
	active, backup := filepath.Join(root, segmentAdapter), filepath.Join(root, segmentSavedLauncher)
	if !segmentCanPark(root) || segmentParked(root) {
		t.Fatal("missing active stage")
	}
	if e := os.Rename(active, backup); e != nil {
		t.Fatal(e)
	}
	if segmentCanPark(root) || !segmentParked(root) || segmentAdapterPresent(root) {
		t.Fatal("backup stage")
	}
	if e := os.Symlink(backup, active); e != nil {
		t.Fatal(e)
	}
	if segmentCanPark(root) || !segmentAdapterPresent(root) {
		t.Fatal("unsafe launcher")
	}
}

func TestSegmentReservations(t *testing.T) {
	c, s, addr, raw := segmentFixture()
	params := M{"mode": "all", "bridges": []string{"br0"}, "segment_sources": []string{"p"}, "devices": []string{}, "subnets": []string{}}
	for _, bad := range []any{[]string{"192.168.0.0/12"}, []string{"192.168.10.5/24"}, []string{"10.0.0.0/7"}, []string{"8.8.8.8/32"}, []string{"fd00::/8"}, true, make([]string, 257)} {
		params["segment_exclusions"] = bad
		if _, e := lanNormalize(params); e == nil {
			t.Error("allowed invalid reservation", bad)
		}
	}
	params["segment_exclusions"] = []string{"192.168.10.9/32", "192.168.10.9/32"}
	got, e := lanNormalize(params)
	if e != nil || len(strList(got["segment_exclusions"])) != 1 {
		t.Fatal(got, e)
	}
	old := lanRevision(c)
	c["segment_exclusions"] = got["segment_exclusions"]
	if old == lanRevision(c) {
		t.Fatal("missing revision")
	}
	for _, excluded := range []string{"192.168.10.9/32", "192.168.0.0/16", "192.168.10.0/24"} {
		c["segment_exclusions"] = []string{excluded}
		result := evaluateSegmentRoutes(c, s, addr, "opkgtun0", raw)
		if result.Rows[0].Reason != "excluded" || len(result.Grants) > 0 {
			t.Fatal(result)
		}
	}
	c["segment_exclusions"] = []string{"192.168.11.0/24"}
	result := evaluateSegmentRoutes(c, s, addr, "opkgtun0", raw)
	if len(result.Grants) != 1 || result.Rows[0].Reason != "" {
		t.Fatal(result)
	}
	for i := 0; i < 6; i++ {
		online := i%2 == 1
		nativeMaps(s["peers"])[0]["Online"] = online
		checked := evaluateSegmentRoutes(c, s, addr, "opkgtun0", raw)
		var err error
		c, err = lanRefreshedPolicy(c, checked.Grants)
		if err != nil || (len(segmentDestinations(c)) > 0) != online || len(strList(c["segment_exclusions"])) != 1 {
			t.Fatal(i, c, err)
		}
	}
}
