package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"
)

type usbCopyReceipt struct {
	CloudPending bool   `json:"cloudPending,omitempty"`
	Minutes      int    `json:"minutes,omitempty"`
	TrashUntil   int64  `json:"trashUntil,omitempty"`
	Pending      bool   `json:"pending,omitempty"`
	Catalog      bool   `json:"catalog,omitempty"`
	Delta        bool   `json:"delta,omitempty"`
	Folder       bool   `json:"folder,omitempty"`
	Sync         string `json:"sealed,omitempty"`
	Next         int64  `json:"next,omitempty"`
	Last         int64  `json:"last,omitempty"`
	State        string `json:"state,omitempty"`
	ID           string `json:"id"`
	Base         string `json:"base"`
	File         string `json:"file"`
	Until        int64  `json:"until"`
	Verified     bool   `json:"verified"`
}

func (r *usbCopyReceipt) UnmarshalJSON(b []byte) error {
	type plain usbCopyReceipt
	var fields struct {
		Until *int64 `json:"until"`
	}
	if e := json.Unmarshal(b, &fields); e != nil || fields.Until == nil {
		return io.ErrUnexpectedEOF
	}
	return json.Unmarshal(b, (*plain)(r))
}

var replicaPattern = regexp.MustCompile("^[0-9a-f]{48}$")

