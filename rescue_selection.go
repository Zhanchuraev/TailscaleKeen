package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Keep the job response small on embedded devices. If the inventory is
// incomplete the legacy all-settings flow remains, never a partial preview.
const rescueChoices = 256

type rescueEntry struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

func rescueVisibleName(s string) bool {
	return len(s) <= 240 && utf8.ValidString(s) && strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) }) < 0
}
func rescueIndex(stats rescueStats) []rescueEntry {
	var rows []rescueEntry
	if stats.Index == "" || json.Unmarshal([]byte(stats.Index), &rows) != nil || len(rows) != stats.Settings || len(rows) > rescueChoices {
		return nil
	}
	return rows
}
func rescueSelect(rows []rescueEntry, ids []string) (map[int]bool, int64, error) {
	if len(ids) == 0 || len(ids) > len(rows) {
		return nil, 0, errRescue
	}
	chosen := map[int]bool{}
	var bytes int64
	for _, str := range ids {
		id, err := strconv.Atoi(str)
		if err != nil || strconv.Itoa(id) != str || id < 1 || id > len(rows) || rows[id-1].ID != id || chosen[id] {
			return nil, 0, errRescue
		}
		chosen[id] = true
		bytes += rows[id-1].Bytes
	}
	return chosen, bytes, nil
}
