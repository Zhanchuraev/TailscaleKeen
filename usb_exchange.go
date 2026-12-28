package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"path"
	"regexp"
	"syscall"
	"time"
)

// Both owners configure the exact same pair, in opposite directions. A peer
// may request the receiving half of an existing plan, never specify writes.
type usbExchangeInbound struct{}

func (p usbPlanSpec) pair(receiver bool) string {
	from, to := []string{p.Volume, p.Path}, []string{p.Source.Volume, p.Source.Path}
	policy := p.Conflict
	if receiver {
		from, to = to, from
		// Priority is relative to each router. Both owners must designate
		// the same writer before either side is allowed to replace a file.
		switch policy {
		case "local":
			policy = "peer"
		case "peer":
			policy = "local"
		}
	}
	return policyRevision(M{"from": from, "to": to, "conflict": policy})
}
func (a *App) receiveUSBExchange(ctx context.Context, q fleetRequest, realm string) bool {
	rt := &a.usbFetch.plans
	if !rt.mu.TryLock() {
		return false
	}
	store, e := a.readUSBPlans()
	busy := rt.running != ""
	rt.mu.Unlock()
	if e != nil || busy {
		return false
	}
	for _, p := range store.Plans {
		if p.Kind != "exchange" || p.Paused || p.Source.Peer != q.Source || p.Source.Realm != realm || p.pair(true) != gs(q.Extra.Params, "pair") {
			continue
		}
		if time.Now().Unix()-p.Last < 10 {
			return false
		}
		ctx = context.WithValue(ctx, usbExchangeInbound{}, true)
		return a.executeUSBPlan(ctx, usbDisks, p.ID, store.revision(), "", nil) == nil
	}
	return false
}

