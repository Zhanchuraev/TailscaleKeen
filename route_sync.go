package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

// Imports are drafts. Only a separate, explicit link to an identical, active
// local list can opt into replacement of its contents (never its policy).
type routeCopy struct {
	Name    string   `json:"name"`
	Entries []string `json:"entries"`
}
type routeFeed struct {
	Extra   []feedSource `json:"extra,omitempty"`
	Exclude []string     `json:"exclude,omitempty"`
	Format  string       `json:"format,omitempty"`
	Group   string       `json:"group,omitempty"`
	Kind    string       `json:"kind"` // url, pull, push, inbox
	Peer    string       `json:"peer,omitempty"`
	URL     string       `json:"url,omitempty"`
	Names   []string     `json:"names"`
	Hours   int          `json:"hours"`
}
type routeDraft struct {
	History      []feedVersion `json:"history,omitempty"`
	Bound        string        `json:"bound,omitempty"`
	LinkedChange bool          `json:"linked_change,omitempty"`
	Paused       bool          `json:"paused,omitempty"`
	Spec         routeFeed     `json:"spec"`
	Lists        []routeCopy   `json:"lists"`
	Changed      int64         `json:"changed"`
	Failed       bool          `json:"failed,omitempty"`
}
type routeBook struct {
	Realm  string                `json:"realm"`
	ACL    string                `json:"acl"`
	Allow  []string              `json:"allow"`
	Drafts map[string]routeDraft `json:"drafts"`
}

const (
	routeSyncInvalid = "Проверьте источник, имена и содержимое списков."
	routeFeedFailed  = "Список не загружен. Проверьте HTTPS, формат данных и доступ к источнику."
	routeSyncBudget  = "До 16 заданий, 1 МиБ черновиков и 56 КиБ за обмен между роутерами."
	routeSyncAccess  = "Для обмена владелец второго роутера должен разрешить этому узлу управление и обмен списками."
)

func (f routeFeed) id() string {
	v := M{"kind": f.Kind, "peer": f.Peer, "url": f.URL, "names": f.Names}
	if len(f.Extra) > 0 {
		v["extra"] = f.Extra
	}
	if len(f.Exclude) > 0 {
		v["exclude"] = f.Exclude
	}
	if f.Format != "" {
		v["format"] = f.Format
		v["group"] = f.Group
	}
	return policyRevision(v)
}
func (f routeFeed) valid(self string) bool {
	if !f.validParts() {
		return false
	}
	if f.Format != "" || f.Group != "" {
		if f.Kind != "url" || f.Format != "geoip" && f.Format != "geosite" || !geoName.MatchString(f.Group) {
			return false
		}
	}
	if f.Hours != 0 && f.Hours != 1 && f.Hours != 6 && f.Hours != 24 || len(f.Names) < 1 || len(f.Names) > 128 {
		return false
	}
	// Reuse publication's exact name checks, including case collisions.
	lists := make([]routeCopy, 0, len(f.Names))
	for _, name := range f.Names {
		lists = append(lists, routeCopy{name, []string{"example.org"}})
	}
	if !validCopies(lists, f.Names) {
		return false
	}
	if f.Kind == "url" {
		u, e := url.Parse(f.URL)
		return len(f.Names) == 1 && f.Peer == "" && e == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && u.User == nil && publicDownloadURL(f.URL)
	}
	return f.URL == "" && f.Peer != self && lanPeerID.MatchString(f.Peer) && (f.Kind == "push" || f.Kind == "pull" || f.Kind == "inbox" && f.Hours == 0)
}
func validCopies(rows []routeCopy, names []string) bool {
	if len(rows) == 0 || len(rows) != len(names) {
		return false
	}
	catalog := make([]any, 0, len(rows))
	for i, r := range rows {
		if names[i] != r.Name {
			return false
		}
		catalog = append(catalog, M{"name": r.Name, "entries": r.Entries, "enabled": false, "policy": "", "kind": "list"})
	}
	_, err := catalogProjection(catalog)
	return err == nil
}
func (s *Service) routeBookPath(realm string) string {
	return filepath.Join(s.state, "route-sync-"+realm+".json")
}

