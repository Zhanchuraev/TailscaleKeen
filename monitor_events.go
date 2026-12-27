package main

import (
	"cmp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// All state belongs to one monitoring scope and is protected by its lock.
// Neither raw health strings nor caller-supplied maps survive an observation.
const monitorEventLimit = 256

type monitorEvents struct {
	issues         map[monitorSignal]monitorIssue
	recent         []monitorNotice
	next           int
	seen           map[string]bool // peers seen online at least once
	primary        map[string]monitorPrimary
	manual, health map[string]bool
}

type monitorSignal struct{ kind, id string }

type monitorPrimary struct {
	owner     string
	withdrawn bool
}

type monitorIssue struct {
	since     int64
	subject   string
	confirmed bool
}

type monitorNotice struct {
	at, duration         int64
	kind, subject, state string
}

func (e *monitorEvents) appendNotice(note monitorNotice) {
	if len(e.recent) < monitorEventLimit {
		e.recent = append(e.recent, note)
		return
	}
	e.recent[e.next] = note
	e.next = (e.next + 1) % monitorEventLimit
}

// Require a second distinct observation before reporting a sampled outage.
// Manual checks and key deadlines are explicit evidence. The first valid
// healthy observation resolves a confirmed issue exactly once.
func (e *monitorEvents) update(now int64, kind, id, subject string, failed, immediate bool) {
	key := monitorSignal{kind, id}
	current, exists := e.issues[key]
	if !failed {
		if exists && current.confirmed {
			e.appendNotice(monitorNotice{now, max(0, now-current.since), kind, current.subject, "recovered"})
		}
		delete(e.issues, key)
		return
	}
	// A gap in the one-minute sampling clock interrupts a pending streak.
	if !exists || (!current.confirmed && now-current.since > 100) {
		current = monitorIssue{since: now, subject: subject}
	}
	if !current.confirmed && (immediate || now > current.since) {
		current.confirmed = true
		e.appendNotice(monitorNotice{current.since, 0, kind, current.subject, "problem"})
	}
	if e.issues == nil {
		e.issues = make(map[monitorSignal]monitorIssue)
	}
	e.issues[key] = current
}

func monitorEventName(node M) string {
	text := strings.TrimSpace(gs(node, "HostName"))
	if text == "" {
		text = strings.TrimSuffix(gs(node, "DNSName"), ".")
	}
	if text == "" {
		text = idOf(node)
	}
	if len(text) > 96 {
		text = text[:96]
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || strings.ContainsRune("<>&", r) {
			return -1
		}
		return r
	}, scrub(text))
}

func (e *monitorEvents) keyExpiry(at time.Time, id, name string, node M) bool {
	expiry, err := time.Parse(time.RFC3339, gs(node, "KeyExpiry"))
	valid := err == nil && !expiry.IsZero()
	expired := gb(node, "Expired") || valid && !expiry.After(at)
	if expired {
		// Expiration supersedes the warning, it is not a recovery.
		delete(e.issues, monitorSignal{"key_soon", id})
	} else if err == nil || node["KeyExpiry"] == nil {
		e.update(at.Unix(), "key_soon", id, name, valid && expiry.Sub(at) <= 14*24*time.Hour, true)
	} else {
		// An invalid timestamp cannot establish that the key was renewed.
		return e.issues[monitorSignal{"key_expired", id}].confirmed
	}
	e.update(at.Unix(), "key_expired", id, name, expired, true)
	return expired
}

