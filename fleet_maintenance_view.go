package main

import (
	"bytes"
	"encoding/json"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"time"
)

const (
	fleetLogLimit     = 20
	fleetAlertLimit   = 20
	fleetBackupBudget = 2 << 20
)

// Only account for events belonging to this profile. Local CLI output,
// request parameters, login records and the details map never cross the wire.
func fleetLogName(name string) bool {
	switch name {
	case "fleet_control_apply", "fleet_control_confirm", "fleet_control_rollback", "fleet_control_failed",
		"fleet_restart_panel", "fleet_restart_client", "fleet_restart_failed", "fleet_restore", "backup_created":
		return true
	}
	return false
}

func (s *Service) fleetAuditRows(realm string) []M {
	return s.fleetJournalRows(realm, false)
}

// Keep the legacy control reply within its original event vocabulary.
func (s *Service) fleetJournalRows(realm string, expanded bool) []M {
	return s.journalRowsMatching(realm, func(event string) bool { return fleetLogName(event) || expanded && fleetExtraLogName(event) })
}

func (s *Service) journalRowsMatching(realm string, allowed func(string) bool) []M {
	rows := []M{}
	if !serviceScopeRE.MatchString(realm) {
		return rows
	}
	s.auditMu.Lock()
	buf, err := readInitFile(s.audit, 544<<10)
	s.auditMu.Unlock()
	if err != nil {
		return rows
	}
	for len(buf) > 0 && len(rows) < fleetLogLimit {
		i := bytes.LastIndexByte(buf, '\n')
		line := buf[i+1:]
		buf = buf[:max(0, i)]
		var row struct {
			At      int64
			Event   string
			Details struct{ Realm string }
		}
		if len(line) > 0 && len(line) <= 4096 && json.Unmarshal(line, &row) == nil &&
			row.Details.Realm == realm && allowed(row.Event) && row.At > 0 && row.At <= 253402300799 {
			rows = append(rows, M{"at": row.At, "event": row.Event})
		}
	}
	return rows
}

func fleetNoticeKind(kind string) bool {
	switch kind {
	case "self", "peer", "key_soon", "key_expired", "snapshot", "route", "dns", "magic", "derp", "mtu":
		return true
	}
	return false
}

func fleetNoticeSubject(kind, subject string) string {
	if kind == "route" {
		prefix, e := netip.ParsePrefix(subject)
		if e == nil && prefix.Masked().String() == subject {
			return subject
		}
		return ""
	}
	return fleetLabel(subject)
}

func fleetTrimNotices(rows []M) []M {
	out := make([]M, 0, min(fleetAlertLimit, len(rows)))
	for _, row := range rows {
		kind := gs(row, "kind")
		if !fleetNoticeKind(kind) {
			continue
		}
		row["subject"] = fleetNoticeSubject(kind, gs(row, "subject"))
		out = append(out, row)
		if len(out) == fleetAlertLimit {
			break
		}
	}
	return out
}

func (s *Service) fleetMonitoring(realm string) (M, []M, []M) {
	s.monitor.historyMu.Lock()
	defer s.monitor.historyMu.Unlock()
	h := &s.monitor.history
	if h.realm != realm || len(h.points) == 0 {
		return nil, []M{}, []M{}
	}
	last := h.points[(h.next+monitorCapacity-1)%monitorCapacity]
	b := monitorBucket{stamp: last.at}
	b.include(last)
	alerts, events := h.events.lists(time.Now())
	// Control has a closed schema shared with older panels. Only the history
	// endpoint and the negotiated fleet summary carry performance samples.
	point, legacy := b.point(), M{}
	for _, key := range []string{"at", "online", "total", "latency", "loss", "rx", "tx"} {
		legacy[key] = point[key]
	}
	return legacy, fleetTrimNotices(alerts), fleetTrimNotices(events)
}

// This workflow restores only reversible boolean preferences. It never
// imports arbitrary JSON or selects a server, a route, or a new identity.
func fleetRestorable(settings M) M {
	out := M{}
	for _, key := range []string{"accept_dns", "accept_routes", "snat", "stateful"} {
		if v, ok := settings[key].(bool); ok {
			out[key] = v
		}
	}
	return out
}