// Equal grants after revoke/re-grant are not the same delegation. The fleet
// store atomically replaces its file. Do not revive a previous opt-in.
func (s *Service) routeAccessStamp(acl fleetAccess) string {
	fi, err := os.Lstat(s.fleetPath(acl.Realm))
	if err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	stat, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	return policyRevision(M{"acl": acl.revision(), "inode": stat.Ino, "mtime": fi.ModTime().UnixNano()})
}
func (b routeBook) valid(self string) bool {
	if b.Allow == nil || len(b.Allow) > fleetLimit || len(b.Drafts) > 16 || b.Drafts == nil || !serviceScopeRE.MatchString(b.Realm) || len(jsonBytes(b)) > 1<<20 {
		return false
	}
	for i, id := range b.Allow {
		if !lanPeerID.MatchString(id) || id == self || i > 0 && b.Allow[i-1] >= id {
			return false
		}
	}
	for k, d := range b.Drafts {
		if d.Bound != "" && (!serviceScopeRE.MatchString(d.Bound) || d.Spec.Kind != "url" || d.Spec.Hours == 0) {
			return false
		}
		if d.Spec.id() != k || !d.Spec.valid(self) || !validCopies(d.Lists, d.Spec.Names) || !d.historyValid() {
			return false
		}
	}
	return true
}
func (s *Service) readRouteBook(snap M) (routeBook, error) {
	realm := lanPeerRealm(snap)
	path := s.routeBookPath(realm)
	info, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return routeBook{Realm: realm, Allow: []string{}, Drafts: map[string]routeDraft{}}, nil
	}
	var b routeBook
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 4<<20 {
		return b, E(fleetDamaged, 409)
	}
	r, e := os.Open(path)
	if e != nil {
		return b, E(fleetDamaged, 409)
	}
	defer r.Close()
	if !catalogDecode(r, 4<<20, &b) || b.Realm != realm || !b.valid(idOf(gm(snap, "self"))) {
		return routeBook{}, E(fleetDamaged, 409)
	}
	return b, nil
}
func (s *Service) writeRouteBook(snap M, b routeBook) error {
	if b.Realm != lanPeerRealm(snap) || !b.valid(idOf(gm(snap, "self"))) {
		return E(routeSyncBudget)
	}
	if err := writeJSON(s.routeBookPath(b.Realm), b); err != nil {
		return E(fleetSaveError, 409)
	}
	saved, err := s.readRouteBook(snap)
	if err != nil || !netEqual(saved, b) {
		return E(fleetSaveError, 409)
	}
	return nil
}
func (s *Service) routeExport(snap M, names []string) ([]routeCopy, error) {
	c, err := s.publicConfig(snap)
	if err != nil || c["pending"] != nil {
		return nil, E(publicStale, 409)
	}
	byName := map[string]routeCopy{}
	for _, r := range nativeMaps(c["catalog"]) {
		if gs(r, "kind") == "ipv4" {
			continue
		}
		name := gs(r, "name")
		byName[name] = routeCopy{name, strList(r["entries"])}
	}
	rows := []routeCopy{}
	if names == nil {
		for name := range byName {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			rows = append(rows, routeCopy{Name: name})
		}
		return rows, nil
	}
	for _, name := range names {
		row, ok := byName[name]
		if !ok {
			return nil, E(publicStale, 409)
		}
		rows = append(rows, row)
	}
	if !validCopies(rows, names) {
		return nil, E(routeSyncInvalid)
	}
	return rows, nil
}
func parseRouteText(raw []byte) ([]string, error) {
	if !utf8.Valid(raw) || len(raw) > catalogBytes {
		return nil, E(routeSyncInvalid)
	}
	seen := map[string]bool{}
	rows := []string{}
	for line := range strings.SplitSeq(strings.TrimPrefix(string(raw), "\uFEFF"), "\n") {
		v := strings.TrimSpace(line)
		if v == "" || strings.HasPrefix(v, "#") {
			continue
		}
		if ip, e := netip.ParseAddr(v); e == nil {
			if ip.Zone() != "" {
				return nil, E(routeSyncInvalid)
			}
			v = netip.PrefixFrom(ip, ip.BitLen()).String()
		} else if prefix, e := netip.ParsePrefix(v); e == nil {
			v = prefix.String()
		} else {
			v = siteDomain(v)
		}
		if !validListEntry(v) {
			return nil, E(routeSyncInvalid)
		}
		if !seen[v] {
			rows = append(rows, v)
			seen[v] = true
		}
	}
	if len(rows) == 0 {
		return nil, E(routeSyncInvalid)
	}
	return rows, nil
}
func routeText(ctx context.Context, f routeFeed) ([]routeCopy, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
	if err != nil {
		return nil, E(routeFeedFailed)
	}
	client := publicDownloadClient()
	defer client.CloseIdleConnections()
	res, err := client.Do(req)
	if err != nil {
		return nil, E(routeFeedFailed)
	}
	defer res.Body.Close()
	limit := int64(catalogBytes)
	if f.Format != "" {
		limit = geoMax
	}
	if res.StatusCode != http.StatusOK || res.ContentLength > limit || res.Header.Get("Content-Encoding") != "" {
		return nil, E(routeFeedFailed)
	}
	if f.Format != "" {
		values, e := parseGeo(res.Body, f.Format, f.Group)
		if e != nil {
			return nil, e
		}
		return []routeCopy{{f.Names[0], values}}, nil
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, catalogBytes+1))
	if err != nil {
		return nil, E(routeFeedFailed)
	}
	values, e := parseRouteText(body)
	if e != nil {
		return nil, e
	}
	return []routeCopy{{f.Names[0], values}}, nil
}
func (s *Service) routePeer(ctx context.Context, snap M, peer string, p M) (M, error) {
	addr := catalogPeer(snap, peer)
	if !addr.IsValid() {
		return nil, E(fleetOffline, 409)
	}
	q := fleetRequestFor(snap, peer, "extra", "")
	q.Extra = &fleetExtraCommand{Kind: "route-sync", Params: p}
	if !q.Extra.valid() {
		return nil, E(routeSyncBudget)
	}
	reply, e := fleetHTTP(ctx, snap, s.tun, addr, fleetPort, q)
	if e != nil {
		return nil, E(fleetOffline, 409)
	}
	if reply.Status != "ready" || reply.Role != "admin" || reply.Result == nil || reply.Result.Error == "denied" {
		return nil, E(routeSyncAccess, 403)
	}
	var out M
	if reply.Result.Error != "" || json.Unmarshal(reply.Result.Data, &out) != nil || gs(out, "source") != peer {
		return nil, E(fleetControlUnknown, 409)
	}
	return out, nil
}
func decodeCopies(v any) ([]routeCopy, error) {
	var rows []routeCopy
	raw := jsonBytes(v)
	if len(raw) > 56<<10 {
		return nil, E(routeSyncBudget)
	}
	if !catalogDecode(strings.NewReader(string(raw)), 56<<10, &rows) {
		return nil, E(routeSyncInvalid)
	}
	return rows, nil
}

