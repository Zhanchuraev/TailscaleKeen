package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"
)

// Per-network, opt-in. Write at most the last hour per checkpoint, never
// rewrite a week on every sample. Slot names and encoded sizes are bounded.
const archiveHours = 7*24 + 1
const archiveStale = "Настройки истории или сеть изменились. Обновите страницу."
const archiveFailure = "Не удалось записать историю. Проверьте накопитель Entware."

type monitorArchive struct {
	Revision    string `json:"revision"`
	Enabled     bool   `json:"enabled"`
	Devices     bool   `json:"devices,omitempty"`
	Lists       bool   `json:"lists,omitempty"`
	EventID     string `json:"event_id,omitempty"`
	PathID      string `json:"path_id,omitempty"`
	pathDigest  string
	pathCount   int
	eventDigest string
	eventCount  int
	saved       int64
	fault       bool
	skipped     int
	restored    int
}

func (a monitorArchive) view() M {
	return M{"enabled": a.Enabled, "devices": a.Devices, "lists": a.Lists, "events": a.EventID != "", "restored_events": a.eventCount, "paths": a.PathID != "", "restored_paths": a.pathCount, "revision": a.uiRevision(), "saved": a.saved, "error": a.fault, "skipped": a.skipped, "restored": a.restored}
}

func (a monitorArchive) uiRevision() string {
	if a.PathID != "" {
		return policyRevision(M{"revision": a.Revision, "devices": a.Devices, "lists": a.Lists, "event_id": a.EventID, "path_id": a.PathID})
	}
	if a.EventID != "" {
		return policyRevision(M{"revision": a.Revision, "devices": a.Devices, "lists": a.Lists, "event_id": a.EventID})
	}
	if a.Lists {
		return policyRevision(M{"revision": a.Revision, "devices": a.Devices, "lists": true})
	}
	if a.Devices {
		return policyRevision(M{"revision": a.Revision, "devices": true})
	}
	return a.Revision
}

type archivePoint struct {
	At                     int64
	Seconds                float64
	Latency                float64
	Attempted, Invalid, Up bool
	Online, Total, Routes  int32
	Delta                  monitorCounters
	Resources              performanceSample
	Peers                  [monitorMaxPeers]peerQuality
}
type archiveBlock struct {
	Version                  int
	Hour                     int64
	Realm, Revision, Targets string
	Data                     []byte
	Digest                   string
}

