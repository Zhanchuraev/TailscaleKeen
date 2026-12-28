package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path"
	"strings"
	"syscall"
	"time"
)

// A one-shot, owner-reviewed pull. No plan, timer or queue journal can
// replay this operation. A new review supersedes the last in-memory ticket.
type usbMirrorReview struct {
	id, owner, volume, dest, fingerprint string
	expires                              time.Time
	source                               usbSnapshotSource
	index                                usbSnapshotIndex
	digests                              map[string]string
	changes                              []M
	removed                              int
}

func usbMirrorFingerprint(ctx context.Context, v usbVolume, parent *os.File, dest string) (string, int, error) {
	left := usbTreeLimit
	fingerprint, err := v.trashFingerprint(ctx, parent, path.Base(dest), dest, &left)
	return fingerprint, usbTreeLimit - left - 1, err
}

func usbMirrorPreview(ctx context.Context, v usbVolume, dest string, remote usbSnapshotReader) (*usbMirrorReview, error) {
	if dest == v.Base || !v.allows(dest) || !dropName(path.Base(dest)) || !remote.Directory {
		return nil, E("usb_invalid")
	}
	parent, e := v.open(usbManagerParent(dest))
	if e != nil {
		return nil, e
	}
	defer parent.Close()
	list, e := v.trashList(ctx, parent, usbManagerParent(dest))
	if e != nil {
		return nil, e
	}
	if gb(list, "full") {
		return nil, E("usb_trash_full", 409)
	}
	fingerprint, n, e := usbMirrorFingerprint(ctx, v, parent, dest)
	if e != nil {
		return nil, e
	}
	local := usbSnapshotReader{disk: v, usbSnapshotSource: usbSnapshotSource{Volume: v.ID, Path: dest, Directory: true}}
	dst, e := local.index(ctx)
	if e != nil || n != len(dst.Entries) {
		return nil, E("usb_changed", 409)
	}
	src, e := remote.index(ctx)
	if e != nil {
		return nil, e
	}
	if len(src.Entries) >= usbTreeLimit {
		return nil, E("usb_archive", 409)
	}
	review := &usbMirrorReview{volume: v.ID, dest: dest, source: remote.usbSnapshotSource, index: src, fingerprint: fingerprint, digests: map[string]string{}, changes: []M{}}
	old := map[string]usbSnapshotEntry{}
	names := map[string]string{}
	for _, row := range dst.Entries {
		old[row.Name] = row
		key := strings.ToLower(row.Name)
		if names[key] != "" {
			return nil, E("usb_mirror_conflict", 409)
		}
		names[key] = row.Name
	}
	for _, row := range src.Entries {
		key := strings.ToLower(row.Name)
		prior, exists := old[row.Name]
		if names[key] != "" && names[key] != row.Name || exists && prior.Directory != row.Directory || !v.allows(path.Join(dest, row.Name)) {
			return nil, E("usb_mirror_conflict", 409)
		}
		names[key] = row.Name
		delete(old, row.Name)
		if !row.Directory {
			digest, e := usbExchangeDigest(ctx, remote, row)
			if e != nil {
				return nil, e
			}
			review.digests[row.Name] = digest
			if exists && row.Size == prior.Size {
				previous, e := usbExchangeDigest(ctx, local, prior)
				if e != nil {
					return nil, e
				}
				if previous == digest {
					continue
				}
			}
		} else if exists {
			continue
		}
		op := "add"
		if exists {
			op = "replace"
		}
		review.changes = append(review.changes, M{"op": op, "name": row.Name, "dir": row.Directory, "size": row.Size, "old": prior.Size})
	}
	for _, row := range dst.Entries {
		if _, ok := old[row.Name]; ok {
			review.removed++
			review.changes = append(review.changes, M{"op": "delete", "name": row.Name, "dir": row.Directory, "old": row.Size})
		}
	}
	now, _, e := usbMirrorFingerprint(ctx, v, parent, dest)
	if e != nil || now != fingerprint {
		return nil, E("usb_changed", 409)
	}
	return review, nil
}

