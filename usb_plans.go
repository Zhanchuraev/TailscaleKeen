package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Plans are local to the panel, separate from both network configuration
// and transferable backups. No startup migration or default schedule.
const (
	usbPlanCount          = 12
	usbVersionCount       = 12
	usbVersionBytes int64 = 8 << 30
)

type usbPlanRuntime struct {
	mu      sync.Mutex
	running string
	cancel  context.CancelFunc
}
type usbPlanSpec struct {
	Kind   string            `json:"kind"`
	Label  string            `json:"label"`
	Volume string            `json:"volume"`
	Path   string            `json:"path"`
	Source usbSnapshotSource `json:"source"`
	Hours  int               `json:"hours"`
	Days   int               `json:"days"`
}
type usbVersion struct {
	Name     string `json:"name"`
	At       int64  `json:"at"`
	Bytes    int64  `json:"bytes"`
	Count    int    `json:"count"`
	Revision string `json:"revision"`
	Digest   string `json:"digest"`
	Output   string `json:"output,omitempty"`
}
type usbPlan struct {
	usbPlanSpec
	ID       string           `json:"id"`
	Paused   bool             `json:"paused"`
	Next     int64            `json:"next"`
	Last     int64            `json:"last"`
	Status   string           `json:"status"`
	Versions []usbVersion     `json:"versions,omitempty"`
	Cleaned  int              `json:"cleaned,omitempty"`
	Seen     map[string]int64 `json:"seen,omitempty"`
}
type usbPlanStore struct {
	Format int       `json:"format"`
	Plans  []usbPlan `json:"plans"`
}
type usbDiskReader func() ([]usbVolume, error)

func (spec usbPlanSpec) valid() bool {
	if !usbIdentity.MatchString(spec.Volume) || spec.Path != "" && !usbPathOK(spec.Path) || len(spec.Label) > 80 || !usbComponent(spec.Label) || !dropName(spec.Label) {
		return false
	}
	src := spec.Source
	if spec.Kind == "cleanup" {
		return spec.Hours == 24 && (spec.Days == 7 || spec.Days == 30 || spec.Days == 90) && src == (usbSnapshotSource{})
	}
	if spec.Days != 0 || !usbIdentity.MatchString(src.Volume) || !usbPathOK(src.Path) || !slices.Contains([]int{0, 1, 6, 24, 168}, spec.Hours) {
		return false
	}
	switch spec.Kind {
	case "shared", "sync":
		return src.Directory && lanPeerID.MatchString(src.Peer) && serviceScopeRE.MatchString(src.Realm) && (spec.Kind != "shared" || spec.Hours == 0)
	case "backup":
		// Avoid creating new snapshots below their own input directory. Saving
		// next to an individual file or a sibling directory is fine.
		return src.Peer == "" && src.Realm == "" && (src.Volume != spec.Volume || !strings.HasPrefix(strings.ToLower(spec.Path)+"/", strings.ToLower(src.Path)+"/"))
	}
	return false
}
func (p usbPlan) valid() bool {
	if !p.usbPlanSpec.valid() || !usbTrashKey.MatchString(p.ID) || len(p.Seen) > usbPageSize || len(p.Versions) > usbVersionCount || p.Next < 0 || p.Last < 0 {
		return false
	}
	var n int64
	for _, v := range p.Versions {
		if v.Output != "" && !usbIdentity.MatchString(v.Output) {
			return false
		}
		if !usbComponent(v.Name) || !dropName(v.Name) || v.Count < 0 || v.Count > usbTreeLimit || v.Bytes < 0 || v.Bytes > dropMax || !usbIdentity.MatchString(v.Digest) || !usbIdentity.MatchString(v.Revision) {
			return false
		}
		n += v.Bytes
	}
	for key, at := range p.Seen {
		if !usbIdentity.MatchString(key) || at <= 0 {
			return false
		}
	}
	return n <= usbVersionBytes
}
func (s usbPlanStore) revision() string { return policyRevision(M{"plans": s}) }
func (s usbPlanStore) find(id string) *usbPlan {
	for i := range s.Plans {
		if s.Plans[i].ID == id {
			return &s.Plans[i]
		}
	}
	return nil
}
func (a *App) usbPlansPath() string { return filepath.Join(a.state, "usb-plans.json") }
func (a *App) readUSBPlans() (usbPlanStore, error) {
	var s usbPlanStore
	f, e := os.Open(a.usbPlansPath())
	if errors.Is(e, os.ErrNotExist) {
		return usbPlanStore{1, []usbPlan{}}, nil
	}
	bad := E("usb_plan_state", 409)
	if e != nil {
		return s, bad
	}
	defer f.Close()
	const limit = 512 << 10
	data, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil || len(data) > limit || json.Unmarshal(data, &s) != nil || s.Format != 1 || s.Plans == nil || len(s.Plans) > usbPlanCount {
		return s, bad
	}
	ids := map[string]bool{}
	for _, p := range s.Plans {
		if ids[p.ID] || !p.valid() {
			return s, bad
		}
		ids[p.ID] = true
	}
	return s, nil
}
func (a *App) saveUSBPlans(s usbPlanStore) error {
	if writeJSON(a.usbPlansPath(), s) != nil {
		return E("usb_plan_state", 503)
	}
	check, e := a.readUSBPlans()
	if e != nil || check.revision() != s.revision() {
		return E("usb_pending", 503)
	}
	return nil
}
func (a *App) usbPlanView(s usbPlanStore) M {
	plans := slices.Clone(s.Plans)
	for i := range plans {
		plans[i].Seen = nil
	}
	return M{"plans": plans, "running": a.usbFetch.plans.running, "revision": s.revision()}
}

