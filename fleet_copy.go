package main

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// The destination pulls bytes directly from the source. Never relay paths,
// source URLs or file contents through a job-status response. The slot is
// independent of Taildrop and of the interactive USB queue's login sessions.
type fleetCopySlot struct {
	batch      *fleetCopyBatch
	mu         sync.Mutex
	owner      [2]string
	id, status string
	received   *atomic.Int64
	total      int64
	cancel     context.CancelFunc
}

func (q *fleetCopySlot) view() M {
	out := M{"id": q.id, "status": q.status, "received": q.received.Load(), "total": q.total}
	if q.batch != nil {
		out["items"] = q.batch.view()
	}
	return out
}

func (q *fleetCopySlot) active(owner [2]string) M {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.cancel == nil || owner != q.owner {
		return nil
	}
	return q.view()
}

func (q *fleetCopySlot) control(owner [2]string, p M) (M, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if gs(p, "action") == "usb-copy-queue" && len(p) == 1 {
		if owner != q.owner || q.id == "" {
			return M{"status": "idle"}, nil
		}
		return q.view(), nil
	}
	if owner != q.owner || q.id == "" || q.id != gs(p, "id") {
		return nil, E(fleetStale, 409)
	}
	switch gs(p, "action") {
	case "usb-copy-status":
		if len(p) != 2 {
			return nil, E(fleetStale, 409)
		}
	case "usb-copy-first", "usb-copy-skip":
		pos, valid := nativeInteger(p["position"], 1, 8)
		if len(p) != 4 || !valid || p["confirm"] != true || q.cancel == nil || q.batch == nil || !q.batch.control(pos, gs(p, "action") == "usb-copy-skip") {
			return nil, E(fleetStale, 409)
		}
	case "usb-copy-stop":
		if len(p) != 3 || p["confirm"] != true || q.cancel == nil {
			return nil, E(fleetStale, 409)
		}
		q.cancel()
	default:
		return nil, E(fleetDenied, 403)
	}
	return q.view(), nil
}

func (q *fleetCopySlot) start(ctx context.Context, stop context.CancelFunc, owner [2]string, total int64, run func(*atomic.Int64) error) (M, error) {
	return q.startBatch(ctx, stop, owner, total, nil, run)
}

func (q *fleetCopySlot) startBatch(ctx context.Context, stop context.CancelFunc, owner [2]string, total int64, batch *fleetCopyBatch, run func(*atomic.Int64) error) (M, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.cancel != nil {
		return nil, E(fleetBusy, 429)
	}
	q.batch = batch
	counter := new(atomic.Int64)
	q.owner, q.id, q.status, q.cancel, q.total, q.received = owner, randHex(16), "copying", stop, total, counter
	go func() {
		err := run(counter)
		q.mu.Lock()
		defer q.mu.Unlock()
		q.status = "copied"
		if err == nil && batch != nil {
			for _, row := range batch.view() {
				if row["status"] == "skipped" {
					q.status = "partial"
					break
				}
			}
		}
		if err != nil {
			q.status = "failed"
			switch err.Error() {
			case fleetDenied:
				q.status = "denied"
			case "usb_exists", dropUSBExists:
				q.status = "exists"
			case dropUSBSpace:
				q.status = "full"
			case "usb_pending", dropUSBPending:
				q.status = "unknown"
			default:
				if ctx.Err() != nil {
					q.status = "stopped"
				}
			}
		}
		stop()
		q.cancel = nil
	}()
	return q.view(), nil
}

// Same shape on the source and destination. Directory sizes are not totals.
// The destination name comes from the source path, never a separate override.
func fleetCopyItem(item M) bool {
	dir, known := item["directory"].(bool)
	size, valid := nativeInteger(item["size"], 0, int(usbPeerMax))
	return len(item) == 5 && known && valid && (!dir || size == 0) &&
		usbIdentity.MatchString(gs(item, "volume")) && usbIdentity.MatchString(gs(item, "stamp")) &&
		usbPathOK(gs(item, "path")) && dropName(path.Base(gs(item, "path")))
}

// The RPC already checked the recipient's grant on the source. Independently
// check the initiating router on the source as well, even in a three-node
// transfer. A grant to the recipient must not let it act as a confused deputy.
func fleetCheckCopySource(volumes []usbVolume, p M, granted func(string) bool) (M, error) {
	item := gm(p, "item")
	id := gs(p, "operator")
	if len(p) != 3 || p["action"] != "usb-copy-check" || !fleetCopyItem(item) || !lanPeerID.MatchString(id) || !granted(id) {
		return nil, E(fleetDenied, 403)
	}
	v, e := usbFind(volumes, gs(item, "volume"))
	if e != nil {
		return nil, e
	}
	f, info, e := v.managerOpen(gs(item, "path"), gs(item, "stamp"))
	if e != nil {
		return nil, e
	}
	defer f.Close()
	size, _ := nativeInteger(item["size"], 0, int(usbPeerMax))
	if info.IsDir() != gb(item, "directory") || !info.IsDir() && (!info.Mode().IsRegular() || info.Size() != int64(size)) {
		return nil, E(fleetStale, 409)
	}
	return M{"ok": true}, nil
}

