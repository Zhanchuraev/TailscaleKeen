package main

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"strings"
	"syscall"
	"time"
)

// Bound the ZIP central directory, manifest and traversal work independently
// of the size of the content. The response is streamed, including ZIP64.
const publicZipLimit = 4096

var errPublicZipLimit = errors.New("folder too large")

type publicZipEntry struct {
	file, stamp string
	dir         bool
	size        int64
}
type publicZipPlan struct {
	entries        []publicZipEntry
	total          int64
	names, scanned int
}

func (a *publicZipPlan) collect(ctx context.Context, v usbVolume, p string, f *os.File) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	st, ok := v.safeFD(int(f.Fd()))
	if !ok {
		return io.ErrUnexpectedEOF
	}
	a.names += len(p)
	if a.names > 1<<20 || len(a.entries) >= publicZipLimit {
		return errPublicZipLimit
	}
	item := publicZipEntry{p, v.managerStamp(p, st), st.Mode&syscall.S_IFMT == syscall.S_IFDIR, st.Size}
	a.entries = append(a.entries, item)
	if !item.dir {
		if st.Size < 0 || st.Size > 1<<50-a.total {
			return errPublicZipLimit
		}
		a.total += st.Size
		return nil
	}
	for {
		names, e := f.Readdirnames(32)
		if e == io.EOF {
			break
		}
		if e != nil {
			return e
		}
		for _, name := range names {
			if e = ctx.Err(); e != nil {
				return e
			}
			a.scanned++
			if a.scanned > 4*publicZipLimit {
				return errPublicZipLimit
			}
			if !usbComponent(name) {
				continue
			}
			file := path.Join(p, name)
			if !v.allows(file) {
				return errPublicZipLimit
			}
			// Use exactly the public browser's link and mount boundaries.
			fd, err := syscall.Openat(int(f.Fd()), name, usbOPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
			if err != nil {
				return err
			}
			want, valid := v.safeFD(fd)
			syscall.Close(fd)
			if !valid {
				continue
			}
			child, err := v.open(file)
			if err != nil {
				return err
			}
			got, valid := v.safeFD(int(child.Fd()))
			if !valid || got.Ino != want.Ino {
				child.Close()
				return io.ErrUnexpectedEOF
			}
			err = a.collect(ctx, v, file, child)
			child.Close()
			if err != nil {
				return err
			}
		}
	}
	now, ok := v.safeFD(int(f.Fd()))
	if !ok || v.managerStamp(p, now) != item.stamp {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func (entry publicZipEntry) appendTo(ctx context.Context, z *zip.Writer, v usbVolume, l publicLink, base string, buf []byte) error {
	f, e := v.open(entry.file)
	if e != nil {
		return e
	}
	defer f.Close()
	if e = ctx.Err(); e != nil {
		return e
	}
	check, e := l.open([]usbVolume{v})
	if e != nil {
		return e
	}
	check.Close()
	same := func() bool {
		st, ok := v.safeFD(int(f.Fd()))
		return ok && entry.stamp == v.managerStamp(entry.file, st)
	}
	if !same() {
		return io.ErrUnexpectedEOF
	}
	name := strings.TrimPrefix(entry.file, base)
	if !usbPathOK(name) {
		return io.ErrUnexpectedEOF
	}
	if entry.dir {
		name += "/"
	}
	header := &zip.FileHeader{Name: name, Method: zip.Store}
	if info, err := f.Stat(); err == nil {
		header.Modified = info.ModTime().UTC()
	}
	w, e := z.CreateHeader(header)
	if e != nil || entry.dir {
		return e
	}
	for remaining := entry.size; remaining > 0; {
		if e = ctx.Err(); e != nil {
			return e
		}
		b := buf[:min(int64(len(buf)), remaining)]
		if _, e = io.ReadFull(f, b); e != nil {
			return e
		}
		if _, e = w.Write(b); e != nil {
			return e
		}
		remaining -= int64(len(b))
	}
	if !same() {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func (s *Service) servePublicArchive(v usbVolume, g *linkGrant, w http.ResponseWriter, r *http.Request, p string, f *os.File) bool {
	l := g.link
	ctx, cancel := context.WithCancel(g.ctx)
	defer cancel()
	stop := context.AfterFunc(r.Context(), cancel)
	defer stop()
	if l.Expires > 0 {
		c, end := context.WithDeadline(ctx, time.Unix(l.Expires, 0))
		defer end()
		ctx = c
	}
	var plan publicZipPlan
	scan, end := context.WithTimeout(ctx, 25*time.Second)
	err := plan.collect(scan, v, p, f)
	end()
	if err == errPublicZipLimit {
		http.Error(w, "В папке слишком много объектов или слишком длинные пути. Скачайте вложенные папки отдельно.", http.StatusRequestEntityTooLarge)
		return true
	}
	if err != nil || ctx.Err() != nil {
		return false
	}
	check, err := l.open([]usbVolume{v})
	if err != nil {
		return false
	}
	check.Close()
	login := ""
	if l.Password != "" {
		login, _, _ = r.BasicAuth()
	}
	_, quota := l.lookupLogin(login)
	limited := l.Limit > 0 || quota != nil && quota.Limit > 0
	out := &linkWriter{ResponseWriter: w, grant: g, limited: limited, stream: ctx, request: r.Context()}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(p) + ".zip"}))
	w.Header().Set("Accept-Ranges", "none")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return true
	}
	if limited {
		out.reserve = func() bool { return s.reserveLinkDownload(g, login) }
	}
	if quota != nil && quota.SpeedKiB > 0 {
		out.personal = &g.accountPace[l.accountSlot(login)]
		out.personalSpeed = quota.SpeedKiB
	}
	active := &s.shares.public.transfers
	display := l
	display.Size = plan.total
	out.transfer = active.begin(display, login, 0, cancel)
	defer active.end(out.transfer)
	done := make(chan struct{})
	interrupt := context.AfterFunc(ctx, func() { defer close(done); _ = http.NewResponseController(w).SetWriteDeadline(time.Now()) })
	defer func() {
		if !interrupt() {
			<-done
		}
	}()
	out.WriteHeader(http.StatusOK)
	if out.denied {
		return true
	}
	z := zip.NewWriter(out)
	buf := make([]byte, 64<<10)
	base := strings.TrimSuffix(p, path.Base(p))
	for _, entry := range plan.entries {
		err = entry.appendTo(ctx, z, v, l, base, buf)
		if err != nil {
			break
		}
	}
	if err == nil && ctx.Err() == nil {
		err = z.Close()
	}
	complete := err == nil && ctx.Err() == nil && r.Context().Err() == nil
	if g.traffic != nil {
		g.traffic.Add(out.written)
	}
	s.shares.public.journal.record(&l, r, out, login, complete)
	if !complete {
		// Never finish the HTTP response as a successful truncated archive.
		panic(http.ErrAbortHandler)
	}
	if !limited {
		g.count.Add(1)
	}
	return true
}
