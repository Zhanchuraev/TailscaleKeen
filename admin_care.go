package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strings"
	"time"
)

const careDelay = 7 * 24 * time.Hour

var errCareBusy = errors.New("Задания пересекаются или заняты все места. Проверьте список заданий Headscale.")
var errCarePolicy = errors.New("Не удалось однозначно проверить автоодобрения Headscale. Автоочистка недоступна.")
var errCareOwner = errors.New("Задание принадлежит другому серверу или API-токену.")
var errCareEmpty = errors.New("Нет подходящих одобрений. Нужен подключённый подтверждённый узел с неиспользуемыми публичными адресами выбранного семейства без пересечений.")

// The record is sealed with a router-local key. Never serialize it to a client.
// A scheduled operation can only shrink its original scope (in fact we abort
// the whole batch when it changes). Keep a write-ahead copy for manual undo.
type adminCare struct {
	Subnets                                                 bool           `json:",omitempty"`
	Selected                                                bool           `json:",omitempty"`
	Audit                                                   *adminKeyAudit `json:",omitempty"`
	Weeks                                                   int            `json:",omitempty"`
	Completed                                               int            `json:",omitempty"`
	IncludeIPv6                                             bool           `json:",omitempty"`
	Slot                                                    int
	Archives                                                []adminArchive
	Kind, Phase, Server, Owner, Revision, Credential, Token string
	ID, Name, Identity, Policy                              string
	Before, After, Removed                                  []string
	Start, Last, End                                        time.Time
	From, To                                                int
	Original, Temporary, TemporaryRev                       string
	Pair                                                    *adminPeerPair `json:",omitempty"`
}

func careStore(state string) adminPolicyStore { return adminPolicyStore{state, "maintenance-v1"} }
func (c adminCare) view() M {
	return M{"subnets": c.Subnets, "audit": c.Audit, "selected": c.Selected, "weeks": c.Weeks, "completed": c.Completed, "includeIPv6": c.IncludeIPv6, "slot": c.Slot, "archives": c.archiveList(), "kind": c.Kind, "phase": c.Phase, "id": c.ID, "name": c.Name, "removed": c.Removed, "start": c.Start, "end": c.End, "last": c.Last, "expect": policyRevision(M{"record": c})}
}

func (a *adminAPI) invitation(q adminRequest) (any, error) {
	// Revoke only a key issued by this workflow for this owner. The proof does
	// not include the secret, which cannot be fetched again from Headscale.
	proof := func(id string) string {
		return policyRevision(M{"purpose": "invitation", "key": id, "user": q.UserID, "server": a.base, "token": a.token, "session": q.policyCtx.session})
	}
	if !adminNumericID(q.UserID) {
		return nil, errAdminRequest
	}
	if q.Action == "inviteRevoke" {
		if !adminNumericID(q.ID) || q.Expect != proof(q.ID) {
			return nil, errAdminRequest
		}
		return M{"ok": true}, a.call("DELETE", "/auth-keys/"+q.ID, nil, "", nil)
	}
	if !slices.Contains([]int{5, 15, 60}, q.Minutes) || q.PreviousName == "" {
		return nil, errAdminRequest
	}
	var user adminDirectoryUser
	if err := a.call("GET", "/users/"+q.UserID, nil, "", &user); err != nil {
		return nil, err
	}
	if user.ID != q.UserID || user.Provider != "local" || user.Name != q.PreviousName {
		return nil, errAdminConflict
	}
	expiry := time.Now().UTC().Truncate(time.Second).Add(time.Duration(q.Minutes) * time.Minute)
	var key struct {
		ID, Key                          string
		Owner                            struct{ User struct{ ID string } }
		Reusable, Preapproved, Ephemeral *bool
		Expiry                           time.Time
	}
	body := M{"userId": q.UserID, "expiry": expiry, "reusable": false, "preapproved": false, "ephemeral": q.Ephemeral, "description": "TailscaleKeen"}
	if err := a.call("POST", "/auth-keys", body, "", &key); err != nil {
		return nil, err
	}
	if !adminNumericID(key.ID) || key.Owner.User.ID != user.ID || !strings.HasPrefix(key.Key, "hskey-auth-") || !validAdminToken(key.Key) || !key.Expiry.Equal(expiry) || key.Reusable == nil || *key.Reusable || key.Preapproved == nil || *key.Preapproved || key.Ephemeral == nil || *key.Ephemeral != q.Ephemeral {
		return nil, errAdminUnknown
	}
	return M{"key": key.Key, "id": key.ID, "expiry": key.Expiry, "ephemeral": q.Ephemeral, "expect": proof(key.ID)}, nil
}

