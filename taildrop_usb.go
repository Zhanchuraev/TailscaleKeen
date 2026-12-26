package main

import (
	"context"
	"errors"
	"io"
	"math"
	"os"
	"path"
	"syscall"
)

const (
	dropUSBExists  = "Файл с таким именем уже есть. Выберите другую папку."
	dropUSBPrivate = "Нет доступа на запись. Для входящих выберите папку без общего доступа."
	dropUSBSpace   = "Недостаточно свободного места на USB-накопителе."
	dropUSBBad     = "Проверьте имя файла, размер и папку на USB-накопителе."
	dropUSBLimit   = "На USB можно сохранить файл размером до 2 ГиБ."
	dropUSBFailed  = "Не удалось записать файл. Проверьте подключение и файловую систему накопителя."
	dropUSBPending = "Запись не подтверждена. Перед повтором проверьте файл на накопителе."
	dropUSBBusy    = "Дождитесь завершения записи на USB-накопитель."
)

// The caller holds profileGate and verifies the revision. Reopen the exact
// item through tailscaled. Never use its reported path or consume the inbox.
func (s *Service) saveDropUSB(ctx context.Context, td *taildropAPI, p M) (M, error) {
	id, _ := p["volume"].(string)
	dir, _ := p["path"].(string)
	name, _ := p["name"].(string)
	revision, _ := p["revision"].(string)
	size, ok := p["size"].(float64)
	if len(p) != 5 || !serviceScopeRE.MatchString(revision) || !usbIdentity.MatchString(id) || !usbPathOK(dir) || !dropName(name) || !usbComponent(name) || !ok || size < 0 || math.IsNaN(size) || math.Trunc(size) != size {
		return nil, E(dropUSBBad)
	}
	if size > float64(dropMax) {
		return nil, E(dropUSBLimit, 413)
	}
	volumes, e := usbDisks()
	if e != nil {
		return nil, e
	}
	v, e := usbFind(volumes, id)
	if e != nil {
		return nil, e
	}
	ctx, cancel := context.WithTimeout(ctx, dropTimeout)
	defer cancel()
	open := func() (io.ReadCloser, error) { return td.open(ctx, name, int64(size)) }
	permitted := func() bool { return !s.dropUSBConflict(v.ID, dir+"/"+name) && td.drivePrivate(v, dir+"/"+name) }
	if e = s.copyUSBNew(ctx, v, dir, name, int64(size), open, permitted); e != nil {
		return nil, e
	}
	return M{"ok": true, "name": name, "size": int64(size)}, nil
}

// WebDAV also uses this writer. Access checks are evaluated with shares.mu
// held, both before opening the source and immediately before publication.
func (s *Service) writeUSBNew(ctx context.Context, v usbVolume, dir, name string, size int64, src io.Reader, permitted func() bool) error {
	if src == nil {
		return E(dropUSBBad)
	}
	return s.copyUSBNew(ctx, v, dir, name, size, func() (io.ReadCloser, error) { return io.NopCloser(src), nil }, permitted)
}

func dropUSBError(err error) error {
	switch {
	case errors.Is(err, syscall.EEXIST):
		return E(dropUSBExists, 409)
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT):
		return E(dropUSBSpace, 507)
	default:
		return E(dropUSBFailed, 503)
	}
}

func dropUSBRoom(space syscall.Statfs_t, size int64, entware bool) bool {
	// Keep room for software updates and logs even when the caller is root.
	reserve := uint64(8 << 20)
	if entware {
		reserve = 240 << 20
	}
	if size < 0 || space.Bsize <= 0 {
		return false
	}
	block := uint64(space.Bsize)
	return uint64(space.Bavail) >= (uint64(size)+reserve+block-1)/block
}
func dropUSBCheckSpace(dir *os.File, size int64, entware bool) error {
	var st syscall.Statfs_t
	if err := syscall.Fstatfs(int(dir.Fd()), &st); err != nil {
		return dropUSBError(err)
	}
	if !dropUSBRoom(st, size, entware) {
		return E(dropUSBSpace, 507)
	}
	return nil
}

