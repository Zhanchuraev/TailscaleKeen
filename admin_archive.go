package main

import (
	"errors"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Slot zero is the v4.0 file. No conversion, copying of credentials or silent
// loss of scheduled revocations on an upgrade.
const adminCareLimit = 8

func careSlotStore(state string, slot int) adminPolicyStore {
	if slot == 0 {
		return careStore(state)
	}
	return adminPolicyStore{state, "care-slot-" + strconv.Itoa(slot)}
}
func loadCareSlots(state string) ([adminCareLimit]adminCare, error) {
	var entries [adminCareLimit]adminCare
	var readErr error
	for i := range entries {
		c, e := readAdminPrivate[adminCare](careSlotStore(state, i))
		if e != nil || c.Kind != "" && c.Slot != i {
			readErr = errPolicyBackup
			continue
		}
		entries[i] = c
	}
	return entries, readErr
}
func careOrder(c adminCare) int {
	if c.Kind == "window" {
		if c.Phase == "waiting" {
			return 1
		}
		return 0
	}
	return 2
}
func sameCareServer(a, b string) bool {
	canonical := func(s string) string { return strings.TrimSuffix(strings.ToLower(s), ":443") }
	return canonical(a) == canonical(b)
}
func (c adminCare) conflicts(next adminCare) bool {
	if c.Kind == "" || !sameCareServer(c.Server, next.Server) {
		return false
	}
	if c.Kind == "key-audit" || next.Kind == "key-audit" {
		return c.Kind == next.Kind
	}
	if c.Kind == "archive" || next.Kind == "archive" {
		return c.Kind == next.Kind
	}
	if c.Phase == "cancelled" || c.Phase == "closed" {
		return false
	}
	// Parallel cleanup is safe for separate nodes only. Temporary access writes
	// the entire policy, which is also a precondition for tracked approvals.
	if c.cleanup() && next.cleanup() {
		return c.ID == next.ID
	}
	if c.cleanup() && c.Phase == "done" {
		return false
	}
	return true
}
func archiveAllowed(entries [adminCareLimit]adminCare, server string) bool {
	for _, job := range entries {
		if job.Kind == "window" && sameCareServer(server, job.Server) && !slices.Contains([]string{"waiting", "closed", "cancelled"}, job.Phase) {
			return false
		}
	}
	return true
}

type adminArchive struct {
	At       time.Time          `json:"at"`
	Server   string             `json:"server"`
	Policy   string             `json:"policy"`
	Mode     string             `json:"mode"`
	Revision string             `json:"revision"`
	Users    []adminUser        `json:"users"`
	Devices  []adminArchiveNode `json:"devices"`
}
type adminArchiveNode struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	OwnerID    string   `json:"ownerId"`
	Tags       []string `json:"tags"`
	Addresses  []string `json:"addresses"`
	Approved   *bool    `json:"approved"`
	Routes     []string `json:"enabledRoutes"`
	Advertised []string `json:"advertisedRoutes"`
}

func (s adminArchive) digest() string { return policyRevision(M{"snapshot": s}) }
func (c adminCare) archiveList() []M {
	if c.Kind != "archive" {
		return nil
	}
	list := []M{}
	for _, s := range c.Archives {
		list = append(list, M{"at": s.At, "digest": s.digest(), "nodes": len(s.Devices), "users": len(s.Users), "bytes": len(jsonBytes(s)), "mode": s.Mode})
	}
	return list
}