// Strip only HuJSON trivia outside JSON strings. A malformed policy or a
// duplicate key makes the approval set ambiguous, so never guess.
func careJSON(text string) ([]byte, error) {
	b := []byte(text)
	quote := false
	for i := 0; i < len(b); i++ {
		if quote && b[i] == '\\' {
			i++
			continue
		}
		if b[i] == '"' {
			quote = !quote
			continue
		}
		if quote || b[i] != '/' || i+1 >= len(b) {
			continue
		}
		start := i
		switch b[i+1] {
		case '/':
			for i < len(b) && b[i] != '\n' {
				i++
			}
		case '*':
			i += 2
			for i+1 < len(b) && !(b[i] == '*' && b[i+1] == '/') {
				i++
			}
			if i+1 >= len(b) {
				return nil, errCarePolicy
			}
			i += 2
		default:
			return nil, errCarePolicy
		}
		for j := start; j < i; j++ {
			b[j] = ' '
		}
		i--
	}
	for i, c := range b {
		if c == '"' {
			n := 0
			for j := i - 1; j >= 0 && b[j] == '\\'; j-- {
				n++
			}
			if n%2 == 0 {
				quote = !quote
			}
		}
		if !quote && c == ',' {
			j := i + 1
			for j < len(b) && strings.ContainsRune(" \t\r\n", rune(b[j])) {
				j++
			}
			if j < len(b) && (b[j] == '}' || b[j] == ']') {
				b[i] = ' '
			}
		}
	}
	return b, nil
}

func careProtected(text string) ([]netip.Prefix, error) {
	b, err := careJSON(text)
	if err != nil {
		return nil, err
	}
	fields := func(v []byte) (map[string]json.RawMessage, error) {
		dec := json.NewDecoder(strings.NewReader(string(v)))
		first, e := dec.Token()
		if !json.Valid(v) || e != nil || first != json.Delim('{') {
			return nil, errCarePolicy
		}
		values := map[string]json.RawMessage{}
		for dec.More() {
			k, e := dec.Token()
			key, ok := k.(string)
			key = strings.ToLower(key)
			var raw json.RawMessage
			if e != nil || !ok || values[key] != nil || dec.Decode(&raw) != nil {
				return nil, errCarePolicy
			}
			values[key] = raw
		}
		return values, nil
	}
	root, err := fields(b)
	if err != nil || root["autoapprovers"] == nil {
		return nil, err
	}
	auto, err := fields(root["autoapprovers"])
	if err != nil || auto["routes"] == nil {
		return nil, err
	}
	routes, err := fields(auto["routes"])
	if err != nil {
		return nil, err
	}
	var out []netip.Prefix
	for s := range routes {
		p, e := netip.ParsePrefix(s)
		if e != nil || p.Addr().Is4In6() || p != p.Masked() {
			return nil, errCarePolicy
		}
		out = append(out, p)
	}
	return out, nil
}

func careIdentity(d adminDevice) string {
	return policyRevision(M{"id": d.ID, "name": d.Name, "owner": d.UserID, "tags": d.Tags, "created": d.Created, "ips": d.IPs})
}
func (a *adminAPI) careSnapshot(id string, includeIPv6 bool) (adminCare, adminDevice, error) {
	return a.careSnapshotKind(id, includeIPv6, false)
}
func (a *adminAPI) careSnapshotKind(id string, includeIPv6, subnets bool) (adminCare, adminDevice, error) {
	inv, err := a.careInventory([]string{id})
	if err != nil {
		return adminCare{}, adminDevice{}, err
	}
	return inv.planKind(id, includeIPv6, subnets)
}