// The peer transport already authenticated WhoIs, the Tailscale IP and its
// admin grant. Also require an owner opt-in tied to the exact ACL revision.
func (s *Service) acceptRouteExchange(snap M, source string, p M) (M, error) {
	if !s.routeSyncMu.TryLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.routeSyncMu.Unlock()
	b, e := s.readRouteBook(snap)
	acl, err := s.fleetAccess(snap)
	if e != nil || err != nil || acl.role(source) != "admin" || b.ACL == "" || b.ACL != s.routeAccessStamp(acl) || !slices.Contains(b.Allow, source) {
		return nil, E(fleetDenied, 403)
	}
	self := idOf(gm(snap, "self"))
	result := M{"source": self}
	if gs(p, "action") == "ready" && len(p) == 1 {
		result["allowed"] = true
		return result, nil
	}
	if gs(p, "action") == "index" && len(p) == 1 {
		rows, e := s.routeExport(snap, nil)
		if e != nil {
			return nil, e
		}
		names := []string{}
		for _, r := range rows {
			names = append(names, r.Name)
		}
		result["names"] = names
		return result, nil
	}
	names, ok := netStrings(p["names"])
	spec := routeFeed{Kind: "inbox", Peer: source, Names: names}
	if !ok || !spec.valid(self) {
		return nil, E(routeSyncInvalid)
	}
	switch gs(p, "action") {
	case "read":
		if len(p) != 2 {
			return nil, E(routeSyncInvalid)
		}
		rows, e := s.routeExport(snap, names)
		if e != nil {
			return nil, e
		}
		if len(jsonBytes(rows)) > 56<<10 {
			return nil, E(routeSyncBudget)
		}
		result["lists"] = rows
	case "stage":
		lists, e := decodeCopies(p["lists"])
		if len(p) != 3 || e != nil || !validCopies(lists, names) {
			return nil, E(routeSyncInvalid)
		}
		key := spec.id()
		if !netEqual(b.Drafts[key].Lists, lists) {
			b.Drafts[key] = routeDraft{Spec: spec, Lists: lists, Changed: time.Now().Unix()}
			if e := s.writeRouteBook(snap, b); e != nil {
				return nil, e
			}
			s.event("route_sync_received", M{"count": len(lists)})
		}
		result["receipt"] = policyRevision(M{"lists": lists})
	default:
		return nil, E(routeSyncInvalid)
	}
	return result, nil
}

