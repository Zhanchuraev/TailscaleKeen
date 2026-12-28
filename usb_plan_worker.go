package main

import (
	"context"
	"os"
	"path"
	"strings"
	"time"
)

func (s usbPlanStore) due(now int64) string {
	var first int64
	id := ""
	for _, plan := range s.Plans {
		if plan.interval() > 0 && !plan.Paused && plan.Next > 0 && plan.Next <= now && (first == 0 || plan.Next < first) {
			id, first = plan.ID, plan.Next
		}
	}
	return id
}

// A scheduled run has no login or impersonated session. Manual jobs use
// the USB queue. Both share the same writer slot, deadline and cancellation.
func (a *App) watchUSBPlans(ctx context.Context) {
	boot := time.NewTicker(10 * time.Second)
	defer boot.Stop()
	started := time.Now()
	var startup <-chan time.Time = boot.C
	var bootProfile string
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-startup:
			if a.resumeUSBQueueOnBoot(ctx, &bootProfile, now.Sub(started) >= 5*time.Minute) || now.Sub(started) >= 5*time.Minute {
				boot.Stop()
				startup = nil
			}
		case now := <-ticker.C:
			if a.stopping.Load() || a.svc.updateActive() || a.svc.dropSaving.Load() {
				continue
			}
			if _, e := os.Stat(a.usbPlansPath()); e != nil {
				continue
			}
			rt := &a.usbFetch.plans
			rt.mu.Lock()
			s, e := a.readUSBPlans()
			busy := rt.running != ""
			rt.mu.Unlock()
			if e != nil || busy {
				continue
			}
			due := s.due(now.Unix())
			if due == "" {
				continue
			}
			job, stop, e := a.svc.usbSubscribe(ctx)
			if e == nil {
				_ = a.executeUSBPlan(job, usbDisks, due, s.revision(), "", nil)
				stop()
			}
		}
	}
}

