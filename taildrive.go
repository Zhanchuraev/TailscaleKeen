package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Native Taildrive uses the client's LocalAPI. Its access policy belongs to
// the coordination server. A WebDAV rule never grants native Taildrive access.
const (
	davNotice      = "Папка и всё её содержимое станут доступны выбранным устройствам по WebDAV внутри Tailscale. Добавление разрешает только новые файлы."
	driveOverlap   = "Путь уже используется для общего доступа. Выберите отдельную папку."
	driveBad       = "Проверьте имя Taildrive, папку и подтверждение прав доступа."
	driveChanged   = "Состояние Taildrive изменилось. Обновите список папок."
	driveUncertain = "Не удалось подтвердить изменение. Проверьте общие папки в Taildrive перед повтором."
	driveNotice    = "Доступ определяют правила сервера, включая ранее выданные права на запись и удаление. Откроется вся папка с вложенными файлами."
	driveRemove    = "Доступ через Taildrive будет закрыт. Файлы останутся на накопителе."
	driveReconcile = "Клиент не публикует эту папку. Панель снимет только свою отметку о публикации. Файлы и права доступа не изменятся."
)

var driveNameRE = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,62}$")

type driveShare struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Who  string `json:"who,omitempty"`
}
type driveGrant struct {
	Realm, Name, Volume, Path, Absolute string
	Attempt                             string `json:",omitempty"`
}

func (g driveGrant) rule() shareRule {
	return shareRule{Kind: "folder", Volume: g.Volume, Path: g.Path}
}
func (s *Service) driveMarker(realm, name string) string {
	return filepath.Join(s.state, "drive-owned-"+policyRevision(M{"realm": realm, "name": name})+".json")
}
func (s *Service) readDriveGrant(file string) (g driveGrant, ok bool) {
	fi, err := os.Lstat(file)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > 16<<10 {
		return g, false
	}
	b, err := os.ReadFile(file)
	if err != nil || len(b) > 16<<10 || json.Unmarshal(b, &g) != nil {
		return g, false
	}
	return g, serviceScopeRE.MatchString(g.Realm) && driveNameRE.MatchString(g.Name) && validUSBShare(g.rule()) &&
		filepath.IsAbs(g.Absolute) && strings.HasSuffix(g.Absolute, "/"+g.Path) && file == s.driveMarker(g.Realm, g.Name)
}

func pathIntersects(a, b string) bool {
	a, b = strings.ToLower(filepath.Clean(a)), strings.ToLower(filepath.Clean(b))
	return a == "/" || b == "/" || a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}
func usbOverlap(a, b shareRule) bool {
	return a.Volume != "" && a.Volume == b.Volume && pathIntersects(a.Path, b.Path)
}
func (s *Service) nativeConflict(r shareRule) bool {
	files, e := filepath.Glob(filepath.Join(s.state, "drive-owned-*.json"))
	if e != nil {
		return true
	}
	for _, file := range files {
		g, ok := s.readDriveGrant(file)
		if !ok || usbOverlap(g.rule(), r) {
			return true
		}
	}
	return false
}

// Called under shares.mu on write, both before copying and at commit. A
// different local Tailscale profile can share the same physical volume later.
func (s *Service) dropUSBConflict(volumeID, relativeFile string) bool {
	r := shareRule{Volume: volumeID, Path: relativeFile}
	return s.publicLinkConflict(r) || s.existingShareConflict(r)
}

func (s *Service) existingShareConflict(r shareRule) bool {
	if s.nativeConflict(r) {
		return true
	}
	files, e := filepath.Glob(filepath.Join(s.state, "share-rules-*.json"))
	if e != nil {
		return true
	}
	for _, file := range files {
		realm := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(file), "share-rules-"), ".json")
		if !serviceScopeRE.MatchString(realm) {
			return true
		}
		cfg, e := s.shareReadRealm(realm)
		if e != nil {
			return true
		}
		for _, other := range cfg.Rules {
			if other.Enabled && usbOverlap(other, r) {
				return true
			}
		}
	}
	return false
}

func (td *taildropAPI) driveCall(method string, data []byte) (int, []driveShare) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, method, dropBase+"drive/shares", bytes.NewReader(data))
	if e != nil {
		return 0, nil
	}
	if method == http.MethodPut {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, e := td.client.Do(req)
	if e != nil {
		return 0, nil
	}
	defer resp.Body.Close()
	if method != http.MethodGet || resp.StatusCode != http.StatusOK {
		return resp.StatusCode, nil
	}
	var items []driveShare
	r := &io.LimitedReader{R: resp.Body, N: 1 << 20}
	d := json.NewDecoder(r)
	if d.Decode(&items) != nil || d.Decode(new(any)) != io.EOF || r.N == 0 || len(items) > 1024 {
		return 0, nil
	}
	names := map[string]bool{}
	for _, it := range items {
		name := strings.ToLower(it.Name)
		if name == "" || names[name] || !filepath.IsAbs(it.Path) {
			return 0, nil
		}
		names[name] = true
	}
	return 200, items
}

