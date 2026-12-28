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
	ID       string `json:"id"`
	Base     string `json:"base"`
	File     string `json:"file"`
	Until    int64  `json:"until"`
	Verified bool   `json:"verified"`
}

var replicaPattern = regexp.MustCompile("^[0-9a-f]{48}$")

func replicaAllowed(l publicLink) bool {
	if l.Folder || l.UploadMiB != 0 || l.Paused || l.Limit != 0 || l.Expires != 0 || l.SpeedKiB != 0 || l.Primary.SpeedKiB != 0 || l.Primary.Limit != 0 || l.Size <= 0 || l.Size > 8<<30 {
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
	invalid, failed := E(fleetNetInvalid), E(storeUnavailable, 502)
	file := filepath.Join(s.state, "usb-replicas.json")
	rows := []usbCopyReceipt{}
	if b, err := os.ReadFile(file); !os.IsNotExist(err) {
		if err != nil || len(b) > 128<<10 || json.Unmarshal(b, &rows) != nil || len(rows) > 64 {
			return nil, E(fleetStale, 409)
		}
	}
	action := gs(p, "action")
	now := time.Now().Unix()
	valid := rows[:0]
	for _, r := range rows {
		origin, e := adminOrigin("headscale", r.Base)
		if e != nil || origin != r.Base || !replicaPattern.MatchString(r.ID) || r.Until <= 0 {
			return nil, E(fleetStale, 409)
		}
		// Expired copies must not exhaust the 64 slots. An unconfirmed
		// upload may have completed later (the server starts expiry after
		// receiving all bytes). Keep its deletion handle for a grace period.
		// An explicit delete may still target any saved receipt.
		if action == "delete" || r.Until > now || !r.Verified && r.Until > now-7200 {
			valid = append(valid, r)
		}
	}
	rows = valid
	if action == "view" && len(p) == 1 {
		return M{"copies": rows}, nil
	}
	secret := gs(p, "password")
	if p["confirm"] != true || len(secret) < 32 || len(secret) > 128 || action != "delete" && action != "create" {
		return nil, invalid
	}
	ctx, stop, e := s.usbSubscribe(parent)
	if e != nil {
		return nil, e
	}
	defer stop()
	var rec usbCopyReceipt
	index := -1
	var link publicLink
	var f *os.File
	var days int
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
		n, ok := nativeInteger(p["days"], 1, 30)
		origin, e := adminOrigin("headscale", gs(p, "base"))
		if !ok || len(p) != 7 || e != nil || len(rows) >= 64 {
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
		if !replicaAllowed(link) {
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
		rec = usbCopyReceipt{Base: origin, File: filepath.Base(link.Path), ID: randHex(24), Until: time.Now().Unix() + int64(days)*86400}
	}
	client, e := adminClient(ctx, rec.Base, net.DefaultResolver.LookupNetIP)
	if e != nil {
		return nil, failed
	}
	client.Timeout = dropTimeout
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
	if !replicateFile(ctx, client, &rec, f, link.Size, days, secret, access) {
		return nil, failed
	}
	// Only roll back a PUT acknowledged and verified by this operation.
	// Keep the durable handle on any failure to confirm the DELETE.
	rollback := func() {
		if revokeReplica(ctx, client, rec, secret) {
			_ = writeJSON(file, rows[:len(rows)-1])
		}
	}
	if !replicaSourceCurrent(link, f) {
		rollback()
		return nil, E(fleetStale, 409)
	}
	current, e := s.readLinks()
	if e != nil || current.revision() != p["revision"] || ctx.Err() != nil {
		rollback()
		return nil, E(fleetStale, 409)
	}
	rows[len(rows)-1] = rec
	if writeJSON(file, rows) != nil {
		rollback()
		return nil, failed
	}
	return M{"url": rec.Base + "/tsk-download/" + rec.ID, "login": "file", "password": access, "until": rec.Until}, nil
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
	h := sha256.New()
	sum := sha256.Sum256([]byte(access))
	req, e := http.NewRequestWithContext(ctx, "PUT", rec.Base+"/tsk-publish/"+rec.ID, io.TeeReader(src, h))
	if e != nil {
		return false
	}
	req.ContentLength = size
	req.SetBasicAuth("publisher", secret)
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
		if !verified {
			revokeReplica(ctx, client, *rec, secret)
		}
	}()
	until, e := strconv.ParseInt(resp.Header.Get("X-Replica-Until"), 10, 64)
	if e != nil || until <= time.Now().Unix() || until > time.Now().Unix()+int64(days)*86400+120 {
		return false
	}
	digest := hex.EncodeToString(h.Sum(nil))
	if resp.Header.Get("X-Replica-Digest") != digest {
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
	rec.Verified = true
	rec.Until = until
	return true
}
