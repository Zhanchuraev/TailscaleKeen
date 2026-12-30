package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The external service is never invoked by the HTTP server. The owner can
// preserve its launcher outside init.d via SSH and put it back unchanged.
const segmentSavedLauncher = "/opt/etc/tsk-home-routes/launcher.before-panel"
const segmentProgram = "/opt/etc/tsk-home-routes/home-routes"

func segmentExecutable(root, path string) bool {
	fi, err := os.Lstat(filepath.Join(root, path))
	return err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0100 != 0 && fi.Mode().Perm()&0022 == 0
}

func segmentProgramPresent(root string) bool {
	fi, err := os.Lstat(filepath.Join(root, filepath.Dir(segmentProgram)))
	return err == nil && fi.IsDir() && fi.Mode().Perm()&0022 == 0 && segmentExecutable(root, segmentProgram)
}

func segmentCanPark(root string) bool {
	_, err := os.Lstat(filepath.Join(root, segmentSavedLauncher))
	return os.IsNotExist(err) && segmentExecutable(root, segmentAdapter) && segmentProgramPresent(root)
}

func segmentParked(root string) bool {
	return segmentExecutable(root, segmentSavedLauncher) && segmentProgramPresent(root)
}

// A migration preview is read-only. Ignore only exact complete adapter
// pairs for this preview. In particular these results must never be used
// as grants; applying a plan always scans the unmodified system again.
func segmentTransitionPreview(current, snap M, addresses []lanAddress, tun string, raw [4]string) segmentChecks {
	active, paired := segmentLegacySelectors(raw[1], raw[0], tun)
	result := segmentChecks{Block: "adapter", Active: active, Transition: "ready"}
	mainLAN := map[string]bool{}
	for _, a := range addresses {
		if a.dev == "br0" {
			mainLAN[a.addr.Masked().String()] = true
		}
	}
	if len(mainLAN) != 1 {
		result.PreviewBlock = "bridge"
	}
	if gs(current, "mode") != "off" {
		result.PreviewBlock = "existing"
	}
	prefs := gm(snap, "prefs")
	if !gb(prefs, "RouteAll") {
		result.PreviewBlock = "accept"
	}
	if gs(prefs, "ExitNodeID") != "" || gs(prefs, "ExitNodeIP") != "" {
		result.PreviewBlock = "exit"
	}
	if !gb(snap, "online") || gs(snap, "backend_state") != "Running" {
		result.PreviewBlock = "offline"
	}
	keep := make([]string, 0)
	for line := range strings.SplitSeq(raw[1], "\n") {
		f := strings.Fields(line)
		if paired[line] && len(f) > 2 && mainLAN[f[2]] {
			continue
		}
		keep = append(keep, line)
		if len(f) > 0 && slices.Contains([]string{"64:", "65:", "66:", "67:", "69:"}, f[0]) &&
			!slices.Equal(f, []string{"69:", "from", "all", "fwmark", "0x80000/0xff0000", "lookup", "main"}) {
			result.PreviewBlock = "busy"
		}
	}
	raw[1] = strings.Join(keep, "\n")
	simulated := evaluateSegmentRoutes(lanOff(), snap, addresses, tun, raw)
	result.Rows = simulated.Rows
	if simulated.Block != "" {
		result.PreviewBlock = simulated.Block
	}
	return result
}
