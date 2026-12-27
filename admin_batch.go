package main

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Deliberately narrow mutation surface. Neither the preview nor its ticket
// can encode a role, grant, device approval, deletion or a login change.
const adminBatchLimit = 12

var errAdminBatch = errors.New("Укажите до 12 разных устройств или локальных пользователей. Проверьте прежние и новые имена, совпадения и возможность возврата.")

type adminBatchChange struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Before string `json:"before"`
	After  string `json:"after"`
}
type adminBatchItem struct {
	Change                         adminBatchChange
	Identity, Revision, WrittenRev string
}
type adminBatchRecord struct {
	ID, Scope, UndoOf, Status string
	At                        time.Time
	Items                     []adminBatchItem
	Done                      int
}
type adminBatchLog struct{ Records []adminBatchRecord }

func batchStore(state string) adminPolicyStore { return adminPolicyStore{state, "care-names-v1"} }
func (r adminBatchRecord) public() M {
	rows := make([]adminBatchChange, len(r.Items))
	for i, x := range r.Items {
		rows[i] = x.Change
	}
	return M{"id": r.ID, "changes": rows, "done": r.Done, "status": r.Status, "at": r.At, "undoOf": r.UndoOf}
}
func (h adminBatchLog) undo(scope, id string) ([]adminBatchChange, []adminBatchItem, error) {
	for _, r := range h.Records {
		if r.Scope != scope {
			continue
		}
		if r.UndoOf == id && r.Done > 0 {
			return nil, nil, errAdminConflict
		}
		if r.ID == id && r.Done > 0 && r.UndoOf == "" && r.Done <= len(r.Items) {
			items := slices.Clone(r.Items[:r.Done])
			slices.Reverse(items)
			changes := make([]adminBatchChange, 0, len(items))
			for _, item := range items {
				x := item.Change
				x.Before, x.After = x.After, x.Before
				changes = append(changes, x)
			}
			return changes, items, nil
		}
	}
	return nil, nil, errAdminConflict
}
func batchUserBinding(u adminUser) string {
	return policyRevision(M{"id": u.ID, "name": u.Name, "email": u.Email, "provider": u.Provider})
}
func batchNodeBinding(d adminDevice) string { d.Name = ""; return careIdentity(d) }
func (a *adminAPI) batchPlan(changes []adminBatchChange, undo []adminBatchItem) ([]adminBatchItem, error) {
	if len(changes) < 1 || len(changes) > adminBatchLimit || undo != nil && len(changes) != len(undo) {
		return nil, errAdminBatch
	}
	snapshot, e := a.overview()
	if e != nil {
		return nil, e
	}
	users := map[string]adminUser{}
	nodes := map[string]adminDevice{}
	names := map[string]bool{}
	for _, d := range snapshot.Devices {
		nodes[d.ID] = d
		names[strings.ToLower(d.Name)] = true
	}
	for _, u := range snapshot.Users {
		if users[u.ID].ID != "" {
			return nil, errAdminInvalid
		}
		users[u.ID] = u
	}
	jobs := make([]adminBatchItem, 0, len(changes))
	seen := map[string]bool{}
	for i, x := range changes {
		key := x.Kind + "/" + x.ID
		if seen[key] || !adminNumericID(x.ID) || x.Before == x.After || secretRE.MatchString(x.Before) || secretRE.MatchString(x.After) {
			return nil, errAdminBatch
		}
		seen[key] = true
		item := adminBatchItem{Change: x}
		switch x.Kind {
		case "user":
			u, ok := users[x.ID]
			if !ok || u.DisplayName != x.Before || u.Provider != "local" || u.Name == "" {
				return nil, errAdminConflict
			}
			if !adminUserText(x.Before, 128) || !adminUserText(x.After, 128) || undo == nil && (x.After == "" || x.After != strings.TrimSpace(x.After)) {
				return nil, errAdminBatch
			}
			item.Identity = batchUserBinding(u)
		case "node":
			d, ok := nodes[x.ID]
			if !ok || d.Name != x.Before || d.Revision == "" || d.Created == "" || len(d.IPs) == 0 {
				return nil, errAdminConflict
			}
			if !adminDeviceName.MatchString(x.Before) || !adminDeviceName.MatchString(x.After) || names[x.After] {
				return nil, errAdminBatch
			}
			names[x.After] = true
			item.Identity = batchNodeBinding(d)
			item.Revision = d.Revision
		default:
			return nil, errAdminBatch
		}
		if undo != nil && (undo[i].Identity != item.Identity || undo[i].WrittenRev != item.Revision) {
			return nil, errAdminConflict
		}
		jobs = append(jobs, item)
	}
	return jobs, nil
}