// Read a single policy and set of nodes for every plan in this preview.
// Approvals of another selected node are still protected for each target.
type careInventory struct {
	policy    string
	targets   map[string]adminDevice
	protected []netip.Prefix
}

func (a *adminAPI) careInventory(ids []string) (careInventory, error) {
	inv := careInventory{targets: map[string]adminDevice{}}
	for _, id := range ids {
		if _, ok := inv.targets[id]; ok || !adminNumericID(id) {
			return inv, errAdminRequest
		}
		inv.targets[id] = adminDevice{}
	}
	doc, _, err := a.requestPolicy("", "", false)
	if err != nil {
		return inv, err
	}
	inv.policy = doc.Revision
	protected, err := careProtected(*doc.Policy)
	if err != nil {
		return inv, err
	}
	seen := map[string]bool{}
	err = a.pages(false, func(page adminPage) error {
		if page.Nodes == nil {
			return errAdminInvalid
		}
		for _, node := range page.Nodes {
			d := node.public(false)
			if seen[d.ID] || len(seen) >= adminMaxRows || !adminNumericID(d.ID) || d.RoutesUnavailable {
				return errAdminInvalid
			}
			seen[d.ID] = true
			routes := slices.Clone(d.Advertised)
			if _, ok := inv.targets[d.ID]; ok {
				inv.targets[d.ID] = d
			} else {
				routes = append(routes, d.Approved...)
			}
			for _, s := range routes {
				p, e := netip.ParsePrefix(s)
				if e != nil || p != p.Masked() || p.String() != s || p.Addr().Is4In6() {
					return errAdminInvalid
				}
				if p.Bits() > 0 {
					if len(protected) >= 8192 {
						return errAdminSize
					}
					protected = append(protected, p)
				}
			}
		}
		return nil
	})
	inv.protected = protected
	return inv, err
}

func (inv careInventory) plan(id string, includeIPv6 bool) (adminCare, adminDevice, error) {
	return inv.planKind(id, includeIPv6, false)
}
func (inv careInventory) planKind(id string, includeIPv6, subnets bool) (adminCare, adminDevice, error) {
	var c adminCare
	d := inv.targets[id]
	protected := slices.Clone(inv.protected)
	for other, device := range inv.targets {
		if other == id {
			continue
		}
		for _, s := range device.Approved {
			p, e := netip.ParsePrefix(s)
			if e != nil || p != p.Masked() || p.String() != s || p.Addr().Is4In6() {
				return c, d, errAdminInvalid
			}
			if p.Bits() > 0 {
				if len(protected) >= 8192 {
					return c, d, errAdminSize
				}
				protected = append(protected, p)
			}
		}
	}
	if !d.Online || d.Authorized == nil || !*d.Authorized || d.Expired || d.Created == "" || d.Name == "" || d.Revision == "" || len(d.IPs) == 0 {
		return c, d, errCareEmpty
	}
	c = adminCare{Subnets: subnets, ID: id, IncludeIPv6: includeIPv6, Name: d.Name, Kind: "cleanup", Identity: careIdentity(d), Policy: inv.policy, Before: sortedAdminRoutes(d.Approved), After: []string{}}
	// Bound route comparisons even for unusually large or hostile replies.
	if len(c.Before) > 4096 || len(protected) > 8192 {
		return c, d, errAdminSize
	}
	// Host jobs also protect whole networks on this node. Subnet jobs
	// reject all overlaps on this node (including nested host approvals).
	// Duplicate candidates are ambiguous even if both would be removed.
	prefixes := make([]netip.Prefix, len(c.Before))
	for i, s := range c.Before {
		p, e := netip.ParsePrefix(s)
		if e != nil || p.String() != s || p.Masked() != p || p.Addr().Is4In6() || i > 0 && s == c.Before[i-1] {
			return c, d, errAdminInvalid
		}
		prefixes[i] = p
		if !subnets && p.Bits() > 0 && !p.IsSingleIP() {
			protected = append(protected, p)
		}
	}
	overlaps := routeOverlapCheck(protected)
	ambiguous := map[string]bool{}
	if subnets {
		// A nested approval protects its parent and vice versa. A /0 is a
		// separate Exit Node decision, never a candidate or a covering prefix.
		seen := make(map[netip.Prefix]bool, len(prefixes))
		for _, p := range prefixes {
			seen[p] = true
		}
		for _, p := range prefixes {
			for n := p.Bits() - 1; n > 0; n-- {
				ancestor := netip.PrefixFrom(p.Addr(), n).Masked()
				if seen[ancestor] {
					ambiguous[ancestor.String()] = true
					ambiguous[p.String()] = true
				}
			}
		}
	}
	for i, s := range c.Before {
		p := prefixes[i]
		can := (p.Addr().Is4() || includeIPv6) && p.IsSingleIP() && adminPublic(p.Addr()) && !overlaps(p)
		if subnets {
			can = !p.IsSingleIP() && !ambiguous[s] && (listPrefix(p) || includeIPv6 && publicV6Prefix(p)) && !overlaps(p)
		}
		if can {
			c.Removed = append(c.Removed, s)
		} else {
			c.After = append(c.After, s)
		}
	}
	if len(c.Removed) == 0 {
		return c, d, errCareEmpty
	}
	if err := d.validatePrune(c.After); err != nil {
		return c, d, err
	}
	return c, d, d.adminRoutes.check(adminRequest{Approved: c.After, Previous: c.Before})
}