func (e *monitorEvents) observe(at time.Time, snap, routing M) {
	now := at.Unix()
	e.update(now, "snapshot", "", "", snap == nil, false)
	if snap == nil {
		return // a failed read says nothing about reachability
	}
	self, prefs := gm(snap, "self"), gm(snap, "prefs")
	name := monitorEventName(self)
	expired := e.keyExpiry(at, "", name, self)
	if prefs["WantRunning"] == false || expired {
		delete(e.issues, monitorSignal{"self", ""})
		return
	}
	offline := gs(snap, "backend_state") != "Running" || snap["online"] != true
	e.update(now, "self", "", name, offline, false)
	if offline {
		return // don't report all the peers as offline too
	}
	e.clientHealth(now, snap["health"])

	raw, ok := snap["peers"].([]M)
	if !ok || len(raw) > monitorRoutePeerLimit {
		return
	}
	peers := make(map[string]M, len(raw))
	for _, peer := range raw {
		id := idOf(peer)
		if !lanPeerID.MatchString(id) || peers[id] != nil {
			return // incomplete peer sets cannot establish withdrawals
		}
		peers[id] = peer
	}
	if e.seen == nil {
		e.seen = make(map[string]bool)
	}
	for id := range e.seen {
		if peers[id] == nil {
			delete(e.seen, id)
			delete(e.issues, monitorSignal{"peer", id})
			delete(e.issues, monitorSignal{"key_soon", id})
			delete(e.issues, monitorSignal{"key_expired", id})
		}
	}
	for id, peer := range peers {
		label := monitorEventName(peer)
		expired := e.keyExpiry(at, id, label, peer)
		online, known := peer["Online"].(bool)
		// Don't flood the journal with sleeping devices at panel startup.
		e.seen[id] = e.seen[id] || (known && online && !expired)
		if expired {
			delete(e.issues, monitorSignal{"peer", id})
			e.seen[id] = false
		} else if known && e.seen[id] {
			e.update(now, "peer", id, label, !online, false)
		}
	}
	if prefs["RouteAll"] == false {
		for prefix := range e.primary {
			delete(e.issues, monitorSignal{"route", prefix})
		}
		e.primary = nil
	} else if gb(prefs, "RouteAll") {
		e.observeRoutes(now, peers, routing)
	}
}

// A primary route can change owners without an outage. Check the prefix,
// never a (peer, prefix) pair. Missing table 52 evidence is not a negative.
func (e *monitorEvents) observeRoutes(now int64, peers map[string]M, routing M) {
	current := make(map[string]monitorPrimary)
	budget := monitorRouteLimit
	reader := monitorRouteMap{complete: true}
	for id, peer := range peers {
		if !gb(peer, "Online") || !e.seen[id] {
			continue
		}
		for _, raw := range monitorRouteList[string](&reader, peer["PrimaryRoutes"], budget) {
			budget--
			p, ok := nativePrefix(raw)
			if !ok {
				return
			}
			if p.Bits() != 0 {
				current[p.String()] = monitorPrimary{owner: id}
			}
		}
	}
	if reader.truncated || !reader.complete {
		return
	}
	installed := make(map[string]bool)
	if !gb(routing, "truncated") {
		for _, row := range monitorRouteList[M](&reader, routing["routes"], monitorRouteLimit) {
			if present, ok := row["installed"].(bool); ok && gs(row, "source") == "peer" {
				installed[gs(row, "prefix")] = present
			}
		}
	}
	for prefix := range current {
		if present, known := installed[prefix]; known {
			e.update(now, "route", prefix, prefix, !present, false)
		} else if e.primary[prefix].withdrawn {
			// An announcement alone is sufficient to resolve a withdrawal,
			// but not a known installation failure.
			e.update(now, "route", prefix, prefix, false, false)
		}
	}
	for prefix, old := range e.primary {
		if _, ok := current[prefix]; ok {
			continue
		}
		// A removed or offline peer is already accounted for. A disappearing
		// prefix still served by a different online peer has no interruption.
		if peer := peers[old.owner]; gb(peer, "Online") && e.seen[old.owner] && len(current) < monitorRouteLimit {
			current[prefix] = monitorPrimary{owner: old.owner, withdrawn: true}
			e.update(now, "route", prefix, prefix, true, false)
		} else {
			delete(e.issues, monitorSignal{"route", prefix})
		}
	}
	e.primary = current
}