// Do not relocate managed backup versions or let a paired exchange
// immediately re-create removed files. Check again at commit under plans.mu.
func (a *App) usbMirrorPlans(volume, dest string) error {
	store, e := a.readUSBPlans()
	if e != nil {
		return e
	}
	for _, p := range store.Plans {
		if p.Volume != volume {
			continue
		}
		if p.Kind == "exchange" && pathIntersects(dest, p.Path) {
			return E("usb_mirror_plan", 409)
		}
		if p.Kind == "backup" || p.Kind == "sync" {
			if strings.HasPrefix(strings.ToLower(p.Path)+"/", strings.ToLower(dest)+"/") {
				return E("usb_mirror_plan", 409)
			}
			for _, version := range p.Versions {
				if pathIntersects(dest, path.Join(p.Path, version.Name)) {
					return E("usb_mirror_plan", 409)
				}
			}
		}
	}
	return nil
}

func (a *App) usbMirrorAction(ctx context.Context, session *Session, p M, disks []usbVolume) (M, error) {
	if session.role != "owner" || session.publicID == "" || session.lifetime == nil || session.lifetime.Err() != nil {
		return nil, E("usb_invalid")
	}
	v, e := usbFind(disks, gs(p, "volume"))
	if e != nil {
		return nil, e
	}
	dest := gs(p, "path")
	if !v.allows(dest) || dest == v.Base {
		return nil, E("usb_invalid")
	}
	f := &a.usbFetch
	if gs(p, "action") == "mirror-preview" && len(p) == 5 {
		src := gm(p, "source")
		source := usbSnapshotSource{Peer: gs(src, "peer"), Realm: gs(src, "realm"), Volume: gs(src, "volume"), Path: gs(src, "path"), Directory: true}
		if len(src) != 4 || source.Path == usbEntware || !lanPeerID.MatchString(source.Peer) || !serviceScopeRE.MatchString(source.Realm) || !usbIdentity.MatchString(source.Volume) || !usbPathOK(source.Path) || !usbIdentity.MatchString(gs(p, "stamp")) {
			return nil, E("usb_invalid")
		}
		select {
		case a.files.listings <- struct{}{}:
			defer func() { <-a.files.listings }()
		default:
			return nil, E(dropUSBBusy, 429)
		}
		ctx, cancel := context.WithDeadline(ctx, session.expires)
		defer cancel()
		stop := context.AfterFunc(session.lifetime, cancel)
		defer stop()
		a.svc.shares.mu.Lock()
		conflict := a.svc.dropUSBConflict(v.ID, dest)
		a.svc.shares.mu.Unlock()
		if conflict || !a.files.drivePrivate(v, dest) {
			return nil, E("usb_conflict", 403)
		}
		if e := a.usbMirrorPlans(v.ID, dest); e != nil {
			return nil, e
		}
		remote, e := a.snapshotReader(source, disks)
		if e != nil {
			return nil, e
		}
		review, e := usbMirrorPreview(ctx, v, dest, remote)
		if e != nil {
			return nil, e
		}
		if review.index.Root != gs(p, "stamp") || ctx.Err() != nil || a.svc.usbRealm() != source.Realm {
			return nil, E("usb_changed", 409)
		}
		review.id, review.owner, review.expires = randHex(16), session.publicID, time.Now().Add(5*time.Minute)
		f.mu.Lock()
		f.mirror = review
		f.mu.Unlock()
		return M{"id": review.id, "bytes": review.index.Bytes, "changes": review.changes, "removed": review.removed}, nil
	}
	if gs(p, "action") != "mirror-apply" || len(p) != 6 || p["confirm"] != true {
		return nil, E("usb_invalid")
	}
	removed, ok := nativeInteger(p["removed"], 0, usbTreeLimit)
	f.mu.Lock()
	review := f.mirror
	if review == nil || review.owner != session.publicID || review.id != gs(p, "id") || review.volume != v.ID || review.dest != dest || !ok || removed != review.removed || !time.Now().Before(review.expires) || len(review.changes) == 0 {
		f.mu.Unlock()
		return nil, E("usb_changed", 409)
	}
	f.mirror = nil
	f.mu.Unlock()
	return a.enqueueUSB(session, "mirror", func(ctx context.Context, j *usbFetchJob) error {
		if !time.Now().Before(review.expires) {
			return E("usb_changed", 409)
		}
		remote, e := a.snapshotReader(review.source, disks)
		if e != nil {
			return e
		}
		go watchUSBRealm(ctx, remote.Realm, a.svc.usbRealm, j.cancel, 10*time.Second)
		return a.applyUSBMirror(ctx, v, review, remote, j)
	})
}

