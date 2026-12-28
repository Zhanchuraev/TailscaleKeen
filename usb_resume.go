package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"hash"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

// Source URLs, validators and network grants never persist. A restartable
// transfer may also hold a sealed, owner- and profile-bound resumption hint.
// It contains no credentials. Normal peer permissions are rechecked on use.
var usbPartialName = regexp.MustCompile("^[.]tsk-[a-f0-9]{32}[.]partial$")

func usbCheckpointPrefix(user, volume, dir string) string {
	return "usb-fetch-" + policyRevision(M{"user": user, "volume": volume, "dir": dir}) + "-"
}

func usbCheckpointPath(state, user, realm, volume, dir, name string, p M) string {
	id := policyRevision(M{"user": user, "realm": realm, "volume": volume, "dir": dir, "name": name, "source": gs(p, "url"), "peer": p["peer"]})
	return filepath.Join(state, usbCheckpointPrefix(user, volume, dir)+id+".private.json")
}

func usbCheckpointInode(st syscall.Stat_t) string {
	return policyRevision(M{"device": st.Dev, "inode": st.Ino})
}

func usbResumeStage(ctx context.Context, v usbVolume, parent *os.File, meta M, sum hash.Hash) (*dropUSBStaged, int64, error) {
	saved := gs(meta, "temp")
	n, ok := nativeInteger(meta["offset"], 0, int(usbPeerMax))
	bad := E("usb_checkpoint", 409)
	if !ok || !usbPartialName.MatchString(saved) {
		return nil, 0, bad
	}
	pfd := int(parent.Fd())
	fd, e := syscall.Openat(pfd, saved, usbOPath|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if e != nil {
		return nil, 0, bad
	}
	defer syscall.Close(fd)
	st, ok := v.safeFD(fd)
	if !ok || st.Mode&syscall.S_IFMT != syscall.S_IFREG || st.Size < int64(n) || usbCheckpointInode(st) != gs(meta, "identity") {
		return nil, 0, bad
	}
	f, e := os.OpenFile(usbFDPath(fd), os.O_RDWR, 0)
	if e != nil {
		return nil, 0, bad
	}
	stage := &dropUSBStaged{file: f, parent: pfd, temp: saved}
	buf := make([]byte, 64<<10)
	for left := n; left > 0; {
		block := buf[:min(left, len(buf))]
		if _, e = io.ReadFull(f, block); e != nil || ctx.Err() != nil {
			f.Close()
			return nil, 0, bad
		}
		sum.Write(block)
		left -= len(block)
	}
	now, ok := v.safeFD(int(f.Fd()))
	if !ok || v.managerStamp(saved, now) != v.managerStamp(saved, st) || !stage.namedInode(now) || hex.EncodeToString(sum.Sum(nil)) != gs(meta, "hash") {
		f.Close()
		return nil, 0, bad
	}
	return stage, int64(n), nil
}

func usbSaveCheckpoint(v usbVolume, stage *dropUSBStaged, file, revision string, sum hash.Hash, n int64, hint ...string) error {
	st, ok := v.safeFD(int(stage.file.Fd()))
	if !ok || st.Size != n || !stage.namedInode(st) || stage.file.Sync() != nil {
		return E("usb_checkpoint", 409)
	}
	m := M{"temp": stage.temp, "identity": usbCheckpointInode(st), "offset": n, "hash": hex.EncodeToString(sum.Sum(nil)), "source": revision}
	if len(hint) == 1 && hint[0] != "" {
		if hint[0] == "browser" || strings.HasPrefix(hint[0], "plan-") && usbTrashKey.MatchString(strings.TrimPrefix(hint[0], "plan-")) {
			m["kind"] = hint[0]
		} else {
			m["hint"] = hint[0]
		}
	}
	if writeJSON(file, m) != nil {
		return E("usb_checkpoint", 409)
	}
	return nil
}

// Re-entry requires the same authenticated user, source and destination.
// Probe a fresh response for the validator, then re-open with a strict
// If-Range request. Never treat a server's 200 response as the next range.
func (a *App) usbResumeFile(v usbVolume, dir, name, user, realm string, p M, body *usbFetchBody) error {
	key := usbCheckpointPath(a.svc.state, user, realm, v.ID, dir, name, p)
	ctx, j := body.ctx, body.job
	return a.usbOutput(ctx, v, path.Join(dir, name), func(parent *os.File, commit func(func() error) error) error {
		if j.auto != nil && (usbQueueDirectory(v, parent) != j.auto.Directory || !a.usbQueueOwnerOK(j.auto, user)) {
			return E("usb_changed", 409)
		}
		var staged *dropUSBStaged
		var offset int64
		sum := sha256.New()
		meta := readJSON(key)
		prior := len(meta) > 0
		expected := gs(p, "resume_stamp")
		if expected != "" && !prior {
			return E("usb_changed", 409)
		}
		var e error
		if prior {
			staged, offset, e = usbResumeStage(ctx, v, parent, meta, sum)
			if e != nil {
				return e
			}
			if expected != "" {
				st, ok := v.safeFD(int(staged.file.Fd()))
				if !ok || v.managerStamp(staged.temp, st) != expected {
					staged.file.Close()
					return E("usb_changed", 409)
				}
			}
		} else {
			staged, e = dropUSBStage(int(parent.Fd()), false)
			if e != nil {
				return dropUSBError(e)
			}
		}
		keep := prior
		defer func() {
			j.mu.Lock()
			stopped := j.phase == "stopping"
			j.mu.Unlock()
			if keep && !stopped {
				staged.file.Close()
				return
			}
			staged.discard()
			_ = os.Remove(key)
		}()
		if incoming := body.incoming; incoming != nil {
			if incoming.offset != offset || prior && (incoming.digest == "" && gs(meta, "kind") != "browser" || incoming.digest != "" && !strings.HasPrefix(gs(meta, "hint"), "browser-v2:")) {
				return E("usb_checkpoint", 409)
			}
			body.stream = incoming.stream
		} else {
			// A peer stamp already identifies the exact object. Ask for the
			// remaining bytes directly, without opening a second full download.
			if peer := gm(p, "peer"); prior && peer != nil {
				n, ok := nativeInteger(peer["size"], 1, int(usbPeerMax))
				if !ok || offset >= int64(n) {
					return E("usb_checkpoint", 409)
				}
				body.tag = gs(peer, "stamp")
				j.mu.Lock()
				j.received, j.total = offset, int64(n)
				j.mu.Unlock()
			}
			if e = body.connect(); e != nil {
				return e
			}
		}
		j.mu.Lock()
		total := j.total
		j.mu.Unlock()
		if body.tag == "" || total <= 0 {
			return E("usb_checkpoint", 409)
		}
		revision := policyRevision(M{"validator": body.tag, "length": total})
		hint := "browser"
		if body.incoming == nil {
			hint, _ = sealAdminToken(a.svc.state, usbHintScope(key, realm), string(jsonBytes(M{"name": name, "total": total, "peer": p["peer"]})))
		} else if body.incoming.digest != "" {
			sealed, err := sealAdminToken(a.svc.state, usbHintScope(key, "browser-v2"), string(jsonBytes(M{"name": name, "total": total})))
			if err != nil {
				return E("usb_checkpoint", 409)
			}
			hint = "browser-v2:" + sealed
		}
		if prior {
			if gs(meta, "source") != revision || offset >= total {
				return E("usb_checkpoint", 409)
			}
			if offset > 0 && body.incoming == nil && p["peer"] == nil {
				body.close()
				j.mu.Lock()
				j.received = offset
				if j.phase == "running" {
					j.phase = "connecting"
				}
				j.mu.Unlock()
				if e = body.connect(); e != nil {
					return e
				}
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if e = staged.file.Truncate(offset); e != nil {
				return dropUSBError(e)
			}
		}
		if e = dropUSBCheckSpace(parent, total-offset, v.Base != ""); e != nil {
			return e
		}
		if !prior {
			if e = usbSaveCheckpoint(v, staged, key, revision, sum, 0, hint); e != nil {
				return e
			}
			if parent.Sync() != nil {
				return E("usb_checkpoint", 409)
			}
			keep = true
		}
		buf := make([]byte, 64<<10)
		// Bound journal and fsync pressure on flash during very large peer copies.
		step := max(int64(8<<20), total/1024)
		next := offset + step
		if offset == 0 {
			next = 1 << 20
		}
		for {
			n, err := body.Read(buf)
			if ctx.Err() != nil || int64(n) > total-offset || err != nil && err != io.EOF || n == 0 && err == nil {
				return E(dropUSBFailed, 503)
			}
			if _, e = staged.file.Write(buf[:n]); e != nil {
				return dropUSBError(e)
			}
			sum.Write(buf[:n])
			offset += int64(n)
			if err == io.EOF {
				break
			}
			if offset >= next && offset < total {
				if e = usbSaveCheckpoint(v, staged, key, revision, sum, offset, hint); e != nil {
					return e
				}
				if e = dropUSBCheckSpace(parent, total-offset, v.Base != ""); e != nil {
					return e
				}
				next = offset + step
			}
		}
		if !body.complete || offset != total || staged.file.Sync() != nil {
			return E(dropUSBFailed, 503)
		}
		if body.incoming != nil && body.incoming.digest != "" && body.incoming.digest != hex.EncodeToString(sum.Sum(nil)) {
			return E("usb_upload_mismatch", 409)
		}
		return commit(func() error {
			if !a.usbQueueOwnerOK(j.auto, user) {
				return E("usb_changed", 409)
			}
			if e := staged.commit(name, total); e != nil {
				return dropUSBError(e)
			}
			keep = false
			return nil
		})
	})
}

// List by owner and target directory only. A stale transfer can be discarded
// even when its original URL expired. Never open a staging file as a download.
func (a *App) usbCheckpointTrash(ctx context.Context, v usbVolume, user, dir string, p M) ([]M, error) {
	prefix := usbCheckpointPrefix(user, v.ID, dir)
	remove := p != nil
	if remove && (len(p) != 6 || p["confirm"] != true || !usbIdentity.MatchString(gs(p, "id")) || !usbIdentity.MatchString(gs(p, "stamp"))) {
		return nil, E("usb_invalid")
	}
	if !a.svc.dropSaving.CompareAndSwap(false, true) {
		return nil, E(dropUSBBusy, 429)
	}
	defer a.svc.dropSaving.Store(false)
	parent, e := v.open(dir)
	if e != nil {
		return nil, e
	}
	defer parent.Close()
	rows := []M{}
	var realm string
	checked := false
	reserve, e := os.Open(a.svc.state)
	if e != nil {
		return nil, E("usb_checkpoint", 409)
	}
	defer reserve.Close()
	for {
		names, e := reserve.Readdirnames(64)
		if e == io.EOF {
			break
		}
		if e != nil || ctx.Err() != nil {
			return nil, E("usb_checkpoint", 409)
		}
		for _, file := range names {
			if !strings.HasPrefix(file, prefix) || !strings.HasSuffix(file, ".private.json") {
				continue
			}
			id := strings.TrimSuffix(strings.TrimPrefix(file, prefix), ".private.json")
			if !usbIdentity.MatchString(id) || remove && id != gs(p, "id") {
				continue
			}
			key := filepath.Join(a.svc.state, file)
			meta := readJSON(key)
			tmp := gs(meta, "temp")
			if !usbPartialName.MatchString(tmp) {
				continue
			}
			fd, e := syscall.Openat(int(parent.Fd()), tmp, usbOPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
			if e != nil {
				continue
			}
			st, ok := v.safeFD(fd)
			syscall.Close(fd)
			if !ok || st.Mode&syscall.S_IFMT != syscall.S_IFREG || gs(meta, "identity") != usbCheckpointInode(st) {
				continue
			}
			stamp := v.managerStamp(tmp, st)
			if remove {
				if stamp != gs(p, "stamp") || ctx.Err() != nil || a.stopping.Load() || a.svc.updateActive() {
					return nil, E("usb_changed", 409)
				}
				if syscall.Unlinkat(int(parent.Fd()), tmp) != nil || parent.Sync() != nil || os.Remove(key) != nil {
					return nil, E("usb_pending", 503)
				}
				return nil, nil
			}
			row := M{"id": id, "stamp": stamp, "size": st.Size, "deleted": st.Mtim.Sec, "partial": true}
			if gs(meta, "kind") == "browser" {
				row["browser"] = true
			}
			if plan, ok := strings.CutPrefix(gs(meta, "kind"), "plan-"); ok && usbTrashKey.MatchString(plan) {
				row["plan"] = plan[:8]
			}
			if sealed, saved := strings.CutPrefix(gs(meta, "hint"), "browser-v2:"); saved {
				row["browser"] = true
				if h := a.usbHint(key, "browser-v2", M{"hint": sealed}); h != nil {
					row["name"], row["total"], row["offset"], row["kind"] = h["name"], h["total"], meta["offset"], "browser"
				}
			} else if gs(meta, "hint") != "" {
				if !checked {
					realm = a.svc.usbRealm()
					checked = true
				}
				if h := a.usbHint(key, realm, meta); h != nil {
					row["name"], row["total"], row["offset"] = h["name"], h["total"], meta["offset"]
					row["kind"] = "https"
					if h["peer"] != nil {
						row["kind"] = "peer"
					}
				}
			}
			rows = append(rows, row)
			if len(rows) >= usbPageSize {
				return rows, nil
			}
		}
	}
	if remove {
		return nil, E("usb_changed", 409)
	}
	return rows, nil
}

func usbSavedUploadMatches(v usbVolume, dir, key, user string, p, meta M) bool {
	if filepath.Base(key) != usbCheckpointPrefix(user, v.ID, dir)+gs(p, "id")+".private.json" || !strings.HasPrefix(gs(meta, "hint"), "browser-v2:") || !usbPartialName.MatchString(gs(meta, "temp")) {
		return false
	}
	parent, e := v.open(dir)
	if e != nil {
		return false
	}
	defer parent.Close()
	tmp := gs(meta, "temp")
	fd, e := syscall.Openat(int(parent.Fd()), tmp, usbOPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if e != nil {
		return false
	}
	defer syscall.Close(fd)
	st, ok := v.safeFD(fd)
	return ok && st.Mode&syscall.S_IFMT == syscall.S_IFREG && v.managerStamp(tmp, st) == gs(p, "stamp") && gs(meta, "identity") == usbCheckpointInode(st)
}

func usbHintScope(key, realm string) []byte {
	return []byte("usb-hint-v1:" + filepath.Base(key) + ":" + realm)
}

func (a *App) usbHint(key, realm string, meta M) M {
	if realm == "" {
		return nil
	}
	text, e := openAdminToken(a.svc.state, usbHintScope(key, realm), gs(meta, "hint"))
	var hint M
	if e != nil || json.Unmarshal([]byte(text), &hint) != nil || !usbComponent(gs(hint, "name")) {
		return nil
	}
	return hint
}

func (a *App) resumeUSBPartial(session *Session, v usbVolume, p M) (M, error) {
	id, dir, stamp := gs(p, "id"), gs(p, "path"), gs(p, "stamp")
	if p["confirm"] != true || !usbIdentity.MatchString(id) || !usbIdentity.MatchString(stamp) || !v.allows(dir) {
		return nil, E("usb_invalid")
	}
	realm := a.svc.usbRealm()
	key := filepath.Join(a.svc.state, usbCheckpointPrefix(session.user, v.ID, dir)+id+".private.json")
	hint := a.usbHint(key, realm, readJSON(key))
	if hint == nil {
		return nil, E("usb_checkpoint", 409)
	}
	name := gs(hint, "name")
	value := M{"action": "fetch", "volume": v.ID, "path": dir, "name": name, "confirm": true, "restart": true}
	switch {
	case hint["peer"] != nil && len(p) == 6:
		value["peer"] = hint["peer"]
	case hint["peer"] == nil && len(p) == 7 && publicDownloadURL(gs(p, "url")):
		value["url"] = p["url"]
	default:
		return nil, E("usb_invalid")
	}
	if usbCheckpointPath(a.svc.state, session.user, realm, v.ID, dir, name, value) != key {
		return nil, E("usb_checkpoint", 409)
	}
	work, err := a.prepareUSBFetch(session, v, value, realm)
	if err != nil {
		return nil, err
	}
	value["resume_stamp"] = stamp
	return a.enqueueUSB(session, work.kind, work.run)
}
