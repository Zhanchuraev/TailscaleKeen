package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const replicaMax = 64 << 30
const replicaTimeout = 24 * time.Hour

func replicaUntil(days int) int64 {
	if days == 0 {
		return 0
	}
	return time.Now().Unix() + int64(days)*86400
}
func validReplicaUntil(until int64, days int) bool {
	if days == 0 {
		return until == 0
	}
	return until > time.Now().Unix() && until <= replicaUntil(days)+120
}
func replicaHash(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func replicaLongClient(c *http.Client) {
	c.Timeout = replicaTimeout
	if tr, ok := c.Transport.(*http.Transport); ok {
		tr.ResponseHeaderTimeout = replicaTimeout
	}
}
func replicaCommand(ctx context.Context, c *http.Client, rec usbCopyReceipt, secret, action, access, match string, body M, out any) bool {
	method := "GET"
	var src io.Reader
	if body != nil {
		method = "POST"
		src = bytes.NewReader(jsonBytes(body))
	}
	req, e := http.NewRequestWithContext(ctx, method, rec.Base+"/tsk-publish/"+rec.ID, src)
	if e != nil {
		return false
	}
	req.SetBasicAuth("publisher", secret)
	req.Header.Set("X-Replica-Action", action)
	if match != "" {
		req.Header.Set("If-Match", `"`+match+`"`)
		req.Header.Set("X-Replica-Access", replicaHash(access))
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, e := c.Do(req)
	if e != nil {
		return false
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("X-Replica-Protocol") != "2" {
		return false
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, 320<<10))
	return e == nil && len(b) < 320<<10 && json.Unmarshal(b, out) == nil
}
func replicaManifest(ctx context.Context, c *http.Client, r usbCopyReceipt, secret, access, match string) (map[string]bool, bool) {
	var stamps []string
	if !replicaCommand(ctx, c, r, secret, "manifest", access, match, nil, &stamps) || len(stamps) > publicZipLimit {
		return nil, false
	}
	known := map[string]bool{}
	for _, s := range stamps {
		if len(s) != 64 {
			return nil, false
		}
		known[s] = true
	}
	return known, true
}
func (c *folderCopy) deltaSize() bool {
	plan := c.plan
	plan.entries = slices.Clone(c.plan.entries)
	var comments int64
	for i, e := range plan.entries {
		if len(e.stamp) != 64 {
			return false
		}
		comments += 64
		if !e.dir && c.refs[e.stamp] {
			plan.entries[i].size = 0
			comments += 4
		}
	}
	if c.plan.zipSize(c.base)+64*int64(len(plan.entries)) > replicaMax {
		return false
	}
	c.stamped = true
	c.size = plan.zipSize(c.base) + comments
	return c.size > 0 && c.size <= replicaMax
}
func verifyCatalog(ctx context.Context, c *http.Client, r usbCopyReceipt, access string) bool {
	for _, status := range []int{401, 200} {
		req, e := http.NewRequestWithContext(ctx, "HEAD", r.Base+"/tsk-download/"+r.ID+"?browse=1", nil)
		if e != nil {
			return false
		}
		if status == 200 {
			req.SetBasicAuth("file", access)
		}
		res, e := c.Do(req)
		if e != nil {
			return false
		}
		res.Body.Close()
		if res.StatusCode != status || status == 200 && res.Header.Get("X-Replica-Catalog") != "1" {
			return false
		}
	}
	return true
}
func (s *Service) manageReplica(ctx context.Context, file string, rows []usbCopyReceipt, p M) (M, error) {
	invalid, failed := E(fleetNetInvalid), E(storeUnavailable, 502)
	if p["confirm"] != true {
		return nil, invalid
	}
	action, secret := gs(p, "action"), gs(p, "password")
	idx := slices.IndexFunc(rows, func(r usbCopyReceipt) bool {
		return r.ID == p["id"] && !r.CloudPending && r.TrashUntil == 0 && r.Verified
	})
	if action == "sync-now" {
		if len(p) != 3 || idx < 0 || rows[idx].Pending || rows[idx].Next == 0 || !rows[idx].Folder || rows[idx].Sync == "" {
			return nil, invalid
		}
		r := &rows[idx]
		r.State = s.syncOneFolder(ctx, r)
		r.Next = time.Now().Unix() + r.interval()
		if r.State == "ok" {
			r.Last = time.Now().Unix()
		}
		if r.State == "stopped" {
			r.Sync = ""
			r.Next = 0
		}
		if writeJSON(file, rows) != nil || r.State != "ok" {
			return nil, failed
		}
		return M{"ok": true}, nil
	}
	if len(secret) < 32 || len(secret) > 128 {
		return nil, invalid
	}
	rec := usbCopyReceipt{ID: randHex(24)}
	if action == "renew" {
		if idx < 0 || len(p) != 5 {
			return nil, invalid
		}
		rec = rows[idx]
	} else {
		base, e := adminOrigin("headscale", gs(p, "base"))
		if e != nil {
			return nil, invalid
		}
		rec.Base = base
	}
	c, e := adminClient(ctx, rec.Base, net.DefaultResolver.LookupNetIP)
	if e != nil {
		return nil, failed
	}
	defer c.CloseIdleConnections()
	if action == "health" {
		if len(p) != 4 {
			return nil, invalid
		}
		var health struct {
			Version                      string
			Files, Folders, Catalogs     int
			Bytes, MaxBytes, Used, Quota int64
		}
		if !replicaCommand(ctx, c, rec, secret, action, "", "", nil, &health) || health.MaxBytes <= 0 {
			return nil, failed
		}
		return M{"version": health.Version, "files": health.Files, "folders": health.Folders, "catalogs": health.Catalogs, "bytes": health.Bytes, "maxBytes": health.MaxBytes, "used": health.Used, "quota": health.Quota}, nil
	}
	days, ok := nativeInteger(p["days"], 0, 30)
	if !ok {
		return nil, invalid
	}
	var ack struct {
		OK    bool
		Until *int64
	}
	body := M{"days": days}
	var syncKey folderSyncKey
	var access string
	switch action {
	case "renew":
		if rec.Sync != "" {
			text, e := openAdminToken(s.state, rec.scope(), rec.Sync)
			if e != nil || json.Unmarshal([]byte(text), &syncKey) != nil {
				return nil, failed
			}
			syncKey.Publisher = secret
		}
	case "catalog":
		name := strings.TrimSpace(gs(p, "name"))
		var ids []string
		if len(rows) >= 64 || len(p) != 7 || name == "" || strings.IndexFunc(name, unicode.IsControl) >= 0 || strings.ContainsAny(name, "/\\") || utf8.RuneCountInString(name) > 80 || json.Unmarshal(jsonBytes(p["ids"]), &ids) != nil || len(ids) < 2 || len(ids) > 16 {
			return nil, invalid
		}
		for i, id := range ids {
			if slices.Contains(ids[:i], id) || !slices.ContainsFunc(rows, func(x usbCopyReceipt) bool {
				return x.Base == rec.Base && !x.CloudPending && x.TrashUntil == 0 && !x.Pending && x.Folder && x.ID == id && x.Verified
			}) {
				return nil, invalid
			}
		}
		rec.File = name
		rec.Catalog = true
		rec.Until = replicaUntil(days)
		access = randHex(24)
		body["ids"], body["name"], body["access"] = ids, name, replicaHash(access)
		rows = append(rows, rec)
		idx = len(rows) - 1
		if writeJSON(file, rows) != nil {
			return nil, failed
		}
	default:
		return nil, invalid
	}
	// A response can be lost even after the server makes a finite
	// publication permanent. Keep its revocation handle until reconfirmed.
	if action == "renew" {
		rows[idx].Pending = true
		if writeJSON(file, rows) != nil {
			return nil, failed
		}
	}
	if !replicaCommand(ctx, c, rec, secret, action, "", "", body, &ack) || !ack.OK || ack.Until == nil || !validReplicaUntil(*ack.Until, days) {
		return nil, failed
	}
	rec.Pending = false
	rec.Until = *ack.Until
	if action == "catalog" {
		if !verifyCatalog(ctx, c, rec, access) {
			revokeReplica(ctx, c, rec, secret)
			return nil, failed
		}
		rec.Verified = true
	} else if rec.Sync != "" && !s.sealFolder(&rec, syncKey) {
		return nil, failed
	}
	rows[idx] = rec
	if writeJSON(file, rows) != nil {
		if action == "catalog" {
			revokeReplica(ctx, c, rec, secret)
		}
		return nil, failed
	}
	if action == "catalog" {
		return M{"url": rec.Base + "/tsk-download/" + rec.ID + "?browse=1", "login": "file", "password": access, "until": rec.Until}, nil
	}
	return M{"ok": true, "until": rec.Until}, nil
}
