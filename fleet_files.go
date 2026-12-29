package main

import (
	"context"
	"maps"
	"sync"
	"time"
)

// Files are never carried in the fleet RPC. The selected router streams
// its own open USB descriptor to tailscaled. Keep only the last result,
// scoped to the requesting node and profile; no tokens, paths or filenames.
type fleetTransfer struct {
	copy       fleetCopySlot
	mu         sync.Mutex
	owner      [2]string
	id, status string
}

func (q *fleetTransfer) view(owner [2]string, id string) M {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.id == "" || q.owner != owner || id != "" && q.id != id {
		return M{"status": "unknown"}
	}
	return M{"status": q.status, "id": q.id}
}

func (q *fleetTransfer) run(owner [2]string, send func() error) (M, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.status == "sending" {
		return nil, E(fleetBusy, 429)
	}
	id := randHex(16)
	q.id, q.status, q.owner = id, "sending", owner
	go func() {
		status := "sent"
		if err := send(); err != nil {
			status = "unknown"
			if e, ok := asError(err); ok && e.Status < 500 {
				status = "failed"
			}
		}
		q.mu.Lock()
		q.status = status
		q.mu.Unlock()
	}()
	return M{"id": id, "status": "sending"}, nil
}

func (s *Service) fleetTransferAllowed(owner [2]string) bool {
	snap, e := s.ts.snapshot(true)
	if e != nil || lanPeerRealm(snap) != owner[0] || !s.catalogOnline(snap) {
		return false
	}
	if idOf(gm(snap, "self")) == owner[1] {
		return true
	}
	acl, e := s.fleetAccess(snap)
	return e == nil && acl.role(owner[1]) != "none" && acl.extras(owner[1]).Files && catalogPeer(snap, owner[1]).IsValid()
}

// A browser disappearing does not cancel an accepted transfer. The
// transfer still stops on grant revocation, network loss or deadline.
func (s *Service) fleetFileSend(owner [2]string, app *App, v usbVolume, p M) (M, error) {
	if len(p) != 6 || !dropID.MatchString(gs(p, "target")) || !serviceScopeRE.MatchString(gs(p, "revision")) || !usbIdentity.MatchString(gs(p, "stamp")) {
		return nil, E(fleetStale, 409)
	}
	if !s.profileGate.TryRLock() {
		return nil, E(fleetBusy, 429)
	}
	out, err := s.fleet.fileTransfer.run(owner, func() error {
		defer s.profileGate.RUnlock()
		if !s.fleetTransferAllowed(owner) {
			return E(fleetDenied, 403)
		}
		ctx, cancel := context.WithTimeout(context.Background(), dropTimeout)
		defer cancel()
		go func() {
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if !s.fleetTransferAllowed(owner) {
						cancel()
						return
					}
				}
			}
		}()
		return app.sendUSB(ctx, v, p)
	})
	if err != nil {
		s.profileGate.RUnlock()
	}
	return out, err
}

func (s *Service) fleetFilesAction(ctx context.Context, p M, publish bool) (any, error) {
	owner, ok := ctx.Value(fleetFilesSource{}).([2]string)
	if !ok || !serviceScopeRE.MatchString(owner[0]) || !lanPeerID.MatchString(owner[1]) || s.fleet.files == nil || ctx.Err() != nil || s.updateActive() {
		return nil, E(fleetDenied, 403)
	}
	return s.fleetFileRequest(ctx, owner, p, publish, usbDisks, s.publicLinks)
}

