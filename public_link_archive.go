package main

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Bound the ZIP central directory, manifest and traversal work independently
// of the size of the content. The response is streamed, including ZIP64.
const publicZipLimit = 4096

var errPublicZipLimit = errors.New("folder too large")

type publicZipEntry struct {
	file, stamp    string
	dir            bool
	size, modified int64
}
type publicZipPlan struct {
	entries        []publicZipEntry
	total          int64
	names, scanned int
	hidden         func(string) bool
}

func (a *publicZipPlan) collect(ctx context.Context, v usbVolume, p string, f *os.File) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	st, ok := v.safeFD(int(f.Fd()))
	if !ok {
		return io.ErrUnexpectedEOF
	}
	if e := a.record(p, v, st); e != nil {
		return e
	}
	item := a.entries[len(a.entries)-1]
	if !item.dir {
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
			if a.hidden != nil && a.hidden(file) {
				continue
			}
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
			// A regular file already has a verified mount and inode from
			// openat on the pinned parent. Reopen it only when streaming.
			if want.Mode&syscall.S_IFMT == syscall.S_IFREG {
				if e = a.record(file, v, want); e != nil {
					return e
				}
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

func (a *publicZipPlan) record(p string, v usbVolume, st syscall.Stat_t) error {
	a.names += len(p)
	if a.names > 1<<20 || len(a.entries) >= publicZipLimit {
		return errPublicZipLimit
	}
	item := publicZipEntry{p, v.managerStamp(p, st), st.Mode&syscall.S_IFMT == syscall.S_IFDIR, st.Size, int64(st.Mtim.Sec)}
	a.entries = append(a.entries, item)
	if !item.dir {
		if st.Size < 0 || st.Size > 1<<50-a.total {
			return errPublicZipLimit
		}
		a.total += st.Size
	}
	return nil
}

func (entry publicZipEntry) appendTo(ctx context.Context, z *zip.Writer, v usbVolume, l publicLink, base string, buf []byte, stamp ...string) error {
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
	header := &zip.FileHeader{Name: name, Method: zip.Store, Modified: time.Unix(entry.modified, 0).UTC()}
	if len(stamp) == 1 {
		header.Comment = stamp[0]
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

func (s *Service) servePublicArchive(v usbVolume, g *linkGrant, w http.ResponseWriter, r *http.Request, p string, f *os.File, request publicArchiveRequest) bool {
	l := g.link
	login := ""
	if l.Password != "" {
		login, _, _ = r.BasicAuth()
	}
	if request.partial {
		// Reject missing/expired tickets before touching the directory tree.
		if tag, _ := g.resumes.resume(r, login, "", false); !l.Presentation.Resume || tag == "" {
			return false
		}
	}
	ctx, cancel := context.WithCancel(g.ctx)
	defer cancel()
	stop := context.AfterFunc(r.Context(), cancel)
	defer stop()
	if l.Expires > 0 {
		c, end := context.WithDeadline(ctx, time.Unix(l.Expires, 0))
		defer end()
		ctx = c
	}
	plan := publicZipPlan{hidden: l.exclusions()}
	scan, end := context.WithTimeout(ctx, 25*time.Second)
	err := plan.collect(scan, v, p, f)
	end()
	if err == errPublicZipLimit {
		http.Error(w, "Слишком много объектов или слишком длинные пути. Откройте вложенную папку отдельно.", http.StatusRequestEntityTooLarge)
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
	// Position-based selection and resumable ZIPs must not depend on readdir order.
	slices.SortFunc(plan.entries, func(a, b publicZipEntry) int { return strings.Compare(a.file, b.file) })
	revision := plan.revision()
	if request.mode == "browse" {
		view, count := g.pageQuota(r)
		if view.spent(count) || ctx.Err() != nil {
			return false
		}
		renderPublicPicker(w, r, view, count, plan, request, revision)
		return true
	}
	if request.mode == "pick" {
		if request.revision != revision {
			http.Error(w, "Состав папки изменился. Обновите список и повторите выбор.", http.StatusConflict)
			return true
		}
		if !plan.selectEntries(request.mask) {
			return false
		}
	}
	_, quota := l.lookupLogin(login)
	limited := l.Limit > 0 || quota != nil && quota.Limit > 0
	base := strings.TrimSuffix(p, path.Base(p))
	size := plan.zipSize(base)
	// Only an interrupted attempt can be resumed. Its single-use ticket is
	// bound to the exact snapshot and selection, even on unmetered links.
	object := "zip:" + revision + ":" + request.mask
	resume := l.Presentation.Resume
	offset, status := int64(0), http.StatusOK
	etag := ""
	if request.partial {
		etag, offset = g.resumes.resume(r, login, object, true)
		if etag == "" || offset <= 0 || offset >= size {
			return false
		}
		status = http.StatusPartialContent
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, size-1, size))
	} else if resume && r.Method == http.MethodGet {
		etag = `"` + randHex(20) + `"`
	}
	if etag != "" {
		w.Header().Set("ETag", etag)
	}
	out := &linkWriter{ResponseWriter: w, grant: g, limited: limited, stream: ctx, request: r.Context(), resumable: resume}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(p) + ".zip"}))
	w.Header().Set("Accept-Ranges", "none")
	if resume {
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Length", strconv.FormatInt(size-offset, 10))
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return true
	}
	if limited && offset == 0 {
		out.reserve = func() bool { return s.reserveLinkDownload(g, login) }
	}
	if quota != nil && quota.SpeedKiB > 0 {
		out.personal = &g.accountPace[l.accountSlot(login)]
		out.personalSpeed = quota.SpeedKiB
	}
	active := &s.shares.public.transfers
	display := l
	display.Size = size
	out.transfer = active.begin(display, login, offset, cancel)
	defer active.end(out.transfer)
	done := make(chan struct{})
	interrupt := context.AfterFunc(ctx, func() { defer close(done); _ = http.NewResponseController(w).SetWriteDeadline(time.Now()) })
	defer func() {
		if !interrupt() {
			<-done
		}
	}()
	out.WriteHeader(status)
	if out.denied {
		return true
	}
	z := zip.NewWriter(&publicZipSuffix{out: out, skip: offset})
	buf := make([]byte, 64<<10)
	for _, entry := range plan.entries {
		err = entry.appendTo(ctx, z, v, l, base, buf)
		if err != nil {
			break
		}
	}
	if err == nil && ctx.Err() == nil {
		err = z.Close()
	}
	complete := err == nil && ctx.Err() == nil && r.Context().Err() == nil && (!resume || offset+out.written == size)
	if resume && !out.transfer.stopped.Load() && out.written > 0 && offset+out.written < size && g.ctx.Err() == nil && !l.expired() {
		g.resumes.save(etag, login, object, offset, offset+out.written)
	}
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
