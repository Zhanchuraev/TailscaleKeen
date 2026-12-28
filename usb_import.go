package main

import (
	"context"
	"path"
)

// Local, owner-only operation. No WebDAV credentials, restored schedules or
// previous version records are needed. Never persist the passphrase in a job.
func (a *App) startUSBImport(session *Session, v usbVolume, p M) (M, error) {
	if session.role != "owner" {
		return nil, E("Недостаточно прав", 403)
	}
	src, stamp, name := gs(p, "path"), gs(p, "stamp"), gs(p, "name")
	pass := gs(p, "passphrase")
	if len(p) != 7 || p["confirm"] != true || len(pass) > 512 || len([]rune(pass)) < 12 ||
		!usbIdentity.MatchString(stamp) || !usbDAVName.MatchString(path.Base(src)) ||
		!usbComponent(name) || !dropName(name) || !v.allows(src) || src == v.Base {
		return nil, E("usb_invalid")
	}
	dest := path.Join(usbManagerParent(src), name)
	if !v.allows(dest) || pathIntersects(src, dest) {
		return nil, E("usb_invalid")
	}
	return a.enqueueUSB(session, "restore-tskf", func(ctx context.Context, j *usbFetchJob) error {
		j.mu.Lock()
		if j.phase == "connecting" {
			j.phase = "running"
		}
		j.mu.Unlock()
		return a.usbImport(ctx, v, src, stamp, dest, pass)
	})
}

func (a *App) usbImport(ctx context.Context, v usbVolume, src, stamp, dest, password string) error {
	return a.usbNewTree(ctx, v, dest, func(w *usbTreeWriter) error {
		f, st, err := v.managerOpen(src, stamp)
		if err != nil {
			return err
		}
		defer f.Close()
		if !st.Mode().IsRegular() {
			return E("usb_import", 409)
		}
		if err = readUSBArchive(ctx, f, password, path.Base(src), nil, w); err != nil {
			if e, ok := asError(err); ok && e.Msg != "usb_vps" {
				return err
			}
			return E("usb_import", 409)
		}
		check, _, err := v.managerOpen(src, stamp)
		if err != nil {
			return err
		}
		return check.Close()
	})
}