func (s *Service) fleetBackupRows(snap M) ([]M, M) {
	rows, prefs := []M{}, M{}
	server := gs(gm(snap, "prefs"), "ControlURL")
	dir := filepath.Join(s.state, "backups")
	if fi, e := os.Lstat(dir); e != nil || !fi.IsDir() || server == "" {
		return rows, prefs
	}
	remaining := int64(fleetBackupBudget)
	index := s.backupIndex()
	for _, b := range index[:min(len(index), backupPageSize)] {
		fi, e := os.Lstat(filepath.Join(dir, b.id+".json"))
		if e != nil || !fi.Mode().IsRegular() || fi.Size() > remaining {
			continue
		}
		remaining -= fi.Size()
		item, e := s.getBackup(b.id)
		if e != nil || gs(item, "server") != server {
			continue
		}
		flags := fleetRestorable(gm(item, "settings"))
		if len(flags) == 0 {
			continue
		}
		prefs[b.id] = flags
		rows = append(rows, M{"id": b.id, "created_at": item["created_at"]})
	}
	return rows, prefs
}

func (s *Service) fleetMaintenanceView(snap M) M {
	realm := monitorRealm(snap)
	point, alerts, events := s.fleetMonitoring(realm)
	backups, prefs := s.fleetBackupRows(snap)
	mtu := 0
	if link, e := net.InterfaceByName(s.tun); e == nil && link.MTU > 0 {
		mtu = link.MTU
	}
	return M{
		"revision": policyRevision(M{"realm": realm, "settings": prefs}),
		"monitor":  point, "alerts": alerts, "events": events, "logs": s.fleetAuditRows(realm),
		"health_count": len(gl(snap, "health")), "mtu": mtu, "backups": backups,
	}
}

// Peer responses are untrusted even after the caller was authenticated. Reject
// extra fields, free-form log text, unverifiable backup IDs and malformed rates.
func fleetMaintenanceValid(m M) bool {
	number := func(raw any, limit float64) bool {
		n, ok := raw.(float64)
		return ok && n >= 0 && n <= limit
	}
	integer := func(raw any, limit float64) bool {
		return number(raw, limit) && float64(int64(raw.(float64))) == raw
	}
	if len(m) != 8 || !serviceScopeRE.MatchString(gs(m, "revision")) || !integer(m["mtu"], 1<<20) || !integer(m["health_count"], 1<<20) {
		return false
	}
	if raw, ok := m["monitor"]; !ok {
		return false
	} else if raw != nil {
		p := gm(m, "monitor")
		if len(p) != 7 || !integer(p["at"], 253402300799) {
			return false
		}
		for key, limit := range map[string]float64{"online": 1 << 24, "total": 1 << 24, "latency": 6e4, "loss": 100, "rx": 1e19, "tx": 1e19} {
			x, exists := p[key]
			if !exists || x != nil && !number(x, limit) {
				return false
			}
		}
	}
	for key, limit := range map[string]int{"alerts": fleetAlertLimit, "events": fleetAlertLimit, "logs": fleetLogLimit, "backups": backupPageSize} {
		rows := gl(m, key)
		if rows == nil || len(rows) > limit {
			return false
		}
		for _, raw := range rows {
			row, ok := raw.(M)
			if !ok {
				return false
			}
			if key == "backups" {
				if len(row) != 2 || !backupIDRE.MatchString(gs(row, "id")) || !integer(row["created_at"], 253402300799) {
					return false
				}
				continue
			}
			if !integer(row["at"], 253402300799) {
				return false
			}
			if key == "logs" {
				if len(row) != 2 || !fleetLogName(gs(row, "event")) {
					return false
				}
				continue
			}
			k, state := gs(row, "kind"), gs(row, "state")
			if len(row) != 5 || !fleetNoticeKind(k) || !integer(row["duration"], 253402300799) ||
				state != "problem" && !(key == "events" && state == "recovered") ||
				row["subject"] != fleetNoticeSubject(k, gs(row, "subject")) {
				return false
			}
		}
	}
	return true
}
