package main

import (
	"context"
	"maps"
	"path/filepath"
	"slices"
)

const feedConflict = "Сначала опубликуйте точную копию черновика и проверьте политику списка."

func feedBinding(pub M, list routeCopy) string {
	if gb(pub, "pending") || gb(pub, "drift") || gb(pub, "degraded") {
		return ""
	}
	for _, r := range nativeMaps(pub["catalog"]) {
		if gs(r, "kind") == "list" && gb(r, "enabled") && gs(r, "name") == list.Name && slices.Equal(strList(r["entries"]), list.Entries) {
			return policyRevision(r)
		}
	}
	return ""
}
func feedUpdate(pub M, d routeDraft) (M, string, error) {
	if d.Bound == "" || d.Paused || d.Failed || d.Spec.Kind != "url" || d.Spec.Format != "" || d.Spec.Hours == 0 || !validCopies(d.Lists, d.Spec.Names) || len(d.Lists) != 1 || gb(pub, "pending") || gb(pub, "drift") || gb(pub, "degraded") {
		return nil, "", E(feedConflict, 409)
	}
	entries := d.Lists[0].Entries
	rows, ok := pub["catalog"].([]any)
	if !ok {
		return nil, "", E(feedConflict, 409)
	}
	catalog := slices.Clone(rows)
	for i, v := range rows {
		old, _ := v.(M)
		if !gb(old, "enabled") || gs(old, "kind") != "list" || gs(old, "name") != d.Lists[0].Name || policyRevision(old) != d.Bound {
			continue
		}
		row := maps.Clone(old)
		row["entries"] = entries
		catalog[i] = row
		active, e := catalogProjection(catalog)
		if e != nil {
			return nil, "", e
		}
		return M{"catalog": catalog, "entries": active, "enabled": len(active) > 0, "revision": pub["revision"]}, policyRevision(row), nil
	}
	return nil, "", E(feedConflict, 409)
}

// No writes for drafts, failed downloads or unchanged lists. An edited list
// loses the link rather than inheriting authority from its display name.
func (s *Service) followDrafts(ctx context.Context) {
	if paths, _ := filepath.Glob(filepath.Join(s.state, "route-sync-*.json")); len(paths) == 0 {
		return
	}
	if !s.routeSyncMu.TryLock() {
		return
	}
	defer s.routeSyncMu.Unlock()
	snap, e := s.ts.snapshot(false)
	if e != nil || !autoRouteReady(snap) {
		return
	}
	b, e := s.readRouteBook(snap)
	if e != nil {
		return
	}
	for key, d := range b.Drafts {
		if !d.LinkedChange || d.Failed || d.Bound == "" || d.Paused {
			continue
		}
		pub, e := s.publicView(snap)
		if e != nil {
			return
		}
		p, next, err := feedUpdate(pub, d)
		record := M{"action": "public_routes", "prefs_revision": policyRevision(gm(snap, "prefs")), "params": M{"revision": pub["revision"]}}
		if err == nil {
			err = s.planPublic(p, snap, record, nil)
		}
		if err == nil && gb(gm(record, "route_after"), "degraded") {
			err = E(feedConflict)
		}
		if ctx.Err() != nil {
			return
		}
		save := func(ok bool) error {
			if ok {
				d.Bound = next
			}
			d.Paused = !ok
			d.LinkedChange = false
			b.Drafts[key] = d
			s.event("route_sync_follow", M{"applied": ok})
			return s.writeRouteBook(snap, b)
		}
		if err != nil {
			if save(false) != nil {
				s.event("route_sync_error", M{})
			}
			return
		}
		err = s.automaticWrite(ctx, snap, func(fresh M) error {
			current, err := s.readRouteBook(fresh)
			if err != nil || !netEqual(current, b) {
				return E(autoChanged, 409)
			}
			_, err = s.applyPublic(record)
			return save(err == nil)
		})
		if err != nil && err.Error() != autoBusy {
			s.event("route_sync_error", M{})
		}
		return
	}
}
