package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Back up only fields supported by the editor. Never archive the daemon's
// raw ServeConfig, auth state, file paths, private keys or arbitrary headers.
const (
	serviceArchiveVersion = "TailscaleKeen/services/1"
	serviceArchiveLimit   = 768 << 10
	serviceArchiveInvalid = "Проверьте формат файла и выбранный профиль Tailscale."
	serviceArchiveError   = "Не удалось сохранить копию сервисов. Проверьте свободное место."
	serviceImportEmpty    = "Все выбранные правила уже сохранены."
)

var serviceScopeRE = regexp.MustCompile("^[a-f0-9]{64}$")

type archivedServeRule struct {
	Service  string `json:"service"`
	Protocol string `json:"protocol"`
	Port     int    `json:"port"`
	Path     string `json:"path"`
	Target   string `json:"target"`
	Proxy    int    `json:"proxy_protocol,omitempty"`
}
type serviceArchiveFile struct {
	Format  string               `json:"format"`
	Realm   string               `json:"realm"`
	Created int64                `json:"created"`
	Kind    string               `json:"kind"`
	Serve   []archivedServeRule  `json:"serve,omitempty"`
	LAN     []lanServiceRule     `json:"lan,omitempty"`
	Domains *serviceDomainConfig `json:"domains,omitempty"`
	Omitted int                  `json:"omitted,omitempty"`
}

func (f serviceArchiveFile) count() int {
	if f.Domains != nil {
		return len(f.Domains.Rules)
	}
	return len(f.Serve) + len(f.LAN)
}
func archiveFile(realm, kind string) serviceArchiveFile {
	return serviceArchiveFile{Format: serviceArchiveVersion, Realm: realm, Kind: kind, Created: time.Now().Unix()}
}
func archiveServe(snap M, st *serveState) serviceArchiveFile {
	f := archiveFile(lanPeerRealm(snap), "serve")
	for _, r := range st.rules {
		if !r.Editable || r.Public || r.Reason != "" || r.Target == "" {
			f.Omitted++
			continue
		}
		f.Serve = append(f.Serve, archivedServeRule{r.Service, r.Protocol, r.Port, r.Path, r.Target, r.ProxyProtocol})
	}
	return f
}
func archiveLAN(c lanServiceConfig) serviceArchiveFile {
	f := archiveFile(c.Realm, "lan")
	f.LAN = c.Rules
	return f
}
func archiveDomains(snap M, c serviceDomainConfig) serviceArchiveFile {
	f := archiveFile(lanPeerRealm(snap), "domains")
	c.Realm = f.Realm
	f.Domains = &c
	return f
}

func decodeArchive(b []byte) (serviceArchiveFile, error) {
	var f serviceArchiveFile
	bad := E(serviceArchiveInvalid)
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if len(b) > serviceArchiveLimit || d.Decode(&f) != nil || d.Decode(new(any)) != io.EOF ||
		f.Format != serviceArchiveVersion || !serviceScopeRE.MatchString(f.Realm) || f.Created <= 0 || f.Omitted < 0 {
		return f, bad
	}
	switch f.Kind {
	case "serve":
		if f.Domains != nil || len(f.LAN) != 0 || len(f.Serve) > 2048 {
			return f, bad
		}
		for _, r := range f.Serve {
			params := M{"operation": "add", "service": r.Service, "protocol": r.Protocol, "port": r.Port, "path": r.Path, "target": r.Target}
			if r.Proxy != 0 {
				params["proxy_protocol"] = r.Proxy
			}
			parsed, err := parseServeRule(params)
			if err != nil || parsed.Target != r.Target || parsed.Path != r.Path {
				return f, bad
			}
		}
	case "lan":
		if f.Domains != nil || len(f.Serve) != 0 || len(f.LAN) > lanServiceLimit {
			return f, bad
		}
		if len(f.LAN) > 0 {
			c := lanServiceConfig{Realm: f.Realm, Rules: f.LAN}
			if c.validate() != nil {
				return f, bad
			}
		}
	case "domains":
		if f.Domains == nil || f.Domains.Realm != f.Realm || f.Domains.validate() != nil || len(f.Serve)+len(f.LAN) != 0 {
			return f, bad
		}
	default:
		return f, bad
	}
	return f, nil
}

// Keep five previous non-empty revisions per section per profile. Deduplicate
// immediate repeats, for example retries after a failed CLI invocation.
func (s *Service) archiveDir(realm string) string {
	return filepath.Join(s.state, "service-copies", realm)
}

type archiveEntry struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Created int64  `json:"created"`
	Count   int    `json:"count"`
	Omitted int    `json:"omitted"`
}

