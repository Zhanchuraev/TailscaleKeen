package main

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// A receiver owns one transfer group. Its two streams share the existing
// writer reservation but never a temporary file. The interactive USB queue
// and every other operator remain private, even with a USB grant.
type fleetCopyBatch struct {
	mu     sync.Mutex
	order  []int
	states []string
}

func newFleetCopyBatch(count int) *fleetCopyBatch {
	b := &fleetCopyBatch{states: make([]string, count)}
	for i := range b.states {
		b.order = append(b.order, i)
		b.states[i] = "waiting"
	}
	return b
}
func (b *fleetCopyBatch) view() []M {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]M, 0, len(b.states))
	for i, x := range b.states {
		if x != "waiting" {
			out = append(out, M{"position": i + 1, "status": x})
		}
	}
	for _, i := range b.order {
		out = append(out, M{"position": i + 1, "status": "waiting"})
	}
	return out
}
func (b *fleetCopyBatch) control(position int, skip bool) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	for n, i := range b.order {
		if i+1 != position {
			continue
		}
		if skip {
			b.order = append(b.order[:n], b.order[n+1:]...)
			b.states[i] = "skipped"
		} else {
			copy(b.order[1:n+1], b.order[:n])
			b.order[0] = i
		}
		return true
	}
	return false
}
func (b *fleetCopyBatch) run(ctx context.Context, copyItem func(int) error) error {
	var wg sync.WaitGroup
	var failure error
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				b.mu.Lock()
				if len(b.order) == 0 || ctx.Err() != nil || failure != nil {
					b.mu.Unlock()
					return
				}
				i := b.order[0]
				b.order = b.order[1:]
				b.states[i] = "copying"
				b.mu.Unlock()
				err := copyItem(i)
				b.mu.Lock()
				b.states[i] = "copied"
				if err != nil {
					if failure == nil {
						failure = err
					}
					b.states[i] = "failed"
					if ctx.Err() != nil {
						b.states[i] = "stopped"
					}
				}
				b.mu.Unlock()
			}
		}()
	}
	wg.Wait()
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, i := range b.order {
		b.states[i] = "stopped"
	}
	b.order = nil
	if failure != nil {
		return failure
	}
	return ctx.Err()
}

// Validate every item and hold the selected parent open before any write.
// Only sibling files on one USB drive are admitted, never directories.
func fleetBatchTargets(v usbVolume, p M) ([]M, *os.File, int64, error) {
	raw, _ := p["items"].([]any)
	bad := E(fleetStale, 409)
	if len(p) != 7 || p["action"] != "usb-copy-batch" || len(raw) < 2 || len(raw) > 8 {
		return nil, nil, 0, bad
	}
	q := maps.Clone(p)
	delete(q, "items")
	q["action"] = "usb-copy"
	var selected *os.File
	var items []M
	var total int64
	seen := map[string]bool{}
	admitted := false
	defer func() {
		if !admitted && selected != nil {
			selected.Close()
		}
	}()
	for _, x := range raw {
		item, _ := x.(M)
		name := gs(item, "path")
		key := strings.ToLower(path.Base(name))
		if !fleetCopyItem(item) || gb(item, "directory") || seen[key] || len(items) > 0 && (gs(items[0], "volume") != gs(item, "volume") || usbManagerParent(name) != usbManagerParent(gs(items[0], "path"))) {
			return nil, nil, 0, bad
		}
		seen[key] = true
		q["item"] = item
		f, e := fleetCopyTarget(v, q)
		if e != nil {
			return nil, nil, 0, e
		}
		if selected == nil {
			selected = f
		} else {
			same := usbSameObject(selected, f)
			f.Close()
			if !same {
				return nil, nil, 0, bad
			}
		}
		size, _ := nativeInteger(item["size"], 0, int(usbPeerMax))
		total += int64(size)
		items = append(items, maps.Clone(item))
	}
	if e := dropUSBCheckSpace(selected, total, v.Base != ""); e != nil {
		return nil, nil, 0, e
	}
	admitted = true
	return items, selected, total, nil
}
func (a *App) startFleetBatch(request context.Context, owner [2]string, volumes []usbVolume, p M) (M, error) {
	v, e := usbFind(volumes, gs(p, "volume"))
	if e != nil {
		return nil, e
	}
	source, dir := gs(p, "source"), gs(p, "path")
	items, parent, total, e := fleetBatchTargets(v, p)
	if e != nil {
		return nil, e
	}
	s := a.svc
	snap, e := s.ts.snapshot(true)
	if e != nil || request.Err() != nil || owner[0] != monitorRealm(snap) || source == idOf(gm(snap, "self")) || !catalogPeer(snap, source).IsValid() {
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
	if !s.dropSaving.CompareAndSwap(false, true) {
		cancel()
		parent.Close()
		return nil, E(fleetBusy, 429)
	}
	done := func() { parent.Close(); s.dropSaving.Store(false) }
	batch := newFleetCopyBatch(len(items))
	out, e := s.fleet.fileTransfer.copy.startBatch(ctx, cancel, owner, total, batch, func(counter *atomic.Int64) error {
		defer done()
		allowed := func() bool { return ctx.Err() == nil && !s.updateActive() && s.fleetTransferAllowed(owner) }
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
		var verifyMu sync.Mutex
		return batch.run(ctx, func(i int) error {
			item := items[i]
			verify := func() bool {
				verifyMu.Lock()
				defer verifyMu.Unlock()
				if !allowed() {
					return false
				}
				reply, err := s.fleetExtraView(ctx, M{"kind": "files", "source": source, "realm": owner[0], "params": M{"action": "usb-copy-check", "item": item, "operator": owner[1]}})
				raw, ok := reply.(json.RawMessage)
				var result struct{ OK bool }
				return err == nil && ok && json.Unmarshal(raw, &result) == nil && result.OK && allowed()
			}
			if !verify() {
				return E(fleetDenied, 403)
			}
			peer := maps.Clone(item)
			delete(peer, "directory")
			peer["source"], peer["realm"] = source, owner[0]
			open := s.usbPeerFetch(peer)
			if open == nil {
				return E(fleetStale, 409)
			}
			tracked := func(c context.Context, start, size int64, stamp string) (io.ReadCloser, int64, string, error) {
				f, n, tag, e := open(c, start, size, stamp)
				if e != nil {
					return nil, 0, "", e
				}
				return &fleetCopyReader{f, counter}, n, tag, nil
			}
			size, _ := nativeInteger(item["size"], 0, int(usbPeerMax))
			return a.fleetStreamFile(ctx, v, path.Join(dir, path.Base(gs(item, "path"))), parent, int64(size), gs(item, "stamp"), tracked, verify, true)
		})
	})
	if e != nil {
		cancel()
		done()
	}
	return out, e
}
