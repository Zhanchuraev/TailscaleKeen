package main

import (
	"context"
	"maps"
	"os"
	"path"
	"time"
)

// A sealed grant is scoped to an existing account revision and destination.
// No login cookies, URLs, credentials or grants from the source router persist.
type usbQueueAuto struct {
	Revision, Directory, Run string
	Paused                   bool
}

var usbQueueRun = randHex(16)

func usbBootOwner(revision string) string { return "usb-boot:" + revision }

func usbQueueDirectory(v usbVolume, dir *os.File) string {
	st, ok := v.safeFD(int(dir.Fd()))
	if !ok {
		return ""
	}
	return policyRevision(M{"volume": v.ID, "inode": st.Ino, "device": st.Dev})
}

func (a *App) usbQueueOwnerOK(auto *usbQueueAuto, user string) bool {
	if auto == nil {
		return true
	}
	if a.acc == nil || auto.Revision == "" {
		return false
	}
	rev, role := a.acc.userRevision(user)
	return role == "owner" && rev == auto.Revision
}

func (s *usbQueueAdmission) arm(v usbVolume, revision string) error {
	if revision == "" {
		return E("usb_invalid")
	}
	for i := range s.entries {
		row := &s.entries[i]
		p := row.Input
		_, ok := nativeInteger(gm(p, "peer")["size"], 1, int(usbPeerMax))
		if !(row.Kind == "peer" && ok || row.Kind == "folder" && gb(gm(p, "peer"), "directory")) || p["restart"] != true || gs(p, "volume") != v.ID {
			return E("usb_invalid")
		}
		dir, e := v.open(gs(p, "path"))
		if e != nil {
			return e
		}
		stamp := usbQueueDirectory(v, dir)
		dir.Close()
		if stamp == "" {
			return E("usb_changed", 409)
		}
		row.Auto = &usbQueueAuto{Revision: revision, Directory: stamp, Run: usbQueueRun}
	}
	return nil
}

// Pause is durable too. A deliberate pause must survive an upgrade/reboot.
// Called with the queue lock held.
func (j *usbFetchJob) setUSBQueuePause(paused bool) error {
	if j.auto == nil || j.saved == nil {
		return nil
	}
	rows, e := usbReadQueue(j.saved.file)
	if e != nil {
		return e
	}
	for _, row := range rows {
		if row.ID == j.saved.id && row.Auto != nil {
			row.Auto.Paused = paused
			return usbWriteQueue(j.saved.file, rows)
		}
	}
	return E("usb_changed", 409)
}

func (row usbQueueEntry) bootEligible(rev, realm string) bool {
	p := row.Input
	peer := gm(p, "peer")
	_, ok := nativeInteger(peer["size"], 1, int(usbPeerMax))
	return row.Auto != nil && rev != "" && realm != "" && row.Auto.Revision == rev && !row.Auto.Paused &&
		row.Auto.Directory != "" && row.Auto.Run != "" && row.Auto.Run != usbQueueRun &&
		(row.Kind == "peer" && ok || row.Kind == "folder" && gb(peer, "directory")) && gs(p, "action") == "fetch" && p["restart"] == true && p["confirm"] == true &&
		gs(peer, "realm") == realm
}

// Poll during startup only. The first healthy profile owns this one attempt.
// An old queue cannot spring to life upon switching accounts later in the day.
func (a *App) resumeUSBQueueOnBoot(ctx context.Context, profile *string, last bool) bool {
	s := a.svc
	if ctx.Err() != nil || a.stopping.Load() {
		return true
	}
	if s.updateActive() || s.dropSaving.Load() {
		return false
	}
	auth, e := a.acc.read()
	if e != nil {
		return false
	}
	user := gs(auth, "username")
	rev, role := accountRevision(auth, user)
	if rev == "" || role != "owner" {
		return true
	}
	snap, e := s.ts.snapshot(true)
	if e != nil || !s.catalogOnline(snap) || !lanServiceReady(snap) {
		return false
	}
	realm := monitorRealm(snap)
	if realm == "" {
		return false
	}
	file := usbQueueFile(s.state, user, realm)
	if *profile != "" && *profile != file {
		return true
	}
	*profile = file
	f := &a.usbFetch
	f.mu.Lock()
	rows, e := usbReadQueue(file)
	busy := f.job != nil
	f.mu.Unlock()
	if busy || e != nil || len(rows) == 0 {
		return true
	}
	admission := &usbQueueAdmission{file: file, revision: usbQueueRevision(rows)}
	disks, e := usbDisks()
	if e != nil {
		return false
	}
	var tasks []*usbWork
	for _, row := range rows {
		if !row.bootEligible(rev, realm) {
			continue
		}
		v, blocked := row.check(disks)
		if blocked == "disk" || !catalogPeer(snap, gs(gm(row.Input, "peer"), "source")).IsValid() {
			if last {
				continue
			}
			return false
		}
		if blocked != "" {
			continue
		}
		task, err := a.prepareUSBPull(user, v, maps.Clone(row.Input), realm)
		if err != nil || task.kind != row.Kind {
			continue
		}
		tasks = append(tasks, task)
		admission.entries = append(admission.entries, row)
	}
	if len(tasks) == 0 {
		return true
	}
	_, e = a.enqueueUSBJobs(usbBootOwner(rev), ctx, time.Now().Add(usbPeerTimeout), true, tasks, admission)
	return e == nil
}

// Stream an unsaved peer transfer under the same privacy, free-space and
// no-clobber checks as resumable transfers. No persistent checkpoint is made.
func (a *App) writeUSBPeer(ctx context.Context, v usbVolume, dir, name string, size int64, body *usbFetchBody) error {
	return a.saveUSBPeer(ctx, v, dir, name, size, body, false)
}

func (a *App) saveUSBPeer(ctx context.Context, v usbVolume, dir, name string, size int64, body *usbFetchBody, reserved bool) error {
	if size < 0 || size > usbPeerMax {
		return E("usb_invalid")
	}
	save := func(parent *os.File, commit func(func() error) error) error {
		if err := dropUSBCheckSpace(parent, size, v.Base != ""); err != nil {
			return err
		}
		stage, err := dropUSBStage(int(parent.Fd()), true)
		if err != nil {
			return dropUSBError(err)
		}
		defer stage.discard()
		if err = dropUSBStream(ctx, stage.file, body, size, v.Base != ""); err != nil {
			return err
		}
		if !body.complete {
			return errUSBSource
		}
		return commit(func() error {
			if e := stage.commit(name, size); e != nil {
				return dropUSBError(e)
			}
			return nil
		})
	}
	if reserved {
		return a.usbOutputReserved(ctx, v, path.Join(dir, name), false, save)
	}
	return a.usbOutput(ctx, v, path.Join(dir, name), save)
}
