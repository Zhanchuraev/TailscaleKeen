package main

import (
	"context"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

// Listing, uploading and sending never use host paths supplied by the
// browser. Downloads default to an attachment and require an exact file stamp.
func (a *App) serveUSBManager(w http.ResponseWriter, r *http.Request, disks func() ([]usbVolume, error)) {
	fail := func(err error) { a.write(w, r, errReply(err, "usb_invalid")) }
	op := r.URL.Path
	download := op == "/api/usb-download"
	if download && r.Method != http.MethodGet && r.Method != http.MethodHead || !download && r.Method != http.MethodPost {
		fail(E("Метод не поддерживается", 405))
		return
	}
	_, session, authErr := a.require(r, !download)
	if authErr != nil {
		fail(authErr)
		return
	}
	if a.stopping.Load() || a.svc.updateActive() {
		fail(E("Дождитесь завершения обновления панели.", 503))
		return
	}
	if r.Header.Get("Content-Encoding") != "" || r.URL.RawPath != "" {
		fail(E("usb_invalid"))
		return
	}
	rc := http.NewResponseController(w)
	ctx, cancel := context.WithTimeout(r.Context(), dropTimeout)
	defer cancel()
	var err error
	var p M
	if op == "/api/usb-manager" {
		if r.URL.RawQuery != "" || r.ContentLength > 32<<10 {
			fail(E("usb_invalid"))
			return
		}
		p, err = a.readBody(r)
		if err != nil {
			fail(err)
			return
		}
		if strings.HasPrefix(gs(p, "action"), "queue-") || strings.HasPrefix(gs(p, "action"), "mirror-") || p["save_queue"] != nil {
			if session.role != "owner" {
				fail(E("Недостаточно прав", 403))
				return
			}
			_ = rc.SetWriteDeadline(time.Now().Add(dropTimeout))
			vols, e := disks()
			if e != nil && gs(p, "action") != "queue-list" && gs(p, "action") != "queue-forget" {
				fail(e)
				return
			}
			var data M
			if strings.HasPrefix(gs(p, "action"), "mirror-") {
				data, e = a.usbMirrorAction(ctx, session, p, vols)
			} else {
				data, e = a.usbQueueAction(session, p, vols)
			}
			if e != nil {
				fail(e)
				return
			}
			a.write(w, r, jsonReply(200, data))
			return
		}
		if strings.HasPrefix(gs(p, "action"), "plan-") {
			if session.role != "owner" {
				fail(E("Недостаточно прав", 403))
				return
			}
			short, stop := context.WithTimeout(ctx, 40*time.Second)
			defer stop()
			result, e := a.usbPlanAction(short, session, p, disks)
			if e != nil {
				fail(e)
				return
			}
			a.write(w, r, jsonReply(200, result))
			return
		}
		if strings.HasPrefix(gs(p, "action"), "fetch-") {
			result, e := a.usbFetch.state(session.publicID, p, session)
			if e != nil {
				fail(e)
				return
			}
			a.write(w, r, jsonReply(200, result))
			return
		}
	} else {
		if len(r.URL.RawQuery) > 8192 {
			fail(E("usb_invalid"))
			return
		}
		q, e := url.ParseQuery(r.URL.RawQuery)
		if e != nil {
			fail(E("usb_invalid"))
			return
		}
		p = M{}
		for k, values := range q {
			if len(values) != 1 {
				fail(E("usb_invalid"))
				return
			}
			p[k] = values[0]
		}
	}
	volumes, err := disks()
	if err != nil {
		fail(err)
		return
	}
	if op == "/api/usb-manager" && gs(p, "action") == "list" {
		select {
		case a.files.listings <- struct{}{}:
			defer func() { <-a.files.listings }()
		default:
			fail(E("Подождите завершения текущей передачи.", 429))
			return
		}
		delete(p, "action")
		data, e := usbManagerList(volumes, p)
		if e != nil {
			fail(e)
			return
		}
		if view, _ := a.usbFetch.state(session.publicID, nil, session); view != nil {
			data["fetch"] = view
		}
		a.write(w, r, jsonReply(200, data))
		return
	}
	id := gs(p, "volume")
	file, present := p["path"].(string)
	if !present || !usbIdentity.MatchString(id) {
		fail(E("usb_invalid"))
		return
	}
	v, e := usbFind(volumes, id)
	if e != nil {
		fail(e)
		return
	}
	if !v.allows(file) {
		fail(E("usb_invalid"))
		return
	}
	if download {
		preview := len(p) == 4 && gs(p, "preview") == "1"
		if !preview && len(p) != 3 || r.ContentLength != 0 || len(r.Header.Values("Range")) > 1 || strings.Contains(r.Header.Get("Range"), ",") {
			fail(E("usb_invalid"))
			return
		}
		select {
		case a.files.downloads <- struct{}{}:
			defer func() { <-a.files.downloads }()
		default:
			fail(E("Подождите завершения текущей передачи.", 429))
			return
		}
		stamp := gs(p, "stamp")
		f, st, e := v.managerOpen(file, stamp)
		if e != nil {
			fail(e)
			return
		}
		defer f.Close()
		if !st.Mode().IsRegular() {
			fail(E("usb_invalid"))
			return
		}
		_ = rc.SetWriteDeadline(time.Now().Add(dropTimeout))
		h := w.Header()
		securityHeaders(h)
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Security-Policy", "default-src 'none'; sandbox; frame-ancestors 'none'")
		if preview {
			serveUSBPreview(w, r, f, file, st)
			return
		}
		h.Set("Content-Type", "application/octet-stream")
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(file)}))
		h.Set("ETag", "\""+stamp+"\"")
		http.ServeContent(w, r, path.Base(file), st.ModTime(), f)
		return
	}
	if op == "/api/usb-manager" && (gs(p, "action") == "copy-batch" || gs(p, "action") == "resume-partial" || gs(p, "action") == "fetch" || gs(p, "action") == "archive" || gs(p, "action") == "extract" || gs(p, "action") == "restore-tskf") {
		var result M
		var e error
		switch gs(p, "action") {
		case "restore-tskf":
			result, e = a.startUSBImport(session, v, p)
		case "copy-batch":
			result, e = a.startUSBBatch(session, v, p)
		case "resume-partial":
			result, e = a.resumeUSBPartial(session, v, p)
		case "fetch":
			result, e = a.startUSBFetch(session, v, p)
		default:
			result, e = a.startUSBArchive(session, v, p)
		}
		if e != nil {
			fail(e)
			return
		}
		a.write(w, r, jsonReply(200, result))
		return
	}
	if !a.svc.profileGate.TryRLock() {
		fail(E(profileBusy, 409))
		return
	}
	defer a.svc.profileGate.RUnlock()
	deadline := time.Now().Add(dropTimeout)
	_ = rc.SetWriteDeadline(deadline)
	switch op {
	case "/api/usb-upload":
		_ = rc.SetReadDeadline(deadline)
		if len(r.Header.Values("X-USB-Transfer")) > 0 || len(r.Header.Values("X-USB-Offset")) > 0 || len(r.Header.Values("X-USB-Persist")) > 0 {
			err = a.uploadChunk(ctx, r, v, p, session)
		} else {
			err = a.uploadUSB(ctx, r, v, p)
		}
	case "/api/usb-manager":
		switch gs(p, "action") {
		case "upload-state":
			result, e := a.uploadOffset(session, v, p)
			if e != nil {
				fail(e)
				return
			}
			a.write(w, r, jsonReply(200, result))
			return
		case "space":
			if len(p) != 3 {
				fail(E("usb_invalid"))
				return
			}
			select {
			case a.files.listings <- struct{}{}:
				defer func() { <-a.files.listings }()
			default:
				fail(E(dropUSBBusy, 429))
				return
			}
			short, stop := context.WithTimeout(ctx, 5*time.Second)
			defer stop()
			result, e := usbSpace(short, v, file)
			if e != nil {
				fail(e)
				return
			}
			a.write(w, r, jsonReply(200, result))
			return
		case "send":
			err = a.sendUSB(ctx, v, p)
		case "discard-partial":
			_, err = a.usbCheckpointTrash(ctx, v, session.user, file, p)
		case "trash-list", "trash", "restore", "purge":
			short, stop := context.WithTimeout(ctx, 25*time.Second)
			defer stop()
			result, e := a.usbTrash(short, v, p)
			if e == nil && gs(p, "action") == "trash-list" {
				result["partials"], e = a.usbCheckpointTrash(short, v, session.user, file, nil)
			}
			if e != nil {
				fail(e)
				return
			}
			a.write(w, r, jsonReply(200, result))
			return
		case "mkdir", "move":
			short, stop := context.WithTimeout(ctx, 25*time.Second)
			defer stop()
			err = a.mutateUSB(short, v, p)
		default:
			err = E("usb_invalid")
		}
	default:
		err = E("usb_invalid")
	}
	if err != nil {
		fail(err)
		return
	}
	a.write(w, r, jsonReply(200, M{"ok": true}))
}

