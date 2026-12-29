package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"
)

// An autonomous copy has its own password and expiry. It cannot inherit
// per-user quotas, a pause, or scopes from the source.
func replicaFolderAllowed(l publicLink) bool {
	if !l.Folder || l.DirectoryID == 0 || len(path.Base(l.Path)) > 251 {
		return false
	}
	l.Folder = false
	l.Size = 1
	return replicaAllowed(l)
}
func folderBinding(l publicLink) string { return (linkConfig{Links: []publicLink{l}}).revision() }

type folderCopy struct {
	svc                    *Service
	link                   publicLink
	disk                   usbVolume
	plan                   publicZipPlan
	base, manifest, digest string
	size                   int64
	stamped                bool
	refs                   map[string]bool
}

func (s *Service) folderPlan(ctx context.Context, l publicLink, disks []usbVolume) (*folderCopy, error) {
	v, e := usbFind(disks, l.Volume)
	if e != nil {
		return nil, e
	}
	f, e := l.open(disks)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	out := &folderCopy{svc: s, link: l, disk: v, base: strings.TrimSuffix(l.Path, path.Base(l.Path))}
	out.plan.hidden = l.exclusions()
	scan, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	if out.plan.collect(scan, v, l.Path, f) != nil {
		return nil, E("replica_restricted", 409)
	}
	slices.SortFunc(out.plan.entries, func(a, b publicZipEntry) int { return strings.Compare(a.file, b.file) })
	out.size = out.plan.zipSize(out.base)
	if out.size <= 0 || out.size > replicaMax {
		return nil, E("replica_restricted", 409)
	}
	out.manifest = out.plan.revision()
	return out, nil
}
func (c *folderCopy) write(ctx context.Context, w io.Writer, volumes func() ([]usbVolume, error)) error {
	z := zip.NewWriter(w)
	buf := make([]byte, 64<<10)
	for _, entry := range c.plan.entries {
		comment := ""
		if c.stamped {
			comment = entry.stamp
			if !entry.dir && c.refs[entry.stamp] {
				entry.size = 0
				comment = "ref:" + entry.stamp
			}
		}
		if e := entry.appendTo(ctx, z, c.disk, c.link, c.base, buf, comment); e != nil {
			return e
		}
	}
	// No central directory until both the grant and the manifest still match.
	disks, e := volumes()
	if e != nil {
		return e
	}
	next, e := c.svc.folderPlan(ctx, c.link, disks)
	if e != nil || next.manifest != c.manifest {
		return io.ErrUnexpectedEOF
	}
	cfg, e := c.svc.readLinks()
	if e != nil || ctx.Err() != nil || c.svc.updateActive() {
		return io.ErrUnexpectedEOF
	}
	for _, l := range cfg.Links {
		if l.withoutStats() == c.link.withoutStats() {
			return z.Close()
		}
	}
	return io.ErrUnexpectedEOF
}
func (c *folderCopy) send(parent context.Context, client *http.Client, rec *usbCopyReceipt, days int, secret, access, match string) bool {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, "HEAD", rec.Base+"/tsk-publish/"+rec.ID, nil)
	if e != nil {
		return false
	}
	req.SetBasicAuth("publisher", secret)
	req.Header.Set("X-Replica-Folder", "1")
	resp, e := client.Do(req)
	if e != nil {
		return false
	}
	resp.Body.Close()
	if resp.StatusCode != 204 || resp.Header.Get("X-Replica-Folder") != "1" {
		return false
	}
	if resp.Header.Get("X-Replica-Protocol") != "2" {
		if days == 0 || c.size > 8<<30 || match != "" && rec.Delta {
			return false
		}
		rec.Delta = false
	}
	if rec.Delta {
		if match != "" {
			refs, ok := replicaManifest(ctx, client, *rec, secret, access, match)
			if !ok {
				return false
			}
			c.refs = refs
		}
		if !c.deltaSize() {
			return false
		}
	}
	rd, wr := io.Pipe()
	done := make(chan struct{})
	go func() { defer close(done); wr.CloseWithError(c.write(ctx, wr, usbDisks)) }()
	ok := sendCopy(ctx, client, rec, rd, c.size, days, secret, access, match, &c.digest)
	cancel()
	rd.Close()
	<-done
	return ok
}