func (a *App) executeUSBPlan(ctx context.Context, disks usbDiskReader, id, revision, restore string, job *usbFetchJob) error {
	rt := &a.usbFetch.plans
	rt.mu.Lock()
	store, e := a.readUSBPlans()
	if e != nil {
		rt.mu.Unlock()
		return e
	}
	p := store.find(id)
	if p == nil || store.revision() != revision || ctx.Err() != nil || a.stopping.Load() || a.svc.updateActive() {
		rt.mu.Unlock()
		return E("usb_changed", 409)
	}
	if rt.running != "" {
		rt.mu.Unlock()
		return E("usb_busy", 409)
	}
	// Persist a conservative crash receipt before the first USB write. Do
	// not repeat a scheduled attempt immediately on a process restart.
	now := time.Now()
	p.Last = now.Unix()
	p.Status = "interrupted"
	if p.interval() > 0 && restore == "" {
		p.Next = now.Add(p.interval()).Unix()
	}
	if e = a.saveUSBPlans(store); e != nil {
		rt.mu.Unlock()
		return e
	}
	before := policyRevision(M{"plan": *p})
	ctx, cancel := context.WithCancel(ctx)
	rt.running, rt.cancel = id, cancel
	rt.mu.Unlock()
	defer cancel()
	defer func() {
		rt.mu.Lock()
		rt.running, rt.cancel = "", nil
		rt.mu.Unlock()
	}()

	// Persist the local version before contacting WebDAV. A restart during
	// upload must recover the same name and independent content digest.
	receipt := func() error {
		rt.mu.Lock()
		defer rt.mu.Unlock()
		latest, err := a.readUSBPlans()
		q := latest.find(id)
		if err != nil || q == nil || policyRevision(M{"plan": *q}) != before {
			return E("usb_pending", 503)
		}
		*q = *p
		q.Status = "interrupted"
		if err = a.saveUSBPlans(latest); err != nil {
			return E("usb_pending", 503)
		}
		before = policyRevision(M{"plan": *q})
		return nil
	}
	p.Status = "done"
	e = a.runUSBPlan(ctx, disks, p, restore, job, now, receipt)
	if e != nil {
		p.Status = "failed"
		if ctx.Err() != nil {
			p.Status = "interrupted"
		}
		if err, ok := asError(e); ok {
			switch err.Msg {
			case "usb_changed", "usb_quota", "usb_archive", "usb_conflict", "usb_pending", "usb_source", "usb_pair", "usb_vps", "usb_vps_partial", "usb_checkpoint", "usb_busy", "usb_exchange":
				p.Status = err.Msg
			case dropUSBSpace:
				p.Status = "usb_full"
			case dropUSBBusy:
				p.Status = "usb_busy"
			}
		}
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	latest, err := a.readUSBPlans()
	q := latest.find(id)
	if err != nil || q == nil || policyRevision(M{"plan": *q}) != before {
		return E("usb_pending", 503)
	}
	*q = *p
	if err = a.saveUSBPlans(latest); err != nil {
		return E("usb_pending", 503)
	}
	return e
}

func (a *App) runUSBPlan(ctx context.Context, disks usbDiskReader, p *usbPlan, restore string, job *usbFetchJob, now time.Time, receipt ...func() error) error {
	ctx = usbPlanRateContext(ctx, p.VPSRateKiB)
	vols, e := disks()
	if e != nil {
		return e
	}
	v, e := usbFind(vols, p.Volume)
	if e != nil || !v.allows(p.Path) {
		return E(usbMissing, 409)
	}
	if p.Kind == "cleanup" && restore == "" {
		limited, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		return a.cleanUSBTrash(limited, v, p, now)
	}
	if p.Kind == "exchange" && restore == "" {
		return a.runUSBExchange(ctx, v, p, vols)
	}
	if p.Kind != "sync" && p.Kind != "backup" {
		return E("usb_invalid")
	}
	src := p.Source
	name := usbSnapshotName(*p, now)
	match := ""
	if remote, ok := strings.CutPrefix(restore, "vps:"); ok {
		for i := range p.Versions {
			ver := &p.Versions[i]
			if p.VPS && ver.Remote != "" && ver.Name == remote {
				return a.usbVPSOperation(ctx, v, p, ver, path.Join(p.Path, "Restore-"+name))
			}
		}
		return E("usb_invalid")
	}
	if restore != "" {
		for _, version := range p.Versions {
			if version.Name == restore {
				src = usbSnapshotSource{Volume: p.Volume, Path: path.Join(p.Path, version.Name), Directory: true}
				match = version.Digest
				break
			}
		}
		if match == "" {
			return E("usb_invalid")
		}
		name = "Restore-" + name
	}
	reader, e := a.snapshotReader(src, vols)
	if e != nil {
		return e
	}
	if src.Peer != "" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		go watchUSBRealm(ctx, src.Realm, a.svc.usbRealm, cancel, 10*time.Second)
	}
	index, e := reader.index(ctx)
	if e != nil {
		return e
	}
	rev := index.revision()
	if restore == "" {
		if p.ExpireDays != 0 {
			if e = a.expireUSBVersions(ctx, v, p, now); e != nil {
				return e
			}
		}
		if p.VPS {
			for i := range p.Versions {
				if p.Versions[i].Remote == "" {
					if e = a.usbVPSOperation(ctx, v, p, &p.Versions[i], ""); e != nil {
						return e
					}
				}
			}
		}
		var total int64
		for _, version := range p.Versions {
			total += version.Bytes
		}
		if len(p.Versions) > 0 {
			last := p.Versions[len(p.Versions)-1]
			if last.Revision == rev && last.Output != "" && usbVersionOutput(ctx, v, p.Path, last) == last.Output {
				p.Status = "unchanged"
				return nil
			}
		}
		if len(p.Versions) >= p.versionLimit() || total+index.Bytes > p.byteLimit() {
			p.Paused = p.interval() > 0
			return E("usb_quota", 409)
		}
	}
	if e = usbSnapshotSufficient(v, p.Path, index.Bytes); e != nil {
		return e
	}
	digest, e := a.copySnapshot(ctx, reader, index, v, path.Join(p.Path, name), match, job, *p)
	if e != nil {
		return e
	}
	if restore != "" {
		p.Status = "restored"
		return nil
	}
	version := usbVersion{Name: name, At: now.Unix(), Bytes: index.Bytes, Count: len(index.Entries), Revision: rev, Digest: digest}
	version.Output = usbVersionOutput(ctx, v, p.Path, version)
	p.Versions = append(p.Versions, version)
	if version.Output == "" {
		return E("usb_pending", 503)
	}
	if p.VPS {
		if len(receipt) > 0 {
			if e = receipt[0](); e != nil {
				return e
			}
		}
		return a.usbVPSOperation(ctx, v, p, &p.Versions[len(p.Versions)-1], "")
	}
	return nil
}

