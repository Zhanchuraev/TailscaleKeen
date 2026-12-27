package main

import (
	"context"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
)

// A browser transfer is tied to one login, immutable File object and target.
// A random nonce stays in the live dialog, never in the query, URL or logs.
// After closing it, only explicit removal of the hidden partial is offered.
type usbBrowserUpload struct {
	offset int64
	stream io.ReadCloser
}

func usbUploadScope(session *Session, token string, size int64) string {
	return policyRevision(M{"login": session.publicID, "nonce": token, "size": size, "kind": "browser-upload-v1"})
}

func validUSBUpload(session *Session, v usbVolume, dir, name, token string, size int64) bool {
	return session.publicID != "" && session.lifetime != nil && session.lifetime.Err() == nil && usbIdentity.MatchString(token) &&
		size > 0 && size <= dropMax && usbComponent(name) && dropName(name) && v.allows(dir) && v.allows(path.Join(dir, name))
}

func (a *App) uploadOffset(session *Session, v usbVolume, p M) (M, error) {
	dir, name, token := gs(p, "path"), gs(p, "name"), gs(p, "token")
	size, ok := nativeInteger(p["size"], 1, int(dropMax))
	if len(p) != 6 || !ok || !validUSBUpload(session, v, dir, name, token, int64(size)) {
		return nil, E("usb_invalid")
	}
	if a.svc.dropSaving.Load() {
		return nil, E(dropUSBBusy, 429)
	}
	if file, e := v.open(path.Join(dir, name)); e == nil {
		file.Close()
		return nil, E("usb_exists", 409)
	}
	realm := usbUploadScope(session, token, int64(size))
	key := usbCheckpointPath(a.svc.state, session.user, realm, v.ID, dir, name, nil)
	meta := readJSON(key)
	if len(meta) == 0 {
		return M{"offset": 0}, nil
	}
	offset, ok := nativeInteger(meta["offset"], 0, size-1)
	if !ok || gs(meta, "kind") != "browser" {
		return nil, E("usb_checkpoint", 409)
	}
	return M{"offset": offset}, nil
}

func (a *App) uploadChunk(ctx context.Context, r *http.Request, v usbVolume, p M, session *Session) error {
	dir, name := gs(p, "path"), gs(p, "name")
	token := r.Header.Get("X-USB-Transfer")
	offset, e := strconv.ParseInt(r.Header.Get("X-USB-Offset"), 10, 64)
	total, err := strconv.ParseInt(gs(p, "size"), 10, 64)
	mt, _, me := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if len(p) != 4 || e != nil || err != nil || me != nil || mt != "application/octet-stream" || len(r.Header.Values("X-USB-Transfer")) != 1 || len(r.Header.Values("X-USB-Offset")) != 1 ||
		!validUSBUpload(session, v, dir, name, token, total) || offset < 0 || offset >= total || r.ContentLength != total-offset {
		return E("usb_invalid")
	}
	realm := usbUploadScope(session, token, total)
	ctx, cancel := context.WithDeadline(ctx, session.expires)
	defer cancel()
	stop := context.AfterFunc(session.lifetime, cancel)
	defer stop()
	job := &usbFetchJob{total: total, received: offset, phase: "running"}
	body := &usbFetchBody{ctx: ctx, job: job, tag: realm, incoming: &usbBrowserUpload{offset, r.Body}}
	return a.usbResumeFile(v, dir, name, session.user, realm, nil, body)
}
