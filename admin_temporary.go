package main

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// Temporary access is only available for the exact isolated policy created by
// this panel. The requested change is a single directed edge. No wildcard
// grants, policy fragments or IDs come from the browser.
var errRoomWindow = errors.New("Выберите две разные группы без действующего разрешения. Начало через 1 минуту — 30 дней, длительность от 5 минут до 24 часов.")

func addRoomWindow(text string, from, to int) (string, string, error) {
	plan, e := readAdminRooms(text)
	if e != nil || plan == nil {
		return "", "", errRoomPolicy
	}
	if from < 0 || to < 0 || from >= len(plan.Groups) || to >= len(plan.Groups) || from == to || slices.Contains(plan.Allow[from], to) {
		return "", "", errRoomWindow
	}
	plan.Allow[from] = append(plan.Allow[from], to)
	slices.Sort(plan.Allow[from])
	grants, e := plan.grants()
	if e != nil {
		return "", "", e
	}
	_, body, _ := strings.Cut(text, "\n")
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(body), &fields) != nil {
		return "", "", errRoomPolicy
	}
	fields["grants"] = jsonBytes(grants)
	pretty, e := json.MarshalIndent(fields, "", "  ")
	if e != nil {
		return "", "", errRoomPolicy
	}
	result := adminRoomHeader + string(jsonBytes(plan)) + "\n" + string(pretty) + "\n"
	if _, e = readAdminRooms(result); e != nil {
		return "", "", e
	}
	return result, plan.Groups[from] + " → " + plan.Groups[to], nil
}
func (a *adminAPI) prepareWindow(q adminRequest, now time.Time) (adminCare, error) {
	start := time.Unix(q.StartAt, 0).UTC()
	if start.Before(now.Add(time.Minute)) || start.After(now.Add(30*24*time.Hour)) || q.Minutes < 5 || q.Minutes > 1440 {
		return adminCare{}, errRoomWindow
	}
	direct := q.Action == "peerPreview" || q.Action == "peerSchedule"
	if direct != (q.Pair != nil) || direct && (q.FromRoom != 0 || q.ToRoom != 0) {
		return adminCare{}, errPeerWindow
	}
	if direct {
		if !windowTimeOK(now, time.Unix(q.ClientTime, 0)) || !q.policyCtx.runtime.alert.running() {
			return adminCare{}, errPeerClock
		}
		a.requireClock = true
		defer func() { a.requireClock = false }()
	}
	doc, _, e := a.requestPolicy("", "", false)
	if e != nil {
		return adminCare{}, e
	}
	if doc.Mode != "database" {
		return adminCare{}, errPolicyReadOnly
	}
	if doc.Revision != q.Revision {
		return adminCare{}, errPolicyMismatch
	}
	var text, name string
	if direct {
		text, name, e = addPeerWindow(*doc.Policy, q.Pair)
		q.policyCtx.pair = q.Pair
	} else {
		text, name, e = addRoomWindow(*doc.Policy, q.FromRoom, q.ToRoom)
	}
	if e != nil {
		return adminCare{}, e
	}
	if e = a.windowWrite(q.policyCtx, text, doc.Revision, false); e != nil {
		return adminCare{}, e
	}
	return adminCare{Kind: "window", Pair: q.Pair, Start: start, End: start.Add(time.Duration(q.Minutes) * time.Minute), Name: name, Policy: doc.Revision, From: q.FromRoom, To: q.ToRoom, Original: *doc.Policy, Temporary: text}, nil
}

// Same dry run, roster check, single-use ticket, backup and conditional
// update as a manual change. The server must read back the exact policy.
func (a *adminAPI) windowWrite(ctx adminPolicyContext, text, rev string, commit bool) error {
	req := adminRequest{Action: "checkPolicy", Policy: text, Revision: rev, policyCtx: ctx}
	checked, e := a.policyRequest(req)
	if e != nil {
		return e
	}
	out, ok := checked.(M)
	if !ok || out["valid"] != true {
		return errPolicyCheck
	}
	req.Ticket, _ = out["ticket"].(string)
	if req.Ticket == "" {
		return errPolicyCheck
	}
	if !commit {
		ctx.runtime.mu.Lock()
		delete(ctx.runtime.tickets, req.Ticket)
		ctx.runtime.mu.Unlock()
		return nil
	}
	req.Action = "applyPolicy"
	_, e = a.policyRequest(req)
	return e
}

func (a *adminAPI) closeWindow(ctx adminPolicyContext, c adminCare) error {
	doc, _, e := a.requestPolicy("", "", false)
	if e != nil {
		return e
	}
	if *doc.Policy == c.Original {
		return nil
	}
	if *doc.Policy != c.Temporary || c.TemporaryRev != "" && c.TemporaryRev != doc.Revision {
		return errPolicyMismatch
	}
	ctx.revokePair = c.Pair
	if e = a.windowWrite(ctx, c.Original, doc.Revision, true); e != nil {
		return e
	}
	// A temporary authorization must not be suggested as a permanent rollback
	// after it expires. Clear only this exact, verified backup.
	store := adminPolicyStore{ctx.state, policyRevision(M{"purpose": "admin-policy-v1", "controller": a.base, "credential": a.token})}
	ctx.runtime.mu.Lock()
	defer ctx.runtime.mu.Unlock()
	hist, e := store.read()
	if e == nil && hist.Previous != nil && hist.Previous.Text == c.Temporary && hist.Previous.After == policyContent(c.Original) && hist.Pending == nil {
		return store.save(adminPolicyHistory{})
	}
	return e
}

