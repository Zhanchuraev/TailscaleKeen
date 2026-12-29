package main

import (
	"encoding/json"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"syscall"
)

// Only explicit peer recovery grants permit unattended execution. Queue
// records have no URL, password, login token or remote access grant. All
// changes, including worker completion, are serialized by usbFetchState.mu.
type usbQueueEntry struct {
	ID, Kind, URLHash string
	Input             M
	Auto              *usbQueueAuto `json:",omitempty"`
}
type usbQueueRef struct{ file, id string }
type usbQueueAdmission struct {
	file, revision string
	entries        []usbQueueEntry
}

func usbQueueFile(state, user, realm string) string {
	return filepath.Join(state, "usb-queue-"+policyRevision(M{"user": user, "realm": realm})+".private.json")
}
func usbReadQueue(file string) ([]usbQueueEntry, error) {
	var ciphertext []byte
	var items []usbQueueEntry
	invalid := E("usb_queue", 409)
	st, e := os.Lstat(file)
	if os.IsNotExist(e) {
		return items, nil
	}
	if e != nil || !st.Mode().IsRegular() || st.Size() > 1<<20 {
		return nil, invalid
	}
	raw, e := os.ReadFile(file)
	if e != nil || json.Unmarshal(raw, &ciphertext) != nil {
		return nil, invalid
	}
	box, e := adminCipher(filepath.Dir(file), false)
	if e != nil {
		return nil, invalid
	}
	plain, e := box.Open(nil, nil, ciphertext, []byte(filepath.Base(file)))
	if e != nil || json.Unmarshal(plain, &items) != nil || len(items) > 8 {
		return nil, invalid
	}
	return items, nil
}
func usbWriteQueue(file string, items []usbQueueEntry) error {
	box, e := adminCipher(filepath.Dir(file), true)
	if e != nil || len(items) > 8 || writeJSON(file, box.Seal(nil, nil, jsonBytes(items), []byte(filepath.Base(file)))) != nil {
		return E("usb_queue", 409)
	}
	dir, e := os.Open(filepath.Dir(file))
	if e != nil {
		return E("usb_pending", 503)
	}
	defer dir.Close()
	if dir.Sync() != nil {
		return E("usb_pending", 503)
	}
	return nil
}
func usbQueueRevision(items []usbQueueEntry) string { return policyRevision(M{"queue": items}) }
func (ref *usbQueueRef) update(remove bool, current *usbQueueRef) error {
	if ref == nil {
		return nil
	}
	items, e := usbReadQueue(ref.file)
	if e != nil {
		return e
	}
	for i, item := range items {
		if item.ID != ref.id {
			continue
		}
		items = slices.Delete(items, i, i+1)
		if !remove {
			pos := 0
			if current != nil && ref.file == current.file {
				for j, x := range items {
					if x.ID == current.id {
						pos = j + 1
						break
					}
				}
			}
			items = slices.Insert(items, pos, item)
		}
		return usbWriteQueue(ref.file, items)
	}
	return E("usb_changed", 409)
}
func usbForgetWaiting(jobs []*usbFetchJob) error {
	files := map[string]map[string]bool{}
	for _, q := range jobs {
		if ref := q.saved; ref != nil {
			if files[ref.file] == nil {
				files[ref.file] = map[string]bool{}
			}
			files[ref.file][ref.id] = true
		}
	}
	for file, ids := range files {
		items, e := usbReadQueue(file)
		if e != nil {
			return e
		}
		if e = usbWriteQueue(file, slices.DeleteFunc(items, func(i usbQueueEntry) bool { return ids[i.ID] })); e != nil {
			return e
		}
	}
	return nil
}
func (f *usbFetchState) inQueue(file, id string) bool {
	for _, q := range append([]*usbFetchJob{f.job}, f.waiting...) {
		if q != nil && q.saved != nil && q.saved.file == file && q.saved.id == id {
			return true
		}
	}
	return false
}
func (s *usbQueueAdmission) attach(f *usbFetchState, jobs []*usbFetchJob) error {
	items, e := usbReadQueue(s.file)
	if e != nil {
		return e
	}
	if len(jobs) != len(s.entries) {
		return E("usb_invalid")
	}
	if s.revision == "" {
		if len(items)+len(jobs) > 8 {
			return E("usb_queue_full", 409)
		}
		if e = usbWriteQueue(s.file, append(items, s.entries...)); e != nil {
			return e
		}
	} else {
		if usbQueueRevision(items) != s.revision {
			return E("usb_changed", 409)
		}
		for _, row := range s.entries {
			if f.inQueue(s.file, row.ID) {
				return E("usb_changed", 409)
			}
		}
	}
	for i, job := range jobs {
		job.saved = &usbQueueRef{s.file, s.entries[i].ID}
		job.auto = s.entries[i].Auto
	}
	return nil
}