func (s *Service) fleetFileRequest(ctx context.Context, owner [2]string, params M, publish bool, disks func() ([]usbVolume, error), links func(M) (M, error)) (M, error) {
	p := maps.Clone(params)
	op := gs(p, "action")
	app := &App{svc: s, files: s.fleet.files}
	bad := E(fleetStale, 409)
	switch op {
	case "usb-copy-status", "usb-copy-stop", "usb-copy-queue", "usb-copy-first", "usb-copy-skip":
		return s.fleet.fileTransfer.copy.control(owner, p)
	case "links", "copy", "create", "access", "revoke":
		if !publish {
			return nil, E(fleetDenied, 403)
		}
		return fleetFileLinks(ctx, p, disks, links)
	case "status":
		if len(p) != 2 || !linkIDPattern.MatchString(gs(p, "id")) {
			return nil, bad
		}
		return s.fleet.fileTransfer.view(owner, gs(p, "id")), nil
	case "targets":
		if len(p) != 1 {
			return nil, bad
		}
		var st dropStatus
		if app.files.metadata(ctx, "status", &st) != nil || dropRevision(st) == "" {
			return nil, E(fleetOffline, 502)
		}
		targets, _, e := app.files.targets(st)
		if e != nil {
			return nil, e
		}
		return M{"revision": dropRevision(st), "targets": targets}, nil
	case "list", "mkdir", "move", "send", "prepare", "storage", "search", "usb-copy", "usb-copy-check", "usb-copy-batch":
	default:
		return nil, E(fleetDenied, 403)
	}
	volumes, e := disks()
	if e != nil {
		return nil, e
	}
	if op == "storage" {
		if len(p) != 1 {
			return nil, bad
		}
		return fleetStorage(ctx, volumes)
	}
	if op == "search" {
		return fleetFileSearch(ctx, volumes, p)
	}
	if op == "usb-copy-check" {
		return fleetCheckCopySource(volumes, p, func(id string) bool {
			return s.fleetTransferAllowed([2]string{owner[0], id})
		})
	}
	if op == "usb-copy-batch" {
		return app.startFleetBatch(ctx, owner, volumes, p)
	}
	if op == "usb-copy" {
		return app.startFleetCopy(ctx, owner, volumes, p)
	}
	if op == "list" {
		delete(p, "action")
		items, err := usbManagerList(volumes, p)
		if err != nil {
			return nil, err
		}
		if job := s.fleet.fileTransfer.view(owner, ""); gs(job, "status") == "sending" {
			items["transfer"] = job
		}
		if job := s.fleet.fileTransfer.copy.active(owner); job != nil {
			items["usbCopy"] = job
		}
		return items, nil
	}
	if p["confirm"] != true || ctx.Err() != nil {
		return nil, bad
	}
	delete(p, "confirm")
	v, e := usbFind(volumes, gs(p, "volume"))
	if e != nil {
		return nil, e
	}
	if op == "prepare" {
		if len(p) != 2 || v.Base != usbEntware {
			return nil, bad
		}
		e = v.prepare()
	} else {
		if !v.allows(gs(p, "path")) {
			return nil, bad
		}
		if op == "send" {
			return s.fleetFileSend(owner, app, v, p)
		}
		e = app.mutateUSB(ctx, v, p)
	}
	if e != nil {
		return nil, e
	}
	return M{"ok": true}, nil
}

// Reuse an existing origin, or the native router's suggested loopback
// listener. The caller cannot select a bind address, arbitrary port or
// proxy. Native configuration and publication settings stay local.
func fleetFileLinks(ctx context.Context, p M, disks func() ([]usbVolume, error), links func(M) (M, error)) (M, error) {
	return fleetLinkRows(ctx, p, disks, links, false)
}

// Classify inbound grants independently of the size limit for remotely
// creating requests. A larger local grant must never become a download.
func fleetInbound(row M) bool {
	size, exists := row["uploadMiB"]
	_, zero := nativeInteger(size, 0, 0)
	return gb(row, "uploadBatch") || exists && !zero
}