func (s *Service) loadServiceCopy(realm, id string) (serviceArchiveFile, error) {
	var empty serviceArchiveFile
	if !planIDRE.MatchString(id) || !serviceScopeRE.MatchString(realm) {
		return empty, E(serviceArchiveInvalid)
	}
	path := filepath.Join(s.archiveDir(realm), id+".json")
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() || st.Size() > serviceArchiveLimit {
		return empty, E(serviceArchiveInvalid)
	}
	raw, e := os.ReadFile(path)
	if e != nil {
		return empty, E(serviceArchiveInvalid)
	}
	f, e := decodeArchive(raw)
	if e != nil || f.Realm != realm {
		return empty, E(serviceArchiveInvalid)
	}
	return f, nil
}
func (s *Service) serviceCopies(realm string) ([]archiveEntry, error) {
	rows := []archiveEntry{}
	items, e := os.ReadDir(s.archiveDir(realm))
	if os.IsNotExist(e) {
		return rows, nil
	}
	if e != nil {
		return nil, E(serviceArchiveError, 500)
	}
	for _, item := range items {
		id, ok := strings.CutSuffix(item.Name(), ".json")
		if !ok || !planIDRE.MatchString(id) {
			continue
		}
		f, e := s.loadServiceCopy(realm, id)
		if e != nil {
			continue
		}
		rows = append(rows, archiveEntry{id, f.Kind, f.Created, f.count(), f.Omitted})
	}
	slices.SortStableFunc(rows, func(a, b archiveEntry) int {
		if a.Created > b.Created {
			return -1
		}
		if a.Created < b.Created {
			return 1
		}
		return strings.Compare(b.ID, a.ID)
	})
	return rows, nil
}
func (s *Service) saveServiceCopy(f serviceArchiveFile) (string, error) {
	if f.count() == 0 {
		return "", nil
	}
	s.serviceBackupMu.Lock()
	defer s.serviceBackupMu.Unlock()
	if s.state == "" {
		return "", E(serviceArchiveError, 500)
	}
	raw, e := json.MarshalIndent(f, "", "  ")
	if e != nil || len(raw)+1 > serviceArchiveLimit {
		return "", E(serviceArchiveError, 500)
	}
	if _, e = decodeArchive(raw); e != nil {
		return "", e
	}
	rows, e := s.serviceCopies(f.Realm)
	if e != nil {
		return "", e
	}
	var same []string
	for _, entry := range rows {
		if entry.Kind == f.Kind {
			same = append(same, entry.ID)
		}
	}
	if len(same) > 0 {
		prior, e := s.loadServiceCopy(f.Realm, same[0])
		prior.Created = f.Created
		if e == nil && netEqual(prior, f) {
			return same[0], nil
		}
	}
	// Disambiguate rapid edits in the same second for retention and deduplication.
	id := fmt.Sprintf("%016x", time.Now().UnixNano()) + randHex(8)
	dir := s.archiveDir(f.Realm)
	if writeJSON(filepath.Join(dir, id+".json"), f) != nil {
		return "", E(serviceArchiveError, 500)
	}
	saved, e := s.loadServiceCopy(f.Realm, id)
	if e != nil || !netEqual(saved, f) {
		return "", E(serviceArchiveError, 500)
	}
	for i := 4; i < len(same); i++ {
		if e := os.Remove(filepath.Join(dir, same[i]+".json")); e != nil && !os.IsNotExist(e) {
			return "", E(serviceArchiveError, 500)
		}
	}
	return id, nil
}
func (s *Service) backupNativeServe(snap M, st *serveState) error {
	_, e := s.saveServiceCopy(archiveServe(snap, st))
	return e
}
func (s *Service) backupLANServices(c lanServiceConfig) error {
	_, e := s.saveServiceCopy(archiveLAN(c))
	return e
}
func (s *Service) backupServiceDomains(snap M, c serviceDomainConfig) error {
	_, e := s.saveServiceCopy(archiveDomains(snap, c))
	return e
}
func (s *Service) serviceBackupView() (M, error) {
	snap, e := s.ts.snapshot(true)
	if e != nil {
		return nil, e
	}
	realm := lanPeerRealm(snap)
	s.serviceBackupMu.Lock()
	defer s.serviceBackupMu.Unlock()
	rows, e := s.serviceCopies(realm)
	if e != nil {
		return nil, e
	}
	return M{"copies": rows, "realm": realm, "limit": serviceArchiveLimit}, nil
}

func (s *Service) currentServiceArchive(snap M, kind string) (serviceArchiveFile, error) {
	var f serviceArchiveFile
	switch kind {
	case "lan":
		c, e := s.lanServiceRead(snap)
		if e != nil {
			return f, e
		}
		f = archiveLAN(c)
	case "domains":
		c, e := s.serviceDomainRead(snap)
		if e != nil {
			return f, e
		}
		f = archiveDomains(snap, c)
	case "serve":
		st, e := s.serveState(snap)
		if e != nil {
			return f, e
		}
		f = archiveServe(snap, st)
	default:
		return f, E(serviceArchiveInvalid)
	}
	if f.count() == 0 {
		return f, E("В этом разделе нет доступных для копирования правил.")
	}
	return decodeArchive(jsonBytes(f))
}
func (s *Service) serviceArchive(p M) (M, error) {
	if len(p) != 3 {
		return nil, E(serviceArchiveInvalid)
	}
	snap, e := s.ts.snapshot(true)
	if e != nil {
		return nil, e
	}
	realm := lanPeerRealm(snap)
	if gs(p, "realm") != realm || idOf(gm(snap, "self")) == "" || gs(gm(snap, "prefs"), "ControlURL") == "" {
		return nil, E(lanServiceChanged, 409)
	}
	var f serviceArchiveFile
	switch gs(p, "operation") {
	case "create", "export":
		f, e = s.currentServiceArchive(snap, gs(p, "kind"))
		if e == nil && gs(p, "operation") == "create" {
			id, e := s.saveServiceCopy(f)
			if e != nil {
				return nil, e
			}
			return M{"id": id, "omitted": f.Omitted}, nil
		}
	case "read":
		s.serviceBackupMu.Lock()
		f, e = s.loadServiceCopy(realm, gs(p, "id"))
		s.serviceBackupMu.Unlock()
	case "validate":
		f, e = decodeArchive(jsonBytes(p["file"]))
	default:
		return nil, E(serviceArchiveInvalid)
	}
	if e != nil {
		return nil, e
	}
	if f.count() == 0 {
		return nil, E(serviceArchiveInvalid)
	}
	if f.Kind == "lan" && f.Realm != realm {
		return nil, E("Правила LAN можно восстановить только в исходном профиле роутера.")
	}
	// A later port change must not block download of an older domain backup.
	// The domain planner checks current port reservations after merging.
	return M{"file": f}, nil
}
