package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Separate consent. Keep a day of path changes, never an identity table,
// last active path or a raw peer map. A cold sampler starts a new baseline.
type pathBlock struct {
	Realm, Revision, PathID string
	Rows                    []pathHistoryRow
	Own                     []int64
	Digest                  string
}

func (b pathBlock) digest() string {
	b.Digest = ""
	return policyRevision(M{"paths": b})
}

func pathHistoryFile(dir string) string { return filepath.Join(dir, "paths.json") }

func removePathHistory(dir string) bool {
	name := pathHistoryFile(dir)
	f, err := os.Lstat(name)
	return os.IsNotExist(err) || err == nil && f.Mode().IsRegular() && os.Remove(name) == nil
}

// The prefix cannot occur in a live ID (lanPeerID). Never double-hash
// records that survive more than one restart.
func savedPathID(realm, id string) string {
	if strings.HasPrefix(id, "~") {
		return id
	}
	return "~" + policyRevision(M{"realm": realm, "observer_peer": id})
}

func (h *monitorHistory) localOutages(start, now int64) []int64 {
	var times []int64
	for _, at := range h.presence.paths.own {
		if at >= start && at <= now {
			times = append(times, at)
		}
	}
	for _, e := range h.disconnects.rows {
		if e.At >= start && e.At <= now && !slices.Contains(e.Signs, "stopped") {
			times = append(times, e.At)
		}
	}
	slices.Sort(times)
	times = slices.Compact(times)
	return times[max(0, len(times)-archivedIncidentLimit):]
}

func readPathBlock(path string) (pathBlock, bool) {
	var b pathBlock
	const limit = 64 << 10
	raw, e := readInitFile(path, limit)
	ok := e == nil && catalogDecode(bytes.NewReader(raw), limit, &b) && len(b.Rows) <= pathJournalLimit && len(b.Own) <= archivedIncidentLimit && b.Digest == b.digest()
	return b, ok
}

func (h *monitorHistory) persistPathHistory(dir string, now int64) bool {
	a := &h.archive
	b := pathBlock{Realm: h.realm, Revision: a.Revision, PathID: a.PathID, Own: h.localOutages(now-86400, now)}
	for _, v := range h.presence.paths.rows {
		if v.at < now-86400 || v.at > now {
			continue
		}
		b.Rows = append(b.Rows, pathHistoryRow{savedPathID(h.realm, v.id)[1:], v.at, v.before, v.after})
	}
	if len(b.Own)+len(b.Rows) == 0 {
		a.pathDigest = ""
		return removePathHistory(dir)
	}
	path := pathHistoryFile(dir)
	info, e := os.Lstat(path)
	if !os.IsNotExist(e) && (e != nil || !info.Mode().IsRegular()) {
		return false
	}
	b.Digest = b.digest()
	if b.Digest == a.pathDigest && e == nil && info.Mode().Perm() == 0600 {
		if prev, ok := readPathBlock(path); ok && prev.Digest == b.Digest {
			return true
		}
	}
	if writeJSON(path, b) != nil {
		return false
	}
	a.pathDigest = b.Digest
	return true
}

func (h *monitorHistory) restorePathHistory(dir string, now int64) bool {
	a := &h.archive
	path := pathHistoryFile(dir)
	f, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return true
	}
	if e != nil || !f.Mode().IsRegular() || f.Mode().Perm() != 0600 {
		return false
	}
	b, ok := readPathBlock(path)
	if !ok || b.Realm != h.realm || b.Revision != a.Revision || b.PathID != a.PathID || b.PathID == "" {
		return false
	}
	j := pathJournal{}
	for i, at := range b.Own {
		if at <= 0 || at > now || i > 0 && b.Own[i-1] >= at {
			return false
		}
		if at >= now-86400 {
			j.selfOffline(at)
		}
	}
	// Offline changes are confirmed one sample later. Order is strict per
	// device, but different devices may have interleaved timestamps.
	seen := make(map[string]int64)
	for _, r := range b.Rows {
		if !serviceScopeRE.MatchString(r.Key) || r.At <= seen[r.Key] || r.At > now || !validTransition(r.Before, r.After) {
			return false
		}
		seen[r.Key] = r.At
		if r.At >= now-86400 {
			j.add(pathTransition{r.At, "~" + r.Key, r.Before, r.After})
		}
	}
	h.presence.paths = j
	a.pathCount = len(j.own) + len(j.rows)
	a.pathDigest = b.Digest
	return true
}