func (b archiveBlock) digest() string {
	return policyRevision(M{"version": b.Version, "hour": b.Hour, "realm": b.Realm, "revision": b.Revision, "targets": b.Targets, "data": b.Data})
}
func (a archivePoint) valid() bool {
	if a.At <= 0 || math.IsNaN(a.Seconds) || a.Seconds < 0 || a.Seconds > 110 || math.IsNaN(a.Latency) || a.Latency < -1 || a.Latency > 60000 ||
		a.Online < 0 || a.Online > a.Total || a.Total > 1<<20 || a.Routes < -1 || a.Routes > 1<<20 || !a.Resources.valid() {
		return false
	}
	for _, p := range a.Peers {
		if math.IsNaN(float64(p.RTT)) || p.RTT < -1 || p.RTT > 60000 || p.Path > 3 {
			return false
		}
	}
	for _, n := range a.Delta {
		if n < -1 {
			return false
		}
	}
	return true
}
func packPoint(p monitorPoint) archivePoint {
	a := archivePoint{p.at, p.seconds, p.latency, p.attempted, p.invalid, p.up, int32(p.online), int32(p.total), int32(p.routes), p.delta, unknownPerformance(), p.peerSamples}
	if p.resources != nil {
		a.Resources = *p.resources
	}
	if a.Seconds > 100 || a.Seconds < 0 {
		a.Seconds = 0
	}
	return a
}
func (a archivePoint) unpack(same bool) monitorPoint {
	// A pointer into a keeps the entire decoded record alive for seven days.
	resources := a.Resources
	p := monitorPoint{at: a.At, seconds: a.Seconds, latency: -1, invalid: a.Invalid, up: a.Up, online: int(a.Online), total: int(a.Total), routes: int(a.Routes), delta: a.Delta, resources: &resources}
	if same {
		p.attempted, p.latency, p.peerSamples = a.Attempted, a.Latency, a.Peers
	}
	return p
}
func (s *Service) monitorArchiveDir(realm string) string {
	return filepath.Join(s.state, "monitor-archive-"+realm)
}
func archiveSlot(dir string, hour int64) string {
	return filepath.Join(dir, fmt.Sprintf("hour-%03d.json", hour%archiveHours))
}
func (s *Service) archiveConfig(realm string) (monitorArchive, error) {
	a := monitorArchive{Revision: policyRevision(M{"empty": realm})}
	if !serviceScopeRE.MatchString(realm) {
		return a, E(archiveStale, 409)
	}
	dir := s.monitorArchiveDir(realm)
	info, e := os.Lstat(dir)
	if os.IsNotExist(e) {
		return a, nil
	}
	if e != nil || !info.IsDir() {
		return a, E(archiveFailure, 409)
	}
	data, e := readInitFile(filepath.Join(dir, "settings.json"), 1024)
	if os.IsNotExist(e) {
		return a, nil
	}
	var c monitorArchive
	if e != nil || !catalogDecode(bytes.NewReader(data), 1024, &c) || !serviceScopeRE.MatchString(c.Revision) ||
		c.EventID != "" && (!c.Enabled || !serviceScopeRE.MatchString(c.EventID)) ||
		c.PathID != "" && (!c.Enabled || !serviceScopeRE.MatchString(c.PathID)) {
		return a, E(archiveFailure, 409)
	}
	return c, nil
}
func (s *Service) openMonitorArchive(h *monitorHistory, now time.Time) {
	a, e := s.archiveConfig(h.realm)
	h.archive = a
	if e != nil {
		h.archive.fault = true
		return
	}
	if !a.Enabled {
		return
	}
	dir := s.monitorArchiveDir(h.realm)
	h.restoreDaily(dir, now)
	if a.PathID != "" && !h.restorePathHistory(dir, now.Unix()) {
		h.archive.skipped++
	}
	if a.EventID != "" {
		h.configureEventHistory(true)
		if !h.restoreEventHistory(dir, now.Unix()) {
			h.archive.skipped++
		}
	}
	if a.Lists {
		h.archive.skipped += h.lists.restore(dir, h.realm, a.Revision, now)
	}
	if a.Devices {
		h.archive.skipped += h.devices.restore(dir, h.realm, a.Revision, now)
	}
	targets := h.targetRevision()
	hour := now.Unix() / 3600
	size := binary.Size(archivePoint{})
	var records [90]archivePoint
	for slot := hour - archiveHours + 1; slot <= hour; slot++ {
		raw, e := readInitFile(archiveSlot(dir, slot), 32<<10)
		if os.IsNotExist(e) {
			continue
		}
		var b archiveBlock
		if e != nil || !catalogDecode(bytes.NewReader(raw), 32<<10, &b) || b.Version != 1 || b.Digest != b.digest() {
			h.archive.skipped++
			continue
		}
		if b.Hour != slot || b.Realm != h.realm || b.Revision != a.Revision {
			continue
		}
		if len(b.Data) == 0 || len(b.Data)%size != 0 || len(b.Data) > size*len(records) {
			h.archive.skipped++
			continue
		}
		rows := records[:len(b.Data)/size]
		if _, err := binary.Decode(b.Data, binary.LittleEndian, rows); err != nil {
			h.archive.skipped++
			continue
		}
		ok := true
		for i, p := range rows {
			if p.At/3600 != slot || !p.valid() || i > 0 && rows[i-1].At >= p.At {
				ok = false
				break
			}
		}
		if !ok {
			h.archive.skipped++
			continue
		}
		for _, p := range rows {
			if p.At > now.Unix() || p.At <= now.Unix()-7*86400 {
				continue
			}
			h.appendPoint(p.unpack(b.Targets == targets))
			h.archive.saved = p.At
		}
	}
	h.archive.restored = len(h.points)
	// Never turn a daemon restart into an artificial counter spike.
	if h.archive.saved > 0 {
		h.last = time.Unix(h.archive.saved, 0)
		for i := range h.prev {
			h.prev[i] = -1
		}
	}
}

