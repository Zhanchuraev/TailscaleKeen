package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path"
	"strings"
	"syscall"
	"time"
)

const usbTreeLimit = 512

// All temporary trees live next to their destination; they cannot be
// selected in the API, or partially published on an interrupted transfer.
func (v usbVolume) privateSubdir(parent *os.File, name string, create bool) (*os.File, error) {
	fd := int(parent.Fd())
	if create {
		if err := syscall.Mkdirat(fd, name, 0700); err != nil {
			return nil, usbManagerError(err)
		}
	}
	sub, err := syscall.Openat(fd, name, syscall.O_NOFOLLOW|syscall.O_DIRECTORY|syscall.O_CLOEXEC|syscall.O_RDONLY, 0)
	if err != nil {
		return nil, E("usb_changed", 409)
	}
	f := os.NewFile(uintptr(sub), usbFDPath(sub))
	if _, ok := v.safeFD(sub); !ok {
		f.Close()
		return nil, E("usb_changed", 409)
	}
	return f, nil
}

func usbSameObject(file *os.File, current *os.File) bool {
	a, e := file.Stat()
	if e != nil {
		return false
	}
	b, e := current.Stat()
	return e == nil && os.SameFile(a, b)
}

type usbTreeWriter struct {
	v        usbVolume
	ctx      context.Context
	dest     string
	root     *os.File
	made     map[string]bool
	order    []string
	bytes    int64
	peerPull bool
}

func (w *usbTreeWriter) enter(p string, create bool) (*os.File, error) {
	cur := w.root
	prefix := ""
	for _, part := range strings.Split(p, "/") {
		if part == "" {
			break
		}
		prefix = path.Join(prefix, part)
		exists, known := w.made[prefix]
		if known && !exists || !known && (!create || len(w.made) >= usbTreeLimit) {
			if cur != w.root {
				cur.Close()
			}
			return nil, E("usb_archive")
		}
		child, e := w.v.privateSubdir(cur, part, !known)
		if cur != w.root {
			cur.Close()
		}
		if e != nil {
			return nil, e
		}
		if !known {
			w.made[prefix] = true
			w.order = append(w.order, prefix)
		}
		cur = child
	}
	return cur, nil
}

// Rollback removes only entries created in this attempt, deepest first.
// Never issue a recursive remove on a removable device.
func (w *usbTreeWriter) rollback() {
	for i := len(w.order) - 1; i >= 0; i-- {
		p := w.order[i]
		parent, e := w.enter(usbManagerParent(p), false)
		if e != nil {
			continue
		}
		if w.made[p] {
			_ = syscall.Rmdir(usbFDPath(int(parent.Fd())) + "/" + path.Base(p))
		} else {
			_ = syscall.Unlinkat(int(parent.Fd()), path.Base(p))
		}
		if parent != w.root {
			parent.Close()
		}
	}
}

func (w *usbTreeWriter) add(name string, dir bool, size int64, open func() (io.ReadCloser, error)) error {
	limit := dropMax
	if w.peerPull {
		limit = usbPeerMax
	}
	if !usbPathOK(name) || !w.v.allows(path.Join(w.dest, name)) || size < 0 || size > limit-w.bytes || w.ctx.Err() != nil {
		return E("usb_archive")
	}
	if _, known := w.made[name]; known && !dir {
		return E("usb_archive")
	}
	parent := usbManagerParent(name)
	if dir {
		parent = name
	}
	f, e := w.enter(parent, true)
	if e != nil {
		return e
	}
	if f != w.root {
		defer f.Close()
	}
	if dir {
		return nil
	}
	if len(w.made) >= usbTreeLimit || !dropName(path.Base(name)) {
		return E("usb_archive")
	}
	if e = dropUSBCheckSpace(f, size, w.v.Base != ""); e != nil {
		return e
	}
	fd, e := syscall.Openat(int(f.Fd()), path.Base(name), syscall.O_CREAT|syscall.O_EXCL|syscall.O_WRONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0600)
	if e != nil {
		return dropUSBError(e)
	}
	dst := os.NewFile(uintptr(fd), usbFDPath(fd))
	defer dst.Close()
	w.made[name] = false
	w.order = append(w.order, name)
	if _, ok := w.v.safeFD(fd); !ok {
		return E("usb_archive")
	}
	src, e := open()
	if e != nil {
		return e
	}
	defer src.Close()
	if e = dropUSBStream(w.ctx, dst, src, size, w.v.Base != ""); e != nil {
		return e
	}
	w.bytes += size
	return nil
}