func replicaAllowed(l publicLink) bool {
	if l.Folder || l.UploadMiB != 0 || l.Paused || l.Limit != 0 || l.Expires != 0 || l.SpeedKiB != 0 || l.Primary.SpeedKiB != 0 || l.Primary.Limit != 0 || l.Size <= 0 || l.Size > replicaMax {
		return false
	}
	for _, u := range l.Guests {
		if u.Name != "" {
			return false
		}
	}
	return true
}
func (s *Service) usbReplica(parent context.Context, p M) (M, error) {
	if !s.hub.mirror.TryLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.hub.mirror.Unlock()

	return s.replicaOperation(parent, p, false)
}
func (s *Service) replicaOperation(parent context.Context, p M, schedule bool) (M, error) {
	invalid, failed := E(fleetNetInvalid), E(storeUnavailable, 502)
	file := filepath.Join(s.state, "usb-replicas.json")
	rows := []usbCopyReceipt{}
	if b, err := os.ReadFile(file); !os.IsNotExist(err) {
		if err != nil || len(b) > 256<<10 || json.Unmarshal(b, &rows) != nil || len(rows) > 64 {
			return nil, E(fleetStale, 409)
		}
	}
	action := gs(p, "action")
	now := time.Now().Unix()
	valid := rows[:0]
	for _, r := range rows {
		origin, e := adminOrigin("headscale", r.Base)
		if e != nil || origin != r.Base || !replicaPattern.MatchString(r.ID) || r.Until < 0 {
			return nil, E(fleetStale, 409)
		}
		// Expired copies must not exhaust the 64 slots. An unconfirmed
		// upload may have completed later (the server starts expiry after
		// receiving all bytes). Keep its deletion handle for a grace period.
		// An explicit delete may still target any saved receipt.
		if !r.CloudPending && r.TrashUntil != 0 && r.TrashUntil <= now && action != "delete" {
			continue
		}
		if action == "delete" || r.Pending || r.Until == 0 || r.Until > now || !r.Verified && r.Until > now-int64(replicaTimeout/time.Second)-7200 {
			valid = append(valid, r)
		}
	}
	if schedule && len(valid) != len(rows) {
		if e := writeJSON(file, valid); e != nil {
			return nil, failed
		}
	}
	rows = valid
	if schedule {
		return nil, s.runFolderSync(parent, file, rows, now)
	}
	if action == "remember" || action == "forget" || action == "drive" {
		return s.driveOperation(parent, p)
	}
	if _, ok := p["saved"]; ok {
		var e error
		p, e = s.withDrivePassword(p, rows)
		if e != nil {
			return nil, e
		}
	}
	if action == "unsync" && len(p) == 3 && p["confirm"] == true {
		for i, r := range rows {
			if p["id"] == r.ID && r.Folder && r.Next != 0 {
				rows[i].Sync, rows[i].Next, rows[i].State = "", 0, "stopped"
				if writeJSON(file, rows) != nil {
					return nil, failed
				}
				return M{"ok": true}, nil
			}
		}
		return nil, invalid
	}
	if action == "view" && len(p) == 1 {
		for i := range rows {
			rows[i].Sync = ""
		}
		return M{"copies": rows, "base": s.driveProfile().Base}, nil
	}
	switch action {
	case "schedule", "cloud":
		return s.cloudSettings(parent, file, rows, p)
	case "health", "catalog", "renew", "sync-now":
		return s.manageReplica(parent, file, rows, p)
	}
	secret := gs(p, "password")
	if p["confirm"] != true || len(secret) < 32 || len(secret) > 128 || action != "delete" && action != "create" && action != "folder" {
		return nil, invalid
	}
	ctx, stop, e := s.usbSubscribeFor(parent, replicaTimeout)
	if e != nil {
		return nil, e
	}
	defer stop()
	var rec usbCopyReceipt
	index := -1
	var link publicLink
	var f *os.File
	var days int
	var folder *folderCopy
	auto, hasAuto := p["sync"].(bool)
	if action == "delete" {
		if len(p) != 4 {
			return nil, invalid
		}
		for i, r := range rows {
			if r.ID == p["id"] {
				index = i
				rec = r
			}
		}
		if index < 0 {
			return nil, invalid
		}
	} else {
		n, ok := nativeInteger(p["days"], 0, 30)
		origin, e := adminOrigin("headscale", gs(p, "base"))
		if !ok || (action == "folder" && (!hasAuto || len(p) != 8)) || (action != "folder" && len(p) != 7) || e != nil || len(rows) >= 64 {
			return nil, invalid
		}
		days = n
		cfg, e := s.readLinks()
		if e != nil || cfg.revision() != gs(p, "revision") {
			return nil, E(fleetStale, 409)
		}
		for _, l := range cfg.Links {
			if p["id"] == l.ID {
				link = l
			}
		}
		if (action == "folder" && !replicaFolderAllowed(link)) || (action != "folder" && !replicaAllowed(link)) {
			return nil, E("replica_restricted", 409)
		}
		disks, e := usbDisks()
		if e != nil {
			return nil, failed
		}
		f, e = link.open(disks)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		rec = usbCopyReceipt{Base: origin, File: filepath.Base(link.Path), ID: randHex(24), Until: replicaUntil(days)}
		if action == "folder" {
			folder, e = s.folderPlan(ctx, link, disks)
			if e != nil {
				return nil, e
			}
			rec.Folder = true
			rec.Delta = auto
			rec.File += ".zip"
		}
	}
	client, e := adminClient(ctx, rec.Base, net.DefaultResolver.LookupNetIP)
	if e != nil {
		return nil, failed
	}
	replicaLongClient(client)
	defer client.CloseIdleConnections()
	if action == "delete" {
		if !revokeReplica(ctx, client, rec, secret) {
			return nil, failed
		}
		rows = append(rows[:index], rows[index+1:]...)
		if writeJSON(file, rows) != nil {
			return nil, failed
		}
		return M{"ok": true}, nil
	}
	// No upload without a durable deletion handle, even after a power cut.
	rows = append(rows, rec)
	if writeJSON(file, rows) != nil {
		return nil, failed
	}
	access := randHex(24)
	var sent bool
	if folder != nil {
		sent = folder.send(ctx, client, &rec, days, secret, access, "")
	} else {
		sent = replicateFile(ctx, client, &rec, f, link.Size, days, secret, access)
	}
	if !sent {
		return nil, failed
	}
	// Only roll back a PUT acknowledged and verified by this operation.
	// Keep the durable handle on any failure to confirm the DELETE.
	rollback := func() {
		if revokeReplica(ctx, client, rec, secret) {
			_ = writeJSON(file, rows[:len(rows)-1])
		}
	}
	if folder == nil && !replicaSourceCurrent(link, f) {
		rollback()
		return nil, E(fleetStale, 409)
	}
	current, e := s.readLinks()
	if e != nil || current.revision() != p["revision"] || ctx.Err() != nil {
		rollback()
		return nil, E(fleetStale, 409)
	}
	if folder != nil && auto {
		rec.Last = time.Now().Unix()
		rec.Next = rec.Last + 3600
		rec.State = "ok"
		auth := folderSyncKey{Publisher: secret, Access: access, Link: link.ID, Revision: folderBinding(link), Manifest: folder.manifest, Digest: folder.digest}
		if !s.sealFolder(&rec, auth) {
			rollback()
			return nil, failed
		}
	}
	rows[len(rows)-1] = rec
	if writeJSON(file, rows) != nil {
		rollback()
		return nil, failed
	}
	url := rec.Base + "/tsk-download/" + rec.ID
	if rec.Folder {
		url += "?browse=1"
	}
	return M{"url": url, "login": "file", "password": access, "until": rec.Until}, nil
}

// Reopening by name catches atomic replacement, removal and USB remounts.
// Stat on the pinned upload descriptor alone would still see the old file.
func replicaSourceCurrent(link publicLink, f *os.File) bool {
	info, e := f.Stat()
	if e != nil || info.ModTime().UnixNano() != link.Modified || info.Size() != link.Size {
		return false
	}
	disks, e := usbDisks()
	if e != nil {
		return false
	}
	now, e := link.open(disks)
	if e != nil {
		return false
	}
	defer now.Close()
	st, e := now.Stat()
	return e == nil && os.SameFile(info, st)
}