func (a *App) uploadUSB(ctx context.Context, r *http.Request, v usbVolume, p M) error {
	dir, name := gs(p, "path"), gs(p, "name")
	size, err := strconv.ParseInt(gs(p, "size"), 10, 64)
	if err != nil || len(p) != 4 || size < 0 || r.ContentLength != size ||
		!usbComponent(name) || !dropName(name) || !v.allows(dir) || !v.allows(path.Join(dir, name)) {
		return E("usb_invalid")
	}
	if mt, _, e := mime.ParseMediaType(r.Header.Get("Content-Type")); e != nil || mt != "application/octet-stream" {
		return E("Неверный формат передачи файла.", 415)
	}
	if size > dropMax {
		return E(dropUSBLimit, 413)
	}
	dest := path.Join(dir, name)
	allowed := func() bool {
		return !a.stopping.Load() && !a.svc.dropUSBConflict(v.ID, dest) && a.files.drivePrivate(v, dest)
	}
	err = a.svc.writeUSBNew(ctx, v, dir, name, size, r.Body, allowed)
	if e, ok := asError(err); ok {
		switch e.Msg {
		case dropUSBPrivate:
			return E("usb_conflict", 403)
		case dropUSBExists:
			return E("usb_exists", 409)
		}
	}
	return err
}

