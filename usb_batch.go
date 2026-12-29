package main

import (
	"path"
	"strings"
)

// All items come from one remote directory. Validate the entire selection
// before reserving any queue slots. Commit each file/tree independently.
func (a *App) startUSBBatch(session *Session, v usbVolume, p M) (M, error) {
	tasks, realm, e := a.prepareUSBBatch(session, v, p)
	if e != nil {
		return nil, e
	}
	if a.svc.usbRealm() != realm {
		return nil, E("usb_source", 409)
	}
	return a.enqueueUSBBatch(session, tasks)
}

func (a *App) prepareUSBBatch(session *Session, v usbVolume, p M) ([]*usbWork, string, error) {
	raw, _ := p["items"].([]any)
	restart, ok := p["restart"].(bool)
	if len(p) != 6 || !ok || p["confirm"] != true || len(raw) < 2 || len(raw) > 8 {
		return nil, "", E("usb_invalid")
	}
	first, _ := raw[0].(M)
	realm := gs(first, "realm")
	if !serviceScopeRE.MatchString(realm) {
		return nil, "", E("usb_invalid")
	}
	tasks := make([]*usbWork, 0, len(raw))
	seen := map[string]bool{}
	var source, volume, parent string
	for i, x := range raw {
		peer, _ := x.(M)
		file := gs(peer, "path")
		name := path.Base(file)
		key := strings.ToLower(name)
		if i == 0 {
			source, volume, parent = gs(peer, "source"), gs(peer, "volume"), usbManagerParent(file)
		}
		if seen[key] || source != gs(peer, "source") || volume != gs(peer, "volume") || parent != usbManagerParent(file) || realm != gs(peer, "realm") {
			return nil, "", E("usb_invalid")
		}
		seen[key] = true
		item := M{"action": "fetch", "confirm": true, "volume": v.ID, "path": gs(p, "path"), "peer": peer, "name": name}
		if _, ok := nativeInteger(peer["size"], 1, int(usbPeerMax)); restart && (ok || gb(peer, "directory")) {
			item["restart"] = true
		}
		work, e := a.prepareUSBFetch(session, v, item, realm)
		if e != nil {
			return nil, "", e
		}
		tasks = append(tasks, work)
	}
	return tasks, realm, nil
}