func (a *adminAPI) careRestore(c adminCare) error {
	var n adminNode
	path := "/nodes/" + c.ID
	if err := a.call("GET", path, nil, "", &n); err != nil {
		return err
	}
	d := n.public(false)
	if careIdentity(d) != c.Identity || d.RoutesUnavailable || !d.Online || d.Expired || d.Authorized == nil || !*d.Authorized {
		return errAdminConflict
	}
	if slices.Equal(sortedAdminRoutes(d.Approved), c.Before) {
		return nil
	}
	if !slices.Equal(sortedAdminRoutes(d.Approved), c.After) {
		return errAdminConflict
	}
	for _, s := range c.Removed {
		if !slices.Contains(d.Advertised, s) {
			return errors.New("Сначала снова объявите все удалённые адреса с исходного узла.")
		}
	}
	if err := a.update(adminRequest{Action: "routes", careIdentity: c.Identity, ID: d.ID, Revision: d.Revision, Approved: c.Before, Previous: c.After}); err != nil {
		return err
	}
	var verify adminNode
	if a.call("GET", path, nil, "", &verify) != nil || careIdentity(verify.public(false)) != c.Identity || !slices.Equal(sortedAdminRoutes(verify.Enabled), c.Before) {
		return errAdminUnknown
	}
	return nil
}