// A separate capability controls inbound requests. Only matching IDs can
// be copied or revoked, and users never supply raw proxy or bind settings.
func fleetLinkRows(ctx context.Context, p M, disks func() ([]usbVolume, error), links func(M) (M, error), requests bool) (M, error) {
	view, e := links(nil)
	if e != nil {
		return nil, e
	}
	op := gs(p, "action")
	rev := gs(view, "revision")
	rows, _ := view["links"].([]M)
	public := make([]M, 0, len(rows))
	origins := []M{}
	byKey := map[string]M{}
	for _, r := range rows {
		upload := fleetInbound(r)
		if upload != requests {
			if (op == "copy" || op == "access" || op == "revoke") && gs(p, "id") == gs(r, "id") {
				return nil, E(fleetStale, 409)
			}
			// A request may reuse a running download origin.
			if !requests {
				continue
			}
		}
		if upload == requests {
			l := M{}
			for _, k := range []string{"id", "name", "domain", "folder", "active", "available", "protected", "expires", "downloads", "limit", "exhausted", "setup"} {
				l[k] = r[k]
			}
			if gb(r, "protected") {
				l["username"] = gs(r, "username")
			}
			if requests {
				l["uploadMiB"] = r["uploadMiB"]
				l["uploadBatch"] = gb(r, "uploadBatch")
			} else {
				l["paused"] = r["paused"]
			}
			public = append(public, l)
		}
		if !gb(r, "active") || byKey[gs(r, "domain")] != nil {
			continue
		}
		bind := gs(r, "bind")
		if gs(r, "mode") == "vps" {
			bind = ""
		}
		byKey[gs(r, "domain")] = M{"mode": r["mode"], "domain": r["domain"], "peer": r["peer"], "bind": bind, "port": r["port"]}
		origins = append(origins, M{"domain": r["domain"], "mode": r["mode"], "port": r["port"], "setup": r["setup"]})
	}
	if hint := gs(view, "keendns"); hint != "" && byKey[hint] == nil && !gb(view, "cloudPortUnsupported") {
		if port, ok := view["suggest"].(int); ok && port >= 18100 && port < 18400 {
			byKey[hint] = M{"mode": "keendns", "domain": hint, "peer": "", "bind": "127.0.0.1", "port": port}
			origins = append(origins, M{"domain": hint, "mode": "keendns", "port": port})
		}
	}
	if op == "links" && len(p) == 1 {
		return M{"revision": rev, "links": public, "origins": origins, "linkAccess": true}, nil
	}
	bad := E(fleetStale, 409)
	if rev == "" || rev != gs(p, "revision") || ctx.Err() != nil {
		return nil, bad
	}
	if op == "copy" && len(p) == 3 {
		for _, r := range rows {
			if gs(r, "id") == gs(p, "id") && gb(r, "active") && gb(r, "available") {
				return M{"url": r["url"]}, nil
			}
		}
		return nil, bad
	}
	if p["confirm"] != true {
		return nil, bad
	}
	if !requests && op == "access" && len(p) == 5 && gm(p, "access") != nil && linkIDPattern.MatchString(gs(p, "id")) {
		// The local change handler validates the full access schema, revision
		// and expiry. Never forward its private response to the caller.
		if _, e = links(p); e != nil {
			return nil, e
		}
		return M{"ok": true}, nil
	}
	if op == "revoke" && len(p) == 4 {
		if _, e = links(p); e != nil {
			return nil, e
		}
		return M{"ok": true}, nil
	}
	_, named := p["username"]
	fields := 12
	if named {
		fields++
	}
	if requests && op != "request" || !requests && op != "create" || len(p) != fields {
		return nil, bad
	}
	if requests {
		maxMiB, maxFiles := uploadLimits(false)
		_, sizeOK := nativeInteger(p["uploadMiB"], 1, maxMiB)
		_, countOK := nativeInteger(p["uploadCount"], 1, maxFiles)
		if _, batch := p["uploadBatch"]; batch || !sizeOK || !countOK {
			return nil, bad
		}
	}
	req := maps.Clone(byKey[gs(p, "domain")])
	if req == nil || !fleetSamePort(req["port"], p["port"]) {
		return nil, bad
	}
	vols, e := disks()
	if e != nil {
		return nil, e
	}
	v, e := usbFind(vols, gs(p, "volume"))
	if e != nil {
		return nil, e
	}
	f, st, e := v.managerOpen(gs(p, "path"), gs(p, "stamp"))
	if e != nil {
		return nil, e
	}
	defer f.Close()
	if requests && (!st.IsDir() || gs(p, "path") == v.Base) || !requests && p["folder"] != st.IsDir() || ctx.Err() != nil {
		return nil, bad
	}
	for _, k := range []string{"action", "confirm", "volume", "path", "revision", "password", "expires"} {
		req[k] = p[k]
	}
	if named {
		req["username"] = p["username"]
	}
	if requests {
		req["uploadMiB"], req["uploadCount"] = p["uploadMiB"], p["uploadCount"]
	} else {
		req["autoCheck"], req["folder"], req["limit"] = false, p["folder"], p["limit"]
	}
	after, e := links(req)
	if e != nil {
		return nil, e
	}
	result, _ := after["links"].([]M)
	if len(result) != len(rows)+1 {
		return nil, bad
	}
	created := result[len(rows)]
	return M{"ok": true, "id": created["id"], "setup": created["setup"]}, nil
}

func fleetSamePort(actual, supplied any) bool {
	a, ok := nativeInteger(actual, 1024, 65535)
	b, valid := nativeInteger(supplied, 1024, 65535)
	return ok && valid && a == b
}

// Return configuration for one download at a time. Never include a USB path,
// raw URL, service credentials, or the sender's history in a settings reply.
func fleetLinkOptions(ctx context.Context, p M, links func(M) (M, error)) (M, error) {
	bad := E(fleetStale, 409)
	if !linkIDPattern.MatchString(gs(p, "id")) || ctx.Err() != nil {
		return nil, bad
	}
	view, e := links(nil)
	if e != nil {
		return nil, e
	}
	if gs(view, "revision") == "" || p["revision"] != view["revision"] || ctx.Err() != nil {
		return nil, bad
	}
	rows, _ := view["links"].([]M)
	var row M
	for _, r := range rows {
		if p["id"] == r["id"] {
			row = r
			break
		}
	}
	if row == nil {
		return nil, bad
	}
	if fleetInbound(row) {
		return nil, bad
	}
	switch gs(p, "action") {
	case "view":
		if len(p) != 3 {
			return nil, bad
		}
		s := M{"externalCheck": gb(view, "externalCheck")}
		for _, k := range []string{"autoCheck", "speedKiB", "mode", "paused", "proxyAddress", "recipients", "presentation", "transfers", "archiveError"} {
			s[k] = row[k]
		}
		return s, nil
	case "options", "delivery", "recipient", "presentation", "cancel-transfer":
		if p["confirm"] != true {
			return nil, bad
		}
		if _, e = links(p); e != nil {
			return nil, e
		}
		return M{"ok": true}, nil
	}
	return nil, E(fleetDenied, 403)
}
