package main

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"tailscalekeen/internal/drive"
	"time"
)

type driveProfile struct{ Base, Sealed string }

func (s *Service) driveFile() string { return filepath.Join(s.state, "usb-private-drive.json") }
func (s *Service) driveProfile() driveProfile {
	var d driveProfile
	b, e := os.ReadFile(s.driveFile())
	if e != nil || len(b) > 4096 || json.Unmarshal(b, &d) != nil || d.Sealed == "" {
		return driveProfile{}
	}
	if o, e := adminOrigin("headscale", d.Base); e != nil || o != d.Base {
		return driveProfile{}
	}
	return d
}
func (d driveProfile) scope() []byte { return []byte("tsk-private-drive:v1:" + d.Base) }
func (s *Service) drivePassword(base string) (string, error) {
	d := s.driveProfile()
	if d.Base == "" || d.Base != base {
		return "", E(fleetStale, 409)
	}
	password, e := openAdminToken(s.state, d.scope(), d.Sealed)
	if e != nil || len(password) < 32 || len(password) > 128 {
		return "", E(storeUnavailable, 502)
	}
	return password, nil
}

// The browser references an origin, never an arbitrary destination. Bind
// receipt operations to the recorded server even if the form is stale.
func (s *Service) withDrivePassword(p M, rows []usbCopyReceipt) (M, error) {
	base, ok := p["saved"].(string)
	if !ok || base == "" || p["password"] != nil {
		return nil, E(fleetNetInvalid)
	}
	switch p["action"] {
	case "health", "create", "folder", "catalog":
		if p["base"] != base {
			return nil, E(fleetDenied, 403)
		}
	case "renew", "delete", "cloud":
		if !slices.ContainsFunc(rows, func(r usbCopyReceipt) bool { return r.ID == p["id"] && r.Base == base }) {
			return nil, E(fleetDenied, 403)
		}
	default:
		return nil, E(fleetNetInvalid)
	}
	secret, e := s.drivePassword(base)
	if e != nil {
		return nil, e
	}
	copy := M{}
	for k, v := range p {
		if k != "saved" {
			copy[k] = v
		}
	}
	copy["password"] = secret
	return copy, nil
}
func driveList(ctx context.Context, c *http.Client, base, secret string, params M) (drive.View, bool) {
	var out drive.View
	ok := replicaCommand(ctx, c, usbCopyReceipt{Base: base, ID: randHex(24)}, secret, "drive", "", "", params, &out)
	return out, ok && out.Valid()
}
func (s *Service) driveOperation(ctx context.Context, p M) (M, error) {
	invalid, failed := E(fleetNetInvalid), E(storeUnavailable, 502)
	base, e := adminOrigin("headscale", gs(p, "base"))
	if e != nil || p["confirm"] != true {
		return nil, invalid
	}
	if p["action"] == "forget" {
		if len(p) != 3 || s.driveProfile().Base != base {
			return nil, E(fleetStale, 409)
		}
		if os.Remove(s.driveFile()) != nil {
			return nil, failed
		}
		return M{"ok": true}, nil
	}
	saving := p["action"] == "remember"
	cmd := M{"op": "list"}
	var secret string
	if saving {
		secret = gs(p, "password")
		if len(p) != 5 || len(secret) < 32 || len(secret) > 128 || p["previous"] != s.driveProfile().Base {
			return nil, invalid
		}
	} else {
		secret, e = s.drivePassword(base)
		if e != nil {
			return nil, e
		}
		switch gs(p, "op") {
		case "list":
			if len(p) != 4 {
				return nil, invalid
			}
		case "mkdir", "edit", "remove":
			if len(p) != 8 || !drive.ID(gs(p, "rev")) {
				return nil, invalid
			}
			cmd = M{"op": p["op"], "rev": p["rev"], "id": gs(p, "id"), "parent": gs(p, "parent"), "name": gs(p, "name")}
		default:
			return nil, invalid
		}
	}
	c, e := adminClient(ctx, base, net.DefaultResolver.LookupNetIP)
	if e != nil {
		return nil, failed
	}
	defer c.CloseIdleConnections()
	out, ok := driveList(ctx, c, base, secret, cmd)
	if !ok {
		return nil, failed
	}
	if saving {
		d := driveProfile{Base: base}
		d.Sealed, e = sealAdminToken(s.state, d.scope(), secret)
		if e != nil || writeJSON(s.driveFile(), d) != nil {
			return nil, failed
		}
	}
	return M{"base": base, "drive": out}, nil
}