type folderSyncKey struct{ Publisher, Access, Link, Revision, Manifest, Digest string }

func (r usbCopyReceipt) scope() []byte {
	return jsonBytes([]any{"folder-sync-v1", r.ID, r.Base, r.Until})
}
func (s *Service) sealFolder(r *usbCopyReceipt, key folderSyncKey) bool {
	sealed, e := sealAdminToken(s.state, r.scope(), string(jsonBytes(key)))
	if e != nil {
		return false
	}
	r.Sync = sealed
	return true
}
func (s *Service) syncOneFolder(parent context.Context, r *usbCopyReceipt) string {
	text, e := openAdminToken(s.state, r.scope(), r.Sync)
	var key folderSyncKey
	if e != nil || json.Unmarshal([]byte(text), &key) != nil || len(key.Digest) != 64 || !replicaPattern.MatchString(key.Access) {
		return "stopped"
	}
	cfg, e := s.readLinks()
	if e != nil {
		return "retry"
	}
	var link publicLink
	for _, l := range cfg.Links {
		if l.ID == key.Link {
			link = l
		}
	}
	if !replicaFolderAllowed(link) || folderBinding(link) != key.Revision {
		return "stopped"
	}
	ctx, cancel, e := s.usbSubscribeFor(parent, replicaTimeout)
	if e != nil {
		return "retry"
	}
	defer cancel()
	disks, e := usbDisks()
	if e != nil {
		return "retry"
	}
	copy, e := s.folderPlan(ctx, link, disks)
	if e != nil {
		return "retry"
	}
	if copy.manifest == key.Manifest {
		return "ok"
	}
	client, e := adminClient(ctx, r.Base, net.DefaultResolver.LookupNetIP)
	if e != nil {
		return "retry"
	}
	replicaLongClient(client)
	defer client.CloseIdleConnections()
	if !copy.send(ctx, client, r, 30, key.Publisher, key.Access, key.Digest) {
		return "retry"
	}
	key.Manifest, key.Digest = copy.manifest, copy.digest
	if !s.sealFolder(r, key) {
		return "stopped"
	}
	return "ok"
}

// Exactly one due folder per maintenance tick. Only this internal path can
// present a saved publisher credential. The UI never receives its envelope.
func (s *Service) runFolderSync(ctx context.Context, file string, rows []usbCopyReceipt, now int64) error {
	index := -1
	for i, r := range rows {
		if !r.Pending && !r.CloudPending && r.TrashUntil == 0 && r.Folder && r.Verified && r.Next > 0 && r.Next <= now && (r.Until == 0 || r.Until > now) &&
			(index < 0 || r.Next < rows[index].Next) {
			index = i
		}
	}
	if index < 0 {
		return nil
	}
	rec := &rows[index]
	rec.State = s.syncOneFolder(ctx, rec)
	stamp := time.Now().Unix()
	rec.Next = stamp + rec.interval()
	if rec.State == "ok" {
		rec.Last = stamp
	}
	if rec.State == "stopped" {
		rec.Sync = ""
		rec.Next = 0
	}
	return writeJSON(file, rows)
}
func (s *Service) scheduleFolderSync(ctx context.Context) {
	if !s.hub.mirror.TryLock() {
		return
	}
	if time.Now().Before(s.hub.nextMirrorCheck) || s.updateActive() {
		s.hub.mirror.Unlock()
		return
	}
	s.hub.nextMirrorCheck = time.Now().Add(time.Minute)
	go func() {
		defer s.hub.mirror.Unlock()
		_, _ = s.replicaOperation(ctx, nil, true)
	}()
}
