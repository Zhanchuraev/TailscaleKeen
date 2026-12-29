package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path"
)

// Save a single private stream of source bytes in canonical index order.
// This keeps at most one resumable temporary file per plan. The checked
// index supplies all names and lengths. No path is read from the USB cache.
type usbSnapshotCache struct {
	parent *os.File
	staged *dropUSBStaged
	file   *os.File
	key    string
	digest string
	keep   bool
}

func (c *usbSnapshotCache) close() {
	if c.file != nil {
		c.file.Close()
	}
	if c.staged != nil {
		if c.keep {
			c.staged.file.Close()
		} else {
			c.staged.discard()
			_ = os.Remove(c.key)
		}
	}
	if c.parent != nil {
		c.parent.Close()
	}
}
func (r usbSnapshotReader) openOffset(ctx context.Context, row usbSnapshotEntry, start int64) (io.ReadCloser, error) {
	if start == 0 {
		return r.open(ctx, row)
	}
	if start < 0 || start >= row.Size {
		return nil, E("usb_checkpoint", 409)
	}
	file := r.Path
	if r.Directory {
		file = path.Join(file, row.Name)
	}
	if r.Peer == "" {
		f, st, e := r.disk.managerOpen(file, row.Stamp)
		if e != nil {
			return nil, e
		}
		if _, e = f.Seek(start, io.SeekStart); e != nil || !st.Mode().IsRegular() || st.Size() != row.Size {
			f.Close()
			return nil, E("usb_changed", 409)
		}
		return f, nil
	}
	open := r.fetch(M{"source": r.Peer, "realm": r.Realm, "volume": r.Volume, "path": file, "stamp": row.Stamp, "size": int(row.Size)})
	if open == nil {
		return nil, errUSBSource
	}
	f, n, tag, e := open(ctx, start, row.Size, row.Stamp)
	if e != nil {
		return nil, e
	}
	if n != row.Size || tag != row.Stamp {
		f.Close()
		return nil, E("usb_changed", 409)
	}
	return f, nil
}

func (a *App) fillSnapshotCache(ctx context.Context, c *usbSnapshotCache, p usbPlan, r usbSnapshotReader, index usbSnapshotIndex, v usbVolume, job *usbFetchJob) error {
	auth, e := a.acc.read()
	if e != nil || gs(auth, "username") == "" {
		return E("usb_checkpoint", 409)
	}
	c.key = usbCheckpointPath(a.svc.state, gs(auth, "username"), p.Source.Realm, v.ID, p.Path, p.Label, M{"url": "plan:" + p.ID})
	return a.fillSnapshotBytes(ctx, c, r, index, v, job, p.Path, "plan-"+p.ID, "")
}

// The cache for an interactive folder uses the same canonical stream as a
// backup. Its lookup is scoped to the logged-in user and full peer identity.
func (a *App) fillSnapshotBytes(ctx context.Context, c *usbSnapshotCache, r usbSnapshotReader, index usbSnapshotIndex, v usbVolume, job *usbFetchJob, dir, marker, expected string) error {
	var e error
	c.parent, e = v.open(dir)
	if e != nil {
		return e
	}
	if job != nil && job.auto != nil && job.auto.Directory != usbQueueDirectory(v, c.parent) {
		return E("usb_changed", 409)
	}
	rev := index.revision()
	sum := sha256.New()
	var offset int64
	if meta := readJSON(c.key); len(meta) != 0 {
		if gs(meta, "source") != rev || (gs(meta, "kind") != marker && (gs(meta, "hint") == "" || a.usbHint(c.key, r.Realm, meta) == nil)) {
			return E("usb_checkpoint", 409)
		}
		c.staged, offset, e = usbResumeStage(ctx, v, c.parent, meta, sum)
		if e != nil {
			return e
		}
		c.keep = true
		if expected != "" {
			st, ok := v.safeFD(int(c.staged.file.Fd()))
			if !ok || v.managerStamp(c.staged.temp, st) != expected {
				return E("usb_changed", 409)
			}
		}
		if offset > index.Bytes || ctx.Err() != nil || c.staged.file.Truncate(offset) != nil {
			return E("usb_checkpoint", 409)
		}
	} else {
		if expected != "" {
			return E("usb_changed", 409)
		}
		c.staged, e = dropUSBStage(int(c.parent.Fd()), false)
		if e != nil {
			return dropUSBError(e)
		}
		if e = usbSaveCheckpoint(v, c.staged, c.key, rev, sum, 0, marker); e != nil || c.parent.Sync() != nil {
			return E("usb_checkpoint", 409)
		}
		c.keep = true
	}
	if e = dropUSBCheckSpace(c.parent, index.Bytes*2-offset, v.Base != ""); e != nil {
		return e
	}
	update := func() {
		if job != nil {
			job.mu.Lock()
			job.received = offset
			job.mu.Unlock()
		}
	}
	update()
	// Also save short completed entries on a network interruption before
	// the next periodic checkpoint. Never claim a partial block or a stream
	// that has not passed the final EOF check as complete.
	saved := offset
	saveProgress := func() {
		if offset > saved && offset < index.Bytes {
			_ = usbSaveCheckpoint(v, c.staged, c.key, rev, sum, offset, marker)
		}
	}
	// Bound synchronous metadata writes as the peer size grows.
	step := max(int64(8<<20), index.Bytes/1024)
	next := offset + step
	if offset == 0 {
		next = 1 << 20
	}
	checkpoint := func() error {
		if offset < next || offset >= index.Bytes {
			return nil
		}
		if err := usbSaveCheckpoint(v, c.staged, c.key, rev, sum, offset, marker); err != nil {
			return err
		}
		saved = offset
		next = offset + step
		return dropUSBCheckSpace(c.parent, index.Bytes*2-offset, v.Base != "")
	}
	buf := make([]byte, 64<<10)
	var base int64
	for _, row := range index.Entries {
		if ctx.Err() != nil {
			saveProgress()
			return ctx.Err()
		}
		start := offset - base
		base += row.Size
		if row.Directory || start >= row.Size {
			continue
		}
		f, e := r.openOffset(ctx, row, start)
		if e != nil {
			saveProgress()
			return e
		}
		for offset < base {
			block := buf[:min(int64(len(buf)), base-offset)]
			if _, e = io.ReadFull(f, block); e != nil || ctx.Err() != nil {
				f.Close()
				saveProgress()
				return E("usb_source", 409)
			}
			if n, err := c.staged.file.Write(block); err != nil || n != len(block) {
				f.Close()
				return E(dropUSBFailed, 503)
			}
			sum.Write(block)
			offset += int64(len(block))
			update()
			// A file boundary becomes resumable only after a clean EOF.
			if offset < base {
				if e = checkpoint(); e != nil {
					f.Close()
					return e
				}
			}
		}
		n, e := f.Read(buf[:1])
		f.Close()
		if n != 0 || e != io.EOF {
			return E("usb_changed", 409)
		}
		if e = checkpoint(); e != nil {
			return e
		}
	}
	if offset != index.Bytes || ctx.Err() != nil {
		return E("usb_checkpoint", 409)
	}
	if e = usbSaveCheckpoint(v, c.staged, c.key, rev, sum, offset, marker); e != nil {
		return e
	}
	c.digest = hex.EncodeToString(sum.Sum(nil))
	c.file, e = os.Open(usbFDPath(int(c.staged.file.Fd())))
	if e != nil {
		return E("usb_checkpoint", 409)
	}
	return nil
}