func (a *App) applyUSBMirror(ctx context.Context, v usbVolume, r *usbMirrorReview, remote usbSnapshotReader, j *usbFetchJob) error {
	dest := r.dest
	j.mu.Lock()
	if j.phase == "connecting" {
		j.phase = "running"
	}
	j.total = r.index.Bytes
	j.mu.Unlock()
	return a.usbOutputMode(ctx, v, dest, true, func(parent *os.File, commit func(func() error) error) error {
		original, _, e := usbMirrorFingerprint(ctx, v, parent, dest)
		if e != nil || original != r.fingerprint {
			return E("usb_changed", 409)
		}
		list, e := v.trashList(ctx, parent, usbManagerParent(dest))
		if e != nil {
			return e
		}
		if gb(list, "full") {
			return E("usb_trash_full", 409)
		}
		if e = dropUSBCheckSpace(parent, r.index.Bytes, v.Base != ""); e != nil {
			return e
		}
		// Stage in a new private trash container. The only namespace change
		// needed at publication swaps the complete trees. A crash before it
		// cannot remove the original, after it the old tree is already in trash.
		hidden, name := usbTrashPrefix+randHex(16), path.Base(dest)
		bin, e := v.privateSubdir(parent, hidden, true)
		if e != nil {
			return e
		}
		defer bin.Close()
		published := false
		defer func() {
			if !published {
				_ = syscall.Rmdir(usbFDPath(int(parent.Fd())) + "/" + hidden)
			}
		}()
		root, e := v.privateSubdir(bin, name, true)
		if e != nil {
			return e
		}
		defer root.Close()
		w := &usbTreeWriter{v: v, ctx: ctx, dest: dest, root: root, made: map[string]bool{}}
		defer func() {
			if !published {
				w.rollback()
				_ = syscall.Rmdir(usbFDPath(int(bin.Fd())) + "/" + name)
			}
		}()
		for _, row := range r.index.Entries {
			h := sha256.New()
			err := w.add(row.Name, row.Directory, row.Size, func() (io.ReadCloser, error) {
				f, e := remote.open(ctx, row)
				if e != nil {
					return nil, e
				}
				return usbSnapshotStream{io.TeeReader(f, h), f}, nil
			})
			if err != nil {
				return err
			}
			if !row.Directory && hex.EncodeToString(h.Sum(nil)) != r.digests[row.Name] {
				return E("usb_changed", 409)
			}
			j.mu.Lock()
			j.received = w.bytes
			j.mu.Unlock()
		}
		j.mu.Lock()
		if j.phase == "running" {
			j.phase = "checking"
		}
		j.mu.Unlock()
		if root.Sync() != nil || bin.Sync() != nil || parent.Sync() != nil {
			return E(dropUSBFailed)
		}
		final, e := remote.index(ctx)
		if e != nil || final.revision() != r.index.revision() || remote.Peer != "" && a.svc.usbRealm() != remote.Realm {
			return E("usb_changed", 409)
		}
		rt := &a.usbFetch.plans
		if !rt.mu.TryLock() {
			return E(dropUSBBusy, 429)
		}
		defer rt.mu.Unlock()
		if e := a.usbMirrorPlans(v.ID, dest); e != nil {
			return e
		}
		return commit(func() error {
			binNow, e := v.privateSubdir(parent, hidden, false)
			if e != nil {
				return e
			}
			defer binNow.Close()
			rootNow, e := v.privateSubdir(binNow, name, false)
			if e != nil {
				return e
			}
			defer rootNow.Close()
			current, _, e := usbMirrorFingerprint(ctx, v, parent, dest)
			if e != nil || current != original || !usbSameObject(bin, binNow) || !usbSameObject(root, rootNow) || ctx.Err() != nil {
				return E("usb_changed", 409)
			}
			const renameExchange = 2
			if e = usbRenameFlags(int(bin.Fd()), name, int(parent.Fd()), name, renameExchange); e != nil {
				return E("usb_exchange", 409)
			}
			published = true
			if bin.Sync() != nil {
				return E("usb_pending", 503)
			}
			return nil
		})
	})
}