// send=true is reserved for a confirmed preview or an existing scheduled push.
// A queued update never grants access, starts a new job or applies a policy.
func (s *Service) routeTransfer(ctx context.Context, snap M, f routeFeed, send bool, want string) ([]routeCopy, string, error) {
	var rows []routeCopy
	var err error
	switch f.Kind {
	case "url":
		rows, err = collectFeeds(ctx, f, routeText)
	case "pull":
		var out M
		out, err = s.routePeer(ctx, snap, f.Peer, M{"action": "read", "names": f.Names})
		if err == nil {
			rows, err = decodeCopies(out["lists"])
		}
	case "push":
		rows, err = s.routeExport(snap, f.Names)
		if err == nil && len(jsonBytes(rows)) > 56<<10 {
			err = E(routeSyncBudget)
		}
	default:
		err = E(routeSyncInvalid)
	}
	if err != nil {
		return nil, "", err
	}
	if !validCopies(rows, f.Names) {
		return nil, "", E(routeSyncInvalid)
	}
	receipt := policyRevision(M{"lists": rows})
	sum := policyRevision(M{"spec": f, "receipt": receipt, "realm": lanPeerRealm(snap)})
	if want != "" && want != sum {
		return nil, "", E(publicStale, 409)
	}
	if f.Kind == "push" && send {
		// Check delegation with an empty probe before revealing any names or
		// addresses. The receiver checks the grant again on the stage request.
		ready, e := s.routePeer(ctx, snap, f.Peer, M{"action": "ready"})
		if e != nil {
			return nil, "", e
		}
		if !gb(ready, "allowed") {
			return nil, "", E(routeSyncAccess, 403)
		}
		out, e := s.routePeer(ctx, snap, f.Peer, M{"action": "stage", "names": f.Names, "lists": rows})
		if e != nil {
			return nil, "", e
		}
		if gs(out, "receipt") != receipt {
			return nil, "", E(fleetControlUnknown, 409)
		}
	}
	return rows, sum, nil
}
func (s *Service) routeSync(ctx context.Context, p M) (M, error) {
	if !s.profileGate.TryRLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.profileGate.RUnlock()
	if !s.routeSyncMu.TryLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.routeSyncMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 22*time.Second)
	defer cancel()
	snap, e := s.ts.snapshot(true)
	if e != nil || !s.catalogOnline(snap) {
		return nil, E(fleetOffline, 409)
	}
	b, e := s.readRouteBook(snap)
	if e != nil {
		return nil, e
	}
	acl, e := s.fleetAccess(snap)
	if e != nil {
		return nil, e
	}
	stamp := s.routeAccessStamp(acl)
	revision := policyRevision(M{"state": b, "access": acl.revision(), "grant": stamp})
	op := gs(p, "op")
	if op != "view" && gs(p, "revision") != revision {
		return nil, E(publicStale, 409)
	}
	self := idOf(gm(snap, "self"))
	switch op {
	case "versions":
		return M{"versions": s.catalogs.get(lanPeerRealm(snap)), "realm": b.Realm}, nil
	case "view":
		peers, choices := fleetCandidates(snap, acl)
		managers := []M{}
		for _, c := range choices {
			if acl.role(gs(c, "id")) == "admin" {
				managers = append(managers, c)
			}
		}
		allowed := b.Allow
		if stamp == "" || b.ACL != stamp {
			allowed = []string{}
		}
		return M{"revision": revision, "realm": b.Realm, "peers": peers, "managers": managers, "allow": allowed, "drafts": b.Drafts}, nil
	case "index":
		peer := gs(p, "peer")
		if len(p) != 3 || !lanPeerID.MatchString(peer) || peer == self {
			return nil, E(routeSyncInvalid)
		}
		response, e := s.routePeer(ctx, snap, peer, M{"action": "index"})
		if e != nil {
			return nil, e
		}
		names, ok := netStrings(response["names"])
		if !ok || len(names) > 8192 {
			return nil, E(routeSyncInvalid)
		}
		return M{"names": names}, nil
	case "access":
		ids, ok := lanGroupStrings(p["allow"])
		if !ok || len(p) != 4 || !gb(p, "confirm") || len(ids) > fleetLimit {
			return nil, E(routeSyncInvalid)
		}
		for _, id := range ids {
			if acl.role(id) != "admin" || id == self {
				return nil, E(fleetDenied, 403)
			}
		}
		slices.Sort(ids)
		b.Allow = slices.Compact(ids)
		if stamp == "" && len(ids) > 0 {
			return nil, E(fleetStale, 409)
		}
		b.ACL = stamp
	case "restore":
		if len(p) != 5 || !gb(p, "confirm") {
			return nil, E(routeSyncInvalid)
		}
		if e := b.restoreFeed(gs(p, "id"), gs(p, "version")); e != nil {
			return nil, e
		}
	case "follow", "unfollow":
		key := gs(p, "id")
		d, ok := b.Drafts[key]
		if !ok || len(p) != 4 || !gb(p, "confirm") || d.Spec.Kind != "url" || d.Spec.Hours == 0 {
			return nil, E(routeSyncInvalid)
		}
		d.Bound = ""
		d.Paused = false
		d.LinkedChange = false
		if op == "follow" {
			pub, err := s.publicView(snap)
			if err != nil {
				return nil, err
			}
			if d.Failed || !autoRouteReady(snap) {
				return nil, E(routeSyncInvalid)
			}
			for _, other := range b.Drafts {
				if other.Bound != "" && other.Spec.Names[0] == d.Spec.Names[0] {
					return nil, E(publicStale, 409)
				}
			}
			if d.Bound = feedBinding(pub, d.Lists[0]); d.Bound == "" {
				return nil, E(feedConflict, 409)
			}
		}
		b.Drafts[key] = d
	case "delete", "pause":
		key := gs(p, "id")
		d, ok := b.Drafts[key]
		if !ok || !gb(p, "confirm") || len(p) != 4 {
			return nil, E(routeSyncInvalid)
		}
		if op == "delete" {
			delete(b.Drafts, key)
		} else {
			d.Spec.Hours = 0
			d.Bound = ""
			d.Paused = false
			d.LinkedChange = false
			b.Drafts[key] = d
		}
	case "preview", "save":
		var f routeFeed
		if !catalogDecode(strings.NewReader(string(jsonBytes(p["spec"]))), 32<<10, &f) || !f.valid(self) || f.Kind == "inbox" ||
			op == "save" && (len(p) != 5 || !gb(p, "confirm") || !serviceScopeRE.MatchString(gs(p, "receipt"))) ||
			op == "preview" && len(p) != 3 {
			return nil, E(routeSyncInvalid)
		}
		if f.Kind == "url" {
			for id, other := range b.Drafts {
				if id != f.id() && other.Bound != "" && strings.EqualFold(other.Spec.Names[0], f.Names[0]) {
					return nil, E("Сначала отключите автозамену прежней подписки с этим именем.", 409)
				}
			}
		}
		rows, sum, e := s.routeTransfer(ctx, snap, f, false, gs(p, "receipt"))
		if e != nil {
			return nil, e
		}
		b.remember(f.id(), routeDraft{Spec: f, Lists: rows, Changed: time.Now().Unix()})
		if !b.valid(self) {
			return nil, E(routeSyncBudget)
		}
		if op == "preview" {
			return M{"receipt": sum, "lists": rows}, nil
		}
		if f.Kind == "push" {
			_, _, e = s.routeTransfer(ctx, snap, f, true, sum)
			if e != nil {
				return nil, e
			}
		}
	default:
		return nil, E(routeSyncInvalid)
	}
	if e := s.writeRouteBook(snap, b); e != nil {
		return nil, e
	}
	s.event("route_sync_"+op, M{"count": len(b.Drafts)})
	return M{"saved": true}, nil
}