func (s *Service) flushMonitorArchive() {
	m := &s.monitor
	m.historyMu.Lock()
	defer m.historyMu.Unlock()
	s.persistMonitor(&m.history, true)
}

// A clean shutdown or a boundary between hours can revisit a checkpoint
// already on USB. Only skip the atomic write for a complete, identical,
// private file. A changed target, stale slot or damaged file must be replaced.
func sameCheckpoint(path string, b archiveBlock) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return false
	}
	raw, err := readInitFile(path, 32<<10)
	var prev archiveBlock
	return err == nil && catalogDecode(bytes.NewReader(raw), 32<<10, &prev) &&
		prev.Version == b.Version && prev.Hour == b.Hour && prev.Realm == b.Realm &&
		prev.Revision == b.Revision && prev.Targets == b.Targets && prev.Digest == b.Digest && bytes.Equal(prev.Data, b.Data)
}

// Called under historyMu. Recheck the generation on disk before writing.
func (s *Service) persistMonitor(h *monitorHistory, force bool) {
	a := &h.archive
	if !a.Enabled || len(h.points) == 0 || h.last.IsZero() {
		return
	}
	last := h.last.Unix()
	if !force && last >= a.saved && last-a.saved < 900 && last/3600 == a.saved/3600 {
		return
	}
	cfg, e := s.archiveConfig(h.realm)
	if e != nil || cfg.uiRevision() != a.uiRevision() || !cfg.Enabled {
		a.fault = true
		return
	}
	dir := s.monitorArchiveDir(h.realm)
	// Finish the previous hour when the timer crossed an hour boundary.
	from := last / 3600
	if a.saved > 0 && a.saved/3600 == from-1 {
		from--
	}
	targets := h.targetRevision()
	var records [90]archivePoint
	for hour := from; hour <= last/3600; hour++ {
		entries := records[:0]
		for i := min(len(h.points), 180); i >= 1; i-- {
			p := h.points[(h.next+monitorCapacity-i)%monitorCapacity]
			if p.at/3600 != hour {
				continue
			}
			entry := packPoint(p)
			if !entry.valid() || len(entries) == cap(entries) {
				a.fault = true
				return
			}
			entries = append(entries, entry)
		}
		if len(entries) == 0 {
			continue
		}
		data, err := binary.Append(nil, binary.LittleEndian, entries)
		if err != nil {
			a.fault = true
			return
		}
		b := archiveBlock{Version: 1, Hour: hour, Revision: a.Revision, Realm: h.realm, Targets: targets, Data: data}
		b.Digest = b.digest()
		path := archiveSlot(dir, hour)
		if hour == a.saved/3600 && entries[len(entries)-1].At == a.saved && sameCheckpoint(path, b) {
			continue
		}
		if writeJSON(path, b) != nil {
			a.fault = true
			return
		}
	}
	if a.Devices && h.devices.persist(dir, h.realm, a.Revision, force) != nil {
		a.fault = true
		return
	}
	if a.Lists && h.lists.persist(dir, h.realm, a.Revision, force) != nil {
		a.fault = true
		return
	}
	if a.EventID != "" && !h.persistEventHistory(dir, last) {
		a.fault = true
		return
	}
	if a.PathID != "" && !h.persistPathHistory(dir, last) {
		a.fault = true
		return
	}
	if (force || a.saved/3600 != last/3600 || a.saved == 0 || a.fault) && writeJSON(dailyPath(dir), dailyFile{h.realm, a.Revision, h.daily}) != nil {
		a.fault = true
		return
	}
	a.saved = last
	a.fault = false
}

