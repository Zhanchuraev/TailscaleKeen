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

var errCareBusy = errors.New("Уже есть задание или копия для восстановления. Проверьте раздел обслуживания.")
var errCarePolicy = errors.New("Не удалось однозначно проверить автоодобрения Headscale. Автоочистка недоступна.")
var errCareOwner = errors.New("Задание принадлежит другому серверу или API-токену.")
var errCareEmpty = errors.New("Нет подходящих одобрений. Нужен подключённый подтверждённый узел с неиспользуемыми публичными IPv4 /32 без пересечений.")

// The record is sealed with a router-local key. Never serialize it to a client.
// A scheduled operation can only shrink its original scope (in fact we abort
// the whole batch when it changes). Keep a write-ahead copy for manual undo.
type adminCare struct {
	Kind, Phase, Server, Owner, Revision, Credential, Token string
	ID, Name, Identity, Policy                              string
	Before, After, Removed                                  []string
	Start, Last, End                                        time.Time
	From, To                                                int
	Original, Temporary, TemporaryRev                       string
}

func careStore(state string) adminPolicyStore { return adminPolicyStore{state, "maintenance-v1"} }
func (c adminCare) view() M {
	return M{"kind": c.Kind, "phase": c.Phase, "id": c.ID, "name": c.Name, "removed": c.Removed, "start": c.Start, "end": c.End, "last": c.Last, "expect": policyRevision(M{"record": c})}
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
	body := M{"userId": q.UserID, "expiry": expiry, "reusable": false, "preapproved": false, "ephemeral": false, "description": "TailscaleKeen"}
	if err := a.call("POST", "/auth-keys", body, "", &key); err != nil {
		return nil, err
	}
	if !adminNumericID(key.ID) || key.Owner.User.ID != user.ID || !strings.HasPrefix(key.Key, "hskey-auth-") || !validAdminToken(key.Key) || !key.Expiry.Equal(expiry) || key.Reusable == nil || *key.Reusable || key.Preapproved == nil || *key.Preapproved || key.Ephemeral == nil || *key.Ephemeral {
		return nil, errAdminUnknown
	}
	return M{"key": key.Key, "id": key.ID, "expiry": key.Expiry, "expect": proof(key.ID)}, nil
}

