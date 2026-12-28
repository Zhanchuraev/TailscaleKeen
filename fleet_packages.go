package main

import (
	"context"
	"regexp"
	"strings"
	"time"
)

type fleetPackagesKey struct{}

var packageRow = regexp.MustCompile(`^([a-z0-9][a-z0-9+._-]{0,80}) - ([A-Za-z0-9.:_+~-]{1,128}) - ([A-Za-z0-9.:_+~-]{1,128})$`)

// The owner can refresh the catalog and upgrade individual non-service utilities.
// Never expose install, removal, command strings, raw feed output or blanket upgrade.
func packageSelectable(name string) bool {
	switch name {
	case "nano", "htop", "tree", "less", "ncdu", "mc", "file", "duf", "pv", "bat", "ripgrep", "tmux", "screen", "btop", "vim", "unzip", "zip", "jq":
		return true
	}
	return false
}
func hubPackageRequest(p M) bool {
	switch gs(p, "action") {
	case "list":
		return len(p) == 1
	case "refresh":
		return len(p) == 2 && p["confirm"] == true
	case "upgrade":
		return len(p) == 4 && p["confirm"] == true && packageSelectable(gs(p, "name")) && serviceScopeRE.MatchString(gs(p, "revision"))
	}
	return false
}
func packageRows(out string) []M {
	rows := []M{}
	for line := range strings.SplitSeq(out, "\n") {
		m := packageRow.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		rows = append(rows, M{"name": m[1], "old": m[2], "next": m[3], "allowed": packageSelectable(m[1]), "revision": policyRevision(M{"row": m[0]})})
		if len(rows) >= 256 {
			break
		}
	}
	return rows
}
func (s *Service) hubPackages(ctx context.Context, p M) (M, error) {
	if !hubPackageRequest(p) || !s.hub.packages.TryLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.hub.packages.Unlock()
	if !s.jobs.lock.TryLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.jobs.lock.Unlock()
	var result M
	err := withOpLock(s.state, func() error {
		if s.fleetControlBusy() {
			return E(fleetBusy, 409)
		}
		var e error
		result, e = s.runHubPackage(ctx, p)
		return e
	})
	return result, err
}
func (s *Service) runHubPackage(ctx context.Context, p M) (M, error) {
	fail := E(fleetControlUnknown, 409)
	execute := func(args ...string) (string, error) {
		if ctx.Err() != nil || s.updateActive() {
			return "", fail
		}
		r, e := run(append([]string{"/opt/bin/opkg"}, args...), 42*time.Second, true, "")
		if e != nil || r.Code != 0 {
			return "", fail
		}
		return r.Stdout, nil
	}
	if p["action"] == "refresh" {
		if _, e := execute("update"); e != nil {
			return nil, e
		}
	}
	catalog, e := execute("list-upgradable")
	if e != nil {
		return nil, e
	}
	rows := packageRows(catalog)
	if p["action"] == "upgrade" {
		name := gs(p, "name")
		expected := ""
		for _, row := range rows {
			if name == gs(row, "name") && p["revision"] == row["revision"] && row["allowed"] == true {
				expected = gs(row, "next")
			}
		}
		if expected == "" {
			return nil, E(fleetStale, 409)
		}
		s.event("fleet_package_start", M{"package": name})
		if _, e = execute("upgrade", name); e != nil {
			return nil, e
		}
		status, e := execute("status", name)
		if e != nil || !strings.Contains("\n"+status+"\n", "\nVersion: "+expected+"\n") || !strings.Contains(status, " installed\n") {
			return nil, fail
		}
		s.event("fleet_package_done", M{"package": name})
		return M{"upgraded": name, "version": expected}, nil
	}
	return M{"packages": rows}, nil
}
