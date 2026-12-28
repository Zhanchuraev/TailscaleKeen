package main

import (
	"context"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
)

// The original mode remains tied to one login and its random nonce.
// The opt-in persistent mode binds the owner and selected file digest.
type usbBrowserUpload struct {
	offset int64
	stream io.ReadCloser
	digest string
}

func usbSavedUploadScope(session *Session, token string, size int64) string {
	return policyRevision(M{"user": session.user, "sha256": token, "size": size, "kind": "browser-upload-v2"})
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
	saved := p["persist"] == true
	if !saved && len(p) != 6 || saved && (session.user == "" || len(p) != 9 || !usbIdentity.MatchString(gs(p, "id")) || !usbIdentity.MatchString(gs(p, "stamp"))) || !ok || !validUSBUpload(session, v, dir, name, token, int64(size)) {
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
	if saved {
		realm = usbSavedUploadScope(session, token, int64(size))
	}
	key := usbCheckpointPath(a.svc.state, session.user, realm, v.ID, dir, name, nil)
	meta := readJSON(key)
	if saved && !usbSavedUploadMatches(v, dir, key, session.user, p, meta) {
		return nil, E("usb_upload_mismatch", 409)
	}
	if len(meta) == 0 {
		return M{"offset": 0}, nil
	}
	offset, ok := nativeInteger(meta["offset"], 0, size-1)
	if !ok || gs(meta, "kind") != "browser" && !saved {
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
	var digest string
	if values := r.Header.Values("X-USB-Persist"); len(values) > 0 {
		if len(values) != 1 || values[0] != "sha256" || session.user == "" {
			return E("usb_invalid")
		}
		realm = usbSavedUploadScope(session, token, total)
		digest = token
	}
	ctx, cancel := context.WithDeadline(ctx, session.expires)
	defer cancel()
	stop := context.AfterFunc(session.lifetime, cancel)
	defer stop()
	job := &usbFetchJob{total: total, received: offset, phase: "running"}
	body := &usbFetchBody{ctx: ctx, job: job, tag: realm, incoming: &usbBrowserUpload{offset, r.Body, digest}}
	return a.usbResumeFile(v, dir, name, session.user, realm, nil, body)
}