// Passive warnings and explicit probes are independent. Silence in Health
// does not prove a manual DNS or DERP check now succeeds.
func (e *monitorEvents) clientHealth(now int64, raw any) {
	if raw == nil {
		return
	}
	reader := monitorRouteMap{complete: true}
	flags := map[string]bool{}
	for _, msg := range monitorRouteList[string](&reader, raw, 64) {
		if len(msg) > 2048 {
			return
		}
		for _, word := range strings.FieldsFunc(strings.ToLower(msg), func(r rune) bool { return !unicode.IsLetter(r) }) {
			switch word {
			case "dns", "derp":
				flags[word] = true
			case "magicdns":
				flags["magic"] = true
			}
		}
	}
	if reader.truncated || !reader.complete {
		return
	}
	e.health = flags
	for _, kind := range []string{"dns", "magic", "derp"} {
		e.update(now, kind, "", "", flags[kind] || e.manual[kind], false)
	}
}

func (e *monitorEvents) checks(at time.Time, checks M) {
	if e.manual == nil {
		e.manual = map[string]bool{}
	}
	for _, field := range []string{"dns", "magic", "derp", "mtu_state"} {
		kind := strings.TrimSuffix(field, "_state")
		switch gs(checks, field) {
		case "off", "na":
			delete(e.manual, kind)
			if !e.health[kind] {
				delete(e.issues, monitorSignal{kind, ""})
			}
		case "warn", "ok":
			e.manual[kind] = gs(checks, field) == "warn"
			if e.manual[kind] || !e.health[kind] {
				e.update(at.Unix(), kind, "", "", e.manual[kind], true)
			}
		}
	}
}

func monitorNoticeOrder(a, b monitorNotice) int {
	return cmp.Or(cmp.Compare(b.at, a.at), cmp.Compare(a.kind, b.kind), cmp.Compare(a.subject, b.subject))
}

func monitorNoticeRows(items []monitorNotice) []M {
	slices.SortFunc(items, monitorNoticeOrder)
	limit := min(len(items), monitorEventLimit)
	rows := make([]M, 0, limit)
	for _, n := range items[:limit] {
		rows = append(rows, M{"at": n.at, "kind": n.kind, "subject": n.subject, "state": n.state, "duration": n.duration})
	}
	return rows
}

func (e *monitorEvents) count() int {
	total := 0
	for _, issue := range e.issues {
		if issue.confirmed {
			total++
		}
	}
	return total
}

// Only report repeated unanswered probes of explicitly watched devices.
// A skipped sample is not another failure and must not clear an alert.
func (e *monitorEvents) probeLoss(at time.Time, snap M, ids []string, quality [monitorMaxPeers]peerQuality) {
	for key := range e.issues {
		if key.kind == "probe" && !slices.Contains(ids, key.id) {
			delete(e.issues, key)
		}
	}
	for i, id := range ids {
		q := quality[i]
		peer, _ := monitorPeer(snap, id)
		if peer == nil || !gb(peer, "Online") || gb(peer, "Expired") {
			delete(e.issues, monitorSignal{"probe", id})
		} else if q.Tried {
			e.update(at.Unix(), "probe", id, monitorEventName(peer), q.RTT < 0, false)
		}
	}
}

func (e *monitorEvents) lists(now time.Time) (alerts, events []M) {
	var active []monitorNotice
	for key, issue := range e.issues {
		if issue.confirmed {
			active = append(active, monitorNotice{issue.since, max(0, now.Unix()-issue.since), key.kind, issue.subject, "problem"})
			// Limit scratch space even if a large set of prefixes vanishes.
			if len(active) == 2*monitorEventLimit {
				slices.SortFunc(active, monitorNoticeOrder)
				active = active[:monitorEventLimit]
			}
		}
	}
	return monitorNoticeRows(active), monitorNoticeRows(slices.Clone(e.recent))
}