// Limit RAM consumption, stop on cancellation, and reject both a short body
// and one with trailing bytes. Space may change during long transfers.
func dropUSBStream(ctx context.Context, dst *os.File, src io.Reader, size int64, entware bool) error {
	buf := make([]byte, 64<<10)
	checkAt := int64(8 << 20)
	for left := size; ; {
		if ctx.Err() != nil {
			return E(dropUSBFailed, 503)
		}
		if size-left >= checkAt {
			checkAt += 8 << 20
			if e := dropUSBCheckSpace(dst, left, entware); e != nil {
				return e
			}
		}
		n, e := src.Read(buf[:min(int64(len(buf)), left+1)])
		if n < 0 || int64(n) > left || (n == 0 && e == nil) || (e != nil && e != io.EOF) || ctx.Err() != nil {
			return E(dropUSBFailed, 503)
		}
		if _, err := dst.Write(buf[:n]); err != nil {
			return dropUSBError(err)
		}
		left -= int64(n)
		if e == io.EOF {
			if left != 0 {
				return E(dropUSBFailed, 503)
			}
			break
		}
	}
	if e := dst.Sync(); e != nil {
		return dropUSBError(e)
	}
	return nil
}

func (s *Service) copyUSBNew(ctx context.Context, v usbVolume, dir, name string, size int64, open func() (io.ReadCloser, error), permitted func() bool) error {
	if size > dropMax {
		return E(dropUSBLimit, 413)
	}
	// Only the manager may explicitly select a data disk root (dir == "").
	// v.allows rejects it for Entware. Validate both components before joining.
	if !usbIdentity.MatchString(v.ID) || size < 0 || !dropName(name) || !usbComponent(name) || !v.allows(dir) || !v.allows(path.Join(dir, name)) || open == nil || permitted == nil {
		return E(dropUSBBad)
	}
	if !s.dropSaving.CompareAndSwap(false, true) {
		return E(dropUSBBusy, 429)
	}
	defer s.dropSaving.Store(false)
	dest, err := v.open(dir)
	if err != nil {
		return err
	}
	defer dest.Close()
	parent, err := dest.Stat()
	if err != nil || !parent.IsDir() {
		return E(usbMissing, 409)
	}
	allowed := func() bool {
		return ctx.Err() == nil && !s.shares.stopped && !s.updateActive() && permitted()
	}
	s.shares.mu.Lock()
	ok := allowed()
	s.shares.mu.Unlock()
	if !ok {
		return E(dropUSBPrivate, 403)
	}
	fd := int(dest.Fd())
	if existing, e := syscall.Openat(fd, name, usbOPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0); e == nil {
		_ = syscall.Close(existing)
		return E(dropUSBExists, 409)
	} else if !errors.Is(e, syscall.ENOENT) {
		return dropUSBError(e)
	}
	if e := dropUSBCheckSpace(dest, size, v.Base != ""); e != nil {
		return e
	}
	staged, e := dropUSBStage(fd, true)
	if e != nil {
		return dropUSBError(e)
	}
	defer staged.discard()
	src, e := open()
	if e != nil {
		return e
	}
	defer src.Close()
	if e = dropUSBStream(ctx, staged.file, src, size, v.Base != ""); e != nil {
		return e
	}
	// No network reads or file copying under the lock. A removed share or
	// disconnected drive must not publish the staged file.
	e = func() error {
		s.shares.mu.Lock()
		defer s.shares.mu.Unlock()
		if !allowed() {
			return E(dropUSBPrivate, 403)
		}
		current, err := v.open(dir)
		if err != nil {
			return err
		}
		defer current.Close()
		now, err := current.Stat()
		if err != nil || !os.SameFile(parent, now) || ctx.Err() != nil {
			return E(usbMissing, 409)
		}
		if err = staged.commit(name, size); err != nil {
			return dropUSBError(err)
		}
		return nil
	}()
	if e != nil {
		return e
	}
	if e = dest.Sync(); e != nil {
		return E(dropUSBPending, 503)
	}
	return nil
}
