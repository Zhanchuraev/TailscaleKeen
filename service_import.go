package main

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
)

// Restore selected rules into the same Tailscale identity. Keep other rules,
// including their enabled status. Re-enabling goes through live checks of
// the host, MAC, listener, peer permissions and Tailscale Serve configuration.
func (s *Service) serviceImportChanges(p, snap M) (old, next lanServiceConfig, changes []M, err error) {
	old, err = s.lanServiceRead(snap)
	if err != nil {
		return
	}
	if len(p) != 3 || gs(p, "realm") != old.Realm || gs(p, "revision") != old.revision() || idOf(gm(snap, "self")) == "" {
		err = E(lanServiceChanged, 409)
		return
	}
	d := json.NewDecoder(bytes.NewReader(jsonBytes(p["rules"])))
	d.DisallowUnknownFields()
	selected := lanServiceConfig{Realm: old.Realm}
	if d.Decode(&selected.Rules) != nil || len(selected.Rules) == 0 || selected.validate() != nil {
		err = E(serviceArchiveInvalid)
		return
	}
	next = lanServiceConfig{Realm: old.Realm, Rules: slices.Clone(old.Rules)}
	_, known := lanServicePeerRows(snap)
	for _, r := range selected.Rules {
		var prev lanServiceRule
		i := next.index(r.ID)
		if i >= 0 {
			prev = next.Rules[i]
			r.Enabled = prev.Enabled
			if netEqual(r, prev) {
				continue
			}
		}
		r.Enabled = false
		if lanServiceManagementPort(r.Port, s.lanServicePort()) {
			err = E(lanServiceBusy, 409)
			return
		}
		names := []string{}
		for _, id := range r.Peers {
			if known[id] == "" {
				err = E(lanServicePeers, 409)
				return
			}
			names = append(names, known[id])
		}
		if i >= 0 {
			next.Rules[i] = r
		} else {
			next.Rules = append(next.Rules, r)
		}
		changes = append(changes, M{"name": r.Name, "before": prev.summary(snap), "after": r.summary(snap) + " · " + strings.Join(names, ", ")}, M{"name": "Включено", "before": prev.Enabled, "after": false})
	}
	if len(changes) == 0 {
		err = E(serviceImportEmpty)
		return
	}
	if len(next.Rules) > lanServiceLimit {
		err = E("В списке LAN может быть до 64 сервисов.")
		return
	}
	err = next.validate()
	return
}

func (s *Service) planServiceImport(p, snap, preview M) error {
	_, _, changes, e := s.serviceImportChanges(p, snap)
	if e != nil {
		return e
	}
	preview["changes"] = changes
	preview["message"] = "Новые и изменённые правила LAN сохранятся выключенными. Остальные правила сохранят своё состояние."
	return nil
}
func (s *Service) applyServiceImport(record M) (any, error) {
	s.lanServiceMu.Lock()
	defer s.lanServiceMu.Unlock()
	snap, e := s.ts.snapshot(true)
	if e != nil {
		return nil, e
	}
	if gs(record, "realm") != lanPeerRealm(snap) {
		return nil, E(lanServiceChanged, 409)
	}
	old, next, _, e := s.serviceImportChanges(gm(record, "params"), snap)
	if e != nil {
		return nil, e
	}
	if e = s.backupLANServices(old); e != nil {
		return nil, e
	}
	if e = writeJSON(s.lanServicePath(next.Realm), next); e != nil {
		return nil, E("Не удалось сохранить правила устройств LAN.", 500)
	}
	_ = s.syncLANServices()
	current, e := s.lanServiceRead(snap)
	if e != nil || current.revision() != next.revision() {
		return nil, E(lanServiceChanged, 409)
	}
	return M{"ok": true, "revision": current.revision()}, nil
}