func (td *taildropAPI) drivePrivate(v usbVolume, p string) bool {
	status, shares := td.driveCall(http.MethodGet, nil)
	if status == 403 || status == 404 {
		return true
	}
	if status != 200 {
		return false
	}
	for _, it := range shares {
		if pathIntersects(it.Path, filepath.Join(v.root, p)) || v.Base != "" && pathIntersects(it.Path, filepath.Join("/opt", p)) {
			return false
		}
	}
	return true
}
func driveRevision(realm string, items []driveShare) string {
	return policyRevision(M{"realm": realm, "shares": items})
}
func (s *Service) ownedDrive(realm string, it driveShare) bool {
	g, ok := s.readDriveGrant(s.driveMarker(realm, it.Name))
	return ok && it.Path == g.Absolute && g.Name == it.Name && realm == g.Realm
}
func driveOverlapWith(items []driveShare, g driveGrant, entware bool) bool {
	for _, it := range items {
		if strings.EqualFold(g.Name, it.Name) || pathIntersects(it.Path, g.Absolute) ||
			entware && pathIntersects(it.Path, filepath.Join("/opt", g.Path)) {
			return true
		}
	}
	return false
}

// Keep orphaned reservations until an operator reviews the same attempt.
// Only expose this profile's relative USB paths, never the daemon's paths.
func (s *Service) pendingDrive(realm string, items []driveShare) []M {
	var pending []M
	files, _ := filepath.Glob(filepath.Join(s.state, "drive-owned-*.json"))
	live := make(map[string]string, len(items))
	for _, it := range items {
		live[it.Name] = it.Path
	}
	for _, file := range files {
		g, ok := s.readDriveGrant(file)
		if !ok || g.Realm != realm || live[g.Name] == g.Absolute {
			continue
		}
		pending = append(pending, M{"name": g.Name, "path": g.Path, "mark": policyRevision(M{"change": g})})
	}
	return pending
}

func (s *Service) nativeView(snap M, td *taildropAPI) M {
	realm := lanPeerRealm(snap)
	status, items := td.driveCall(http.MethodGet, nil)
	if status != 200 {
		why := "unavailable"
		if status == 403 {
			why = "permission"
		} else if status == 404 {
			why = "unsupported"
		}
		return M{"reason": why}
	}
	rows := []M{}
	for _, it := range items {
		rows = append(rows, M{"name": it.Name, "owned": s.ownedDrive(realm, it)})
	}
	view := M{"ready": lanServiceReady(snap) && len(items) < shareLimit, "revision": driveRevision(realm, items), "shares": rows}
	if lanServiceReady(snap) {
		view["pending"] = s.pendingDrive(realm, items)
	}
	return view
}