// Only the projected configuration is retained. The API does not expose
// config.yaml, a transactional database snapshot, TLS keys or device secrets.
func (a *adminAPI) captureArchive(origin string) (adminArchive, error) {
	var out adminArchive
	doc, _, e := a.requestPolicy("", "", false)
	if e != nil {
		return out, e
	}
	if doc.Policy == nil || strings.TrimSpace(*doc.Policy) == "" {
		return out, errPolicyReadOnly
	}
	roster, e := a.overview()
	if e != nil {
		return out, e
	}
	if roster.Warning != "" {
		return out, errAdminInvalid
	}
	out = adminArchive{Server: origin, Policy: *doc.Policy, Mode: doc.Mode, Revision: doc.Revision, Users: roster.Users, Devices: []adminArchiveNode{}}
	seen := map[string]bool{}
	for _, u := range out.Users {
		if seen[u.ID] {
			return out, errAdminInvalid
		}
		seen[u.ID] = true
	}
	for _, d := range roster.Devices {
		if d.RoutesUnavailable || d.Authorized == nil {
			return out, errAdminInvalid
		}
		out.Devices = append(out.Devices, adminArchiveNode{ID: d.ID, Name: d.Name, OwnerID: d.UserID, Tags: d.Tags, Addresses: d.IPs, Approved: d.Authorized, Routes: d.Approved, Advertised: d.Advertised})
	}
	slices.SortFunc(out.Devices, func(a, b adminArchiveNode) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(out.Users, func(a, b adminUser) int { return strings.Compare(a.ID, b.ID) })
	again, _, e := a.requestPolicy("", "", false)
	if e != nil {
		return out, e
	}
	if doc.Revision != again.Revision || *doc.Policy != *again.Policy {
		return out, errPolicyMismatch
	}
	data := jsonBytes(out)
	defer clear(data)
	if len(data) > 900<<10 {
		return out, errAdminSize
	}
	if secretRE.Match(data) {
		return out, errors.New("В данных найден ключ. Уберите его из полей и комментариев перед копированием.")
	}
	return out, nil
}
func (a *adminAPI) manageArchive(q adminRequest, b adminPolicyStore, c adminCare, now time.Time) (any, error) {
	switch q.Action {
	case "archiveRead":
		for _, s := range c.Archives {
			if s.digest() == q.ID && s.Server == q.Server {
				return M{"snapshot": s}, nil
			}
		}
		return nil, errAdminConflict
	case "archivePause":
		c.Token = ""
		c.Phase = "paused"
	case "archiveResume":
		if c.Token != "" || a.ctx.Err() != nil || a.sessionValid != nil && !a.sessionValid() {
			return nil, errAdminRequest
		}
		if _, _, e := a.requestPolicy("", "", false); e != nil {
			return nil, e
		}
		c.Owner = q.ownerName
		c.Revision = q.ownerRevision
		c.Token = a.token
		c.Credential = policyRevision(M{"token": a.token, "server": q.Server})
		c.Phase = "waiting"
		c.End = now
	case "archiveErase":
		if c.Token != "" || c.Phase != "paused" && c.Phase != "cancelled" {
			return nil, errAdminRequest
		}
		if os.Remove(b.path()) != nil {
			return nil, errPolicyBackup
		}
		return M{"ok": true}, nil
	default:
		return nil, errAdminRequest
	}
	return c.view(), saveAdminPrivate(b, c)
}
func (a *adminAPI) advanceArchive(ctx adminPolicyContext, b adminPolicyStore, c adminCare, now time.Time) {
	if c.Token == "" || now.Before(c.End) {
		return
	}
	slots, e := loadCareSlots(ctx.state)
	if e != nil || !archiveAllowed(slots, c.Server) {
		c.Phase = "retry"
		c.End = now.Add(time.Hour)
		_ = saveAdminPrivate(b, c)
		return
	}
	snapshot, e := a.captureArchive(c.Server)
	if e != nil {
		c.Phase = "retry"
		c.End = now.Add(time.Hour)
		_ = saveAdminPrivate(b, c)
		return
	}
	snapshot.At = now
	c.Archives = append([]adminArchive{snapshot}, c.Archives[:min(len(c.Archives), 2)]...)
	c.Phase = "waiting"
	c.Last = now
	c.End = now.Add(24 * time.Hour)
	_ = saveAdminPrivate(b, c)
}

type adminKeyInfo struct {
	ID, State string
	Expiry    *time.Time
}

func (a *adminAPI) keySeries(kind string, now time.Time, warningDays int) ([]M, error) {
	rows := []M{}
	pages := map[string]bool{}
	seen := map[string]bool{}
	for suffix := ""; ; {
		var page struct {
			APIKeys, AuthKeys []adminKeyInfo
			NextPageToken     string
		}
		if e := a.call("GET", "/"+kind+"-keys?pageSize=200"+suffix, nil, "", &page); e != nil {
			return nil, e
		}
		keys := page.APIKeys
		if kind == "auth" {
			keys = page.AuthKeys
		}
		if keys == nil || len(rows)+len(keys) > adminMaxRows {
			return nil, errAdminInvalid
		}
		for _, k := range keys {
			if !adminNumericID(k.ID) || seen[k.ID] || !slices.Contains([]string{"valid", "revoked", "expired", "used"}, k.State) {
				return nil, errAdminInvalid
			}
			seen[k.ID] = true
			state := k.State
			if state == "valid" {
				switch {
				case k.Expiry == nil:
					state = "unlimited"
				case !k.Expiry.After(now):
					state = "expired"
				case !k.Expiry.After(now.Add(time.Duration(warningDays) * keyAuditInterval)):
					state = "soon"
				}
			}
			rows = append(rows, M{"kind": kind, "id": k.ID, "state": state, "expiry": k.Expiry})
		}
		next := page.NextPageToken
		if next == "" {
			return rows, nil
		}
		if len(next) > 4096 || len(pages) >= 32 || pages[next] {
			return nil, errAdminInvalid
		}
		pages[next] = true
		suffix = "&pageToken=" + url.QueryEscape(next)
	}
}
func (a *adminAPI) keyExpiry(now time.Time) (M, error) {
	api, apiErr := a.keySeries("api", now, 7)
	auth, authErr := a.keySeries("auth", now, 7)
	if apiErr != nil && authErr != nil {
		return nil, apiErr
	}
	rows := append(api, auth...)
	order := []string{"soon", "expired", "unlimited", "valid", "used", "revoked"}
	slices.SortStableFunc(rows, func(a, b M) int { return slices.Index(order, gs(a, "state")) - slices.Index(order, gs(b, "state")) })
	return M{"keys": rows, "apiUnavailable": apiErr != nil, "authUnavailable": authErr != nil, "checked": now}, nil
}
