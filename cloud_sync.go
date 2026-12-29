package main

import (
	"context"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"tailscalekeen/internal/drive"
)

type cloudSyncRuntime struct {
	busy   atomic.Bool
	worker atomic.Pointer[cloudSyncWorker]
}

type cloudSyncWorker struct {
	start    chan cloudSyncPlan
	shutdown <-chan struct{}
}

type cloudSyncRecord struct {
	ID, Name, Stamp string
}

// No new publisher credential. The selected source and exact sealed VPS
// profile must still match at the start of every manual or scheduled run.
type cloudSyncPlan struct {
	Enabled                               bool
	Minutes                               int
	Paths                                 []string
	Last, Next                            int64
	State, Source, Target, Folder, Parent string
	Copies                                map[string]cloudSyncRecord
}

func (s *Service) cloudPlanFile() string { return filepath.Join(s.state, "home-cloud-sync.json") }

func cloudPrivate(path string) bool {
	for name := range strings.SplitSeq(path, "/") {
		name = strings.ToLower(name)
		if name == ".tsk-history" || strings.HasPrefix(name, ".tsk-upload-") {
			return true
		}
	}
	return false
}
func cloudSyncPaths(paths []string) bool {
	if paths == nil || len(paths) > 32 {
		return false
	}
	seen := map[string]bool{}
	size := 0
	for _, p := range paths {
		size += len(p)
		if size > 16384 || !usbPathOK(p) || cloudPrivate(p) || seen[p] {
			return false
		}
		seen[p] = true
	}
	return true
}

func cloudInterval(minutes int) bool {
	switch minutes {
	case 15, 60, 360, 1440:
		return true
	}
	return false
}

func (s *Service) cloudPlan() (cloudSyncPlan, error) {
	var p cloudSyncPlan
	b, e := os.ReadFile(s.cloudPlanFile())
	if os.IsNotExist(e) {
		return cloudSyncPlan{Minutes: 60, Paths: []string{}}, nil
	}
	if e != nil || len(b) > 256<<10 || json.Unmarshal(b, &p) != nil ||
		!cloudInterval(p.Minutes) || !cloudSyncPaths(p.Paths) ||
		p.Enabled && (p.Next <= 0 || len(p.Paths) == 0) ||
		len(p.Paths) > 0 && (!usbIdentity.MatchString(p.Target) || !usbIdentity.MatchString(p.Source) || !drive.Name(p.Folder)) ||
		p.Parent != "" && !drive.ID(p.Parent) {
		return cloudSyncPlan{}, E(fleetStale, 409)
	}
	if p.Copies == nil {
		p.Copies = map[string]cloudSyncRecord{}
	}
	return p, nil
}

func (s *Service) cloudDisk() usbVolume {
	root, err := s.homeCloudRoot()
	if err != nil || !filepath.IsAbs(root) || root == "/" {
		return usbVolume{}
	}
	disk := cloudSyncVolume(root)
	// Check again after pinning the inode, including the installation's
	// volume/owner check. Every child is opened from the pinned root.
	if check, err := s.homeCloudRoot(); err != nil || root != check {
		return usbVolume{}
	}
	return disk
}

func cloudSyncVolume(root string) usbVolume {
	fd, err := syscall.Open(root, usbOPath|syscall.O_NOFOLLOW|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return usbVolume{}
	}
	defer syscall.Close(fd)
	v := usbVolume{root: root, mountID: usbMountID(fd)}
	st, ok := v.safeFD(fd)
	resolved, e := os.Readlink(usbFDPath(fd))
	if !ok || e != nil || resolved != root {
		return usbVolume{}
	}
	v.ID = policyRevision(M{"root": root, "inode": st.Ino})
	return v
}

// Directory replacement must not retarget a saved selection. The underlying
// USB walker pins the opened file and rejects symlinks, hard links and mounts.
func cloudSyncOpen(v usbVolume, name string) (*os.File, error) {
	f, e := v.open(name)
	if e != nil {
		return nil, e
	}
	if v.ID == "" || cloudSyncVolume(v.root).ID != v.ID {
		f.Close()
		return nil, E(usbMissing, 409)
	}
	return f, nil
}

