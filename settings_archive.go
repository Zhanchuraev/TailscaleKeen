package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const backupPageSize = 25

type backupEntry struct {
	id  string
	mod time.Time
}

// Order by filesystem time as in the original API, with a stable tie-breaker.
// Only decode the selected page, even on routers with many automatic backups.
func (s *Service) backupIndex() []backupEntry {
	dir := filepath.Join(s.state, "backups")
	files, _ := os.ReadDir(dir)
	var items []backupEntry
	for _, f := range files {
		if !backupFileRE.MatchString(f.Name()) || f.IsDir() {
			continue
		}
		item := backupEntry{id: strings.TrimSuffix(f.Name(), ".json")}
		if st, e := f.Info(); e == nil {
			item.mod = st.ModTime()
		}
		items = append(items, item)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].mod.After(items[j].mod) })
	return items
}

func (s *Service) backupRows(entries []backupEntry, summary bool) []M {
	rows := make([]M, 0, len(entries))
	for _, entry := range entries {
		rec, e := s.getBackup(entry.id)
		if e != nil {
			rec = M{"id": entry.id, "damaged": true, "settings": M{}}
			if !entry.mod.IsZero() {
				rec["created_at"] = entry.mod.Unix()
			}
		} else if summary {
			rec = M{"id": entry.id, "created_at": rec["created_at"], "settings": M{"hostname": gs(gm(rec, "settings"), "hostname")}}
		}
		rows = append(rows, rec)
	}
	return rows
}

// Keep the unpaged API for existing clients. The panel only needs summaries.
func (s *Service) backups() []M {
	return s.backupRows(s.backupIndex(), false)
}

func (s *Service) backupPage(page int) M {
	index := s.backupIndex()
	pages := max(1, (len(index)+backupPageSize-1)/backupPageSize)
	page = max(1, min(page, pages))
	start := (page - 1) * backupPageSize
	rows := s.backupRows(index[start:min(start+backupPageSize, len(index))], true)
	return M{"page": page, "pages": pages, "total": len(index), "items": rows}
}

// Validate structure without requiring the original exit peer to be online.
// Availability and route conflicts are checked again by the restore preview.
func backupSettingsValid(settings M) bool {
	if len(settings) == 0 {
		return false
	}
	local := make(M, len(settings))
	for k, v := range settings {
		switch k {
		case "exit_node":
			if _, ok := v.(string); !ok {
				return false
			}
		case "allow_lan":
			if _, ok := v.(bool); !ok {
				return false
			}
		default:
			local[k] = v
		}
	}
	_, _, err := setArgs(local, M{})
	return err == nil
}

func (s *Service) getBackup(id string) (M, error) {
	if !backupIDRE.MatchString(id) {
		return nil, E("Копия не найдена", 404)
	}
	const maxBackupBytes = 2 << 20
	raw, err := readInitFile(filepath.Join(s.state, "backups", id+".json"), maxBackupBytes)
	if os.IsNotExist(err) {
		return nil, E("Копия не найдена", 404)
	}
	var m M
	if err != nil || len(raw) > maxBackupBytes || json.Unmarshal(raw, &m) != nil || m["schema"] != float64(1) ||
		m["id"] != id || !backupSettingsValid(gm(m, "settings")) {
		return nil, E("Не удалось прочитать копию настроек", 422)
	}
	if created, ok := m["created_at"].(float64); !ok || created <= 0 || created > 253402300799 || created != float64(int64(created)) {
		return nil, E("Не удалось прочитать копию настроек", 422)
	}
	return m, nil
}
