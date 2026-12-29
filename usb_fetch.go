package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"
)

// A job owns the USB writer only until logout, expiry or the transfer
// deadline. URLs, paths and external credentials are never saved in a job
// snapshot, audit event, browser storage or the service configuration.
type usbFetchState struct {
	mirror  *usbMirrorReview
	plans   usbPlanRuntime
	mu      sync.Mutex
	job     *usbFetchJob
	waiting []*usbFetchJob
	recent  []M
}
type usbFetchJob struct {
	saved                     *usbQueueRef
	auto                      *usbQueueAuto
	unattended                bool
	mu                        sync.Mutex
	id, owner, phase, failure string
	kind                      string
	position                  int
	received, total           int64
	canResume                 bool
	run                       func() error
	release                   func()
	wake                      chan struct{}
	cancel, interrupt         context.CancelFunc
}

func (j *usbFetchJob) active() bool {
	switch j.phase {
	case "connecting", "running", "paused", "interrupted", "checking", "stopping":
		return true
	}
	return false
}
func (j *usbFetchJob) snapshot() M {
	return M{"id": j.id, "kind": j.kind, "position": j.position, "phase": j.phase, "error": j.failure, "received": j.received, "total": j.total, "resumable": j.canResume, "auto_resume": j.auto != nil, "unattended": j.unattended}
}

// Only the owning login sees pending work. Keep controls tied to the exact
// active job even when a poll crosses the boundary between two transfers.
func (f *usbFetchState) view() M {
	v := f.job.snapshot()
	v["queued"] = len(f.waiting)
	queue := make([]M, 0, len(f.waiting))
	for _, q := range f.waiting {
		queue = append(queue, M{"id": q.id, "kind": q.kind, "position": q.position})
	}
	v["queue"] = queue
	v["recent"] = append([]M{}, f.recent...)
	return v
}