func (a *adminAPI) care(q adminRequest, now time.Time) (any, error) {
	rt := q.policyCtx.runtime
	if !rt.careMu.TryLock() {
		return nil, errPolicyBusy
	}
	defer rt.careMu.Unlock()
	if q.Slot < 0 || q.Slot >= adminCareLimit {
		return nil, errAdminRequest
	}
	entries, err := loadCareSlots(q.policyCtx.state)
	// A damaged record must block new plans without blocking an
	// independent cancellation or revocation in a healthy slot.
	if err != nil && q.Action != "careView" && q.Action != "careStop" && q.Action != "archivePause" {
		return nil, err
	}
	credential := policyRevision(M{"token": a.token, "server": q.Server})
	verified := false
	view := []M{}
	for _, entry := range entries {
		if entry.Kind == "" || entry.Server != q.Server {
			continue
		}
		if entry.Credential != credential {
			if entry.Owner != q.ownerName {
				return nil, errCareOwner
			}
			if !verified {
				if _, _, err := a.requestPolicy("", "", false); err != nil {
					return nil, err
				}
				verified = true
			}
		}
		view = append(view, entry.view())
	}
	// Full prefixes require an explicit single-node selection and a fresh
	// second preview. Never let a batch or a weekly plan expand its scope.
	if q.CareSubnets && (q.CareNodes != nil || q.CareSelection != nil || q.CareWeeks != 0 || (q.Action == "careEnable" && len(q.CareRoutes) == 0)) {
		return nil, errAdminRequest
	}
	if q.CareNodes != nil || q.CareSelection != nil {
		return a.careBatch(q, entries, credential, now)
	}
	c := entries[q.Slot]
	b := careSlotStore(q.policyCtx.state, q.Slot)
	switch q.Action {
	case "careView":
		out := adminCare{}.view()
		if len(view) == 1 {
			for k, v := range view[0] {
				out[k] = v
			}
		}
		out["jobs"] = view
		out["damaged"] = err != nil
		out["capacity"] = adminCareLimit
		return out, nil
	case "archiveRead", "archivePause", "archiveResume", "archiveErase", "careStop", "careRestore", "careDiscard":
		if c.Kind == "" || c.Server != q.Server || q.Expect != c.view()["expect"] {
			return nil, errAdminConflict
		}
		if c.Kind == "archive" || strings.HasPrefix(q.Action, "archive") {
			if c.Kind != "archive" {
				return nil, errAdminRequest
			}
			return a.manageArchive(q, b, c, now)
		}
		if q.Action == "careStop" && c.Kind == "periodic" && c.Phase == "waiting" && c.Completed > 0 {
			// A stop must not destroy the only undo copy for previous weeks.
			c = c.stopCleanup()
			return c.view(), saveAdminPrivate(b, c)
		}
		if q.Action == "careDiscard" {
			// Only release a conflicted window after independent resolution.
			// If the temporary grant is still present, refuse to discard.
			if c.Kind != "window" || c.Phase != "review" {
				return nil, errAdminRequest
			}
			doc, _, e := a.requestPolicy("", "", false)
			if e != nil {
				return nil, e
			}
			if doc.Policy == nil || !careGrantRemoved(c, *doc.Policy) {
				return nil, errPolicyMismatch
			}
		} else if q.Action == "careRestore" {
			if !c.cleanup() || c.Phase != "done" && c.Phase != "review" {
				return nil, errAdminRequest
			}
			if err := a.careRestore(c); err != nil {
				return nil, err
			}
		} else if c.Kind == "window" && c.Phase != "waiting" && c.Phase != "cancelled" && c.Phase != "closed" {
			if err := a.closeWindow(q.policyCtx, c); err != nil {
				return nil, err
			}
		}
		if os.Remove(b.path()) != nil {
			return nil, errPolicyBackup
		}
		return adminCare{}.view(), nil
	}
	free := -1
	for i, entry := range entries {
		if entry.Kind == "" {
			free = i
			break
		}
	}
	if free < 0 {
		return nil, errCareBusy
	}
	b = careSlotStore(q.policyCtx.state, free)
	switch q.Action {
	case "keyAuditPreview", "keyAuditEnable":
		if q.CareConsent != (q.Action == "keyAuditEnable") {
			return nil, errAdminRequest
		}
		c = adminCare{Kind: "key-audit", Name: "Headscale"}
		c.Audit, err = a.inspectKeyAudit(q.Days, q.WarningDays, now)
	case "carePreview", "careEnable":
		if !slices.Contains([]int{0, 2, 4, 8}, q.CareWeeks) || q.CareConsent != (q.Action == "careEnable" && q.CareWeeks > 0) {
			return nil, errAdminRequest
		}
		c, _, err = a.careSnapshotKind(q.ID, q.IncludeIPv6, q.CareSubnets)
		if err == nil && q.CareRoutes != nil {
			err = c.selectApprovals(q.CareRoutes)
		}
		if err == nil && q.CareWeeks > 0 {
			if len(c.Removed) < q.CareWeeks {
				return nil, errors.New("Для еженедельной очистки нужен минимум один адрес на каждую неделю. Уменьшите срок или выберите разовую очистку.")
			}
			// Older schedulers must not execute a full removal after downgrade.
			c.Kind, c.Weeks = "periodic", q.CareWeeks
		}
	case "roomPreview", "roomSchedule", "peerPreview", "peerSchedule":
		c, err = a.prepareWindow(q, now)
	case "archivePreview", "archiveEnable":
		if !archiveAllowed(entries, q.Server) {
			return nil, errCareBusy
		}
		var snapshot adminArchive
		snapshot, err = a.captureArchive(q.Server)
		c = adminCare{Kind: "archive", Name: "Headscale", Archives: []adminArchive{snapshot}}
	default:
		return nil, errAdminRequest
	}
	if err != nil {
		return nil, err
	}
	c.Owner, c.Revision, c.Credential, c.Server = q.ownerName, q.ownerRevision, credential, q.Server
	c.Slot = free
	for _, entry := range entries {
		if entry.conflicts(c) {
			return nil, errCareBusy
		}
	}
	if q.Action == "keyAuditPreview" || q.Action == "carePreview" || q.Action == "roomPreview" || q.Action == "peerPreview" || q.Action == "archivePreview" {
		return c.view(), nil
	}
	if q.Expect != c.view()["expect"] || a.ctx.Err() != nil || a.sessionValid != nil && !a.sessionValid() {
		return nil, errAdminConflict
	}
	c.Token = a.token
	c.Last = now
	c.Phase = "waiting"
	if c.Kind == "key-audit" {
		c.Start, c.End, c.Completed = now, now.Add(time.Duration(c.Audit.Days)*keyAuditInterval), 1
	}
	if c.Kind == "archive" {
		c.Archives[0].At = now
		c.Start = now
		c.End = now.Add(24 * time.Hour)
	}
	if c.cleanup() {
		c.Start = now
		c.End = now.Add(careDelay)
	}
	return c.view(), saveAdminPrivate(b, c)
}