func (a *adminAPI) advanceWindow(ctx adminPolicyContext, b adminPolicyStore, c adminCare, now time.Time) {
	c.Last = now
	if c.Phase == "waiting" {
		if now.Before(c.Start) {
			return
		}
		// Do not open a window missed during a restart.
		if now.Sub(c.Start) > 2*time.Minute || !now.Before(c.End) {
			c.Phase = "cancelled"
			c.Token = ""
			_ = saveAdminPrivate(b, c)
			return
		}
		// A crash between PUT and readback turns into a rollback on restart,
		// never a second opening attempt.
		c.Phase = "closing"
		if saveAdminPrivate(b, c) != nil {
			return
		}
		open := ctx
		open.pair = c.Pair
		a.requireClock = c.Pair != nil
		err := a.windowWrite(open, c.Temporary, c.Policy, true)
		// Revocation must still be attempted after clock drift.
		a.requireClock = false
		if err == nil {
			doc, _, e := a.requestPolicy("", "", false)
			if e == nil && *doc.Policy == c.Temporary {
				c.Phase = "open"
				c.TemporaryRev = doc.Revision
				if saveAdminPrivate(b, c) == nil {
					return
				}
			}
		}
	}
	if c.Phase == "open" && now.Before(c.End) {
		return
	}
	if e := a.closeWindow(ctx, c); e != nil {
		// Never overwrite an independent edit. Keep a visible record requiring
		// review. Transient errors are retried while the owner is still valid.
		if errors.Is(e, errPolicyMismatch) || errors.Is(e, errRoomRoster) {
			c.Phase = "review"
			c.Token = ""
		} else {
			c.Phase = "closing"
		}
	} else {
		c.Phase = "closed"
		c.Token = ""
	}
	_ = saveAdminPrivate(b, c)
}

// Atomic replacement lets the dashboard and scheduler cache deadlines, not
// task contents or credentials. A due operation always rereads its sealed
// record under the operation lock before touching the controller.
type adminCareSignal struct {
	keyWarning    bool
	file          os.FileInfo
	next, warning time.Time
	order         int
}
type adminCareAlert struct {
	mu     sync.Mutex
	beat   time.Time
	readAt time.Time
	slots  [adminCareLimit]adminCareSignal
}

func (s *adminCareAlert) signals(state string, now time.Time, force bool) [adminCareLimit]adminCareSignal {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !force && !s.readAt.IsZero() && !now.Before(s.readAt) && now.Sub(s.readAt) < 15*time.Second {
		return s.slots
	}
	s.readAt = now
	for i, prev := range s.slots {
		b := careSlotStore(state, i)
		st, e := os.Lstat(b.path())
		if os.IsNotExist(e) {
			s.slots[i] = adminCareSignal{}
			continue
		}
		if e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 {
			s.slots[i] = adminCareSignal{warning: now}
			continue
		}
		if prev.file != nil && os.SameFile(prev.file, st) && st.Size() == prev.file.Size() && st.ModTime() == prev.file.ModTime() {
			continue
		}
		c, e := readAdminPrivate[adminCare](b)
		if e != nil || c.Slot != i || c.Kind == "" {
			s.slots[i] = adminCareSignal{warning: now}
			continue
		}
		sig := adminCareSignal{file: st, order: careOrder(c)}
		if c.Kind == "key-audit" && c.Audit != nil {
			sig.keyWarning = c.Phase == "review" || c.Phase == "waiting" && (c.Audit.Soon > 0 || c.Audit.Expired > 0)
		}
		if c.Kind == "window" {
			switch c.Phase {
			case "open":
				sig.warning = c.End
			case "review", "closing":
				sig.warning = now
			}
		}
		if c.Token != "" {
			switch c.Kind {
			case "window":
				switch c.Phase {
				case "waiting":
					sig.next = c.Start
				case "open":
					sig.next = c.End
				default:
					sig.next = now
				}
			case "key-audit":
				if c.Phase == "waiting" && c.Audit != nil {
					sig.next = c.keyAuditDue()
				}
			case "cleanup", "periodic":
				sig.next = c.Last.Add(time.Hour)
			case "archive":
				sig.next = c.End
			}
		}
		s.slots[i] = sig
	}
	return s.slots
}
func (s *adminCareAlert) due(state, role string, now time.Time) bool {
	if role != "owner" || state == "" {
		return false
	}
	for _, slot := range s.signals(state, now, false) {
		if !slot.warning.IsZero() && !now.Before(slot.warning) {
			return true
		}
	}
	return false
}