func (a *App) sendUSB(ctx context.Context, v usbVolume, p M) error {
	target, revision := gs(p, "target"), gs(p, "revision")
	file := gs(p, "path")
	name := path.Base(file)
	if len(p) != 6 || !dropID.MatchString(target) || !dropName(name) || !serviceScopeRE.MatchString(revision) {
		return E("usb_invalid")
	}
	td := a.files
	finish, err := td.beginSend(target, name)
	if err != nil {
		return err
	}
	defer finish()
	var st dropStatus
	if td.metadata(ctx, "status", &st) != nil || dropRevision(st) == "" {
		return E(dropProfileUnknown, 503)
	}
	if revision != dropRevision(st) {
		return E(dropProfileChanged, 409)
	}
	peers, _, err := td.targets(st)
	if err != nil {
		return err
	}
	for _, peer := range peers {
		if peer.ID != target {
			continue
		}
		f, info, e := v.managerOpen(file, gs(p, "stamp"))
		if e != nil {
			return e
		}
		defer f.Close()
		if !info.Mode().IsRegular() {
			return E("usb_invalid")
		}
		if info.Size() > dropMax {
			return E("Максимальный размер отправляемого файла — 2 ГиБ.", 413)
		}
		return td.send(ctx, target, name, info.Size(), f)
	}
	return E("Получатель недоступен. Обновите список устройств.", 409)
}