// Hold the exact selected directory until publication. Its ctime may change
// as we create staging files, so compare the live descriptor after admission.
func fleetCopyTarget(v usbVolume, p M) (*os.File, error) {
	item := gm(p, "item")
	dir, named := p["path"].(string)
	name := path.Base(gs(item, "path"))
	if len(p) != 7 || p["action"] != "usb-copy" || p["confirm"] != true || !lanPeerID.MatchString(gs(p, "source")) ||
		!fleetCopyItem(item) || gs(p, "volume") != v.ID || !named || !v.allows(dir) || !v.allows(path.Join(dir, name)) || !usbIdentity.MatchString(gs(p, "stamp")) {
		return nil, E(fleetStale, 409)
	}
	parent, err := v.open(dir)
	if err != nil {
		return nil, err
	}
	fd := int(parent.Fd())
	st, ok := v.safeFD(fd)
	if !ok || st.Mode&syscall.S_IFMT != syscall.S_IFDIR || v.managerStamp(dir, st) != gs(p, "stamp") {
		parent.Close()
		return nil, E(fleetStale, 409)
	}
	exists, err := syscall.Openat(fd, name, usbOPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != syscall.ENOENT {
		if err == nil {
			syscall.Close(exists)
		}
		parent.Close()
		return nil, E(fleetStale, 409)
	}
	return parent, nil
}

func (a *App) startFleetCopy(request context.Context, owner [2]string, volumes []usbVolume, p M) (M, error) {
	s := a.svc
	source := gs(p, "source")
	v, e := usbFind(volumes, gs(p, "volume"))
	if e != nil {
		return nil, e
	}
	parent, e := fleetCopyTarget(v, p)
	if e != nil {
		return nil, e
	}
	snap, e := s.ts.snapshot(true)
	if e != nil || owner[0] != monitorRealm(snap) || source == idOf(gm(snap, "self")) || !catalogPeer(snap, source).IsValid() || request.Err() != nil {
		parent.Close()
		return nil, E(fleetStale, 409)
	}
	ctx, release, e := s.usbSubscribeFor(context.Background(), usbPeerTimeout)
	if e != nil {
		parent.Close()
		return nil, e
	}
	var once sync.Once
	cancel := func() { once.Do(release) }
	item := maps.Clone(gm(p, "item"))
	total, _ := nativeInteger(item["size"], 0, int(usbPeerMax))
	if gb(item, "directory") {
		total = -1
	}
	dest := path.Join(gs(p, "path"), path.Base(gs(item, "path")))
	out, e := s.fleet.fileTransfer.copy.start(ctx, cancel, owner, int64(total), func(received *atomic.Int64) error {
		defer parent.Close()
		allowed := func() bool { return ctx.Err() == nil && !s.updateActive() && s.fleetTransferAllowed(owner) }
		verify := func() bool {
			if !allowed() {
				return false
			}
			reply, err := s.fleetExtraView(ctx, M{"kind": "files", "source": source, "realm": owner[0],
				"params": M{"action": "usb-copy-check", "item": item, "operator": owner[1]}})
			raw, ok := reply.(json.RawMessage)
			var result struct{ OK bool }
			if err != nil || !ok || json.Unmarshal(raw, &result) != nil || !result.OK || !allowed() {
				return false
			}
			current, err := v.open(usbManagerParent(dest))
			if err != nil {
				return false
			}
			defer current.Close()
			return usbSameObject(parent, current)
		}
		// Run peer RPCs only in the worker, never while handling the request
		// under the fleet lock. A lost grant also interrupts a stalled read.
		if !verify() {
			return E(fleetDenied, 403)
		}
		go func() {
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if !allowed() {
						cancel()
						return
					}
				}
			}
		}()
		peer := maps.Clone(item)
		peer["source"], peer["realm"] = source, owner[0]
		fetch := func(m M) usbFetchOpen {
			open := s.usbPeerFetch(m)
			if open == nil {
				return nil
			}
			return func(c context.Context, start, size int64, stamp string) (io.ReadCloser, int64, string, error) {
				f, n, tag, e := open(c, start, size, stamp)
				if e != nil {
					return nil, 0, "", e
				}
				return &fleetCopyReader{f, received}, n, tag, nil
			}
		}
		if total < 0 {
			delete(peer, "size")
			return a.usbNewTree(ctx, v, dest, func(w *usbTreeWriter) error {
				return w.pullFolder(peer, s.fleetExtraView, fetch, verify)
			})
		}
		delete(peer, "directory")
		return a.fleetCopyFile(ctx, v, dest, parent, int64(total), gs(item, "stamp"), fetch(peer), verify)
	})
	if e != nil {
		cancel()
		parent.Close()
	}
	return out, e
}

type fleetCopyReader struct {
	io.ReadCloser
	counter *atomic.Int64
}

func (r *fleetCopyReader) Read(b []byte) (int, error) {
	n, err := r.ReadCloser.Read(b)
	r.counter.Add(int64(n))
	return n, err
}

func (a *App) fleetCopyFile(ctx context.Context, v usbVolume, dest string, selected *os.File, size int64, stamp string, open usbFetchOpen, verify func() bool) error {
	return a.fleetStreamFile(ctx, v, dest, selected, size, stamp, open, verify, false)
}

func (a *App) fleetStreamFile(ctx context.Context, v usbVolume, dest string, selected *os.File, size int64, stamp string, open usbFetchOpen, verify func() bool, reserved bool) error {
	if open == nil || size < 0 || size > usbPeerMax {
		return E(fleetStale, 409)
	}
	check := func() bool {
		current, err := v.open(usbManagerParent(dest))
		if err != nil {
			return false
		}
		defer current.Close()
		return usbSameObject(selected, current) && verify()
	}
	job := &usbFetchJob{phase: "connecting", total: -1}
	body := &usbFetchBody{ctx: ctx, job: job, open: open, verify: check, failFast: true}
	defer body.close()
	if err := body.connect(); err != nil {
		return err
	}
	if job.total != size || body.tag != stamp {
		return errUSBSource
	}
	return a.saveUSBPeer(ctx, v, usbManagerParent(dest), path.Base(dest), size, body, reserved)
}