func (s *Service) watchRouteSync(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	due := map[string]time.Time{}
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if s.checkRouteSync(ctx, now, due) {
				s.followDrafts(ctx)
			}
		}
	}
}
func (s *Service) checkRouteSync(parent context.Context, now time.Time, due map[string]time.Time) (linked bool) {
	// A stock install performs no Tailscale or network requests for sync.
	if files, _ := filepath.Glob(filepath.Join(s.state, "route-sync-*.json")); len(files) == 0 {
		return
	}
	if !s.profileGate.TryRLock() {
		return
	}
	defer s.profileGate.RUnlock()
	if !s.routeSyncMu.TryLock() {
		return
	}
	defer s.routeSyncMu.Unlock()
	snap, e := s.ts.snapshot(false)
	if e != nil || !s.catalogOnline(snap) {
		return
	}
	b, e := s.readRouteBook(snap)
	if e != nil {
		return
	}
	for _, d := range b.Drafts {
		if d.LinkedChange && !d.Failed && !d.Paused && d.Bound != "" {
			linked = true
			break
		}
	}
	if len(due) > 128 {
		clear(due)
	}
	// Only one bounded transfer per minute; unchanged data never wears the USB.
	for key, d := range b.Drafts {
		every := time.Duration(d.Spec.Hours) * time.Hour
		cursor := b.Realm + key
		if every == 0 || now.Before(time.Unix(d.Changed, 0).Add(every)) || now.Before(due[cursor]) {
			continue
		}
		due[cursor] = now.Add(every)
		ctx, cancel := context.WithTimeout(parent, 22*time.Second)
		rows, _, err := s.routeTransfer(ctx, snap, d.Spec, true, "")
		cancel()
		if parent.Err() != nil {
			return
		}
		if err != nil {
			if d.Failed {
				return
			}
			d.Failed = true // retain last reviewed payload on errors
		} else {
			if netEqual(rows, d.Lists) && !d.Failed {
				return
			}
			d.LinkedChange = d.Bound != "" && !d.Paused && (d.LinkedChange || !netEqual(rows, d.Lists))
			linked = linked || d.LinkedChange
			d.Lists = rows
			d.Changed = now.Unix()
			d.Failed = false
		}
		b.remember(key, d)
		if err = s.writeRouteBook(snap, b); err != nil {
			s.event("route_sync_error", M{})
			return
		}
		s.event("route_sync_refresh", M{"failed": d.Failed})
		return
	}
	return
}