// A changed revision or whitespace alone says nothing about the grant.
// Only accept a verified room policy with the same principals and no edge.
// readAdminRooms also checks the effective grants against its metadata.
func careGrantRemoved(c adminCare, text string) bool {
	if c.Pair != nil {
		return text == c.Original
	}
	before, err := readAdminRooms(c.Original)
	if err != nil || before == nil || c.From < 0 || c.To < 0 || c.From == c.To ||
		c.From >= len(before.Groups) || c.To >= len(before.Groups) || slices.Contains(before.Allow[c.From], c.To) {
		return false
	}
	current, err := readAdminRooms(text)
	return err == nil && current != nil && slices.Equal(before.Groups, current.Groups) &&
		slices.EqualFunc(before.Peers, current.Peers, func(a, b adminRoomPeer) bool {
			return a.ID == b.ID && a.Room == b.Room && slices.Equal(a.IPs, b.IPs)
		}) && !slices.Contains(current.Allow[c.From], c.To)
}

const careBudget = 40 * time.Second

// Pick only one job. After every network operation revisit all deadlines
// using the current clock. Reserve the next controller slot for an imminent
// revocation, even if a slow archive or opening is already due.
func nextCare(signals [adminCareLimit]adminCareSignal, retry [adminCareLimit]time.Time, now time.Time) (int, time.Duration) {
	slot, wait := -1, 15*time.Second
	var nearClose bool
	var first time.Time
	for i, sig := range signals {
		if sig.next.IsZero() {
			continue
		}
		if sig.order == 0 && sig.next.After(now) && sig.next.Sub(now) <= careBudget {
			nearClose = true
		}
		when := sig.next
		if retry[i].After(when) {
			when = retry[i]
		}
		if when.After(now) {
			wait = min(wait, when.Sub(now))
			continue
		}
		if slot < 0 || sig.order < signals[slot].order || sig.order == signals[slot].order && when.Before(first) {
			slot, first = i, when
		}
	}
	if slot < 0 || nearClose && signals[slot].order != 0 {
		return -1, wait
	}
	return slot, 0
}