func usbQueueRecord(p M, kind string, restart bool) usbQueueEntry {
	row := usbQueueEntry{ID: randHex(16), Kind: kind, Input: M{"action": gs(p, "action"), "volume": gs(p, "volume"), "path": gs(p, "path"), "name": gs(p, "name"), "confirm": true}}
	if peer := gm(p, "peer"); kind == "peer" || kind == "folder" {
		row.Input["peer"] = peer
	}
	if kind == "https" {
		row.URLHash = policyRevision(M{"url": gs(p, "url")})
	}
	if kind == "archive" || kind == "extract" {
		row.Input["stamp"] = gs(p, "stamp")
	}
	if restart {
		row.Input["restart"] = true
	}
	return row
}
func (a *App) queueTask(session *Session, v usbVolume, p M, realm string) (*usbWork, error) {
	switch gs(p, "action") {
	case "fetch":
		if peer := gm(p, "peer"); len(peer) > 0 && gs(peer, "realm") != realm {
			return nil, E("usb_changed", 409)
		}
		return a.prepareUSBFetch(session, v, p, realm)
	case "archive", "extract":
		return a.prepareUSBArchive(v, p)
	}
	return nil, E("usb_invalid")
}
func (a *App) saveUSBQueue(session *Session, v usbVolume, p M, realm, file string) (M, error) {
	delete(p, "save_queue")
	auto := p["auto_resume"] == true
	if auto {
		delete(p, "auto_resume")
		if p["restart"] != true || session.role != "owner" || session.rev == "" {
			return nil, E("usb_invalid")
		}
	}
	if dir, ok := p["path"].(string); !ok || !v.allows(dir) {
		return nil, E("usb_invalid")
	}
	admission := &usbQueueAdmission{file: file}
	restart := p["restart"] == true
	var tasks []*usbWork
	if gs(p, "action") == "copy-batch" {
		group, profile, err := a.prepareUSBBatch(session, v, p)
		if err != nil {
			return nil, err
		}
		if realm != profile {
			return nil, E("usb_changed", 409)
		}
		tasks = group
		for i, obj := range p["items"].([]any) {
			peer := obj.(M)
			item := M{"action": "fetch", "volume": v.ID, "path": gs(p, "path"), "name": path.Base(gs(peer, "path")), "peer": peer}
			_, ok := nativeInteger(peer["size"], 1, int(usbPeerMax))
			admission.entries = append(admission.entries, usbQueueRecord(item, tasks[i].kind, restart && (ok || tasks[i].kind == "folder")))
		}
	} else {
		task, err := a.queueTask(session, v, p, realm)
		if err != nil {
			return nil, err
		}
		tasks = []*usbWork{task}
		admission.entries = []usbQueueEntry{usbQueueRecord(p, task.kind, restart)}
	}
	if auto {
		if err := admission.arm(v, session.rev); err != nil {
			return nil, err
		}
	}
	return a.enqueueUSBBatch(session, tasks, admission)
}
func (row usbQueueEntry) check(disks []usbVolume) (usbVolume, string) {
	p := row.Input
	v, err := usbFind(disks, gs(p, "volume"))
	dir := gs(p, "path")
	if err != nil || !v.allows(dir) {
		return v, "disk"
	}
	if row.Kind == "archive" || row.Kind == "extract" {
		src, _, e := v.managerOpen(dir, gs(p, "stamp"))
		if e != nil {
			return v, "source"
		}
		src.Close()
		dir = usbManagerParent(dir)
	}
	f, e := v.open(dir)
	if e != nil {
		return v, "folder"
	}
	defer f.Close()
	if row.Auto != nil && row.Auto.Directory != usbQueueDirectory(v, f) {
		return v, "folder"
	}
	fd, e := syscall.Openat(int(f.Fd()), gs(p, "name"), usbOPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if e == nil {
		syscall.Close(fd)
		return v, "exists"
	}
	if e != syscall.ENOENT {
		return v, "folder"
	}
	return v, ""
}

func (a *App) usbQueueAction(session *Session, p M, disks []usbVolume) (M, error) {
	realm := a.svc.usbRealm()
	if realm == "" || session.user == "" || session.role != "owner" {
		return nil, E("usb_source", 409)
	}
	file := usbQueueFile(a.svc.state, session.user, realm)
	if p["save_queue"] == true {
		v, e := usbFind(disks, gs(p, "volume"))
		if e != nil {
			return nil, e
		}
		return a.saveUSBQueue(session, v, p, realm, file)
	}
	return a.restoreUSBQueue(session, p, disks, realm, file)
}
func (a *App) restoreUSBQueue(session *Session, p M, disks []usbVolume, realm, file string) (M, error) {
	f := &a.usbFetch
	f.mu.Lock()
	locked := true
	defer func() {
		if locked {
			f.mu.Unlock()
		}
	}()
	items, e := usbReadQueue(file)
	if e != nil {
		return nil, e
	}
	revision := usbQueueRevision(items)
	op := gs(p, "action")
	if op == "queue-list" && len(p) == 1 {
		out := []M{}
		for _, row := range items {
			if f.inQueue(file, row.ID) {
				continue
			}
			v, blocked := row.check(disks)
			in := row.Input
			auto := row.Auto != nil && !row.Auto.Paused && session.rev == row.Auto.Revision
			if row.Auto != nil && row.Auto.Revision != session.rev {
				blocked = "owner"
			}
			out = append(out, M{"id": row.ID, "auto_resume": auto, "kind": row.Kind, "volume": gs(in, "volume"), "label": v.Name, "path": gs(in, "path"), "name": gs(in, "name"), "restart": in["restart"] == true, "blocked": blocked, "peer": gs(gm(in, "peer"), "source"), "source": gs(gm(in, "peer"), "path")})
		}
		return M{"revision": revision, "items": out}, nil
	}
	if p["confirm"] != true || revision != gs(p, "revision") || !(op == "queue-forget" && len(p) == 4 || op == "queue-run" && len(p) == 5) {
		return nil, E("usb_changed", 409)
	}
	selected, _ := p["ids"].([]any)
	if len(selected) == 0 || len(selected) > 8 {
		return nil, E("usb_invalid")
	}
	ids := map[string]bool{}
	for _, id := range selected {
		key, _ := id.(string)
		ids[key] = true
	}
	var tasks []*usbWork
	admission := &usbQueueAdmission{file: file, revision: revision}
	for _, row := range items {
		if !ids[row.ID] {
			continue
		}
		if f.inQueue(file, row.ID) {
			return nil, E("usb_changed", 409)
		}
		admission.entries = append(admission.entries, row)
		if op == "queue-forget" {
			continue
		}
		v, blocked := row.check(disks)
		if blocked != "" {
			return nil, E("usb_changed", 409)
		}
		if row.Auto != nil && row.Auto.Revision != session.rev {
			return nil, E("usb_changed", 409)
		}
		input := maps.Clone(row.Input)
		if row.Kind == "https" {
			url := gs(gm(p, "urls"), row.ID)
			if url == "" || policyRevision(M{"url": url}) != row.URLHash {
				return nil, E("usb_queue_url", 409)
			}
			input["url"] = url
		}
		task, err := a.queueTask(session, v, input, realm)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	if len(admission.entries) != len(selected) {
		return nil, E("usb_changed", 409)
	}
	if op == "queue-forget" {
		return M{"ok": true}, usbWriteQueue(file, slices.DeleteFunc(items, func(i usbQueueEntry) bool { return ids[i.ID] }))
	}
	f.mu.Unlock()
	locked = false
	return a.enqueueUSBBatch(session, tasks, admission)
}