func (a *App) usbPlanPreview(ctx context.Context, s usbPlanStore, p M, disks usbDiskReader) (usbPlanSpec, M, error) {
	var spec usbPlanSpec
	invalid := E("usb_invalid")
	decoder := json.NewDecoder(bytes.NewReader(jsonBytes(p["spec"])))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&spec) != nil || !spec.valid() {
		return spec, nil, invalid
	}
	if len(s.Plans) >= usbPlanCount {
		return spec, nil, E("usb_quota", 409)
	}
	for _, other := range s.Plans {
		if strings.EqualFold(other.Label, spec.Label) || other.Kind == spec.Kind && other.Source == spec.Source && spec.Volume == other.Volume && spec.Path == other.Path {
			return spec, nil, E("usb_exists", 409)
		}
	}
	vols, e := disks()
	if e != nil {
		return spec, nil, e
	}
	v, e := usbFind(vols, spec.Volume)
	if e != nil || !v.allows(spec.Path) {
		return spec, nil, E(usbMissing, 409)
	}
	parent, e := v.open(spec.Path)
	if e != nil {
		return spec, nil, e
	}
	defer parent.Close()
	st, ok := v.safeFD(int(parent.Fd()))
	if !ok {
		return spec, nil, E("usb_changed", 409)
	}
	info, e := parent.Stat()
	if e != nil || !info.IsDir() {
		return spec, nil, E("usb_changed", 409)
	}
	proof := M{"rev": s.revision(), "spec": spec, "directory": v.managerStamp(spec.Path, st)}
	var size int64
	count := 0
	if spec.Kind == "cleanup" {
		rows, e := v.trashList(ctx, parent, spec.Path)
		if e != nil {
			return spec, nil, e
		}
		proof["trash"] = rows
		count = len(rows["entries"].([]M))
	} else {
		reader, e := a.snapshotReader(spec.Source, vols)
		if e != nil {
			return spec, nil, e
		}
		if spec.Kind == "shared" {
			page, e := reader.page(ctx, spec.Source.Path, 0)
			if e != nil {
				return spec, nil, e
			}
			proof["stamp"] = page.Stamp
		} else {
			index, e := reader.index(ctx)
			if e != nil {
				return spec, nil, e
			}
			size, count = index.Bytes, len(index.Entries)
			proof["source"] = index.revision()
			dest := path.Join(spec.Path, spec.Label+"-20060101-000000-00000000")
			if !v.allows(dest) || a.svc.dropUSBConflict(v.ID, dest) || !a.files.drivePrivate(v, dest) {
				return spec, nil, E("usb_conflict", 403)
			}
			for _, entry := range index.Entries {
				if !v.allows(path.Join(dest, entry.Name)) {
					return spec, nil, invalid
				}
			}
			if e = dropUSBCheckSpace(parent, size, v.Base != ""); e != nil {
				return spec, nil, e
			}
		}
	}
	return spec, M{"proof": policyRevision(proof), "bytes": size, "count": count}, nil
}

