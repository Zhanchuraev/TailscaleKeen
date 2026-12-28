package main

import (
	"archive/zip"
	"context"
	"encoding/binary"
	"io"
	"os"
	"path"
	"strings"
	"syscall"
)

func (a *App) startUSBArchive(session *Session, v usbVolume, p M) (M, error) {
	work, err := a.prepareUSBArchive(v, p)
	if err != nil {
		return nil, err
	}
	return a.enqueueUSB(session, work.kind, work.run)
}

func (a *App) prepareUSBArchive(v usbVolume, p M) (*usbWork, error) {
	src, stamp, name := gs(p, "path"), gs(p, "stamp"), gs(p, "name")
	pack := gs(p, "action") == "archive"
	if len(p) != 6 || p["confirm"] != true || src == v.Base || !usbIdentity.MatchString(stamp) || !usbComponent(name) || pack && !strings.EqualFold(path.Ext(name), ".zip") || !pack && !strings.EqualFold(path.Ext(src), ".zip") {
		return nil, E("usb_invalid")
	}
	dest := path.Join(usbManagerParent(src), name)
	if !v.allows(dest) || !dropName(name) || pathIntersects(src, dest) {
		return nil, E("usb_invalid")
	}
	return &usbWork{gs(p, "action"), func(ctx context.Context, j *usbFetchJob) error {
		j.mu.Lock()
		if j.phase == "connecting" {
			j.phase = "running"
		}
		j.mu.Unlock()
		if pack {
			return a.usbZip(ctx, v, src, stamp, dest)
		}
		return a.usbUnzip(ctx, v, src, stamp, dest)
	}}, nil
}

// Regular ZIP only. Check bounds *before* archive/zip reads an untrusted
// central directory. The standard ZIP64 locator, split archives and trailing
// data are deliberately unsupported on the router.
func usbZipReader(src io.ReaderAt, n int64) (*zip.Reader, error) {
	bad := E("usb_archive")
	if n < 22 || n > dropMax {
		return nil, bad
	}
	var footer [42]byte
	end := footer[:min(n, int64(len(footer)))]
	if _, e := src.ReadAt(end, n-int64(len(end))); e != nil {
		return nil, bad
	}
	le := binary.LittleEndian
	h := end[len(end)-22:]
	entries := int(le.Uint16(h[10:]))
	size, start := int64(le.Uint32(h[12:])), int64(le.Uint32(h[16:]))
	if le.Uint32(h) != 0x06054b50 || le.Uint32(h[4:]) != 0 || le.Uint16(h[8:]) != uint16(entries) || entries > usbTreeLimit || size > 1<<20 || start+size != n-22 || le.Uint16(h[20:]) != 0 || len(end) == 42 && le.Uint32(end) == 0x07064b50 {
		return nil, bad
	}
	var header [46]byte
	for i := 0; i < entries; i++ {
		if _, e := src.ReadAt(header[:], start); e != nil || le.Uint32(header[:]) != 0x02014b50 {
			return nil, bad
		}
		start += 46 + int64(le.Uint16(header[28:])) + int64(le.Uint16(header[30:])) + int64(le.Uint16(header[32:]))
	}
	if start != n-22 {
		return nil, bad
	}
	r, e := zip.NewReader(src, n)
	if e != nil || len(r.File) != entries {
		return nil, bad
	}
	return r, nil
}

func (w *usbTreeWriter) extract(z *zip.Reader) error {
	seen := map[string]bool{}
	for _, f := range z.File {
		dir := strings.HasSuffix(f.Name, "/")
		name := strings.TrimSuffix(f.Name, "/")
		key := strings.ToLower(name)
		if seen[key] || !usbPathOK(name) || f.Flags&1 != 0 || f.Method != zip.Store && f.Method != zip.Deflate || f.UncompressedSize64 > uint64(dropMax) || f.Mode().IsDir() != dir ||
			!dir && !f.Mode().IsRegular() || dir && f.UncompressedSize64 != 0 {
			return E("usb_archive")
		}
		seen[key] = true
		if e := w.add(name, dir, int64(f.UncompressedSize64), f.Open); e != nil {
			return e
		}
	}
	return nil
}

