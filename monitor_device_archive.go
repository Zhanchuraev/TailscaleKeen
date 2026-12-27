package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Opt-in only. One rotating file per UTC day. No addresses, labels, raw
// identities, absolute counters or outage details are written to Entware.
type deviceBlock struct {
	Realm, Revision string
	Day             int64
	Rows            map[string]deviceBin
	Digest          string
}

func (b deviceBlock) digest() string {
	return policyRevision(M{"realm": b.Realm, "revision": b.Revision, "day": b.Day, "rows": b.Rows})
}
func deviceSlot(dir string, day int64) string {
	return filepath.Join(dir, fmt.Sprintf("devices-%02d.json", day%30))
}

func (d *deviceLedger) persist(dir, realm, revision string, force bool) error {
	if d.stamp <= 0 || d.saved == d.stamp || !force && d.saved/3600 == d.stamp/3600 {
		return nil
	}
	day := (d.stamp - 1) / 86400
	first := day
	if d.saved != 0 && (d.saved-1)/86400 == day-1 {
		first--
	}
	for slot := first; slot <= day; slot++ {
		b := deviceBlock{Realm: realm, Revision: revision, Day: slot, Rows: make(map[string]deviceBin)}
		for id, s := range d.data {
			row := s.days[slot%30]
			if int64(row.Slot) == slot && row.Seconds > 0 {
				b.Rows[id] = row
			}
		}
		if len(b.Rows) == 0 {
			continue
		}
		b.Digest = b.digest()
		if err := writeJSON(deviceSlot(dir, slot), b); err != nil {
			return err
		}
	}
	d.saved = d.stamp
	return nil
}

func (d *deviceLedger) restore(dir, realm, revision string, now time.Time) int {
	d.data = make(map[string]*deviceSeries)
	skipped := 0
	day := (now.Unix() - 1) / 86400
	for slot := day; slot >= day-29 && slot >= 0; slot-- {
		raw, err := readInitFile(deviceSlot(dir, slot), 256<<10)
		if os.IsNotExist(err) {
			continue
		}
		var b deviceBlock
		if err != nil || !catalogDecode(bytes.NewReader(raw), 256<<10, &b) || len(b.Rows) > monitoredDevices || b.Digest != b.digest() {
			skipped++
			continue
		}
		if b.Day != slot || b.Realm != realm || b.Revision != revision {
			continue
		}
		for id, row := range b.Rows {
			if !serviceScopeRE.MatchString(id) || int64(row.Slot) != slot || row.Seconds == 0 || row.Seconds > 86500 || max(row.RX, row.TX) > uint64(row.Seconds)*12_500_000_000 {
				skipped++
				continue
			}
			if d.data[id] == nil {
				if len(d.data) >= monitoredDevices {
					continue
				}
				d.data[id] = &deviceSeries{}
			}
			d.data[id].days[slot%30] = row
		}
	}
	return skipped
}
