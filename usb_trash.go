package main

import (
	"context"
	"io"
	"os"
	"path"
	"regexp"
	"strings"
	"syscall"
)

const usbTrashPrefix = ".tsk-trash-"

var usbTrashKey = regexp.MustCompile("^[0-9a-f]{32}$")

// The original name is retained inside a private directory on the same
// mount. An opaque, versioned ID prevents collisions and stale actions.
func (v usbVolume) trashEntry(parent *os.File, dir, id string) (*os.File, M, error) {
	if !usbTrashKey.MatchString(id) {
		return nil, nil, E("usb_invalid")
	}
	bin, e := v.privateSubdir(parent, usbTrashPrefix+id, false)
	if e != nil {
		return nil, nil, e
	}
	names, e := bin.Readdirnames(2)
	if e != nil || len(names) != 1 || !usbComponent(names[0]) || !v.allows(path.Join(dir, names[0])) {
		bin.Close()
		return nil, nil, E("usb_changed", 409)
	}
	name := names[0]
	fd, e := syscall.Openat(int(bin.Fd()), name, usbOPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if e != nil {
		bin.Close()
		return nil, nil, E("usb_changed", 409)
	}
	defer syscall.Close(fd)
	st, ok := v.safeFD(fd)
	if !ok {
		bin.Close()
		return nil, nil, E("usb_changed", 409)
	}
	stamp := v.managerStamp(path.Join(dir, usbTrashPrefix+id, name), st)
	return bin, M{"id": id, "stamp": stamp, "name": name, "dir": st.Mode&syscall.S_IFMT == syscall.S_IFDIR, "size": st.Size, "deleted": st.Ctim.Sec}, nil
}

func (v usbVolume) trashList(ctx context.Context, parent *os.File, dir string) (M, error) {
	rows := []M{}
	for {
		batch, e := parent.Readdirnames(32)
		if e == io.EOF {
			break
		}
		if e != nil || ctx.Err() != nil {
			return nil, E("usb_changed", 409)
		}
		for _, item := range batch {
			if id, ok := strings.CutPrefix(item, usbTrashPrefix); ok {
				bin, row, e := v.trashEntry(parent, dir, id)
				if e != nil {
					continue
				}
				bin.Close()
				rows = append(rows, row)
				if len(rows) >= usbPageSize {
					return M{"entries": rows, "full": true}, nil
				}
			}
		}
	}
	return M{"entries": rows}, nil
}

// Refuse unexpected objects before restoring or deleting a directory.
// A purge is explicitly confirmed and never follows links or crosses mounts.
func (v usbVolume) trashWalk(ctx context.Context, parent *os.File, name, original string, left *int, purge bool) error {
	if *left <= 0 || ctx.Err() != nil || !usbComponent(name) || !v.allows(original) {
		return E("usb_changed", 409)
	}
	*left--
	fd, e := syscall.Openat(int(parent.Fd()), name, usbOPath|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if e != nil {
		return E("usb_changed", 409)
	}
	st, ok := v.safeFD(fd)
	syscall.Close(fd)
	if !ok {
		return E("usb_changed", 409)
	}
	if st.Mode&syscall.S_IFMT == syscall.S_IFDIR {
		dir, e := v.privateSubdir(parent, name, false)
		if e != nil {
			return e
		}
		defer dir.Close()
		names, e := dir.Readdirnames(*left + 1)
		if e != nil && e != io.EOF || len(names) > *left {
			return E("usb_changed", 409)
		}
		for _, child := range names {
			if e = v.trashWalk(ctx, dir, child, path.Join(original, child), left, purge); e != nil {
				return e
			}
		}
		if purge && syscall.Rmdir(usbFDPath(int(parent.Fd()))+"/"+name) != nil {
			return E("usb_pending", 503)
		}
	} else if purge && syscall.Unlinkat(int(parent.Fd()), name) != nil {
		return E("usb_pending", 503)
	}
	return nil
}

func (v usbVolume) trashFingerprint(ctx context.Context, parent *os.File, name, original string, left *int) (string, error) {
	if *left <= 0 || ctx.Err() != nil || !usbComponent(name) || !v.allows(original) {
		return "", E("usb_changed", 409)
	}
	*left--
	fd, e := syscall.Openat(int(parent.Fd()), name, usbOPath|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if e != nil {
		return "", E("usb_changed", 409)
	}
	st, ok := v.safeFD(fd)
	syscall.Close(fd)
	if !ok {
		return "", E("usb_changed", 409)
	}
	children := M{}
	if st.Mode&syscall.S_IFMT == syscall.S_IFDIR {
		dir, e := v.privateSubdir(parent, name, false)
		if e != nil {
			return "", e
		}
		defer dir.Close()
		names, e := dir.Readdirnames(*left + 1)
		if e != nil && e != io.EOF || len(names) > *left {
			return "", E("usb_changed", 409)
		}
		for _, sub := range names {
			digest, e := v.trashFingerprint(ctx, dir, sub, path.Join(original, sub), left)
			if e != nil {
				return "", e
			}
			children[sub] = digest
		}
	}
	return policyRevision(M{"item": v.managerStamp(original, st), "children": children}), nil
}

func (a *App) usbTrash(ctx context.Context, v usbVolume, p M) (M, error) {
	return a.usbTrashChecked(ctx, v, p, "")
}

func (a *App) usbTrashChecked(ctx context.Context, v usbVolume, p M, fingerprint string) (M, error) {
	action, dir := gs(p, "action"), gs(p, "path")
	if !v.allows(dir) {
		return nil, E("usb_invalid")
	}
	if action == "trash" {
		if len(p) != 5 || dir == v.Base {
			return nil, E("usb_invalid")
		}
		dir = usbManagerParent(dir)
	} else if action == "trash-list" {
		if len(p) != 3 {
			return nil, E("usb_invalid")
		}
	} else if len(p) != 6 || !usbTrashKey.MatchString(gs(p, "id")) || action != "restore" && action != "purge" {
		return nil, E("usb_invalid")
	}
	s := a.svc
	if !s.dropSaving.CompareAndSwap(false, true) {
		return nil, E(dropUSBBusy, 429)
	}
	defer s.dropSaving.Store(false)
	parent, e := v.open(dir)
	if e != nil {
		return nil, e
	}
	defer parent.Close()
	if action == "trash-list" {
		return v.trashList(ctx, parent, dir)
	}
	stamp, id := gs(p, "stamp"), gs(p, "id")
	if p["confirm"] != true || !usbIdentity.MatchString(stamp) {
		return nil, E("usb_invalid")
	}
	var bin *os.File
	var name string
	if action == "trash" {
		list, e := v.trashList(ctx, parent, dir)
		if e != nil {
			return nil, e
		}
		if gb(list, "full") {
			return nil, E("usb_trash_full", 409)
		}
		name = path.Base(gs(p, "path"))
		id = randHex(16)
	} else {
		var row M
		bin, row, e = v.trashEntry(parent, dir, id)
		if e != nil {
			return nil, e
		}
		defer bin.Close()
		if gs(row, "stamp") != stamp {
			return nil, E("usb_changed", 409)
		}
		name = gs(row, "name")
	}
	original := path.Join(dir, name)
	from := parent
	if bin != nil {
		from = bin
	}
	left := usbTreeLimit
	if e = v.trashWalk(ctx, from, name, original, &left, false); e != nil {
		return nil, e
	}
	if !a.files.drivePrivate(v, original) {
		return nil, E("usb_conflict", 403)
	}
	s.shares.mu.Lock()
	defer s.shares.mu.Unlock()
	if a.stopping.Load() || ctx.Err() != nil || s.shares.stopped || s.updateActive() || s.dropUSBConflict(v.ID, original) {
		return nil, E("usb_conflict", 403)
	}
	current, e := v.open(dir)
	if e != nil {
		return nil, e
	}
	defer current.Close()
	if !usbSameObject(parent, current) {
		return nil, E("usb_changed", 409)
	}
	fd := int(parent.Fd())
	hidden := usbTrashPrefix + id
	if action == "trash" {
		f, _, e := v.managerOpen(original, stamp)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		if e = dropUSBCheckSpace(parent, 0, v.Base != ""); e != nil {
			return nil, e
		}
		bin, e = v.privateSubdir(parent, hidden, true)
		if e != nil {
			return nil, e
		}
		defer bin.Close()
		if e = usbRenameNew(fd, name, int(bin.Fd()), name); e != nil {
			_ = syscall.Rmdir(usbFDPath(fd) + "/" + hidden)
			return nil, usbManagerError(e)
		}
	} else {
		check, row, e := v.trashEntry(parent, dir, id)
		if e != nil {
			return nil, e
		}
		defer check.Close()
		if !usbSameObject(bin, check) || gs(row, "stamp") != stamp {
			return nil, E("usb_changed", 409)
		}
		if action == "restore" {
			if e = usbRenameNew(int(bin.Fd()), name, fd, name); e != nil {
				return nil, usbManagerError(e)
			}
		} else {
			if fingerprint != "" {
				left = usbTreeLimit
				current, e := v.trashFingerprint(ctx, bin, name, original, &left)
				if e != nil || current != fingerprint {
					return nil, E("usb_changed", 409)
				}
			}
			left = usbTreeLimit
			if e = v.trashWalk(ctx, bin, name, original, &left, true); e != nil {
				return nil, E("usb_pending", 503)
			}
		}
		if syscall.Rmdir(usbFDPath(fd)+"/"+hidden) != nil {
			return nil, E("usb_pending", 503)
		}
	}
	if parent.Sync() != nil {
		return nil, E("usb_pending", 503)
	}
	return M{"ok": true}, nil
}