// Uploads stream straight to the pinned HTTPS publisher. Downloads use
// owner authentication and an opaque ID plus index revision, never a secret URL.
func (a *App) servePrivateDrive(w http.ResponseWriter, r *http.Request) {
	fail := func(e error) { a.write(w, r, errReply(e, "usb_invalid")) }
	put := r.Method == "POST"
	_, ses, e := a.require(r, put)
	if e != nil {
		fail(e)
		return
	}
	if ses.role != "owner" || r.URL.RawPath != "" || r.Header.Get("Content-Encoding") != "" || !put && r.Method != "GET" {
		fail(E(fleetDenied, 403))
		return
	}
	s := a.svc
	if a.stopping.Load() || s.updateActive() || !s.hub.mirror.TryLock() {
		fail(E(fleetBusy, 409))
		return
	}
	defer s.hub.mirror.Unlock()
	deadline := time.Now().Add(replicaTimeout)
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(deadline)
	ctx, cancel := context.WithDeadline(r.Context(), deadline)
	defer cancel()
	d := s.driveProfile()
	var body io.Reader
	var rev, id, parent, name string
	method, op := "GET", "drive-get"
	if put {
		method, op = "PUT", "drive-put"
		rev = r.Header.Get("X-Drive-Rev")
		parent = r.Header.Get("X-Drive-Parent")
		name, e = url.PathUnescape(r.Header.Get("X-Drive-Name"))
		if r.URL.RawQuery != "" || e != nil || r.Header.Get("X-Drive-Origin") != d.Base || !drive.Name(name) || parent != "" && !drive.ID(parent) || r.ContentLength < 0 || r.ContentLength > 64<<30 {
			fail(E(fleetNetInvalid))
			return
		}
		_ = rc.SetReadDeadline(deadline)
		if r.ContentLength > 0 {
			body = r.Body
		}
	} else {
		q := r.URL.Query()
		rev = q.Get("rev")
		id = q.Get("drive")
		if len(q) != 2 || !drive.ID(id) {
			fail(E(fleetNetInvalid))
			return
		}
	}
	if !drive.ID(rev) {
		fail(E(fleetNetInvalid))
		return
	}
	secret, e := s.drivePassword(d.Base)
	if e != nil {
		fail(e)
		return
	}
	failed := E(storeUnavailable, 502)
	c, e := adminClient(ctx, d.Base, net.DefaultResolver.LookupNetIP)
	if e != nil {
		fail(failed)
		return
	}
	defer c.CloseIdleConnections()
	var file drive.Entry
	if !put {
		out, ok := driveList(ctx, c, d.Base, secret, M{"op": "list"})
		if !ok || out.Revision != rev {
			fail(E(fleetStale, 409))
			return
		}
		for _, it := range out.Items {
			if it.ID == id && !it.Folder {
				file = it
			}
		}
		if file.ID == "" {
			fail(E(fleetStale, 409))
			return
		}
	}
	replicaLongClient(c)
	req, e := http.NewRequestWithContext(ctx, method, d.Base+"/tsk-publish/"+randHex(24), body)
	if e != nil {
		fail(failed)
		return
	}
	req.SetBasicAuth("publisher", secret)
	req.Header.Set("X-Replica-Action", op)
	req.Header.Set("X-Drive-Rev", rev)
	if put {
		req.ContentLength = r.ContentLength
		req.Header.Set("X-Drive-Parent", parent)
		req.Header.Set("X-Drive-Name", url.PathEscape(name))
	} else {
		req.Header.Set("X-Drive-Id", id)
	}
	res, e := c.Do(req)
	if e != nil {
		fail(failed)
		return
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("X-Replica-Protocol") != "2" {
		fail(failed)
		return
	}
	if put {
		var view drive.View
		b, e := io.ReadAll(io.LimitReader(res.Body, 320<<10))
		if e != nil || len(b) >= 320<<10 || json.Unmarshal(b, &view) != nil || !view.Valid() || view.Revision == rev || !slices.ContainsFunc(view.Items, func(it drive.Entry) bool {
			return !it.Folder && it.Parent == parent && it.Name == name && it.Size == r.ContentLength
		}) {
			fail(failed)
			return
		}
		a.accessAudit(ses, clientIP(r), r.URL.Path, M{"action": "drive-put"}, 200)
		a.write(w, r, jsonReply(200, M{"drive": view, "base": d.Base}))
		return
	}
	if res.ContentLength != file.Size || res.Header.Get("Content-Encoding") != "" {
		fail(failed)
		return
	}
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "private, no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Length", strconv.FormatInt(file.Size, 10))
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.Name}))
	_, _ = io.CopyN(w, res.Body, file.Size)
}