func (app *App) watchAdminMaintenance(ctx context.Context) {
	if app.state != liveState {
		return
	}
	defer app.policyEditor.alert.heartbeat(time.Time{})
	var retry [adminCareLimit]time.Time
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			timer.Reset(app.careTick(ctx, &retry))
		}
	}
}
func (app *App) careTick(ctx context.Context, retry *[adminCareLimit]time.Time) time.Duration {
	rt := &app.policyEditor
	rt.alert.heartbeat(time.Now())
	now := time.Now().UTC()
	signals := rt.alert.signals(app.state, now, true)
	i, wait := nextCare(signals, *retry, now)
	if i < 0 {
		return wait
	}
	if ctx.Err() != nil || !rt.careMu.TryLock() {
		return time.Second
	}
	defer rt.careMu.Unlock()
	b := careSlotStore(app.state, i)
	c, err := readAdminPrivate[adminCare](b)
	if err != nil || c.Kind == "" || c.Token == "" || c.Server == "" || c.Slot != i || careOrder(c) != signals[i].order {
		return time.Second
	}
	if signals[i].order == 0 {
		// Share a timeout across simultaneous revocations. One unreachable
		// server should not delay all seven other attempts by 40s each.
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, careCloseBudget(signals, now))
		defer cancel()
	}
	app.careRun(ctx, b, c, time.Now().UTC())
	// A failing server must not monopolize the queue. Give an interrupted
	// opening a short path back to a crash-recovery close.
	delay := 30 * time.Second
	if signals[i].order == 1 {
		delay = 3 * time.Second
	}
	retry[i] = time.Now().UTC().Add(delay)
	return time.Second
}

func careCloseBudget(signals [adminCareLimit]adminCareSignal, now time.Time) time.Duration {
	var pending int
	for _, s := range signals {
		if s.order == 0 && !s.next.IsZero() && s.next.Sub(now) <= careBudget {
			pending++
		}
	}
	return careBudget / time.Duration(max(1, pending))
}

func (app *App) careRun(ctx context.Context, b adminPolicyStore, c adminCare, now time.Time) {
	rt := &app.policyEditor
	if c.Kind == "archive" && now.Before(c.End) {
		return
	}
	closing := c.Kind == "window" && c.Phase != "waiting"
	if closing && c.Phase == "open" && now.Before(c.End) || !closing && now.Before(c.Start) || c.cleanup() && now.Sub(c.Last) < time.Hour {
		return
	}
	valid := func() bool { rev, role := app.acc.userRevision(c.Owner); return rev == c.Revision && role == "owner" }
	if !closing && (c.Kind == "window" && now.Sub(c.Start) > 2*time.Minute || c.cleanup() && now.Sub(c.Last) > 2*time.Hour) {
		c = c.stopCleanup()
		c.Last = now
		_ = saveAdminPrivate(b, c)
		return
	}
	if !valid() {
		if closing {
			c.Phase = "review"
		} else {
			c = c.stopCleanup()
		}
		c.Token = ""
		_ = saveAdminPrivate(b, c)
		return
	}
	if c.Kind == "key-audit" && !now.Before(c.End) {
		c.Phase, c.Token = "done", ""
		_ = saveAdminPrivate(b, c)
		return
	}
	origin, e := adminOrigin("headscale", c.Server)
	if e != nil || origin != c.Server {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, careBudget)
	defer cancel()
	client, e := adminClient(ctx, origin, net.DefaultResolver.LookupNetIP)
	if e != nil {
		if c.Kind == "key-audit" {
			c.Phase, c.Token = "review", ""
			_ = saveAdminPrivate(b, c)
		}
		if c.Kind == "archive" {
			c.Phase = "retry"
			c.End = now.Add(time.Hour)
			_ = saveAdminPrivate(b, c)
		}
		return
	}
	defer client.CloseIdleConnections()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	a := adminAPI{ctx: ctx, client: client, token: c.Token, remaining: adminMaxBytes, sessionValid: valid, base: origin + "/api/headscale/v0"}
	a.advanceCare(adminPolicyContext{runtime: rt, state: app.state, session: randHex(16)}, b, c, now)
}