// Expire only verified local copies. Never expire the most recent copy,
// versions with WebDAV receipts, or anything edited outside the panel.
func (a *App) expireUSBVersions(ctx context.Context, v usbVolume, p *usbPlan, now time.Time) error {
	if p.VPS || p.ExpireDays <= 0 || len(p.Versions) < 2 {
		return nil
	}
	newest := p.Versions[len(p.Versions)-1]
	if newest.Output == "" || usbVersionOutput(ctx, v, p.Path, newest) != newest.Output {
		return E("usb_changed", 409)
	}
	cutoff := now.UTC().AddDate(0, 0, -p.ExpireDays).Unix()
	for len(p.Versions) > 1 {
		old := p.Versions[0]
		if old.At <= 0 || old.At > cutoff || old.Remote != "" {
			break
		}
		file := path.Join(p.Path, old.Name)
		f, e := v.open(file)
		if e != nil {
			return e
		}
		st, ok := v.safeFD(int(f.Fd()))
		f.Close()
		if !ok || old.Output == "" || usbVersionOutput(ctx, v, p.Path, old) != old.Output {
			return E("usb_changed", 409)
		}
		if !a.svc.usbCommitGuard(ctx) {
			return E("usb_busy", 409)
		}
		_, e = a.usbTrash(ctx, v, M{"action": "trash", "volume": v.ID, "path": file, "stamp": v.managerStamp(file, st), "confirm": true})
		a.svc.profileGate.RUnlock()
		if e != nil {
			return e
		}
		p.Versions = p.Versions[1:]
	}
	return nil
}

// Start the retention clock at first observation, never from a file's own
// date (a removable drive may carry arbitrary timestamps). Only trash in this
// exact directory qualifies. A changed item must wait another full period.
func (a *App) cleanUSBTrash(ctx context.Context, v usbVolume, p *usbPlan, now time.Time) error {
	// A cold boot before network time is available must not age trash by
	// decades at the next clock synchronization.
	const minEpoch = 1704067200 // 2024-01-01 UTC
	if now.Unix() < minEpoch {
		return E("usb_changed", 409)
	}
	parent, e := v.open(p.Path)
	if e != nil {
		return e
	}
	defer parent.Close()
	list, e := v.trashList(ctx, parent, p.Path)
	if e != nil {
		return e
	}
	seen := map[string]int64{}
	p.Cleaned = 0
	budget := usbTreeLimit
	for _, row := range list["entries"].([]M) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if budget <= 0 {
			break
		}
		id, stamp := gs(row, "id"), gs(row, "stamp")
		bin, current, e := v.trashEntry(parent, p.Path, id)
		if e != nil {
			continue
		}
		name := gs(current, "name")
		fingerprint, e := v.trashFingerprint(ctx, bin, name, path.Join(p.Path, name), &budget)
		bin.Close()
		if e != nil || stamp != gs(current, "stamp") {
			continue
		}
		key := policyRevision(M{"id": id, "stamp": stamp, "tree": fingerprint})
		first := p.Seen[key]
		if first < minEpoch || first > now.Unix() {
			first = now.Unix()
		}
		if now.Unix()-first < int64(p.Days)*86400 || p.Cleaned >= 8 {
			seen[key] = first
			continue
		}
		if !a.svc.usbCommitGuard(ctx) {
			return E("usb_busy", 409)
		}
		_, e = a.usbTrashChecked(ctx, v, M{"action": "purge", "volume": v.ID, "path": p.Path, "id": id, "stamp": stamp, "confirm": true}, fingerprint)
		a.svc.profileGate.RUnlock()
		if e != nil {
			return e
		}
		p.Cleaned++
	}
	p.Seen = seen
	return nil
}