// Lock only the final rename. No network I/O while the share registry or
// the account profile is held; both are rechecked before publication.
func (a *App) usbOutput(ctx context.Context, v usbVolume, dest string, run func(*os.File, func(func() error) error) error) error {
	return a.usbOutputMode(ctx, v, dest, false, run)
}

// Only an explicitly reviewed mirror can exchange an existing directory.
func (a *App) usbOutputMode(ctx context.Context, v usbVolume, dest string, exchange bool, run func(*os.File, func(func() error) error) error) error {
	s := a.svc
	if !s.dropSaving.CompareAndSwap(false, true) {
		return E(dropUSBBusy, 429)
	}
	defer s.dropSaving.Store(false)
	return a.usbOutputReserved(ctx, v, dest, exchange, run)
}

// A bounded set of peer workers can share one dropSaving reservation. The
// checks and final share lock remain per destination, including for a batch.
func (a *App) usbOutputReserved(ctx context.Context, v usbVolume, dest string, exchange bool, run func(*os.File, func(func() error) error) error) error {
	s := a.svc
	if !s.dropSaving.Load() {
		return E(dropUSBBusy, 429)
	}
	if dest == v.Base || !v.allows(dest) || !dropName(path.Base(dest)) {
		return E("usb_invalid")
	}
	dir := usbManagerParent(dest)
	parent, e := v.open(dir)
	if e != nil {
		return e
	}
	defer parent.Close()
	allowed := func() bool {
		return ctx.Err() == nil && !a.stopping.Load() && !s.shares.stopped && !s.updateActive() && !s.dropUSBConflict(v.ID, dest) && a.files.drivePrivate(v, dest)
	}
	s.shares.mu.Lock()
	ok := allowed()
	s.shares.mu.Unlock()
	if !ok {
		return E("usb_conflict", 403)
	}
	fd, err := syscall.Openat(int(parent.Fd()), path.Base(dest), usbOPath|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err == nil {
		st, safe := v.safeFD(fd)
		syscall.Close(fd)
		if !exchange {
			return E("usb_exists", 409)
		}
		if !safe || st.Mode&syscall.S_IFMT != syscall.S_IFDIR {
			return E("usb_changed", 409)
		}
	} else if exchange || err != syscall.ENOENT {
		return dropUSBError(err)
	}
	if e = dropUSBCheckSpace(parent, 0, v.Base != ""); e != nil {
		return e
	}
	commit := func(publish func() error) error {
		s.shares.mu.Lock()
		defer s.shares.mu.Unlock()
		if !allowed() || !s.usbCommitGuard(ctx) {
			return E("usb_conflict", 403)
		}
		defer s.profileGate.RUnlock()
		now, e := v.open(dir)
		if e != nil {
			return e
		}
		defer now.Close()
		if !usbSameObject(parent, now) || ctx.Err() != nil {
			return E("usb_changed", 409)
		}
		if e = publish(); e != nil {
			return e
		}
		if parent.Sync() != nil {
			return E("usb_pending", 503)
		}
		return nil
	}
	return run(parent, commit)
}

func (a *App) usbNewTree(ctx context.Context, v usbVolume, dest string, write func(*usbTreeWriter) error) error {
	return a.usbOutput(ctx, v, dest, func(parent *os.File, commit func(func() error) error) error {
		tmp := ".tsk-tree-" + randHex(16)
		root, e := v.privateSubdir(parent, tmp, true)
		if e != nil {
			return e
		}
		defer root.Close()
		w := &usbTreeWriter{v: v, ctx: ctx, dest: dest, root: root, made: map[string]bool{}}
		published := false
		defer func() {
			if !published {
				w.rollback()
				_ = syscall.Rmdir(usbFDPath(int(parent.Fd())) + "/" + tmp)
			}
		}()
		if e = write(w); e != nil {
			return e
		}
		if root.Sync() != nil {
			return E(dropUSBFailed)
		}
		return commit(func() error {
			now, e := v.privateSubdir(parent, tmp, false)
			if e != nil {
				return e
			}
			defer now.Close()
			if !usbSameObject(now, root) {
				return E("usb_changed", 409)
			}
			fd := int(parent.Fd())
			if e = usbRenameNew(fd, tmp, fd, path.Base(dest)); e != nil {
				return usbManagerError(e)
			}
			published = true
			return nil
		})
	})
}

func (a *App) prepareUSBFolder(v usbVolume, p M, user string, restart bool) (*usbWork, error) {
	peer := gm(p, "peer")
	src, realm, vol, base, stamp := gs(peer, "source"), gs(peer, "realm"), gs(peer, "volume"), gs(peer, "path"), gs(peer, "stamp")
	if !usbPathOK(base) || !serviceScopeRE.MatchString(realm) || !lanPeerID.MatchString(src) || !usbIdentity.MatchString(vol) || !usbIdentity.MatchString(stamp) {
		return nil, E("usb_invalid")
	}
	dest := path.Join(gs(p, "path"), gs(p, "name"))
	return &usbWork{"folder", func(ctx context.Context, j *usbFetchJob) error {
		s := a.svc
		if s.usbRealm() != realm {
			return errUSBSource
		}
		go watchUSBRealm(ctx, realm, s.usbRealm, j.cancel, 10*time.Second)
		j.mu.Lock()
		if j.phase == "connecting" {
			j.phase = "running"
		}
		j.mu.Unlock()
		if restart {
			reader := usbSnapshotReader{
				usbSnapshotSource: usbSnapshotSource{Peer: src, Realm: realm, Volume: vol, Path: base, Directory: true},
				list:              s.fleetExtraView, fetch: s.usbPeerFetch,
			}
			index, e := reader.indexLimit(ctx, usbPeerMax)
			if e != nil {
				return e
			}
			if index.Root != stamp || !a.usbQueueOwnerOK(j.auto, user) {
				return E("usb_changed", 409)
			}
			return a.resumeUSBTree(ctx, v, dest, index, reader, user, p, j)
		}
		return a.usbNewTree(ctx, v, dest, func(w *usbTreeWriter) error {
			return w.pullFolder(peer, s.fleetExtraView, s.usbPeerFetch, func() bool { return s.usbRealm() == realm })
		})
	}}, nil
}

func (w *usbTreeWriter) pullFolder(peer M, list func(context.Context, M) (any, error), fetch func(M) usbFetchOpen, verify func() bool) error {
	w.peerPull = true
	src, realm, vol, base := gs(peer, "source"), gs(peer, "realm"), gs(peer, "volume"), gs(peer, "path")
	count, pages := 0, 0
	var walk func(string, string) error
	walk = func(rel, stamp string) error {
		remote := path.Join(base, rel)
		for offset := 0; ; {
			pages++
			if pages > usbTreeLimit+16 || w.ctx.Err() != nil {
				return errUSBSource
			}
			params := M{"action": "list", "volume": vol, "path": remote, "offset": float64(offset)}
			result, e := list(w.ctx, M{"kind": "files", "source": src, "realm": realm, "params": params})
			raw, ok := result.(json.RawMessage)
			var page struct {
				Path           string
				DirectoryStamp string `json:"directory_stamp"`
				Entries        []usbManagerItem
				Truncated      bool
				Next, Offset   int
			}
			if e != nil || !ok || json.Unmarshal(raw, &page) != nil || page.Path != remote || page.DirectoryStamp != stamp || page.Offset != offset || page.Entries == nil {
				return errUSBSource
			}
			for _, row := range page.Entries {
				count++
				if count > usbTreeLimit || !usbComponent(row.Name) || !usbIdentity.MatchString(row.Stamp) {
					return errUSBSource
				}
				name := path.Join(rel, row.Name)
				if !usbPathOK(path.Join(base, name)) {
					return errUSBSource
				}
				if row.Dir {
					if e = w.add(name, true, 0, nil); e != nil {
						return e
					}
					if e = walk(name, row.Stamp); e != nil {
						return e
					}
				} else {
					e = w.add(name, false, row.Size, func() (io.ReadCloser, error) {
						open := fetch(M{"source": src, "realm": realm, "volume": vol, "path": path.Join(base, name), "stamp": row.Stamp, "size": int(row.Size)})
						if open == nil {
							return nil, errUSBSource
						}
						f, n, tag, e := open(w.ctx, 0, -1, "")
						if e != nil {
							return nil, e
						}
						if n != row.Size || tag != row.Stamp {
							f.Close()
							return nil, errUSBSource
						}
						return f, nil
					})
					if e != nil {
						return e
					}
				}
			}
			if !page.Truncated {
				break
			}
			if page.Next != offset+usbPageSize {
				return errUSBSource
			}
			offset = page.Next
		}
		// Recheck both the grant and the directory after the last child.
		// Changes during a paginated copy must not look like a complete folder.
		check, e := list(w.ctx, M{"kind": "files", "source": src, "realm": realm, "params": M{"action": "list", "volume": vol, "path": remote}})
		raw, ok := check.(json.RawMessage)
		var after struct {
			Stamp string `json:"directory_stamp"`
		}
		if e != nil || !ok || json.Unmarshal(raw, &after) != nil || after.Stamp != stamp {
			return errUSBSource
		}
		return nil
	}
	if e := walk("", gs(peer, "stamp")); e != nil {
		return e
	}
	if !verify() {
		return errUSBSource
	}
	return nil
}