// Recheck the target before each write. User PATCH has no If-Match, so
// update only displayName and verify identity and contents independently.
func (a *adminAPI) batchStep(item *adminBatchItem) error {
	x := item.Change
	if x.Kind == "user" {
		path := "/users/" + x.ID
		var u adminDirectoryUser
		if err := a.call(http.MethodGet, path, nil, "", &u); err != nil {
			return err
		}
		if batchUserBinding(u.public(false)) != item.Identity || u.DisplayName != x.Before || u.Provider != "local" {
			return errAdminConflict
		}
		if err := a.editUser(path, u, adminRequest{Name: u.Name, PreviousEmail: &u.Email, Email: &u.Email, PreviousDisplayName: &x.Before, DisplayName: &x.After}); err != nil {
			return err
		}
		var check adminDirectoryUser
		if a.call(http.MethodGet, path, nil, "", &check) != nil || batchUserBinding(check.public(false)) != item.Identity || check.DisplayName != x.After {
			return errAdminUnknown
		}
		return nil
	}
	path := "/nodes/" + x.ID
	var before adminNode
	if err := a.call(http.MethodGet, path, nil, "", &before); err != nil {
		return err
	}
	if batchNodeBinding(before.public(false)) != item.Identity || before.Name != x.Before || before.Revision != item.Revision {
		return errAdminConflict
	}
	if e := a.call(http.MethodPatch, path, M{"name": x.After}, item.Revision, nil); e != nil {
		return e
	}
	var after adminNode
	if a.call(http.MethodGet, path, nil, "", &after) != nil || batchNodeBinding(after.public(false)) != item.Identity || after.Name != x.After || after.Revision == "" || after.Revision == item.Revision {
		return errAdminUnknown
	}
	item.WrittenRev = after.Revision
	return nil
}

func (a *adminAPI) batch(q adminRequest, now time.Time) (any, error) {
	rt := q.policyCtx.runtime
	if !rt.careMu.TryLock() {
		return nil, errPolicyBusy
	}
	defer rt.careMu.Unlock()
	b := batchStore(q.policyCtx.state)
	h, e := readAdminPrivate[adminBatchLog](b)
	if e != nil {
		return nil, e
	}
	scope := policyRevision(M{"controller": a.base, "credential": a.token, "owner": q.ownerName})
	if q.Action == "batchHistory" {
		rows := []M{}
		undone := map[string]bool{}
		for _, r := range h.Records {
			if r.Scope != scope {
				continue
			}
			row := r.public()
			row["undoable"] = r.Done > 0 && r.UndoOf == "" && !undone[r.ID]
			if r.Done > 0 && r.UndoOf != "" {
				undone[r.UndoOf] = true
			}
			rows = append(rows, row)
		}
		return M{"history": rows}, nil
	}
	undo := q.Action == "batchUndoPreview" || q.Action == "batchUndo"
	apply := q.Action == "batchUndo" || q.Action == "batchCommit"
	if q.policyCtx.session == "" || apply && !planIDRE.MatchString(q.Ticket) || !apply && q.Ticket != "" {
		return nil, errAdminRequest
	}
	for k, t := range rt.batchTickets {
		if !now.Before(t.expires) {
			delete(rt.batchTickets, k)
		}
	}
	ticket := rt.batchTickets[q.Ticket]
	if apply {
		delete(rt.batchTickets, q.Ticket)
		if ticket.scope == "" {
			return nil, errAdminConflict
		}
	}
	changes := q.Changes
	var original []adminBatchItem
	if undo {
		if !planIDRE.MatchString(q.ID) || len(changes) > 0 {
			return nil, errAdminRequest
		}
		changes, original, e = h.undo(scope, q.ID)
		if e != nil {
			return nil, e
		}
	} else if q.ID != "" {
		return nil, errAdminRequest
	}
	// Names are part of the approval guard, and changing a tracked source
	// would invalidate the later automatic cleanup or its recovery copy.
	slots, e := loadCareSlots(q.policyCtx.state)
	if e != nil {
		return nil, e
	}
	for _, c := range slots {
		if c.Kind != "cleanup" || c.Phase == "cancelled" || !sameCareServer(q.Server, c.Server) {
			continue
		}
		for _, x := range changes {
			if x.Kind == "node" && c.ID == x.ID {
				return nil, errCareBusy
			}
		}
	}
	items, e := a.batchPlan(changes, original)
	if e != nil {
		return nil, e
	}
	bound := policyRevision(M{"scope": scope, "session": q.policyCtx.session, "ownerRevision": q.ownerRevision, "undoOf": q.ID, "items": items})
	if !apply {
		if len(rt.batchTickets) >= 32 {
			return nil, errPolicyBusy
		}
		if rt.batchTickets == nil {
			rt.batchTickets = map[string]adminPolicyTicket{}
		}
		id := randHex(16)
		rt.batchTickets[id] = adminPolicyTicket{bound, now.Add(3 * time.Minute)}
		return M{"changes": changes, "ticket": id}, nil
	}
	if ticket.scope != bound || !now.Before(ticket.expires) || a.ctx.Err() != nil || a.sessionValid != nil && !a.sessionValid() {
		return nil, errAdminConflict
	}
	// Persist the reviewed pre-image and completed prefix before returning.
	// A crash leaves "review", never an unattended write on the next launch.
	r := adminBatchRecord{Items: items, ID: randHex(16), At: now, Scope: scope, UndoOf: q.ID, Status: "review"}
	h.Records = append([]adminBatchRecord{r}, h.Records[:min(len(h.Records), 15)]...)
	if saveAdminPrivate(b, h) != nil {
		return nil, errPolicyBackup
	}
	entry := &h.Records[0]
	for i := range entry.Items {
		if stepErr := a.batchStep(&entry.Items[i]); stepErr != nil {
			if stepErr == errAdminConflict {
				entry.Status = "conflict"
			}
			if saveAdminPrivate(b, h) != nil {
				return nil, errAdminUnknown
			}
			out := entry.public()
			out["warning"] = stepErr.Error()
			return out, nil
		}
		entry.Done++
		if entry.Done == len(entry.Items) {
			entry.Status = "done"
		}
		if saveAdminPrivate(b, h) != nil {
			return nil, errAdminUnknown
		}
	}
	return entry.public(), nil
}