func (f *usbFetchState) state(owner string, query M, viewer ...*Session) (M, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j := f.job
	if j != nil && j.unattended && len(viewer) == 1 && viewer[0].role == "owner" {
		owner = usbBootOwner(viewer[0].rev)
	}
	if j == nil || j.owner != owner {
		if query == nil {
			return nil, nil
		}
		return nil, E("usb_changed", 409)
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if query == nil {
		return f.view(), nil
	}
	if len(query) == 2 && gs(query, "action") == "fetch-state" && gs(query, "id") != j.id {
		for _, r := range f.recent {
			if gs(r, "id") == gs(query, "id") {
				return f.view(), nil
			}
		}
	}
	if len(query) == 3 && gs(query, "id") == j.id && (gs(query, "action") == "fetch-remove" || gs(query, "action") == "fetch-first") {
		for i, q := range f.waiting {
			if q.id != gs(query, "pending") {
				continue
			}
			if err := q.saved.update(gs(query, "action") == "fetch-remove", j.saved); err != nil {
				return nil, err
			}
			if gs(query, "action") == "fetch-remove" {
				q.release()
				copy(f.waiting[i:], f.waiting[i+1:])
				f.waiting[len(f.waiting)-1] = nil
				f.waiting = f.waiting[:len(f.waiting)-1]
			} else {
				copy(f.waiting[1:], f.waiting[:i])
				f.waiting[0] = q
			}
			return f.view(), nil
		}
		return nil, E("usb_changed", 409)
	}
	if len(query) != 2 || gs(query, "id") != j.id {
		return nil, E("usb_changed", 409)
	}
	switch gs(query, "action") {
	case "fetch-state":
	case "fetch-pause":
		if j.phase != "running" || !j.canResume || j.received >= j.total {
			return nil, E("usb_changed", 409)
		}
		if err := j.setUSBQueuePause(true); err != nil {
			return nil, err
		}
		j.phase = "paused"
		j.interrupt()
	case "fetch-resume":
		if j.phase != "paused" && j.phase != "interrupted" {
			return nil, E("usb_changed", 409)
		}
		if err := j.setUSBQueuePause(false); err != nil {
			return nil, err
		}
		j.phase = "connecting"
		select {
		case j.wake <- struct{}{}:
		default:
		}
	case "fetch-stop":
		if !j.active() || j.phase == "checking" {
			return nil, E("usb_changed", 409)
		}
		if err := j.saved.update(true, nil); err != nil {
			return nil, err
		}
		j.saved = nil
		j.phase = "stopping"
		j.cancel()
	case "fetch-empty":
		if err := usbForgetWaiting(f.waiting); err != nil {
			return nil, err
		}
		for _, q := range f.waiting {
			q.release()
		}
		f.waiting = nil
	case "fetch-clear":
		if j.active() {
			return nil, E("usb_changed", 409)
		}
		f.job = nil
		f.recent = nil
		return M{"ok": true}, nil
	default:
		return nil, E("usb_invalid")
	}
	return f.view(), nil
}

// A source must bind resumed reads to the exact same object. The first
// response establishes both the full length and the optional strong ETag.
type usbFetchOpen func(context.Context, int64, int64, string) (io.ReadCloser, int64, string, error)

var usbStrongETag = regexp.MustCompile("^\"[!#-~]{1,512}\"$")
var errUSBSource = errors.New("usb_source")

func usbFetchHTTPS(client *http.Client, raw string) usbFetchOpen {
	return func(ctx context.Context, start, total int64, tag string) (io.ReadCloser, int64, string, error) {
		if !publicDownloadURL(raw) {
			return nil, 0, "", errUSBSource
		}
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
		if e != nil {
			return nil, 0, "", errUSBSource
		}
		req.Header.Set("Accept-Encoding", "identity")
		if total >= 0 {
			if !usbStrongETag.MatchString(tag) || start < 0 || start >= total {
				return nil, 0, "", errUSBSource
			}
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", start))
			req.Header.Set("If-Range", tag)
		}
		res, e := client.Do(req)
		if e != nil {
			return nil, 0, "", errUSBSource
		}
		current := res.Header.Get("ETag")
		if len(res.Header.Values("ETag")) != 1 || !usbStrongETag.MatchString(current) {
			current = ""
		}
		valid := res.ContentLength >= 0 && res.ContentLength <= dropMax && res.Header.Get("Content-Encoding") == "" && !res.Uncompressed
		if total < 0 {
			valid = valid && start == 0 && res.StatusCode == http.StatusOK && len(res.Header.Values("Content-Range")) == 0
			total = res.ContentLength
			if !strings.EqualFold(res.Header.Get("Accept-Ranges"), "bytes") {
				current = ""
			}
		} else {
			valid = valid && res.StatusCode == http.StatusPartialContent && res.ContentLength == total-start && tag == current &&
				len(res.Header.Values("Content-Range")) == 1 && res.Header.Get("Content-Range") == fmt.Sprintf("bytes %d-%d/%d", start, total-1, total)
		}
		if !valid {
			res.Body.Close()
			return nil, 0, "", errUSBSource
		}
		return res.Body, total, current, nil
	}
}

type usbFetchBody struct {
	failFast bool // scheduled pulls resume on next run, without waiting for a browser
	ctx      context.Context
	job      *usbFetchJob
	open     usbFetchOpen
	verify   func() bool
	complete bool
	stream   io.ReadCloser
	incoming *usbBrowserUpload
	tag      string
}

func (b *usbFetchBody) connect() error {
	j := b.job
	ctx, interrupt := context.WithCancel(b.ctx)
	j.mu.Lock()
	j.interrupt = interrupt
	start, total := j.received, j.total
	j.mu.Unlock()
	if total >= 0 && b.verify != nil && !b.verify() {
		interrupt()
		return errUSBSource
	}
	f, total, tag, err := b.open(ctx, start, total, b.tag)
	if err != nil {
		interrupt()
		return err
	}
	b.stream, b.tag = f, tag
	j.mu.Lock()
	j.total = total
	j.canResume = total > 0 && tag != ""
	if j.phase == "connecting" {
		j.phase = "running"
	}
	j.mu.Unlock()
	return nil
}
func (b *usbFetchBody) close() {
	if b.stream != nil {
		b.job.mu.Lock()
		interrupt := b.job.interrupt
		b.job.mu.Unlock()
		if interrupt != nil {
			interrupt()
		}
		b.stream.Close()
		b.stream = nil
	}
}

func (b *usbFetchBody) Read(buf []byte) (int, error) {
	j := b.job
	for {
		if b.ctx.Err() != nil {
			return 0, b.ctx.Err()
		}
		j.mu.Lock()
		phase := j.phase
		j.mu.Unlock()
		switch phase {
		case "paused", "interrupted":
			b.close()
			select {
			case <-b.ctx.Done():
				return 0, b.ctx.Err()
			case <-j.wake:
			}
			continue
		case "connecting":
			b.close()
			if err := b.connect(); err != nil {
				return 0, err
			}
			continue
		case "stopping":
			return 0, context.Canceled
		}
		n, e := b.stream.Read(buf)
		j.mu.Lock()
		j.received += int64(n)
		switch {
		case j.received > j.total:
			e = errUSBSource
		case j.received == j.total && (e == io.EOF || e == nil):
			if j.phase != "stopping" {
				j.phase = "checking"
			}
		case e != nil && j.received < j.total && j.canResume && (!b.failFast || j.phase == "paused" || j.phase == "connecting") && b.ctx.Err() == nil && !errors.Is(e, errUSBSource):
			if j.phase == "running" {
				j.phase = "interrupted"
			}
			e = nil
		}
		j.mu.Unlock()
		if e == io.EOF {
			if b.verify != nil && !b.verify() {
				return 0, errUSBSource
			}
			b.complete = true
		}
		if n != 0 || e != nil {
			return n, e
		}
	}
}

func (a *App) startUSBFetch(session *Session, v usbVolume, p M) (M, error) {
	work, e := a.prepareUSBFetch(session, v, p, "")
	if e != nil {
		return nil, e
	}
	return a.enqueueUSB(session, work.kind, work.run)
}

type usbWork struct {
	kind string
	run  func(context.Context, *usbFetchJob) error
}

func (a *App) prepareUSBFetch(session *Session, v usbVolume, p M, realm string) (*usbWork, error) {
	return a.prepareUSBPull(session.user, v, p, realm)
}

// Boot recovery uses a bound account identifier, never a browser session.
func (a *App) prepareUSBPull(user string, v usbVolume, p M, realm string) (*usbWork, error) {
	dir, name := gs(p, "path"), gs(p, "name")
	if p["confirm"] != true || !usbComponent(name) || !dropName(name) || !v.allows(dir) || !v.allows(path.Join(dir, name)) {
		return nil, E("usb_invalid")
	}
	restart := p["restart"] == true
	if restart {
		delete(p, "restart")
	}
	if peer := gm(p, "peer"); len(p) == 6 && len(peer) == 6 && peer["directory"] == true {
		if realm != "" && gs(peer, "realm") != realm {
			return nil, E("usb_changed", 409)
		}
		return a.prepareUSBFolder(v, p, user, restart)
	}
	var open usbFetchOpen
	switch {
	case len(p) == 6 && publicDownloadURL(gs(p, "url")):
		open = usbFetchHTTPS(publicDownloadClient(), gs(p, "url"))
	case len(p) == 6 && p["peer"] != nil:
		open = a.svc.usbPeerFetch(gm(p, "peer"))
	}
	if open == nil {
		return nil, E("usb_invalid")
	}
	if realm == "" {
		realm = a.svc.usbRealm()
	}
	if realm == "" {
		return nil, E("usb_source", 409)
	}
	kind := "https"
	if p["peer"] != nil {
		kind = "peer"
	}
	return &usbWork{kind, func(ctx context.Context, job *usbFetchJob) error {
		if a.svc.usbRealm() != realm {
			return errUSBSource
		}
		body := &usbFetchBody{ctx: ctx, job: job, open: open, failFast: job.unattended, verify: func() bool {
			return ctx.Err() == nil && a.svc.usbRealm() == realm && a.usbQueueOwnerOK(job.auto, user) && ctx.Err() == nil
		}}
		defer body.close()
		err := errUSBSource
		if realm != "" && ctx.Err() == nil && (p["peer"] == nil || gs(gm(p, "peer"), "realm") == realm) {
			go watchUSBRealm(ctx, realm, a.svc.usbRealm, job.cancel, 10*time.Second)
			if restart {
				return a.usbResumeFile(v, dir, name, user, realm, p, body)
			}
			err = body.connect()
		}
		if err == nil && kind == "peer" {
			return a.writeUSBPeer(ctx, v, dir, name, job.total, body)
		}
		if err == nil {
			dest := path.Join(dir, name)
			locked := false
			permitted := func() bool {
				if a.stopping.Load() || a.svc.dropUSBConflict(v.ID, dest) || !a.files.drivePrivate(v, dest) {
					return false
				}
				if !body.complete {
					return ctx.Err() == nil
				}
				locked = a.svc.usbCommitGuard(ctx)
				return locked
			}
			err = a.svc.writeUSBNew(ctx, v, dir, name, job.total, body, permitted)
			if locked {
				a.svc.profileGate.RUnlock()
			}
		}

		return err
	}}, nil
}

// Queued work has the same absolute deadline, owner and profile cancellation
// as an active transfer. Unstarted URLs never leave the closure.
func (a *App) enqueueUSB(session *Session, kind string, run func(context.Context, *usbFetchJob) error) (M, error) {
	return a.enqueueUSBBatch(session, []*usbWork{{kind, run}})
}

func (a *App) enqueueUSBBatch(session *Session, tasks []*usbWork, journal ...*usbQueueAdmission) (M, error) {
	return a.enqueueUSBJobs(session.publicID, session.lifetime, session.expires, false, tasks, journal...)
}

func (a *App) enqueueUSBJobs(owner string, lifetime context.Context, expires time.Time, unattended bool, tasks []*usbWork, journal ...*usbQueueAdmission) (M, error) {
	if owner == "" || lifetime == nil || len(tasks) == 0 || len(tasks) > 8 {
		return nil, E("usb_invalid")
	}
	f := &a.usbFetch
	f.mu.Lock()
	defer f.mu.Unlock()
	busy := false
	if old := f.job; old != nil {
		old.mu.Lock()
		busy = old.active()
		old.mu.Unlock()
		if busy && (unattended || old.owner != owner || len(f.waiting)+len(tasks) > 7) {
			return nil, E(dropUSBBusy, 429)
		}
	}
	jobs := make([]*usbFetchJob, 0, len(tasks))
	for i, task := range tasks {
		ctx, cancel := context.WithDeadline(lifetime, expires)
		timeout := dropTimeout
		if task.kind == "peer" || task.kind == "folder" {
			timeout = usbPeerTimeout
		}
		ctx, stop, err := a.svc.usbSubscribeFor(ctx, timeout)
		if err != nil {
			cancel()
			for _, q := range jobs {
				q.release()
			}
			return nil, err
		}
		job := &usbFetchJob{owner: owner, unattended: unattended, kind: task.kind, id: randHex(16), phase: "connecting", total: -1, wake: make(chan struct{}, 1), cancel: cancel}
		job.release = func() { stop(); cancel() }
		job.run = func() error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return task.run(ctx, job)
		}
		if len(tasks) > 1 {
			job.position = i + 1
		}
		jobs = append(jobs, job)
	}
	if len(journal) > 0 {
		if err := journal[0].attach(f, jobs); err != nil {
			for _, q := range jobs {
				q.release()
			}
			return nil, err
		}
	}
	if busy {
		f.waiting = append(f.waiting, jobs...)
		f.job.mu.Lock()
		defer f.job.mu.Unlock()
		return f.view(), nil
	}
	f.recent = nil
	f.job = jobs[0]
	f.waiting = jobs[1:]
	result := f.view()
	go f.drain(f.job)
	return result, nil
}