func (a *App) usbUnzip(ctx context.Context, v usbVolume, src, stamp, dest string) error {
	return a.usbNewTree(ctx, v, dest, func(w *usbTreeWriter) error {
		f, info, e := v.managerOpen(src, stamp)
		if e != nil {
			return e
		}
		defer f.Close()
		if !info.Mode().IsRegular() {
			return E("usb_archive")
		}
		z, e := usbZipReader(f, info.Size())
		if e != nil {
			return e
		}
		if e = w.extract(z); e != nil {
			return e
		}
		check, _, e := v.managerOpen(src, stamp)
		if e != nil {
			return e
		}
		return check.Close()
	})
}

type usbZipOutput struct {
	f             *os.File
	ctx           context.Context
	written, next int64
	entware       bool
}

func (o *usbZipOutput) Write(b []byte) (int, error) {
	if o.ctx.Err() != nil || int64(len(b)) > dropMax-o.written {
		return 0, E("usb_archive")
	}
	if o.written >= o.next {
		if err := dropUSBCheckSpace(o.f, 1<<20, o.entware); err != nil {
			return 0, err
		}
		o.next = o.written + (1 << 20)
	}
	n, e := o.f.Write(b)
	o.written += int64(n)
	return n, e
}

func (a *App) usbZip(ctx context.Context, v usbVolume, src, stamp, dest string) error {
	return a.usbOutput(ctx, v, dest, func(parent *os.File, commit func(func() error) error) error {
		staged, e := dropUSBStage(int(parent.Fd()), true)
		if e != nil {
			return dropUSBError(e)
		}
		defer staged.discard()
		output := &usbZipOutput{ctx: ctx, f: staged.file, entware: v.Base != ""}
		z := zip.NewWriter(output)
		count := 0
		var total int64
		buf := make([]byte, 64<<10)
		var pack func(string, string) error
		pack = func(file, rel string) error {
			count++
			if count > usbTreeLimit || !usbPathOK(rel) || ctx.Err() != nil {
				return E("usb_archive")
			}
			f, e := v.open(file)
			if e != nil {
				return e
			}
			defer f.Close()
			st, ok := v.safeFD(int(f.Fd()))
			if !ok || file == src && v.managerStamp(file, st) != stamp {
				return E("usb_changed", 409)
			}
			if st.Mode&syscall.S_IFMT == syscall.S_IFDIR {
				if _, e = z.Create(rel + "/"); e != nil {
					return e
				}
				for {
					children, e := f.Readdirnames(16)
					if e == io.EOF {
						break
					}
					if e != nil || len(children) == 0 {
						return E("usb_archive")
					}
					for _, child := range children {
						if !usbComponent(child) {
							return E("usb_archive")
						}
						if e = pack(path.Join(file, child), path.Join(rel, child)); e != nil {
							return e
						}
					}
				}
			} else {
				if st.Size < 0 || st.Size > dropMax-total {
					return E("usb_archive")
				}
				total += st.Size
				member, e := z.Create(rel)
				if e != nil {
					return e
				}
				for left := st.Size; left > 0; {
					block := buf[:min(left, int64(len(buf)))]
					if _, e = io.ReadFull(f, block); e != nil || ctx.Err() != nil {
						return E("usb_changed", 409)
					}
					if _, e = member.Write(block); e != nil {
						return e
					}
					left -= int64(len(block))
				}
			}
			now, ok := v.safeFD(int(f.Fd()))
			if !ok || v.managerStamp(file, now) != v.managerStamp(file, st) {
				return E("usb_changed", 409)
			}
			return nil
		}
		if e = pack(src, path.Base(src)); e != nil {
			return e
		}
		if e = z.Close(); e != nil {
			return e
		}
		if e = staged.file.Sync(); e != nil {
			return dropUSBError(e)
		}
		return commit(func() error {
			if err := staged.commit(path.Base(dest), output.written); err != nil {
				return dropUSBError(err)
			}
			return nil
		})
	})
}