func (a *App) usbPlanAction(ctx context.Context, session *Session, q M, disks usbDiskReader) (M, error) {
	action := gs(q, "action")
	rt := &a.usbFetch.plans
	rt.mu.Lock()
	s, e := a.readUSBPlans()
	if e != nil {
		rt.mu.Unlock()
		return nil, e
	}
	if action == "plan-list" && len(q) == 1 {
		defer rt.mu.Unlock()
		return a.usbPlanView(s), nil
	}
	changed := E("usb_changed", 409)
	if gs(q, "revision") != s.revision() {
		rt.mu.Unlock()
		return nil, changed
	}
	if action == "plan-preview" || action == "plan-save" {
		rt.mu.Unlock()
		if action == "plan-preview" && len(q) != 3 || action == "plan-save" && (len(q) != 5 || q["confirm"] != true) {
			return nil, E("usb_invalid")
		}
		select {
		case a.files.listings <- struct{}{}:
			defer func() { <-a.files.listings }()
		default:
			return nil, E("usb_busy", 429)
		}
		spec, preview, e := a.usbPlanPreview(ctx, s, q, disks)
		if e != nil || action == "plan-preview" {
			return preview, e
		}
		if gs(q, "proof") != gs(preview, "proof") || ctx.Err() != nil {
			return nil, changed
		}
		rt.mu.Lock()
		defer rt.mu.Unlock()
		latest, e := a.readUSBPlans()
		if e != nil || latest.revision() != s.revision() || a.stopping.Load() || a.svc.updateActive() {
			return nil, changed
		}
		plan := usbPlan{usbPlanSpec: spec, ID: randHex(16), Status: "idle"}
		if spec.Hours > 0 {
			plan.Next = time.Now().Unix()
		}
		s.Plans = append(s.Plans, plan)
		if e = a.saveUSBPlans(s); e != nil {
			return nil, e
		}
		return a.usbPlanView(s), nil
	}
	defer rt.mu.Unlock()
	plan := s.find(gs(q, "id"))
	if plan == nil || q["confirm"] != true || len(q) != 4 && action != "plan-restore" {
		return nil, E("usb_invalid")
	}
	if action == "plan-stop" && rt.running == plan.ID && rt.cancel != nil {
		rt.cancel()
		return a.usbPlanView(s), nil
	}
	if rt.running == plan.ID {
		return nil, E("usb_busy", 409)
	}
	switch action {
	case "plan-remove":
		id := plan.ID
		s.Plans = slices.DeleteFunc(s.Plans, func(p usbPlan) bool { return p.ID == id })
	case "plan-pause":
		if plan.Hours == 0 {
			return nil, E("usb_invalid")
		}
		plan.Paused = !plan.Paused
		if !plan.Paused {
			plan.Next = time.Now().Unix()
		}
	case "plan-run", "plan-restore":
		restore := ""
		if plan.Kind == "shared" {
			return nil, E("usb_invalid")
		}
		if action == "plan-restore" {
			restore = gs(q, "version")
			if len(q) != 5 || !slices.ContainsFunc(plan.Versions, func(v usbVersion) bool { return v.Name == restore }) {
				return nil, E("usb_invalid")
			}
		}
		return a.enqueueUSB(session, "snapshot", func(ctx context.Context, j *usbFetchJob) error {
			j.mu.Lock()
			if j.phase == "connecting" {
				j.phase = "running"
			}
			j.mu.Unlock()
			return a.executeUSBPlan(ctx, disks, plan.ID, s.revision(), restore, j)
		})
	default:
		return nil, E("usb_invalid")
	}
	if e = a.saveUSBPlans(s); e != nil {
		return nil, e
	}
	return a.usbPlanView(s), nil
}
