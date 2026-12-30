package main

import (
	"os"
	"slices"
	"time"
)

// Called under careMu. A batch schedules independent existing jobs, never
// immediate server mutations. Every slot, node, revision and route is bound
// to the same preview. A drift invalidates the entire confirmation.
func (a *adminAPI) careBatch(q adminRequest, entries [adminCareLimit]adminCare, credential string, now time.Time) (any, error) {
	enable := q.Action == "careEnable"
	if (!enable && (q.Action != "carePreview" || q.Expect != "")) || enable != q.CareConsent ||
		q.ID != "" || q.Slot != 0 || q.CareRoutes != nil ||
		(q.CareSelection != nil && len(q.CareSelection) != len(q.CareNodes)) || len(q.CareNodes) < 2 || len(q.CareNodes) > adminCareLimit ||
		!slices.Contains([]int{0, 2, 4, 8}, q.CareWeeks) {
		return nil, errAdminRequest
	}
	var free []int
	for i, j := range entries {
		if j.Kind == "" {
			free = append(free, i)
		}
	}
	if len(free) < len(q.CareNodes) {
		return nil, errCareBusy
	}
	inv, err := a.careInventory(q.CareNodes)
	if err != nil {
		return nil, err
	}
	var plans []adminCare
	var revisions []string
	var jobs []M
	total := 0
	for i, id := range q.CareNodes {
		c, d, err := inv.plan(id, q.IncludeIPv6)
		if err != nil {
			return nil, err
		}
		// If narrowed, every node must have an explicit, nonempty subset.
		// selectApprovals binds the selection to this node's live eligibility,
		// and matchesCleanup repeats that check at each maintenance tick.
		if q.CareSelection != nil {
			if err := c.selectApprovals(q.CareSelection[id]); err != nil {
				return nil, err
			}
		}
		if q.CareWeeks > 0 {
			if len(c.Removed) < q.CareWeeks {
				return nil, errCareEmpty
			}
			c.Kind, c.Weeks = "periodic", q.CareWeeks
		}
		c.Owner, c.Revision, c.Credential, c.Server, c.Slot = q.ownerName, q.ownerRevision, credential, q.Server, free[i]
		for _, e := range entries {
			if e.conflicts(c) {
				return nil, errCareBusy
			}
		}
		plans = append(plans, c)
		revisions = append(revisions, d.Revision)
		job := c.view()
		job["beforeCount"], job["afterCount"] = len(c.Before), len(c.After)
		jobs = append(jobs, job)
		total += len(c.Removed)
	}
	expect := policyRevision(M{"purpose": "care-batch", "session": q.policyCtx.session, "plans": plans, "revisions": revisions})
	if !enable {
		return M{"expect": expect, "jobs": jobs, "total": total}, nil
	}
	if q.Expect != expect || a.ctx.Err() != nil || a.sessionValid != nil && !a.sessionValid() {
		return nil, errAdminConflict
	}
	for i, c := range plans {
		c.Token, c.Phase, c.Last, c.Start, c.End = a.token, "waiting", now, now, now.Add(careDelay)
		if err := saveAdminPrivate(careSlotStore(q.policyCtx.state, c.Slot), c); err != nil {
			// Only files created by this request, under the same lock.
			failed := false
			for _, written := range plans[:i] {
				if os.Remove(careSlotStore(q.policyCtx.state, written.Slot).path()) != nil {
					failed = true
				}
			}
			if failed {
				return nil, errPolicyBackup
			}
			return nil, err
		}
	}
	return M{"scheduled": len(plans)}, nil
}