func cloudSyncFile(v usbVolume, name string) (*os.File, syscall.Stat_t, string) {
	if name == "" || v.ID == "" {
		return nil, syscall.Stat_t{}, ""
	}
	f, e := cloudSyncOpen(v, name)
	if e != nil {
		return nil, syscall.Stat_t{}, ""
	}
	st, ok := v.safeFD(int(f.Fd()))
	if !ok || st.Mode&syscall.S_IFMT != syscall.S_IFREG || st.Size < 0 || st.Size > replicaMax {
		f.Close()
		return nil, syscall.Stat_t{}, ""
	}
	// Linux device and mount numbers can change across a reboot. They
	// protect the live read, but are not part of a persistent version.
	stamp := policyRevision(M{"disk": v.ID, "path": name, "ino": st.Ino, "size": st.Size, "mtime": st.Mtim, "ctime": st.Ctim})
	return f, st, stamp
}

func (p cloudSyncPlan) revision(d driveProfile, disk usbVolume) string {
	if p.Copies == nil {
		p.Copies = map[string]cloudSyncRecord{}
	}
	return policyRevision(M{"plan": p, "profile": d, "disk": disk.ID})
}
func (p cloudSyncPlan) matches(d driveProfile, disk usbVolume) bool {
	return d.Base != "" && p.Target == policyRevision(M{"drive": d}) && disk.ID != "" && p.Source == disk.ID
}

func (s *Service) cloudSyncView(p cloudSyncPlan, d driveProfile, v usbVolume, dir string, offset int) (M, error) {
	items := []M{}
	more := false
	if v.ID != "" {
		if cloudPrivate(dir) {
			return nil, E("cloud_invalid")
		}
		f, e := cloudSyncOpen(v, dir)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		rows, truncated, e := v.items(f, dir, offset)
		if e != nil {
			return nil, e
		}
		more = truncated
		for _, row := range rows {
			if cloudPrivate(row.Name) {
				continue
			}
			items = append(items, M{"path": path.Join(dir, row.Name), "name": row.Name, "folder": row.Dir, "size": row.Size})
		}
	}
	state, enabled, next := p.State, p.Enabled, p.Next
	rebind := len(p.Paths) > 0 && !p.matches(d, v)
	if rebind {
		state = "conflict"
		if v.ID == "" {
			state = "offline"
		} else {
			enabled = false
			next = 0
		}
	}
	return M{"rev": p.revision(d, v), "ready": v.ID != "", "busy": s.cloudJobs.busy.Load(), "base": d.Base,
		"enabled": enabled, "next": next, "minutes": p.Minutes, "last": p.Last, "state": state, "rebind": rebind,
		"paths": p.Paths, "items": items, "path": dir, "offset": offset, "truncated": more, "folder": p.Folder}, nil
}

func (s *Service) cloudSync(ctx context.Context, q M) (M, error) {
	return s.cloudSyncWithDisk(ctx, q, s.cloudDisk)
}