func (s *Service) setMonitorArchive(body M) (M, error) {
	enabled, ok := body["enabled"].(bool)
	devices, specified := body["devices"].(bool)
	lists, hasLists := body["lists"].(bool)
	events, hasEvents := body["events"].(bool)
	paths, hasPaths := body["paths"].(bool)
	n := 4
	if hasPaths {
		n++
	}
	if hasEvents {
		n++
	}
	if hasLists {
		n++
	}
	if specified {
		n++
	}
	if !ok || (devices || lists || events || paths) && !enabled || len(body) != n || body["confirm"] != true || !s.profileGate.TryRLock() {
		return nil, E(archiveStale, 409)
	}
	defer s.profileGate.RUnlock()
	snap, e := s.ts.snapshot(true)
	realm := monitorRealm(snap)
	if e != nil || realm == "" || gs(body, "epoch") != monitorEpoch(snap) {
		return nil, E(archiveStale, 409)
	}
	m := &s.monitor
	m.historyMu.Lock()
	defer m.historyMu.Unlock()
	h := s.bindMonitor(realm)
	cfg, e := s.archiveConfig(realm)
	if e != nil {
		return nil, e
	}
	if cfg.uiRevision() != gs(body, "revision") || cfg.uiRevision() != h.archive.uiRevision() {
		return nil, E(archiveStale, 409)
	}
	if enabled && !specified {
		devices = cfg.Devices
	}
	if enabled && !hasLists {
		lists = cfg.Lists
	}
	wasSavingEvents := cfg.EventID != ""
	if enabled && !hasEvents {
		events = wasSavingEvents
	}
	wasSavingPaths := cfg.PathID != ""
	if enabled && !hasPaths {
		paths = wasSavingPaths
	}
	if enabled == cfg.Enabled && devices == cfg.Devices && lists == cfg.Lists && events == wasSavingEvents && paths == wasSavingPaths && !h.archive.fault {
		return h.archive.view(), nil
	}
	dir := s.monitorArchiveDir(realm)
	next := monitorArchive{Enabled: enabled, Revision: randHex(32), Devices: devices, Lists: lists}
	if cfg.Enabled && enabled {
		next = h.archive
		next.Devices = devices
		next.Lists = lists
	}
	if events != wasSavingEvents {
		next.EventID = ""
		if events {
			next.EventID = randHex(32)
		}
		next.eventDigest, next.eventCount = "", 0
	}
	if paths != wasSavingPaths {
		next.PathID, next.pathDigest, next.pathCount = "", "", 0
		if paths {
			next.PathID = randHex(32)
		}
	}
	if e = writeJSON(filepath.Join(dir, "settings.json"), next); e != nil {
		return nil, E(archiveFailure, 500)
	}
	h.archive = next
	if events != wasSavingEvents {
		h.configureEventHistory(events)
	}
	pathRemovalFailed := !paths && (wasSavingPaths || !enabled || h.archive.fault) && !removePathHistory(dir)
	eventRemovalFailed := !events && (wasSavingEvents || !enabled || h.archive.fault) && !removeEventHistory(dir)
	if pathRemovalFailed || eventRemovalFailed {
		h.archive.fault = true
		return nil, E(archiveFailure, 500)
	}
	if lists != cfg.Lists || !enabled {
		h.lists.saved = 0
	}
	if !lists && (cfg.Lists || !enabled || h.archive.fault) && !removeListArchive(dir) {
		h.archive.fault = true
		if enabled {
			return nil, E(archiveFailure, 500)
		}
	}
	if devices != cfg.Devices || !enabled {
		h.devices.saved = 0
	}
	if !devices && (cfg.Devices || !enabled || h.archive.fault) {
		cleanupFault := false
		for i := int64(0); i < 30; i++ {
			path := deviceSlot(dir, i)
			info, err := os.Lstat(path)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil || !info.Mode().IsRegular() || os.Remove(path) != nil {
				cleanupFault = true
			}
		}
		if cleanupFault {
			h.archive.fault = true
			if enabled {
				return nil, E(archiveFailure, 500)
			}
		}
	}
	if enabled {
		s.persistMonitor(h, true)
	} else {
		if err := os.Remove(dailyPath(dir)); err != nil && !os.IsNotExist(err) {
			h.archive.fault = true
		}
		for i := int64(0); i < archiveHours; i++ {
			path := archiveSlot(dir, i)
			info, err := os.Lstat(path)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil || !info.Mode().IsRegular() || os.Remove(path) != nil {
				h.archive.fault = true
			}
		}
	}
	return h.archive.view(), nil
}
