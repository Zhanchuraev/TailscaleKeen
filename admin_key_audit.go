package main

import (
	"slices"
	"time"
)

// An operator may narrow a server-verified snapshot, never extend it. Each
// later pass re-derives eligibility before checking the pinned subset.
func (c *adminCare) selectApprovals(selected []string) error {
	if len(selected) == 0 || len(selected) > 128 {
		return errAdminRequest
	}
	choose := make(map[string]bool, len(selected))
	for _, route := range selected {
		if choose[route] {
			return errAdminRequest
		}
		choose[route] = true
	}
	var chosen []string
	kept := slices.Clone(c.After)
	for _, route := range c.Removed {
		if choose[route] {
			chosen = append(chosen, route)
		} else {
			kept = append(kept, route)
		}
	}
	if len(chosen) != len(selected) {
		return errAdminConflict
	}
	slices.Sort(kept)
	c.Removed, c.After, c.Selected = chosen, kept, true
	return nil
}

// Scheduled key checks are strictly read-only. Retain counts, not key IDs,
// API responses or individual enrollment metadata.
type adminKeyAudit struct {
	WarningDays int `json:"warningDays,omitempty"`
	Days        int `json:"days"`
	API         int `json:"api"`
	Enrollment  int `json:"enrollment"`
	Soon        int `json:"soon"`
	Expired     int `json:"expired"`
	Unlimited   int `json:"unlimited"`
}

const keyAuditInterval = 24 * time.Hour

func (a *adminAPI) inspectKeyAudit(days, warningDays int, now time.Time) (*adminKeyAudit, error) {
	if warningDays == 0 { // existing jobs and older clients
		warningDays = 7
	}
	if !slices.Contains([]int{7, 30, 90}, days) || !slices.Contains([]int{1, 3, 7, 14, 30, 90}, warningDays) {
		return nil, errAdminRequest
	}
	audit := &adminKeyAudit{Days: days, WarningDays: warningDays}
	for _, kind := range []string{"api", "auth"} {
		keys, err := a.keySeries(kind, now, warningDays)
		if err != nil {
			return nil, err
		}
		if kind == "api" {
			audit.API = len(keys)
		} else {
			audit.Enrollment = len(keys)
		}
		for _, row := range keys {
			switch gs(row, "state") {
			case "soon":
				audit.Soon++
			case "expired":
				audit.Expired++
			case "unlimited":
				audit.Unlimited++
			}
		}
	}
	return audit, nil
}

func (c adminCare) keyAuditDue() time.Time {
	next := c.Last.Add(keyAuditInterval)
	if next.After(c.End) {
		return c.End
	}
	return next
}

func (a *adminAPI) advanceKeyAudit(b adminPolicyStore, c adminCare, now time.Time) {
	if c.Audit == nil || c.Phase != "waiting" || now.Before(c.keyAuditDue()) {
		return
	}
	if !now.Before(c.End) {
		c.Phase, c.Token = "done", ""
	} else {
		snapshot, err := a.inspectKeyAudit(c.Audit.Days, c.Audit.WarningDays, now)
		if err != nil || a.sessionValid != nil && !a.sessionValid() {
			// Do not turn a partial result into a healthy zero count or keep
			// attempting to use an invalid token.
			c.Phase, c.Token = "review", ""
		} else {
			c.Audit = snapshot
			c.Last = now
			c.Completed++
		}
	}
	_ = saveAdminPrivate(b, c)
}

func (s *adminCareAlert) keyWarning(state, role string, now time.Time) bool {
	if role != "owner" || state == "" {
		return false
	}
	for _, slot := range s.signals(state, now, false) {
		if slot.keyWarning {
			return true
		}
	}
	return false
}
