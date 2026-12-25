package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	shareLimit   = 32
	shareBad     = "Проверьте тип публикации, название, порт и список устройств."
	shareCorrupt = "Не удалось прочитать публикации этого профиля. Доступ закрыт."
	shareError   = "Не удалось сохранить публикацию. Проверьте свободное место."
	shareNotice  = "Выбранные устройства смогут читать файлы по HTTP внутри Tailscale. Доступ к сайту распространяется на его содержимое."
	proxyNotice  = "Выбранные устройства смогут открывать публичные сайты через этот роутер по TCP на портах 80 и 443."
	shareOff     = "Подключения к этой публикации будут закрыты. Файлы останутся на диске."
)

type shareRule struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`
	Volume  string   `json:"volume"`
	Path    string   `json:"path"`
	Port    int      `json:"port"`
	Peers   []string `json:"peers"`
	Writers []string `json:"writers,omitempty"`
	Enabled bool     `json:"enabled"`
}
type shareConfig struct {
	Realm string      `json:"realm"`
	Rules []shareRule `json:"rules"`
}

func (r shareRule) proxy() bool { return r.Kind == "socks5" || r.Kind == "http-proxy" }
func (r shareRule) valid() bool {
	if !planIDRE.MatchString(r.ID) || !domainPortValid(r.Port) || r.Name == "" || strings.TrimSpace(r.Name) != r.Name ||
		strings.IndexFunc(r.Name, unicode.IsControl) != -1 || utf8.RuneCountInString(r.Name) > 64 || len(r.Peers) == 0 || len(r.Peers) > 64 {
		return false
	}
	for i, id := range r.Peers {
		if !lanPeerID.MatchString(id) || i > 0 && r.Peers[i-1] >= id {
			return false
		}
	}
	for i, id := range r.Writers {
		if r.Kind != "webdav" || !slices.Contains(r.Peers, id) || i > 0 && r.Writers[i-1] >= id {
			return false
		}
	}
	if r.proxy() {
		return r.Volume == "" && r.Path == ""
	}
	return validUSBShare(r)
}
func (c shareConfig) revision() string { return policyRevision(M{"shares": c}) }
func (c shareConfig) index(id string) int {
	return slices.IndexFunc(c.Rules, func(r shareRule) bool { return r.ID == id })
}
func (c shareConfig) validate() error {
	if !serviceScopeRE.MatchString(c.Realm) || len(c.Rules) > shareLimit || c.Rules == nil {
		return E(shareBad)
	}
	used := map[int]bool{}
	for i, r := range c.Rules {
		if !r.valid() || c.index(r.ID) != i {
			return E(shareBad)
		}
		if r.Enabled {
			for _, prior := range c.Rules[:i] {
				if prior.Enabled && (prior.Kind == "webdav" || r.Kind == "webdav") && usbOverlap(prior, r) {
					return E(driveOverlap, 409)
				}
			}
			if used[r.Port] {
				return E(lanServiceBusy, 409)
			}
			used[r.Port] = true
		}
	}
	return nil
}
func (s *Service) sharePath(realm string) string {
	return filepath.Join(s.state, "share-rules-"+realm+".json")
}
func (s *Service) shareRead(snap M) (shareConfig, error) {
	return s.shareReadRealm(lanPeerRealm(snap))
}
func (s *Service) shareReadRealm(realm string) (shareConfig, error) {
	cfg := shareConfig{Realm: realm, Rules: []shareRule{}}
	file, e := os.Open(s.sharePath(realm))
	if os.IsNotExist(e) {
		return cfg, nil
	}
	if e != nil {
		return shareConfig{}, E(shareCorrupt, 409)
	}
	defer file.Close()
	info, e := file.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return shareConfig{}, E(shareCorrupt, 409)
	}
	var stored shareConfig
	d := json.NewDecoder(file)
	d.DisallowUnknownFields()
	if d.Decode(&stored) != nil || d.Decode(new(any)) != io.EOF || stored.Realm != realm || stored.validate() != nil {
		return shareConfig{}, E(shareCorrupt, 409)
	}
	return stored, nil
}
func (s *Service) sharePortBusy(snap M, port int) error {
	if s.shares.public.reserves(port) {
		return E(lanServiceBusy, 409)
	}
	c, e := s.shareRead(snap)
	if e != nil {
		return e
	}
	for _, r := range c.Rules {
		if r.Enabled && r.Port == port {
			return E(lanServiceBusy, 409)
		}
	}
	return nil
}

func (c shareConfig) change(p M, id string) (shareConfig, shareRule, shareRule, error) {
	var before, after shareRule
	bad := E(shareBad)
	next := shareConfig{Realm: c.Realm, Rules: slices.Clone(c.Rules)}
	if gs(p, "revision") != c.revision() {
		return c, before, after, E(lanServiceChanged, 409)
	}
	switch gs(p, "operation") {
	case "save":
		if len(p) != 3 {
			return c, before, after, bad
		}
		raw := gm(p, "rule")
		dav := gs(raw, "kind") == "webdav"
		if dav && (len(raw) != 9 || raw["writers"] == nil) || !dav && len(raw) != 8 {
			return c, before, after, bad
		}
		for _, k := range []string{"id", "name", "kind", "volume", "path", "port", "peers", "enabled"} {
			if raw[k] == nil {
				return c, before, after, bad
			}
		}
		d := json.NewDecoder(bytes.NewReader(jsonBytes(raw)))
		d.DisallowUnknownFields()
		if d.Decode(&after) != nil {
			return c, before, after, bad
		}
		slices.Sort(after.Peers)
		slices.Sort(after.Writers)
		if len(after.Writers) == 0 {
			after.Writers = nil
		}
		if after.ID == "" {
			after.ID = id
			next.Rules = append(next.Rules, after)
		} else {
			i := c.index(after.ID)
			if i < 0 {
				return c, before, after, E(lanServiceChanged, 409)
			}
			before = c.Rules[i]
			if before.proxy() != after.proxy() || (before.Kind == "webdav") != dav || netEqual(before, after) {
				return c, before, after, bad
			}
			next.Rules[i] = after
		}
	case "enable", "disable", "remove":
		i := c.index(gs(p, "id"))
		if i < 0 || len(p) != 3 {
			return c, before, after, E(lanServiceChanged, 409)
		}
		before = c.Rules[i]
		if gs(p, "operation") == "remove" {
			next.Rules = slices.Delete(next.Rules, i, i+1)
		} else {
			after = before
			after.Enabled = gs(p, "operation") == "enable"
			if after.Enabled == before.Enabled {
				return c, before, after, E(lanServiceChanged, 409)
			}
			next.Rules[i] = after
		}
	default:
		return c, before, after, bad
	}
	return next, before, after, next.validate()
}

// A disabled or missing USB drive must never prevent revocation.
func (s *Service) shareChange(p, snap M, id string) (shareConfig, shareConfig, shareRule, shareRule, error) {
	old, e := s.shareRead(snap)
	if e != nil {
		return old, old, shareRule{}, shareRule{}, e
	}
	next, before, r, e := old.change(p, id)
	if e == nil && (r.Enabled || gs(p, "operation") == "save") {
		e = s.checkShare(snap, old.Realm, before, r)
	}
	return old, next, before, r, e
}
func (s *Service) checkShare(snap M, realm string, prior, r shareRule) error {
	if idOf(gm(snap, "self")) == "" || gs(gm(snap, "prefs"), "ControlURL") == "" {
		return E(lanServiceBlocked, 409)
	}
	_, known := lanServicePeerRows(snap)
	for _, id := range r.Peers {
		if known[id] == "" {
			return E(lanServicePeers, 409)
		}
	}
	if !r.proxy() {
		if r.Enabled && (s.nativeConflict(r) || (r.Kind == "webdav" && s.publicLinkConflict(r))) {
			return E(driveOverlap, 409)
		}
		if r.Enabled && r.Kind == "webdav" {
			vols, e := usbDisks()
			if e != nil {
				return e
			}
			v, e := usbFind(vols, r.Volume)
			if e != nil {
				return e
			}
			if !newTaildropAPI().drivePrivate(v, r.Path) {
				return E(driveOverlap, 409)
			}
		}
		if e := s.validateUSBShare(r); e != nil {
			return e
		}
	}
	if !r.Enabled {
		return nil
	}
	if !lanServiceReady(snap) || !netTun.MatchString(s.tun) {
		return E(lanServiceBlocked, 409)
	}
	current, e := s.serveState(snap)
	if e != nil {
		return e
	}
	if s.shares.public.reserves(r.Port) || lanServiceReserved(r.Port, s.lanServicePort(), current) || s.serviceDomainPortBusy(r.Port) || s.funnelTargetBusy(r.Port) {
		return E(lanServiceBusy, 409)
	}
	lan, e := s.lanServiceRead(snap)
	if e != nil {
		return e
	}
	for _, l := range lan.Rules {
		if l.Enabled && l.Port == r.Port {
			return E(lanServiceBusy, 409)
		}
	}
	if (prior.Port != r.Port || !s.shares.active(realm, prior)) && localTCPListeners()[r.Port] {
		return E(lanServiceBusy, 409)
	}
	return nil
}
func (s *Service) planShare(p, snap, record, preview M) error {
	id := randHex(16)
	_, _, before, r, e := s.shareChange(p, snap, id)
	if e != nil {
		return e
	}
	record["share_id"] = id
	_, known := lanServicePeerRows(snap)
	names := func(ids []string) string {
		result := []string{}
		for _, id := range ids {
			label := known[id]
			if label == "" {
				label = id
			}
			result = append(result, label)
		}
		return strings.Join(result, ", ")
	}
	summary := func(rule shareRule) string {
		if rule.ID == "" {
			return "—"
		}
		address := fmt.Sprintf("%s · %s · TCP %d", rule.Name, rule.Kind, rule.Port)
		if !rule.proxy() {
			address += " · " + rule.Volume[:8] + "/" + rule.Path
		}
		return address
	}
	preview["changes"] = []M{{"name": "Общий доступ", "before": summary(before), "after": summary(r)},
		{"name": "Разрешённые устройства", "before": names(before.Peers), "after": names(r.Peers)},
		{"name": "Включено", "before": before.Enabled, "after": r.Enabled}}
	preview["message"] = shareNotice
	if r.Kind == "webdav" || before.Kind == "webdav" {
		preview["changes"] = append(preview["changes"].([]M), M{"name": "Добавление файлов", "before": names(before.Writers), "after": names(r.Writers)})
		preview["message"] = davNotice
	}
	if r.proxy() {
		preview["message"] = proxyNotice
	}
	if !r.Enabled {
		preview["message"] = shareOff
		if before.ID == "" || !before.Enabled {
			preview["message"] = "Публикация будет выключена. Доступ к сети не изменится."
		}
	}
	return nil
}

func (s *Service) shareView(proxies bool) (M, error) {
	return s.sharePanel(proxies, false)
}
func (s *Service) sharePanel(proxies, drive bool) (M, error) {
	snap, e := s.ts.snapshot(true)
	if e != nil {
		return nil, e
	}
	cfg, e := s.shareRead(snap)
	if e != nil {
		return nil, e
	}
	busy := localTCPListeners()
	busy[s.lanServicePort()] = true
	lan, e := s.lanServiceRead(snap)
	if e != nil {
		return nil, e
	}
	for _, r := range lan.Rules {
		if r.Enabled {
			busy[r.Port] = true
		}
	}
	st, err := s.serveState(snap)
	if err == nil && st != nil {
		for _, r := range st.rules {
			if r.Service == "" {
				busy[r.Port] = true
			}
		}
	}
	peers, _ := lanServicePeerRows(snap)
	rows := []M{}
	for _, r := range cfg.Rules {
		busy[r.Port] = true
		if r.proxy() == proxies && (r.Kind == "webdav") == drive {
			rows = append(rows, M{"rule": r, "active": s.shares.active(cfg.Realm, r)})
		}
	}
	suggest := func(start int) int {
		for port := start; port < start+256; port++ {
			if !busy[port] && !s.shares.public.reserves(port) && !s.serviceDomainPortBusy(port) && !s.funnelTargetBusy(port) {
				return port
			}
		}
		return 0
	}
	result := M{"revision": cfg.revision(), "ready": lanServiceReady(snap) && err == nil && st != nil && st.enabled, "proxies": proxies,
		"rules": rows, "peers": peers, "ip": listIP(gm(snap, "self")).String(), "full": len(cfg.Rules) >= shareLimit,
		"suggest": M{"usb": suggest(18090), "socks5": suggest(11080), "http-proxy": suggest(13128)}}
	if drive {
		gm(result, "suggest")["dav"] = suggest(18091)
		result["native"] = s.nativeView(snap, newTaildropAPI())
	}
	return result, nil
}
