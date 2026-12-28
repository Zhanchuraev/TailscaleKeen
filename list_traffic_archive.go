package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Persist aggregates only. Files are ring slots scoped to the monitor
// profile and its current archive generation, never a connection log.
type listTrafficBlock struct {
	Realm, Revision, Digest string
	Data                    *listDay
}

func (b listTrafficBlock) digest() string {
	return policyRevision(M{"realm": b.Realm, "revision": b.Revision, "data": b.Data})
}
func listTrafficSlot(dir string, day int64) string {
	return filepath.Join(dir, fmt.Sprintf("lists-%02d.json", day%listDaySlots))
}

func (l *listTrafficLog) persist(dir, realm, revision string, force bool) error {
	if l.stamp == 0 || l.stamp == l.saved || !force && l.stamp/3600 == l.saved/3600 {
		return nil
	}
	// Include any still-retained in-memory totals when first enabled.
	for _, d := range l.days {
		if d == nil || d.At <= l.saved || d.At <= l.stamp-listDaySlots*86400 {
			continue
		}
		b := listTrafficBlock{Realm: realm, Revision: revision, Data: d}
		b.Digest = b.digest()
		if err := writeJSON(listTrafficSlot(dir, d.Day), b); err != nil {
			return err
		}
	}
	l.saved = l.stamp
	return nil
}

func (d *listDay) valid(now int64) bool {
	if d == nil || d.At <= 0 || d.At > now || d.Day != d.At/86400 || len(d.Lists) > listSeriesLimit || d.Lists == nil {
		return false
	}
	for i, h := range d.Hours {
		if int64(i) > d.At/3600%24 && h != (listHour{}) {
			return false
		}
		if min(h.Samples, h.Missing, h.Unmetered, h.Ambiguous, h.Resets, h.Skipped, h.Baselines) < 0 ||
			h.Samples > 120 || h.Missing > 120 || max(h.Unmetered, h.Ambiguous, h.Resets, h.Skipped, h.Baselines) > 120*16384 {
			return false
		}
	}
	for id, bins := range d.Lists {
		if !serviceScopeRE.MatchString(id) || bins == nil {
			return false
		}
		for i, pair := range bins {
			if max(pair[0], pair[1]) > listHourMax || d.Hours[i].Samples == 0 && pair != [2]uint64{} {
				return false
			}
		}
	}
	return true
}
func (l *listTrafficLog) restore(dir, realm, revision string, now time.Time) int {
	const maxBytes = 192 << 10
	skipped := 0
	day := now.Unix() / 86400
	for slot := day; slot >= 0 && slot > day-listDaySlots; slot-- {
		raw, err := readInitFile(listTrafficSlot(dir, slot), maxBytes)
		if os.IsNotExist(err) {
			continue
		}
		var b listTrafficBlock
		if err != nil || len(raw) > maxBytes || !catalogDecode(bytes.NewReader(raw), maxBytes, &b) || b.Digest != b.digest() || !b.Data.valid(now.Unix()) {
			skipped++
			continue
		}
		if b.Realm != realm || b.Revision != revision || b.Data.Day != slot {
			continue
		}
		l.days[slot%listDaySlots] = b.Data
		l.stamp = max(l.stamp, b.Data.At)
	}
	l.saved = l.stamp
	l.prev, l.last = nil, 0
	return skipped
}

func removeListArchive(dir string) bool {
	ok := true
	for day := int64(0); day < listDaySlots; day++ {
		path := listTrafficSlot(dir, day)
		fi, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !fi.Mode().IsRegular() || os.Remove(path) != nil {
			ok = false
		}
	}
	return ok
}