func (s *Service) requestUSBExchange(ctx context.Context, p usbPlanSpec) error {
	snap, e := s.ts.snapshot(true)
	bad := E("usb_pair", 409)
	if e != nil || monitorRealm(snap) != p.Source.Realm || !s.catalogOnline(snap) || !lanServiceReady(snap) {
		return bad
	}
	peer := catalogPeer(snap, p.Source.Peer)
	q := fleetRequestFor(snap, p.Source.Peer, "extra", "")
	q.Extra = &fleetExtraCommand{Kind: "files", Params: M{"action": "exchange", "pair": p.pair(false)}}
	transport, host, e := fleetTransport(snap, s.tun, peer, fleetPort, q)
	if e != nil {
		return bad
	}
	req, e := http.NewRequestWithContext(ctx, "POST", "http://"+host+usbPeerEndpoint, bytes.NewReader(jsonBytes(q)))
	if e != nil {
		return bad
	}
	req.Header.Set("X-TailscaleKeen", fleetProtocol)
	req.Header.Set("Content-Type", "application/json")
	resp, e := transport.RoundTrip(req)
	if e != nil {
		return E("usb_pending", 503)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 204 || resp.Header.Get("X-Fleet-Nonce") != q.Nonce || listCaller(ctx, host) != q.Target || s.usbRealm() != p.Source.Realm {
		return bad
	}
	return nil
}

func usbExchangeDigest(ctx context.Context, r usbSnapshotReader, row usbSnapshotEntry) (string, error) {
	f, e := r.open(ctx, row)
	if e != nil {
		return "", e
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 64<<10)
	for left := row.Size; left > 0; {
		block := buf[:min(int64(len(buf)), left)]
		if _, e = io.ReadFull(f, block); e != nil || ctx.Err() != nil {
			return "", E("usb_changed", 409)
		}
		h.Write(block)
		left -= int64(len(block))
	}
	if n, e := f.Read(buf[:1]); n != 0 || e != io.EOF {
		return "", E("usb_changed", 409)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Subtrees blocked by a file and file/directory collisions are always
// skipped. Content conflicts get a stable name, excluded from reverse pulls
// so repeated runs do not generate copies of conflict copies.
var usbConflictSuffix = regexp.MustCompile(`\.tsk-conflict-[a-f0-9]{16}$`)

type usbExchangeItem struct {
	row      usbSnapshotEntry
	dest     string
	oldStamp string
	digest   string
	reuse    bool
}

func usbMergeEntries(ctx context.Context, policy string, remote, local usbSnapshotReader, src, dst usbSnapshotIndex) ([]usbExchangeItem, int, error) {
	entries := map[string]usbSnapshotEntry{}
	blocked := map[string]bool{}
	for _, row := range dst.Entries {
		entries[row.Name] = row
	}
	tasks := []usbExchangeItem{}
	conflicts := 0
	total := dst.Bytes
	for _, row := range src.Entries {
		if ctx.Err() != nil {
			return nil, conflicts, ctx.Err()
		}
		parent := usbManagerParent(row.Name)
		if blocked[parent] || usbConflictSuffix.MatchString(row.Name) {
			blocked[row.Name] = true
			continue
		}
		target := row.Name
		item := usbExchangeItem{row: row}
		existing, exists := entries[row.Name]
		if exists {
			if existing.Directory && row.Directory {
				continue
			}
			if existing.Directory != row.Directory {
				conflicts++
				blocked[row.Name] = true
				continue
			}
			incoming, e := usbExchangeDigest(ctx, remote, row)
			if e != nil {
				return nil, conflicts, e
			}
			if existing.Size == row.Size {
				hash, e := usbExchangeDigest(ctx, local, existing)
				if e != nil {
					return nil, conflicts, e
				}
				if hash == incoming {
					continue
				}
			}
			conflicts++
			if policy != "both" && policy != "peer" {
				continue
			}
			suffix := incoming[:16]
			if policy == "peer" {
				item.oldStamp, item.digest = existing.Stamp, incoming
				suffix = policyRevision(M{"old": existing.Stamp, "new": incoming})[:16]
			}
			target = row.Name + ".tsk-conflict-" + suffix
			if !usbComponent(path.Base(target)) {
				target = path.Join(parent, "copy-"+policyRevision(M{"name": row.Name})[:12]+".tsk-conflict-"+suffix)
			}
			if other, found := entries[target]; found {
				if other.Directory {
					return nil, conflicts, E("usb_exists", 409)
				}
				h, e := usbExchangeDigest(ctx, local, other)
				if e != nil || h != incoming {
					return nil, conflicts, E("usb_changed", 409)
				}
				if item.oldStamp != "" {
					// A previous run verified the incoming file but stopped
					// before the atomic swap. Do not copy it a second time.
					item.dest, item.reuse = target, true
					tasks = append(tasks, item)
				}
				continue
			}
		}
		if len(entries) >= usbTreeLimit || row.Size > dropMax-total || !local.disk.allows(path.Join(local.Path, target)) {
			return nil, conflicts, E("usb_quota", 409)
		}
		entries[target] = row
		total += row.Size
		item.dest = target
		tasks = append(tasks, item)
	}
	return tasks, conflicts, nil
}

func (a *App) runUSBExchange(ctx context.Context, v usbVolume, p *usbPlan, vols []usbVolume) error {
	p.Copied, p.Conflicts = 0, 0
	if p.Paused || p.Path == v.Base || !v.allows(p.Path) || a.svc.dropUSBConflict(v.ID, p.Path) || !a.files.drivePrivate(v, p.Path) {
		return E("usb_conflict", 403)
	}
	auth, e := a.acc.read()
	if e != nil || gs(auth, "username") == "" {
		return E("usb_changed", 409)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go watchUSBRealm(ctx, p.Source.Realm, a.svc.usbRealm, cancel, 10*time.Second)
	local := usbSnapshotReader{disk: v, usbSnapshotSource: usbSnapshotSource{Volume: v.ID, Path: p.Path, Directory: true}}
	remote, e := a.snapshotReader(p.Source, vols)
	if e != nil {
		return e
	}
	if _, inbound := ctx.Value(usbExchangeInbound{}).(bool); !inbound {
		// Resolve both sides from their saved plans. The returning peer calls only
		// the existing read-only stream endpoint, so it cannot recurse.
		if _, e = local.index(ctx); e != nil {
			return e
		}
		if e = a.svc.requestUSBExchange(ctx, p.usbPlanSpec); e != nil {
			return e
		}
	}
	src, e := remote.index(ctx)
	if e != nil {
		return e
	}
	dst, e := local.index(ctx)
	if e != nil {
		return e
	}
	tasks, n, e := usbMergeEntries(ctx, p.Conflict, remote, local, src, dst)
	p.Conflicts = n
	if e != nil {
		return e
	}
	var size int64
	for _, item := range tasks {
		if !item.reuse {
			size += item.row.Size
		}
	}
	if e = usbSnapshotSufficient(v, p.Path, size); e != nil {
		return e
	}
	for _, item := range tasks {
		if ctx.Err() != nil || a.svc.usbRealm() != remote.Realm {
			return E("usb_changed", 409)
		}
		dest := path.Join(p.Path, item.dest)
		row, dir, name := item.row, usbManagerParent(dest), path.Base(dest)
		if row.Directory {
			if !a.svc.usbCommitGuard(ctx) {
				return E("usb_busy", 409)
			}
			e = a.mutateUSB(ctx, v, M{"action": "mkdir", "volume": v.ID, "path": dir, "name": name})
			a.svc.profileGate.RUnlock()
		} else if !item.reuse {
			peer := M{"source": remote.Peer, "realm": remote.Realm, "volume": remote.Volume, "path": path.Join(remote.Path, row.Name), "stamp": row.Stamp, "size": int(row.Size)}
			open := remote.fetch(peer)
			if open == nil {
				return E("usb_source", 409)
			}
			verify := func() bool { return ctx.Err() == nil && a.svc.usbRealm() == remote.Realm }
			if row.Size == 0 {
				e = a.svc.copyUSBNew(ctx, v, dir, name, 0, func() (io.ReadCloser, error) { return remote.open(ctx, row) }, func() bool {
					return verify() && !a.stopping.Load() && !a.svc.dropUSBConflict(v.ID, dest) && a.files.drivePrivate(v, dest)
				})
			} else {
				j := &usbFetchJob{phase: "connecting", total: -1}
				body := &usbFetchBody{ctx: ctx, job: j, open: open, verify: verify, failFast: true}
				e = a.usbResumeFile(v, dir, name, gs(auth, "username"), remote.Realm, M{"peer": peer}, body)
				body.close()
			}
		}
		if e != nil {
			return e
		}
		if item.oldStamp != "" {
			if e = a.swapUSBExchange(ctx, local, item, func() bool { return a.svc.usbRealm() == remote.Realm }); e != nil {
				return e
			}
		}
		p.Copied++
	}
	after, e := remote.index(ctx)
	if e != nil || after.revision() != src.revision() || a.svc.usbRealm() != remote.Realm {
		return E("usb_changed", 409)
	}
	if p.Copied == 0 {
		p.Status = "unchanged"
	}
	return nil
}

// Stage the incoming version beside the original. RENAME_EXCHANGE makes the
// old version the local conflict copy. No delete/overwrite fallback on FAT.
func (a *App) swapUSBExchange(ctx context.Context, local usbSnapshotReader, item usbExchangeItem, validRealm func() bool) error {
	v, s := local.disk, a.svc
	old, staged := path.Join(local.Path, item.row.Name), path.Join(local.Path, item.dest)
	changed := E("usb_changed", 409)
	if item.digest == "" || item.oldStamp == "" || old == staged || !usbConflictSuffix.MatchString(staged) || usbManagerParent(old) != usbManagerParent(staged) || !v.allows(old) || !v.allows(staged) {
		return changed
	}
	if !s.dropSaving.CompareAndSwap(false, true) {
		return E(dropUSBBusy, 429)
	}
	defer s.dropSaving.Store(false)
	parent, e := v.open(usbManagerParent(old))
	if e != nil {
		return e
	}
	defer parent.Close()
	// Pin the directory for both checks and the swap. Reject symlinks,
	// hard links, foreign mounts and stale names even during digest reads.
	fd := int(parent.Fd())
	stamp := func(name string) string {
		child, err := syscall.Openat(fd, path.Base(name), usbOPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		if err != nil {
			return ""
		}
		defer syscall.Close(child)
		st, ok := v.safeFD(child)
		if !ok || st.Mode&syscall.S_IFMT != syscall.S_IFREG {
			return ""
		}
		return v.managerStamp(name, st)
	}
	stagedStamp := stamp(staged)
	if stagedStamp == "" || stamp(old) != item.oldStamp {
		return changed
	}
	hash, e := usbExchangeDigest(ctx, local, usbSnapshotEntry{Name: item.dest, Stamp: stagedStamp, Size: item.row.Size})
	if e != nil || hash != item.digest || ctx.Err() != nil || !validRealm() {
		return changed
	}
	s.shares.mu.Lock()
	defer s.shares.mu.Unlock()
	if a.stopping.Load() || s.shares.stopped || s.updateActive() || s.dropUSBConflict(v.ID, local.Path) || !a.files.drivePrivate(v, local.Path) || !s.usbCommitGuard(ctx) {
		return E("usb_conflict", 403)
	}
	defer s.profileGate.RUnlock()
	now, e := v.open(usbManagerParent(old))
	if e != nil {
		return e
	}
	defer now.Close()
	if !usbSameObject(parent, now) || stamp(old) != item.oldStamp || stamp(staged) != stagedStamp || ctx.Err() != nil {
		return changed
	}
	const renameExchange = 2
	if e = usbRenameFlags(fd, path.Base(staged), fd, path.Base(old), renameExchange); e != nil {
		return E("usb_exchange", 409)
	}
	if parent.Sync() != nil {
		return E("usb_pending", 503)
	}
	return nil
}
