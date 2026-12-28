package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"strings"
	"syscall"
	"time"
)

// The previous checkpoint is always a whole block. A short HTTP request
// cannot change the confirmed offset, even when the client goes offline.
func (s *Service) uploadBlock(v usbVolume, root *os.File, h *linkServer, g *linkGrant, w http.ResponseWriter, r *http.Request, caller func(linkOrigin, *http.Request) bool, j *uploadJob) (int, bool) {
	l := g.link
	deadline := time.Now().Add(dropTimeout)
	if exp := time.Unix(l.Expires, 0); exp.Before(deadline) {
		deadline = exp
	}
	ctx, cancel := context.WithDeadline(r.Context(), deadline)
	defer cancel()
	stopGrant := context.AfterFunc(g.ctx, cancel)
	defer stopGrant()
	ctrl := http.NewResponseController(w)
	_ = ctrl.SetReadDeadline(deadline)
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		_ = ctrl.SetReadDeadline(time.Now())
		close(done)
	})
	defer func() {
		if !stop() {
			<-done
		}
	}()

	if j.dir == nil {
		dir, e := l.open([]usbVolume{v})
		if e != nil {
			return 409, false
		}
		j.dir = dir
	}
	if !usbSameObject(root, j.dir) {
		return 409, false
	}
	// Recheck independent sharing permissions at block admission and publication.
	allowed := func() bool {
		if ctx.Err() != nil || g.ctx.Err() != nil || s.shares.stopped || s.updateActive() || h.dead.Load() ||
			h.grant(l.Token) != g || l.expired() || l.spent(g.count.Load()) ||
			s.existingShareConflict(l.file()) || !s.fleet.files.drivePrivate(v, l.Path) {
			return false
		}
		current, e := l.open([]usbVolume{v})
		if e != nil {
			return false
		}
		defer current.Close()
		return usbSameObject(j.dir, current) && ctx.Err() == nil
	}
	s.shares.mu.Lock()
	ok := allowed()
	s.shares.mu.Unlock()
	if !ok {
		return 409, j.Offset > 0 && r.Context().Err() != nil
	}
	if !s.shares.public.inbox.space(j, v.Base != "") {
		return 507, j.Offset > 0
	}
	if j.stage == nil {
		staged, e := dropUSBStage(int(j.dir.Fd()), true)
		if e != nil {
			return 409, false
		}
		j.stage = staged
	}
	fd := int(j.stage.file.Fd())
	var st syscall.Stat_t
	if syscall.Fstat(fd, &st) != nil || st.Size != j.Offset || st.Mode&syscall.S_IFMT != syscall.S_IFREG ||
		j.stage.temp != "" && (st.Nlink != 1 || !j.stage.namedInode(st)) || j.stage.temp == "" && st.Nlink != 0 {
		return 409, false
	}
	rollback := func() bool {
		if j.Offset == 0 || j.stage.file.Truncate(j.Offset) != nil {
			return false
		}
		pos, e := j.stage.file.Seek(j.Offset, io.SeekStart)
		return e == nil && pos == j.Offset
	}
	sum := sha256.New()
	body := &uploadBody{Reader: io.TeeReader(r.Body, sum), verify: func() bool { return ctx.Err() == nil && caller(h.origin, r) }}
	if dropUSBStream(ctx, j.stage.file, body, r.ContentLength, v.Base != "") != nil || !body.complete || ctx.Err() != nil {
		return 409, rollback()
	}
	digest := uploadProof(j.Proof, sum.Sum(nil))
	next := j.Offset + r.ContentLength
	if next < j.total {
		j.Offset, j.Proof = next, digest
		return 204, true
	}
	if next != j.total {
		return 409, false
	}

	s.shares.mu.Lock()
	defer s.shares.mu.Unlock()
	if !allowed() || !s.usbCommitGuard(ctx) {
		return 409, rollback()
	}
	defer s.profileGate.RUnlock()

	// No remote component can be interpreted as a path outside the new
	// grant-specific directory. Directories appear only after a full body.
	dir, err := uploadDestination(v, j.dir, l, j.name)
	if err != nil {
		return 409, false
	}
	defer dir.Close()
	name := path.Base(j.name)
	existing, e := syscall.Openat(int(dir.Fd()), name, usbOPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if e == nil {
		syscall.Close(existing)
		return 409, false
	}
	if !errors.Is(e, syscall.ENOENT) || ctx.Err() != nil || g.ctx.Err() != nil || l.expired() {
		return 409, false
	}
	// Persist the slot before a no-replace publication, as for single uploads.
	if !s.reserveLinkLocked(g) {
		return 409, false
	}
	if !commitUpload(j.stage, dir, name, j.total) || dir.Sync() != nil {
		return 409, false
	}
	j.Offset, j.Proof, j.Done = next, digest, true
	if g.traffic != nil {
		g.traffic.Add(j.total)
	}
	return 201, false
}

// Pin and validate every directory from the owner's chosen root. The path is
// validated before Mkdirat, and reopened from the volume to reject moved
// folders, mount switches, symlinks and aliases on case-insensitive drives.
func uploadDestination(v usbVolume, root *os.File, l publicLink, name string) (*os.File, error) {
	if !usbPathOK(name) || !v.allows(path.Join(l.Path, l.uploadName(), name)) {
		return nil, os.ErrInvalid
	}
	rel := path.Dir(path.Join(l.uploadName(), name))
	full := l.Path
	parent := root
	defer func() {
		if parent != root {
			parent.Close()
		}
	}()
	for component := range strings.SplitSeq(rel, "/") {
		if !usbComponent(component) || !dropName(component) {
			return nil, os.ErrInvalid
		}
		e := syscall.Mkdirat(int(parent.Fd()), component, 0700)
		if e != nil && !errors.Is(e, syscall.EEXIST) {
			return nil, e
		}
		if e == nil && parent.Sync() != nil {
			return nil, os.ErrInvalid
		}
		dir, e := v.privateSubdir(parent, component, false)
		if e != nil {
			return nil, e
		}
		if parent != root {
			parent.Close()
		}
		parent = dir
		full = path.Join(full, component)
	}
	check, e := v.open(full)
	if e != nil {
		return nil, e
	}
	if !usbSameObject(parent, check) {
		check.Close()
		return nil, os.ErrInvalid
	}
	return check, nil
}

func commitUpload(stage *dropUSBStaged, dir *os.File, name string, size int64) bool {
	if stage.temp == "" {
		stage.parent = int(dir.Fd())
		return stage.commit(name, size) == nil
	}
	var st syscall.Stat_t
	if syscall.Fstat(int(stage.file.Fd()), &st) != nil || st.Nlink != 1 || st.Size != size || !stage.namedInode(st) {
		return false
	}
	if usbRenameNew(stage.parent, stage.temp, int(dir.Fd()), name) != nil {
		return false
	}
	stage.temp = ""
	return true
}