func (s *Service) cloudSyncWithDisk(ctx context.Context, q M, disk func() usbVolume) (M, error) {
	invalid := E(fleetNetInvalid)
	action := gs(q, "action")
	if action == "sync-view" {
		dir, offset := "", 0
		for k, x := range q {
			var ok bool
			switch k {
			case "action":
				continue
			case "path":
				dir, ok = x.(string)
				ok = ok && (dir == "" || usbPathOK(dir))
			case "offset":
				offset, ok = nativeInteger(x, 0, 131072)
				ok = ok && offset%usbPageSize == 0
			}
			if !ok {
				return nil, invalid
			}
		}
		p, e := s.cloudPlan()
		if e != nil {
			return nil, e
		}
		return s.cloudSyncView(p, s.driveProfile(), disk(), dir, offset)
	}
	if q["confirm"] != true || action != "sync-save" && action != "sync-run" {
		return nil, invalid
	}
	if ctx.Err() != nil || s.updateActive() || !s.hub.mirror.TryLock() {
		return nil, E(fleetBusy, 409)
	}
	release := true
	defer func() {
		if release {
			s.hub.mirror.Unlock()
		}
	}()
	p, e := s.cloudPlan()
	if e != nil {
		return nil, e
	}
	d, v := s.driveProfile(), disk()
	if q["rev"] != p.revision(d, v) {
		return nil, E(fleetStale, 409)
	}
	if action == "sync-run" {
		if len(q) != 3 || len(p.Paths) == 0 {
			return nil, invalid
		}
		if !p.matches(d, v) {
			return nil, E(fleetStale, 409)
		}
		out, e := s.cloudSyncView(p, d, v, "", 0)
		if e != nil {
			return nil, e
		}
		worker := s.cloudJobs.worker.Load()
		if worker == nil {
			return nil, E(fleetBusy, 409)
		}
		s.cloudJobs.busy.Store(true)
		// Transfer the lock only when the managed worker accepts the
		// job. Shutdown waits for this same worker, including manual jobs.
		select {
		case worker.start <- p:
			release = false
		case <-ctx.Done():
			s.cloudJobs.busy.Store(false)
			return nil, E(fleetBusy, 409)
		case <-worker.shutdown:
			s.cloudJobs.busy.Store(false)
			return nil, E(fleetBusy, 409)
		}
		out["busy"] = true
		return out, nil
	}
	paths, ok := lanGroupStrings(q["paths"])
	minutes, valid := nativeInteger(q["minutes"], 15, 1440)
	enabled, isBool := q["enabled"].(bool)
	if len(q) != 6 || !ok || !cloudSyncPaths(paths) || !valid || !cloudInterval(minutes) || !isBool || enabled && len(paths) == 0 {
		return nil, invalid
	}
	// Pausing an existing schedule must remain possible with an unplugged
	// disk or a forgotten VPS, without rebinding a prior consent to either.
	rebind := !p.matches(d, v) || p.State == "conflict"
	pausing := !enabled && slices.Equal(paths, p.Paths) && (!rebind || d.Base == "" || v.ID == "")
	if len(paths) == 0 {
		p = cloudSyncPlan{Paths: []string{}}
	} else if !pausing {
		if d.Base == "" || v.ID == "" {
			return nil, E(fleetStale, 409)
		}
		for _, name := range paths {
			f, _, _ := cloudSyncFile(v, name)
			if f == nil {
				return nil, E(usbMissing, 409)
			}
			f.Close()
		}
		if rebind {
			p = cloudSyncPlan{Source: v.ID, Target: policyRevision(M{"drive": d}), Folder: "USB-" + randHex(6)}
		}
		for name := range p.Copies {
			if !slices.Contains(paths, name) {
				delete(p.Copies, name)
			}
		}
	}
	p.Paths, p.Minutes, p.Enabled, p.Next = paths, minutes, enabled, 0
	if enabled {
		p.Next = time.Now().Unix() + int64(minutes*60)
	}
	if e := writeJSON(s.cloudPlanFile(), p); e != nil {
		return nil, E(storeUnavailable, 502)
	}
	return s.cloudSyncView(p, d, v, "", 0)
}

// Never queue a backlog when another private drive job is running.
func (s *Service) cloudSyncLoop(ctx context.Context) {
	worker := &cloudSyncWorker{start: make(chan cloudSyncPlan), shutdown: ctx.Done()}
	s.cloudJobs.worker.Store(worker)
	defer s.cloudJobs.worker.Store(nil)
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case p := <-worker.start:
			s.executeCloudSync(ctx, p)
		case <-ticker.C:
			p, e := s.cloudPlan()
			if e != nil || !p.Enabled || p.Next > time.Now().Unix() || s.updateActive() || !s.hub.mirror.TryLock() {
				continue
			}
			p, e = s.cloudPlan()
			if e != nil || !p.Enabled || p.Next > time.Now().Unix() {
				s.hub.mirror.Unlock()
				continue
			}
			s.cloudJobs.busy.Store(true)
			s.executeCloudSync(ctx, p)
		}
	}
}
