package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

// Separate opt-in and generation for visibility and incident records. Do not
// persist the peer map, names, addresses, process IDs or raw health messages.
const (
	eventDays             = 30
	archivedPresenceLimit = 2048
	archivedIncidentLimit = 128
	eventBlockLimit       = 768 << 10
)

type eventBlock struct {
	Realm, Revision, EventID string
	Visibility               []visibilityEvent
	Incidents                []disconnectEvent
	Digest                   string
}

func (b eventBlock) digest() string {
	b.Digest = ""
	return policyRevision(M{"events": b})
}

func eventHistoryFile(dir string) string { return filepath.Join(dir, "events.json") }

func removeEventHistory(dir string) bool {
	name := eventHistoryFile(dir)
	f, err := os.Lstat(name)
	return os.IsNotExist(err) || err == nil && f.Mode().IsRegular() && os.Remove(name) == nil
}

func (h *monitorHistory) configureEventHistory(on bool) {
	p, d := &h.presence, &h.disconnects
	p.extended, d.extended = on, on
	if !on {
		// Once consent is withdrawn, a later opt-in must not bring back
		// expired records that were hidden only by a shorter view window.
		cutoff := time.Now().Unix() - 7*86400
		p.rows = slices.DeleteFunc(p.rows, func(v visibilityEvent) bool { return v.At <= cutoff })
		d.rows = slices.DeleteFunc(d.rows, func(v disconnectEvent) bool { return v.At <= cutoff })
		trim := max(0, len(p.rows)-presenceLimit)
		p.omitted += trim
		p.rows = slices.Clone(p.rows[trim:])
		d.rows = slices.Clone(d.rows[max(0, len(d.rows)-32):])
	}
}

var archivedNode = regexp.MustCompile(`^[0-9a-f]{12}$`)

func (v visibilityEvent) validRecord() bool {
	after := []string{"online", "offline", "expired", "unknown"}
	if v.At <= 0 || v.Seconds < 0 || v.Seconds > v.At || v.Name != "" || !archivedNode.MatchString(v.Node) {
		return false
	}
	switch v.Kind {
	case "appeared":
		return v.Before == "" && slices.Contains(after, v.After)
	case "hidden":
		return slices.Contains(after, v.Before) && v.After == "absent"
	default:
		return v.Kind == v.After && v.Before != v.After && slices.Contains(after[:3], v.Before) && slices.Contains(after[:3], v.After)
	}
}

func (e disconnectEvent) validRecord() bool {
	p := performanceSample{CPU: e.CPU, RAM: e.RAM, Temp: e.Temperature}
	if e.At <= 0 || (e.Recovered != 0 && (e.Recovered <= e.At || e.Interrupted)) || !p.valid() ||
		e.WANKnown < 0 || e.WANKnown > 32 || e.WANUp < 0 || e.WANUp > e.WANKnown || e.WANLost < 0 || e.WANLost > e.WANKnown-e.WANUp || !e.Before.valid() {
		return false
	}
	allowed := []string{"stopped", "expired", "login", "starting", "process", "uplink", "dns", "derp", "cpu", "ram", "temperature", "unknown"}
	if len(e.Signs) == 0 || len(e.Signs) > len(allowed) {
		return false
	}
	for i, sign := range e.Signs {
		if !slices.Contains(allowed, sign) || slices.Contains(e.Signs[:i], sign) || sign == "unknown" && len(e.Signs) > 1 {
			return false
		}
	}
	return true
}

func (h *monitorHistory) restoreEventHistory(dir string, now int64) bool {
	path := eventHistoryFile(dir)
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return true
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return false
	}
	buf, err := readInitFile(path, eventBlockLimit)
	var b eventBlock
	a := &h.archive
	if err != nil || !catalogDecode(bytes.NewReader(buf), eventBlockLimit, &b) || b.Realm != h.realm || b.Revision != a.Revision ||
		b.EventID != a.EventID || b.Digest != b.digest() || len(b.Visibility) > archivedPresenceLimit || len(b.Incidents) > archivedIncidentLimit {
		return false
	}
	for i, v := range b.Visibility {
		if !v.validRecord() || v.At > now || i > 0 && v.At < b.Visibility[i-1].At {
			return false
		}
	}
	for i, e := range b.Incidents {
		if !e.validRecord() || e.At > now || e.Recovered > now || i > 0 && e.At <= b.Incidents[i-1].At {
			return false
		}
	}
	expired := now - eventDays*86400
	p, d := &h.presence, &h.disconnects
	p.rows = slices.DeleteFunc(b.Visibility, func(v visibilityEvent) bool { return v.At <= expired })
	d.rows = slices.DeleteFunc(b.Incidents, func(v disconnectEvent) bool { return v.At <= expired })
	// A new process starts a fresh observation baseline. Never turn downtime
	// into a service outage, a peer transition or a guessed recovery time.
	for i, e := range d.rows {
		if e.Recovered == 0 {
			d.rows[i].Interrupted = true
		}
	}
	if len(p.rows) > 0 {
		p.start = p.rows[0].At
		p.gaps = 1
	}
	a.eventCount = len(p.rows) + len(d.rows)
	a.eventDigest = b.Digest
	return true
}

func (h *monitorHistory) persistEventHistory(dir string, now int64) bool {
	a := &h.archive
	b := eventBlock{Realm: h.realm, Revision: a.Revision, EventID: a.EventID}
	expired := now - eventDays*86400
	for _, v := range h.presence.rows {
		if v.At > expired && v.At <= now {
			v.Name = ""
			b.Visibility = append(b.Visibility, v)
		}
	}
	for _, e := range h.disconnects.rows {
		if e.At > expired && e.At <= now {
			b.Incidents = append(b.Incidents, e)
		}
	}
	if len(b.Visibility)+len(b.Incidents) == 0 {
		a.eventDigest = ""
		return removeEventHistory(dir)
	}
	path := eventHistoryFile(dir)
	info, err := os.Lstat(path)
	if !os.IsNotExist(err) && (err != nil || !info.Mode().IsRegular()) {
		return false
	}
	b.Digest = b.digest()
	if b.Digest == a.eventDigest {
		// Avoid repeating stable writes, but repair damaged or missing data
		// before a clean shutdown would leave us with an unreadable archive.
		if err == nil && info.Mode().Perm() == 0600 {
			raw, e := readInitFile(path, eventBlockLimit)
			var old eventBlock
			if e == nil && catalogDecode(bytes.NewReader(raw), eventBlockLimit, &old) && old.Digest == b.Digest && old.digest() == b.Digest {
				return true
			}
		}
	}
	if writeJSON(path, b) != nil {
		return false
	}
	a.eventDigest = b.Digest
	return true
}
