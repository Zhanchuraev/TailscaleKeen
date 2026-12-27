package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path"
	"syscall"
)

type usbManagerItem struct {
	usbItem
	Stamp    string `json:"stamp"`
	Modified int64  `json:"modified"`
}

// Directory pages are snapshots, not permissions. Revalidate the identity of
// the selected object on the same mount for every read and move.
func (v usbVolume) managerStamp(p string, st syscall.Stat_t) string {
	return policyRevision(M{"volume": v.ID, "mount": v.mountID, "path": p, "dev": st.Dev, "inode": st.Ino,
		"mode": st.Mode, "size": st.Size, "mtime": st.Mtim, "ctime": st.Ctim})
}

func usbManagerList(volumes []usbVolume, p M) (M, error) {
	data, err := usbBrowse(volumes, p)
	if err != nil || gs(p, "volume") == "" || gb(data, "setup") {
		return data, err
	}
	v, err := usbFind(volumes, gs(p, "volume"))
	if err != nil {
		return nil, err
	}
	dir := gs(data, "path")
	parent, err := v.open(dir)
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	fd := int(parent.Fd())
	var fs syscall.Statfs_t
	if syscall.Fstatfs(fd, &fs) == nil && fs.Bsize > 0 {
		data["free"] = fs.Bavail * uint64(fs.Bsize)
	}
	entries := []usbManagerItem{}
	for _, row := range data["entries"].([]usbItem) {
		child, e := syscall.Openat(fd, row.Name, usbOPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		if e != nil {
			continue
		}
		st, ok := v.safeFD(child)
		_ = syscall.Close(child)
		if !ok || (st.Mode&syscall.S_IFMT == syscall.S_IFDIR) != row.Dir {
			continue
		}
		row.Size = st.Size
		entries = append(entries, usbManagerItem{row, v.managerStamp(path.Join(dir, row.Name), st), st.Mtim.Sec})
	}
	if st, ok := v.safeFD(fd); ok {
		data["directory_stamp"] = v.managerStamp(dir, st)
	}
	data["entries"] = entries
	return data, nil
}

func (v usbVolume) managerOpen(p, stamp string) (*os.File, os.FileInfo, error) {
	if !usbIdentity.MatchString(stamp) || p == v.Base || !v.allows(p) {
		return nil, nil, E("usb_invalid")
	}
	f, err := v.open(p)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err == nil {
		if st, ok := info.Sys().(*syscall.Stat_t); ok && v.managerStamp(p, *st) == stamp {
			return f, info, nil
		}
	}
	f.Close()
	return nil, nil, E("usb_changed", 409)
}

func usbManagerParent(p string) string {
	parent := path.Dir(p)
	if parent == "." {
		return ""
	}
	return parent
}

// Renaming a directory must not relocate items that the manager cannot see,
// including hidden files, bind mounts, special files and symlinks. Check
// bounded pages and keep at most one descriptor per allowed path component.
func (v usbVolume) managerTree(ctx context.Context, dir *os.File, src, dst string) error {
	for {
		names, err := dir.Readdirnames(32)
		if err == io.EOF {
			return nil
		}
		if err != nil || len(names) == 0 {
			return E(usbMissing, 409)
		}
		for _, name := range names {
			if ctx.Err() != nil {
				return E("usb_move", 409)
			}
			p, q := path.Join(src, name), path.Join(dst, name)
			if !usbComponent(name) || !v.allows(p) || !v.allows(q) {
				return E("usb_move", 409)
			}
			child, e := v.open(p)
			if e != nil {
				return e
			}
			info, e := child.Stat()
			if e != nil {
				child.Close()
				return E(usbMissing, 409)
			}
			if info.IsDir() {
				e = v.managerTree(ctx, child, p, q)
			}
			child.Close()
			if e != nil {
				return e
			}
		}
	}
}

func usbManagerError(err error) error {
	if errors.Is(err, syscall.EEXIST) || errors.Is(err, syscall.ENOTEMPTY) {
		return E("usb_exists", 409)
	}
	if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) {
		return E(dropUSBSpace, 507)
	}
	return E("usb_move", 409)
}

// Use the same writer slot and conflict rules as Taildrop. The slow tree
// walk and native client check happen outside shares.mu. A panel share
// created while they run is checked again inside the final critical section.
func (a *App) mutateUSB(ctx context.Context, v usbVolume, p M) error {
	src, dst, stamp := "", gs(p, "destination"), gs(p, "stamp")
	switch gs(p, "action") {
	case "mkdir":
		parent, ok := p["path"].(string)
		name := gs(p, "name")
		if len(p) != 4 || !ok || !v.allows(parent) || !usbComponent(name) {
			return E("usb_invalid")
		}
		dst = path.Join(parent, name)
	case "move":
		src = gs(p, "path")
		if len(p) != 5 || src == v.Base || !v.allows(src) || !usbIdentity.MatchString(stamp) ||
			pathIntersects(src, dst) {
			return E("usb_invalid")
		}
	default:
		return E("usb_invalid")
	}
	if dst == v.Base || !v.allows(dst) || !dropName(path.Base(dst)) {
		return E("usb_invalid")
	}
	s := a.svc
	if !s.dropSaving.CompareAndSwap(false, true) {
		return E(dropUSBBusy, 429)
	}
	defer s.dropSaving.Store(false)
	if src != "" {
		f, st, err := v.managerOpen(src, stamp)
		if err != nil {
			return err
		}
		if st.IsDir() {
			err = v.managerTree(ctx, f, src, dst)
		}
		f.Close()
		if err != nil {
			return err
		}
	}
	if !a.files.drivePrivate(v, dst) || src != "" && !a.files.drivePrivate(v, src) {
		return E("usb_conflict", 403)
	}
	s.shares.mu.Lock()
	defer s.shares.mu.Unlock()
	if a.stopping.Load() || s.shares.stopped || s.updateActive() || ctx.Err() != nil {
		return E(dropUSBBusy, 409)
	}
	if s.dropUSBConflict(v.ID, dst) || src != "" && s.dropUSBConflict(v.ID, src) {
		return E("usb_conflict", 403)
	}
	dest, err := v.open(usbManagerParent(dst))
	if err != nil {
		return err
	}
	defer dest.Close()
	dfd := int(dest.Fd())
	if src == "" {
		if err = dropUSBCheckSpace(dest, 0, v.Base != ""); err != nil {
			return err
		}
		if err = syscall.Mkdirat(dfd, path.Base(dst), 0700); err != nil {
			return usbManagerError(err)
		}
		made, e := v.open(dst)
		if e != nil {
			return E("usb_pending", 503)
		}
		info, e := made.Stat()
		made.Close()
		if e != nil || !info.IsDir() {
			return E("usb_pending", 503)
		}
	} else {
		parent, e := v.open(usbManagerParent(src))
		if e != nil {
			return e
		}
		defer parent.Close()
		f, st, e := v.managerOpen(src, stamp)
		if e != nil {
			return e
		}
		defer f.Close()
		if e = usbRenameNew(int(parent.Fd()), path.Base(src), dfd, path.Base(dst)); e != nil {
			return usbManagerError(e)
		}
		moved, e := v.open(dst)
		if e != nil {
			return E("usb_pending", 503)
		}
		after, e := moved.Stat()
		moved.Close()
		if e != nil || !os.SameFile(st, after) || parent.Sync() != nil {
			return E("usb_pending", 503)
		}
	}
	if dest.Sync() != nil {
		return E("usb_pending", 503)
	}
	return nil
}