func (s *Service) driveChange(p, snap M, td *taildropAPI, disks func() ([]usbVolume, error)) (driveGrant, error) {
	realm := lanPeerRealm(snap)
	g := driveGrant{Realm: realm, Name: gs(p, "name")}
	if !driveNameRE.MatchString(g.Name) || idOf(gm(snap, "self")) == "" || gs(gm(snap, "prefs"), "ControlURL") == "" {
		return g, E(driveBad)
	}
	status, items := td.driveCall(http.MethodGet, nil)
	if status != 200 || driveRevision(realm, items) != gs(p, "revision") {
		return g, E(driveChanged, 409)
	}
	if gs(p, "operation") == "remove" && len(p) == 3 {
		for _, it := range items {
			if it.Name == g.Name && s.ownedDrive(realm, it) {
				g.Absolute = it.Path
				return g, nil
			}
		}
		return g, E(driveChanged, 409)
	}
	reconcile := gs(p, "operation") == "reconcile"
	if !lanServiceReady(snap) {
		return g, E(driveBad)
	}
	if reconcile {
		grant, ok := s.readDriveGrant(s.driveMarker(g.Realm, g.Name))
		if len(p) != 4 || !ok || grant.Name != g.Name || grant.Realm != g.Realm || gs(p, "mark") != policyRevision(M{"change": grant}) {
			return g, E(driveChanged, 409)
		}
		g = grant
	} else {
		if gs(p, "operation") != "add" || len(p) != 6 || p["confirm"] != true || len(items) >= shareLimit {
			return g, E(driveBad)
		}
		g.Volume = gs(p, "volume")
		g.Path = gs(p, "path")
	}
	vols, e := disks()
	if e != nil {
		return g, e
	}
	v, e := usbFind(vols, g.Volume)
	if e != nil {
		return g, e
	}
	if v.Base == g.Path || v.validate(g.rule()) != nil {
		return g, E(driveBad)
	}
	absolute := filepath.Join(v.root, g.Path)
	if reconcile && g.Absolute != absolute {
		return g, E(driveChanged, 409)
	}
	g.Absolute = absolute
	if driveOverlapWith(items, g, v.Base != "") {
		return g, E(driveOverlap, 409)
	}
	if reconcile {
		return g, nil
	}
	if s.dropUSBConflict(g.Volume, g.Path) {
		return g, E(driveOverlap, 409)
	}
	if _, e = os.Lstat(s.driveMarker(g.Realm, g.Name)); !os.IsNotExist(e) {
		return g, E(driveChanged, 409)
	}
	return g, nil
}
func (s *Service) planTaildrive(p, snap, record, preview M) error {
	g, e := s.driveChange(p, snap, newTaildropAPI(), usbDisks)
	if e != nil {
		return e
	}
	record["drive_check"] = policyRevision(M{"change": g})
	change := M{"name": "Taildrive", "before": g.Name, "after": "—"}
	preview["message"] = driveRemove
	if gs(p, "operation") == "add" {
		change["before"] = "—"
		change["after"] = g.Name + " · USB " + g.Volume[:8] + "/" + g.Path
		preview["message"] = driveNotice
	} else if gs(p, "operation") == "reconcile" {
		change["before"] = g.Name + " · USB " + g.Volume[:8] + "/" + g.Path
		preview["message"] = driveReconcile
	}
	preview["changes"] = []M{change}
	return nil
}
func (s *Service) applyTaildrive(record M) (any, error) {
	if !s.profileGate.TryRLock() {
		return nil, E(profileBusy, 409)
	}
	defer s.profileGate.RUnlock()
	s.shares.mu.Lock()
	defer s.shares.mu.Unlock()
	snap, e := s.ts.snapshot(true)
	if e != nil {
		return nil, e
	}
	if s.shares.stopped || s.updateActive() || s.dropSaving.Load() || gs(record, "realm") != lanPeerRealm(snap) {
		return nil, E(driveChanged, 409)
	}
	return s.commitDrive(record, snap, newTaildropAPI(), usbDisks)
}
func (s *Service) commitDrive(record, snap M, td *taildropAPI, disks func() ([]usbVolume, error)) (any, error) {
	p := gm(record, "params")
	g, e := s.driveChange(p, snap, td, disks)
	if e != nil {
		return nil, e
	}
	if gs(record, "drive_check") != policyRevision(M{"change": g}) {
		return nil, E(driveChanged, 409)
	}
	marker := s.driveMarker(g.Realm, g.Name)
	if gs(p, "operation") == "reconcile" {
		// Check once more after USB validation. A delayed PUT must not be
		// mistaken for an orphan. Never send DELETE for an absent share.
		status, items := td.driveCall(http.MethodGet, nil)
		current, ok := s.readDriveGrant(marker)
		if status != 200 || driveRevision(g.Realm, items) != gs(p, "revision") || !ok || current != g {
			return nil, E(driveChanged, 409)
		}
		if os.Remove(marker) != nil {
			return nil, E(driveUncertain, 409)
		}
		return M{"ok": true}, nil
	}
	removing := gs(p, "operation") == "remove"
	if removing {
		if code, _ := td.driveCall(http.MethodDelete, []byte(g.Name)); code != 204 {
			return nil, E(driveUncertain, 409)
		}
	} else {
		// Write ownership before exposing a directory. Retain the record on
		// ambiguous transport errors so that a successful share can be revoked.
		g.Attempt = randHex(12)
		if writeJSON(marker, g) != nil {
			return nil, E(shareError, 500)
		}
		if code, _ := td.driveCall(http.MethodPut, jsonBytes(driveShare{Name: g.Name, Path: g.Absolute})); code != 201 {
			if code >= 400 && code < 500 {
				_ = os.Remove(marker)
			}
			return nil, E(driveUncertain, 409)
		}
	}
	status, items := td.driveCall(http.MethodGet, nil)
	if status != 200 {
		return nil, E(driveUncertain, 409)
	}
	for _, it := range items {
		if it.Name != g.Name {
			continue
		}
		if !removing && s.ownedDrive(g.Realm, it) {
			return M{"ok": true}, nil
		}
		return nil, E(driveUncertain, 409)
	}
	if !removing || os.Remove(marker) != nil {
		return nil, E(driveUncertain, 409)
	}
	return M{"ok": true}, nil
}