func revokeReplica(ctx context.Context, client *http.Client, rec usbCopyReceipt, secret string) bool {
	req, e := http.NewRequestWithContext(ctx, "DELETE", rec.Base+"/tsk-publish/"+rec.ID, nil)
	if e != nil {
		return false
	}
	req.SetBasicAuth("publisher", secret)
	resp, e := client.Do(req)
	if e != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == 204
}

func replicateFile(ctx context.Context, client *http.Client, rec *usbCopyReceipt, src io.Reader, size int64, days int, secret, access string) (verified bool) {
	return sendCopy(ctx, client, rec, src, size, days, secret, access, "", nil)
}
func sendCopy(ctx context.Context, client *http.Client, rec *usbCopyReceipt, src io.Reader, size int64, days int, secret, access, match string, output *string) (verified bool) {
	h := sha256.New()
	sum := sha256.Sum256([]byte(access))
	req, e := http.NewRequestWithContext(ctx, "PUT", rec.Base+"/tsk-publish/"+rec.ID, io.TeeReader(src, h))
	if e != nil {
		return false
	}
	req.Header.Set("X-Replica-Protocol", "2")
	if rec.Delta && match != "" {
		req.Method = "POST"
		req.Header.Set("X-Replica-Delta", "1")
		req.Header.Set("X-Replica-Action", "delta")
	}
	req.ContentLength = size
	req.SetBasicAuth("publisher", secret)
	if rec.Folder {
		req.Header.Set("X-Replica-Folder", "1")
		if match != "" {
			req.Header.Set("If-Match", `"`+match+`"`)
		}
	}
	req.Header.Set("X-Replica-Days", strconv.Itoa(days))
	req.Header.Set("X-Replica-Name", url.PathEscape(rec.File))
	req.Header.Set("X-Replica-Access", hex.EncodeToString(sum[:]))
	resp, e := client.Do(req)
	if e != nil {
		return false
	}
	resp.Body.Close()
	if resp.StatusCode != 201 {
		return false
	}
	// A receipt alone is not protection if a reverse proxy accidentally
	// serves the object without a password. Revoke a confirmed PUT on
	// any verification failure. Keep the deletion handle for a retry.
	defer func() {
		if !verified && match == "" {
			revokeReplica(ctx, client, *rec, secret)
		}
	}()
	until, e := strconv.ParseInt(resp.Header.Get("X-Replica-Until"), 10, 64)
	if e != nil || match != "" && until != rec.Until || rec.Folder && resp.Header.Get("X-Replica-Folder") != "1" || match == "" && !validReplicaUntil(until, days) || until != 0 && until <= time.Now().Unix() {
		return false
	}
	digest := hex.EncodeToString(h.Sum(nil))
	if rec.Delta && match != "" {
		if resp.Header.Get("X-Replica-Transfer") != digest {
			return false
		}
		digest = resp.Header.Get("X-Replica-Digest")
		size, e = strconv.ParseInt(resp.Header.Get("X-Replica-Size"), 10, 64)
		if e != nil || size <= 0 || size > replicaMax || len(digest) != 64 {
			return false
		}
	} else if resp.Header.Get("X-Replica-Digest") != digest {
		return false
	}
	check, e := http.NewRequestWithContext(ctx, "HEAD", rec.Base+"/tsk-download/"+rec.ID, nil)
	if e != nil {
		return false
	}
	verify, e := client.Do(check)
	if e != nil {
		return false
	}
	verify.Body.Close()
	if verify.StatusCode != 401 {
		return false
	}
	check.SetBasicAuth("file", access)
	verify, e = client.Do(check)
	if e != nil {
		return false
	}
	verify.Body.Close()
	if verify.StatusCode != 200 || verify.ContentLength != size || verify.Header.Get("ETag") != "\""+digest+"\"" {
		return false
	}
	if rec.Folder {
		if verify.Header.Get("X-Replica-Folder") != "1" {
			return false
		}
		// A proxy that drops query strings would return the ZIP instead of a catalog.
		check.URL.RawQuery = "browse=1"
		check.Header.Del("Authorization")
		for _, status := range []int{401, 200} {
			if status == 200 {
				check.SetBasicAuth("file", access)
			}
			page, err := client.Do(check)
			if err != nil {
				return false
			}
			page.Body.Close()
			if page.StatusCode != status || status == 200 && page.Header.Get("Content-Type") != "text/html; charset=utf-8" {
				return false
			}
		}
	}
	if output != nil {
		*output = digest
	}
	rec.Verified = true
	rec.Until = until
	return true
}
