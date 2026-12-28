package main

import (
	"context"
	"net/http"
	"net/netip"
	"sync"
	"time"
)

// Value types keep the grant snapshot immutable, including on an unsuccessful edit.
type linkAllowance struct {
	Limit     int64
	Used      int64
	SpeedKiB  int    `json:",omitempty"`
	Subfolder string `json:",omitempty"`
}
type linkRecipient struct {
	Name      string
	Hash      string
	Allowance linkAllowance
}

const extraRecipients = 8

func (q linkAllowance) valid() bool {
	return q.SpeedKiB >= 0 && q.SpeedKiB <= 1048576 && (q.Subfolder == "" || len(q.Subfolder) <= 512 && usbPathOK(q.Subfolder)) && q.Limit >= 0 && q.Limit <= 1000000 && q.Used >= 0 && q.Used <= 1000000
}

func (l *publicLink) validDelivery() bool {
	if l.ProxyAddress && (l.Mode != "vps" || l.UploadMiB != 0) {
		return false
	}
	if l.Primary.Subfolder != "" || !l.Presentation.valid() || (l.UploadMiB > 0 && l.Presentation != (linkPresentation{})) {
		return false
	}
	if l.SpeedKiB < 0 || l.SpeedKiB > 1048576 || !l.Primary.valid() {
		return false
	}
	if l.UploadMiB != 0 && (l.Paused || l.SpeedKiB != 0 || l.Primary != (linkAllowance{}) || l.Guests != ([extraRecipients]linkRecipient{})) {
		return false
	}
	if l.Password == "" && (l.Primary != (linkAllowance{}) || l.Guests != ([extraRecipients]linkRecipient{})) {
		return false
	}
	seen := map[string]bool{l.loginName(): true}
	for _, u := range l.Guests {
		if u == (linkRecipient{}) {
			continue
		}
		if !validLinkUsername(u.Name) || seen[u.Name] || !linkHashPattern.MatchString(u.Hash) || !u.Allowance.valid() || (!l.Folder && u.Allowance.Subfolder != "") {
			return false
		}
		seen[u.Name] = true
	}
	return true
}

func (l *publicLink) lookupLogin(name string) (string, *linkAllowance) {
	if name == "" || l.Password == "" {
		return "", nil
	}
	if name == l.loginName() {
		return l.Password, &l.Primary
	}
	for i := range l.Guests {
		u := &l.Guests[i]
		if u.Name == name {
			return u.Hash, &u.Allowance
		}
	}
	return "", nil
}

func (l *publicLink) recipientRows() []M {
	rows := []M{}
	if l.Password == "" || l.UploadMiB > 0 {
		return rows
	}
	add := func(name string, q linkAllowance) {
		rows = append(rows, M{"name": name, "limit": q.Limit, "used": q.Used, "speedKiB": q.SpeedKiB, "subfolder": q.Subfolder})
	}
	add(l.loginName(), l.Primary)
	for _, u := range l.Guests {
		if u.Name != "" {
			add(u.Name, u.Allowance)
		}
	}
	return rows
}

// Keep the durable reservation under shares.mu as the final check. The
// snapshot here also covers HEAD, landing pages and directory listings.
func (l *publicLink) accountSlot(name string) int {
	for i, u := range l.Guests {
		if name != "" && name == u.Name {
			return i + 1
		}
	}
	return 0
}
func (g *linkGrant) pageQuota(r *http.Request) (publicLink, int64) {
	l := g.link
	count := g.count.Load()
	if l.Password != "" {
		name, _, _ := r.BasicAuth()
		if _, q := l.lookupLogin(name); q != nil && q.Limit > 0 {
			used := g.charged[l.accountSlot(name)].Load()
			if l.Limit == 0 || q.Limit-used < l.Limit-count {
				l.Limit = q.Limit
				return l, used
			}
		}
	}
	return l, count
}

// A zero limit disables future charging. Retain previous reservations so
// resetting access or changing a password never silently resets a quota.
func (l *publicLink) editRecipient(p M) bool {
	name := gs(p, "name")
	if l.Password == "" || !validLinkUsername(name) {
		return false
	}
	_, quota := l.lookupLogin(name)
	limit, valid := nativeInteger(p["limit"], 0, 1000000)
	settings := linkAllowance{Limit: int64(limit)}
	if quota != nil {
		settings = *quota
		settings.Limit = int64(limit)
	}
	n := len(p)
	if v, ok := p["speedKiB"]; ok {
		speed, validSpeed := nativeInteger(v, 0, 1048576)
		if !validSpeed {
			return false
		}
		settings.SpeedKiB = speed
		n--
	}
	if v, ok := p["subfolder"]; ok {
		path, typed := v.(string)
		if !typed || !l.Folder || name == l.loginName() {
			return false
		}
		settings.Subfolder = path
		n--
	}
	if !settings.valid() {
		return false
	}
	switch gs(p, "mode") {
	case "remove":
		if len(p) != 2 || quota == nil || name == l.loginName() {
			return false
		}
		for i, u := range l.Guests {
			if u.Name == name {
				l.Guests[i] = linkRecipient{}
				return true
			}
		}
	case "quota":
		if n != 3 || !valid || quota == nil {
			return false
		}
		*quota = settings
		return true
	case "add", "update":
		pwd, ok := p["password"].(string)
		insert := gs(p, "mode") == "add"
		if !valid || n != 4 || !ok || name == l.loginName() || insert != (quota == nil) {
			return false
		}
		for i, u := range l.Guests {
			if insert && u.Name == "" || !insert && u.Name == name {
				var user publicLink
				if !user.setCredentials(name, pwd) {
					return false
				}
				l.Guests[i] = linkRecipient{Name: name, Hash: user.Password, Allowance: settings}
				return true
			}
		}
	}
	return false
}