func (f *usbFetchState) drain(job *usbFetchJob) {
	for {
		err := job.run()
		job.release()
		f.mu.Lock()
		job.mu.Lock()
		job.run, job.release = nil, nil
		job.interrupt = nil
		job.cancel = nil
		switch {
		case err == nil:
			job.phase = "done"
			if job.saved.update(true, nil) != nil {
				job.phase = "failed"
				job.failure = "usb_pending"
			}
		case job.phase == "stopping":
			job.phase = "stopped"
		default:
			job.phase = "failed"
			job.failure = "usb_source"
			if e, ok := asError(err); ok {
				switch e.Msg {
				case "usb_archive", "usb_conflict", "usb_changed", "usb_pending", "usb_exists", "usb_checkpoint", "usb_quota", "usb_busy", "usb_vps", "usb_vps_partial", "usb_pair", "usb_import", "usb_exchange", "usb_trash_full", "usb_mirror_plan", "usb_plan_state":
					job.failure = e.Msg
				case dropUSBExists:
					job.failure = "usb_exists"
				case dropUSBPrivate:
					job.failure = "usb_conflict"
				case dropUSBPending:
					job.failure = "usb_pending"
				case dropUSBSpace:
					job.failure = "usb_full"
				case dropUSBBusy:
					job.failure = "usb_busy"
				case dropUSBFailed:
					job.failure = "usb_transfer"
				}
			}
		}
		job.saved = nil
		if len(f.waiting) == 0 {
			job.mu.Unlock()
			f.mu.Unlock()
			return
		}
		f.recent = append(f.recent, job.snapshot())
		if len(f.recent) > 8 {
			f.recent = f.recent[1:]
		}
		job.mu.Unlock()
		job = f.waiting[0]
		f.job = job
		f.waiting[0] = nil
		f.waiting = f.waiting[1:]
		f.mu.Unlock()
	}
}