// Strip only HuJSON trivia outside JSON strings. A malformed policy or a
// duplicate key makes the approval set ambiguous, so never guess.
func careProtected(text string) ([]netip.Prefix, error) {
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
func (a *adminAPI) careSnapshot(id string) (adminCare, adminDevice, error) {
	var c adminCare
	var target adminDevice
	if !adminNumericID(id) {
		return c, target, errAdminRequest
	}
	doc, _, err := a.requestPolicy("", "", false)
	if err != nil {
		return c, target, err
	}
	protected, err := careProtected(*doc.Policy)
	if err != nil {
		return c, target, err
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
			if d.ID == id {
				target = d
			}
			routes := slices.Clone(d.Advertised)
			if d.ID != id {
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
	if err != nil {
		return c, target, err
	}
	d := target
	if !d.Online || d.Authorized == nil || !*d.Authorized || d.Expired || d.Created == "" || d.Name == "" || d.Revision == "" || len(d.IPs) == 0 {
		return c, d, errCareEmpty
	}
	c = adminCare{ID: id, Name: d.Name, Kind: "cleanup", Identity: careIdentity(d), Policy: doc.Revision, Before: sortedAdminRoutes(d.Approved), After: []string{}}
	// Bound route comparisons even for unusually large or hostile replies.
	if len(c.Before) > 4096 || len(protected) > 8192 {
		return c, d, errAdminSize
	}
	// Exclude every non-host approval on the source as well. A duplicated
	// candidate is ambiguous even if both copies would be removed.
	prefixes := make([]netip.Prefix, len(c.Before))
	for i, s := range c.Before {
		p, e := netip.ParsePrefix(s)
		if e != nil || p.String() != s || p.Masked() != p || p.Addr().Is4In6() || i > 0 && s == c.Before[i-1] {
			return c, d, errAdminInvalid
		}
		prefixes[i] = p
		if p.Bits() > 0 && p.Bits() < 32 {
			protected = append(protected, p)
		}
	}
	overlaps := routeOverlapCheck(protected)
	for i, s := range c.Before {
		p := prefixes[i]
		can := p.Addr().Is4() && p.Bits() == 32 && adminPublic(p.Addr()) && !overlaps(p)
		if can {
			c.Removed = append(c.Removed, s)
		} else {
			c.After = append(c.After, s)
		}
	}
	if len(c.Removed) == 0 {
		return c, d, errCareEmpty
	}
	if err = d.validatePrune(c.After); err != nil {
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
	b := careStore(q.policyCtx.state)
	c, err := readAdminPrivate[adminCare](b)
	if err != nil {
		return nil, err
	}
	credential := policyRevision(M{"token": a.token, "server": q.Server})
	if c.Kind != "" {
		if c.Server != q.Server {
			return nil, errCareOwner
		}
		if c.Credential != credential {
			// A replacement API token can recover the same owner's job after
			// revocation. Verify its policy access at the exact same controller.
			// Never silently adopt it for future background requests.
			if c.Owner != q.ownerName {
				return nil, errCareOwner
			}
			if _, _, err := a.requestPolicy("", "", false); err != nil {
				return nil, err
			}
		}
	}
	switch q.Action {
	case "careView":
		return c.view(), nil
	case "careStop", "careRestore", "careDiscard":
		if c.Kind == "" || q.Expect != c.view()["expect"] {
			return nil, errAdminConflict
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
			if *doc.Policy == c.Temporary {
				return nil, errPolicyMismatch
			}
		} else if q.Action == "careRestore" {
			if c.Kind != "cleanup" || c.Phase != "done" && c.Phase != "review" {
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
	if c.Kind != "" {
		return nil, errCareBusy
	}
	if q.Action == "carePreview" || q.Action == "careEnable" {
		c, _, err = a.careSnapshot(q.ID)
	} else {
		c, err = a.prepareWindow(q, now)
	}
	if err != nil {
		return nil, err
	}
	c.Owner, c.Revision, c.Credential, c.Server = q.ownerName, q.ownerRevision, credential, q.Server
	if q.Action == "carePreview" || q.Action == "roomPreview" {
		return c.view(), nil
	}
	if q.Expect != c.view()["expect"] || a.ctx.Err() != nil || a.sessionValid != nil && !a.sessionValid() {
		return nil, errAdminConflict
	}
	c.Token = a.token
	c.Last = now
	c.Phase = "waiting"
	if c.Kind == "cleanup" {
		c.Start = now
		c.End = now.Add(careDelay)
	}
	return c.view(), saveAdminPrivate(b, c)
}

func (app *App) watchAdminMaintenance(ctx context.Context) {
	if app.state != liveState {
		return
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			app.careTick(ctx, now.UTC())
		}
	}
}
func (app *App) careTick(ctx context.Context, now time.Time) {
	rt := &app.policyEditor
	if !rt.careMu.TryLock() {
		return
	}
	defer rt.careMu.Unlock()
	b := careStore(app.state)
	c, err := readAdminPrivate[adminCare](b)
	if err != nil || c.Token == "" || c.Server == "" {
		return
	}
	closing := c.Kind == "window" && c.Phase != "waiting"
	if closing && c.Phase == "open" && now.Before(c.End) || !closing && now.Before(c.Start) || c.Kind == "cleanup" && now.Sub(c.Last) < time.Hour {
		return
	}
	valid := func() bool { rev, role := app.acc.userRevision(c.Owner); return rev == c.Revision && role == "owner" }
	if !closing && (c.Kind == "window" && now.Sub(c.Start) > 2*time.Minute || c.Kind == "cleanup" && now.Sub(c.Last) > 2*time.Hour) {
		c.Phase = "cancelled"
		c.Token = ""
		c.Last = now
		_ = saveAdminPrivate(b, c)
		return
	}
	if !valid() {
		if closing {
			c.Phase = "review"
		} else {
			c.Phase = "cancelled"
		}
		c.Token = ""
		_ = saveAdminPrivate(b, c)
		return
	}
	origin, e := adminOrigin("headscale", c.Server)
	if e != nil || origin != c.Server {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	client, e := adminClient(ctx, origin, net.DefaultResolver.LookupNetIP)
	if e != nil {
		return
	}
	defer client.CloseIdleConnections()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	a := adminAPI{ctx: ctx, client: client, token: c.Token, remaining: adminMaxBytes, sessionValid: valid, base: origin + "/api/headscale/v0"}
	a.advanceCare(adminPolicyContext{runtime: rt, state: app.state, session: randHex(16)}, b, c, now)
}

func (a *adminAPI) advanceCare(ctx adminPolicyContext, b adminPolicyStore, c adminCare, now time.Time) {
	if c.Kind == "window" {
		a.advanceWindow(ctx, b, c, now)
		return
	}
	if c.Kind != "cleanup" || c.Phase != "waiting" {
		return
	}
	fresh, d, e := a.careSnapshot(c.ID)
	if e != nil || now.Sub(c.Last) > 2*time.Hour || fresh.Identity != c.Identity || c.Policy != fresh.Policy || !slices.Equal(c.Before, fresh.Before) || !slices.Equal(c.Removed, fresh.Removed) {
		c.Phase = "cancelled"
		c.Token = ""
	} else if !now.Before(c.End) {
		// Persist the recovery set and erase credentials before making any change.
		c.Phase = "review"
		c.Token = ""
		c.Last = now
		if saveAdminPrivate(b, c) != nil {
			return
		}
		// Check policy once more after paging all devices. The controller
		// supports per-node preconditions, not a global transaction.
		doc, _, err := a.requestPolicy("", "", false)
		if err != nil || doc.Revision != c.Policy {
			c.Phase = "cancelled"
			_ = saveAdminPrivate(b, c)
			return
		}
		if a.update(adminRequest{Action: "revokeUnused", careIdentity: c.Identity, ID: d.ID, Revision: d.Revision, PreviousName: d.Name, Previous: c.Before, Approved: c.After}) != nil {
			return
		}
		c.Phase = "done"
	}
	c.Last = now
	_ = saveAdminPrivate(b, c)
}