func linkExpiry(value any) (int64, bool) {
	switch v := value.(type) {
	case float64:
		if v >= 0 && v <= 253402300799 && v == float64(int64(v)) {
			return int64(v), true
		}
	case int:
		return int64(v), v >= 0 && int64(v) <= 253402300799
	}
	return 0, false
}

func (l *publicLink) setDelivery(p M) bool {
	paused, ok := p["paused"].(bool)
	speed, valid := nativeInteger(p["speedKiB"], 0, 1048576)
	end, hasEnd := linkExpiry(p["expires"])
	n := len(p)
	if flag, present := p["proxyAddress"]; present {
		trust, isBool := flag.(bool)
		if !isBool || l.Mode != "vps" {
			return false
		}
		l.ProxyAddress = trust
		n--
	}
	if n != 3 || !ok || !valid || !hasEnd || end != 0 && int64(end) <= time.Now().Unix() {
		return false
	}
	l.Paused, l.SpeedKiB, l.Expires = paused, speed, int64(end)
	return true
}

// Pace all simultaneous readers of a publication on a single timeline.
// Do not keep a grant or the service mutex locked while waiting for the client.
type linkPacer struct {
	mu   sync.Mutex
	next time.Time
}

func (p *linkPacer) reserve(n, speed int) time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	if p.next.Before(now) {
		p.next = now
	}
	p.next = p.next.Add(time.Duration(int64(n) * int64(time.Second) / (int64(speed) * 1024)))
	return p.next
}

func (w *linkWriter) paceChunk(size int) bool {
	var end time.Time
	if speed := w.grant.link.SpeedKiB; speed > 0 {
		end = w.grant.pace.reserve(size, speed)
	}
	if w.personalSpeed > 0 {
		if own := w.personal.reserve(size, w.personalSpeed); own.After(end) {
			end = own
		}
	}
	return end.IsZero() || waitLinkChunk(w.stream, w.request, time.Until(end))
}

func (p *linkPacer) wait(ctx, request context.Context, n, speed int) bool {
	return waitLinkChunk(ctx, request, time.Until(p.reserve(n, speed)))
}
func waitLinkChunk(ctx, request context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return ctx.Err() == nil && request.Err() == nil
	case <-request.Done():
		return false
	case <-ctx.Done():
		return false
	}
}

// No URLs, filenames, authorization data or failed login attempts.
// The immediate peer is a reverse proxy. Do not equate it with the recipient.
type linkDownloadEvent struct {
	Archive  bool   `json:"-"`
	Client   string `json:"client,omitempty"`
	ID       string `json:"-"`
	Time     int64  `json:"time"`
	Peer     string `json:"peer"`
	Login    string `json:"login"`
	Bytes    int64  `json:"bytes"`
	Partial  bool   `json:"partial"`
	Complete bool   `json:"complete"`
}
type downloadJournal struct {
	loaded, dirty, archiveError bool
	lastFlush                   time.Time
	mu                          sync.Mutex
	events                      []linkDownloadEvent
}

func (j *downloadJournal) record(l *publicLink, r *http.Request, out *linkWriter, login string, complete bool) {
	e := linkDownloadEvent{ID: l.ID, Archive: l.Presentation.Archive, Time: time.Now().Unix(), Login: login, Bytes: out.written, Partial: out.status == http.StatusPartialContent, Complete: complete}
	if ap, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
		e.Peer = ap.Addr().Unmap().String()
		// Opt-in for the pinned proxy only, after linkCaller verified its
		// tailnet identity. Never use this value for admission or quota.
		if l.Mode == "vps" && l.ProxyAddress && e.Peer == l.Peer && len(r.Header.Values("X-TSK-Viewer")) == 1 {
			if ip, e2 := netip.ParseAddr(r.Header.Get("X-TSK-Viewer")); e2 == nil && ip.Zone() == "" && ip.IsGlobalUnicast() {
				e.Client = ip.Unmap().String()
			}
		}
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.events) >= 128 {
		j.events = append(j.events[:0], j.events[1:]...)
	}
	j.events = append(j.events, e)
	if l.Presentation.Archive {
		j.dirty = true
	}
}
func (j *downloadJournal) rows(id string) []linkDownloadEvent {
	j.mu.Lock()
	defer j.mu.Unlock()
	rows := []linkDownloadEvent{}
	for i := len(j.events) - 1; i >= 0; i-- {
		if j.events[i].ID == id {
			rows = append(rows, j.events[i])
		}
	}
	return rows
}