func (a *adminAPI) advanceCare(ctx adminPolicyContext, b adminPolicyStore, c adminCare, now time.Time) {
	if c.Kind == "key-audit" {
		a.advanceKeyAudit(b, c, now)
		return
	}
	if c.Kind == "archive" {
		a.advanceArchive(ctx, b, c, now)
		return
	}
	if c.Kind == "window" {
		a.advanceWindow(ctx, b, c, now)
		return
	}
	if !c.cleanup() || c.Phase != "waiting" {
		return
	}
	fresh, d, e := a.careSnapshotKind(c.ID, c.IncludeIPv6, c.Subnets)
	if e != nil || now.Sub(c.Last) > 2*time.Hour || !c.matchesCleanup(fresh) {
		c = c.stopCleanup()
	} else if !now.Before(c.End) {
		// Store a token-free cumulative recovery set before each mutation. A
		// crash or an unverified response never replays or advances the series.
		next := c.Completed + 1
		recovery := c.recovery(next)
		recovery.Last = now
		if saveAdminPrivate(b, recovery) != nil {
			return
		}
		doc, _, err := a.requestPolicy("", "", false)
		if err != nil || doc.Revision != c.Policy {
			c = c.stopCleanup()
		} else {
			if a.update(adminRequest{Action: "revokeUnused", careIdentity: c.Identity, ID: d.ID, Revision: d.Revision, PreviousName: d.Name, Previous: fresh.Before, Approved: recovery.After}) != nil {
				return
			}
			if c.Kind == "periodic" && next < c.Weeks {
				c.Completed = next
				c.End = now.Add(careDelay)
				// The guarded PUT already checked the target. Recheck the
				// entire scope before retaining the credential for another week.
				check, _, e := a.careSnapshotKind(c.ID, c.IncludeIPv6, c.Subnets)
				if e != nil || !c.matchesCleanup(check) || a.sessionValid != nil && !a.sessionValid() {
					c = c.stopCleanup()
				}
			} else {
				c = recovery
				c.Phase = "done"
			}
		}
	}
	c.Last = now
	_ = saveAdminPrivate(b, c)
}

func (c adminCare) cleanup() bool { return c.Kind == "cleanup" || c.Kind == "periodic" }

// Split the approved, sorted snapshot into fixed nonempty weekly portions.
// No newly discovered approval can be added to the plan.
func (c adminCare) progress(weeks int) int {
	if c.Kind != "periodic" || c.Weeks < 2 {
		if weeks > 0 {
			return len(c.Removed)
		}
		return 0
	}
	return (len(c.Removed)*weeks + c.Weeks - 1) / c.Weeks
}
func (c adminCare) matchesCleanup(fresh adminCare) bool {
	if (c.Kind == "periodic" && (!slices.Contains([]int{2, 4, 8}, c.Weeks) || c.Weeks > len(c.Removed) || c.Completed < 0 || c.Completed >= c.Weeks)) ||
		(c.Kind == "cleanup" && (c.Weeks != 0 || c.Completed != 0)) {
		return false
	}
	offset := c.progress(c.Completed)
	if fresh.Subnets != c.Subnets || c.Subnets && (!c.Selected || c.Kind != "cleanup") {
		return false
	}
	if c.Selected && fresh.selectApprovals(c.Removed[offset:]) != nil {
		return false
	}
	return fresh.Identity == c.Identity && c.Policy == fresh.Policy &&
		slices.Equal(fresh.Before, c.remaining(offset)) && slices.Equal(fresh.Removed, c.Removed[offset:]) && slices.Equal(fresh.After, c.After)
}
func (c adminCare) remaining(offset int) []string {
	if offset == 0 {
		return c.Before
	}
	list := append([]string{}, c.After...)
	list = append(list, c.Removed[offset:]...)
	slices.Sort(list)
	return list
}
func (c adminCare) recovery(weeks int) adminCare {
	offset := c.progress(weeks)
	c.After = c.remaining(offset)
	c.Removed = c.Removed[:offset]
	c.Phase, c.Token = "review", ""
	if c.Kind == "periodic" {
		c.Completed = weeks
	}
	return c
}
func (c adminCare) stopCleanup() adminCare {
	if c.Kind == "periodic" && c.Completed > 0 && c.Completed < c.Weeks && c.Weeks <= len(c.Removed) {
		return c.recovery(c.Completed)
	}
	c.Phase, c.Token = "cancelled", ""
	return c
}
