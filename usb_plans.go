package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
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
	VPSRateKiB int               `json:"vps_rate_kib,omitempty"`
	VPSResume  bool              `json:"vps_resume,omitempty"`
	Resume     bool              `json:"resume,omitempty"`
	Conflict   string            `json:"conflict,omitempty"`
	Keep       int               `json:"keep,omitempty"`
	QuotaMiB   int               `json:"quota_mib,omitempty"`
	ExpireDays int               `json:"expire_days,omitempty"`
	VPS        bool              `json:"vps,omitempty"`
	Kind       string            `json:"kind"`
	Label      string            `json:"label"`
	Volume     string            `json:"volume"`
	Path       string            `json:"path"`
	Source     usbSnapshotSource `json:"source"`
	Hours      int               `json:"hours"`
	Minutes    int               `json:"minutes,omitempty"`
	Days       int               `json:"days"`
}
type usbVersion struct {
	Upload   string `json:"upload,omitempty"`
	Remote   string `json:"remote,omitempty"`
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
	Binding   string           `json:"binding,omitempty"`
	Copied    int              `json:"copied,omitempty"`
	Conflicts int              `json:"conflicts,omitempty"`
	ID        string           `json:"id"`
	Paused    bool             `json:"paused"`
	Next      int64            `json:"next"`
	Last      int64            `json:"last"`
	Status    string           `json:"status"`
	Versions  []usbVersion     `json:"versions,omitempty"`
	Cleaned   int              `json:"cleaned,omitempty"`
	Seen      map[string]int64 `json:"seen,omitempty"`
}
type usbPlanStore struct {
	Format int       `json:"format"`
	Plans  []usbPlan `json:"plans"`
}
type usbDiskReader func() ([]usbVolume, error)

// Only priority mode can replace files. Do not silently give it write
// access to another exchange or to saved versions on the receiving disk.
func (spec usbPlanSpec) priorityOverlap(other usbPlan) bool {
	if spec.Kind != "exchange" || spec.Conflict != "peer" || spec.Volume != other.Volume {
		return false
	}
	switch other.Kind {
	case "exchange":
		return pathIntersects(spec.Path, other.Path)
	case "backup", "sync":
		if strings.HasPrefix(strings.ToLower(other.Path)+"/", strings.ToLower(spec.Path)+"/") {
			return true
		}
		for _, ver := range other.Versions {
			if pathIntersects(spec.Path, path.Join(other.Path, ver.Name)) {
				return true
			}
		}
	}
	return false
}

func (spec usbPlanSpec) interval() time.Duration {
	return time.Duration(spec.Hours)*time.Hour + time.Duration(spec.Minutes)*time.Minute
}

func (spec usbPlanSpec) valid() bool {
	if spec.Minutes != 0 && (spec.Minutes != 15 || spec.Kind != "exchange" || spec.Hours != 0) {
		return false
	}
	if spec.VPSRateKiB < 0 || spec.VPSRateKiB > 1048576 || !spec.VPS && (spec.VPSRateKiB != 0 || spec.VPSResume) {
		return false
	}
	if !usbIdentity.MatchString(spec.Volume) || spec.Path != "" && !usbPathOK(spec.Path) || len(spec.Label) > 80 || !usbComponent(spec.Label) || !dropName(spec.Label) {
		return false
	}
	src := spec.Source
	if spec.Kind != "backup" && spec.Kind != "sync" {
		if spec.Keep != 0 || spec.QuotaMiB != 0 || spec.ExpireDays != 0 || spec.VPS || spec.Resume {
			return false
		}
	} else if spec.Keep < 0 || spec.Keep > usbVersionCount || spec.QuotaMiB < 0 || spec.QuotaMiB > 8192 || !slices.Contains([]int{0, 7, 30, 90}, spec.ExpireDays) || spec.VPS && spec.ExpireDays != 0 {
		return false
	}
	if spec.Kind != "exchange" && spec.Conflict != "" {
		return false
	}
	if spec.Kind == "cleanup" {
		return spec.Hours == 24 && (spec.Days == 7 || spec.Days == 30 || spec.Days == 90) && src == (usbSnapshotSource{})
	}
	if spec.Days != 0 || !usbIdentity.MatchString(src.Volume) || !usbPathOK(src.Path) || !slices.Contains([]int{0, 1, 6, 24, 168}, spec.Hours) {
		return false
	}
	switch spec.Kind {
	case "exchange":
		return spec.Path != "" && spec.Path != usbEntware && src.Path != usbEntware && src.Directory && lanPeerID.MatchString(src.Peer) && serviceScopeRE.MatchString(src.Realm) && slices.Contains([]string{"skip", "both", "local", "peer"}, spec.Conflict)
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
	if p.VPS != usbIdentity.MatchString(p.Binding) || !p.VPS && p.Binding != "" {
		return false
	}
	if !p.usbPlanSpec.valid() || !usbTrashKey.MatchString(p.ID) || len(p.Seen) > usbPageSize || len(p.Versions) > usbVersionCount || p.Next < 0 || p.Last < 0 {
		return false
	}
	var n int64
	for _, v := range p.Versions {
		if v.Upload != "" && (!p.VPS || v.Upload != "put" && (!p.VPSResume || v.Upload != "patch")) {
			return false
		}
		if v.Remote != "" && (!p.VPS || !usbDAVName.MatchString(v.Remote)) {
			return false
		}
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
	return n <= p.byteLimit() && len(p.Versions) <= p.versionLimit()
}
func (p usbPlanSpec) byteLimit() int64 {
	if p.QuotaMiB == 0 {
		return usbVersionBytes
	}
	return int64(p.QuotaMiB) << 20
}
func (p usbPlanSpec) versionLimit() int {
	if p.Keep == 0 {
		return usbVersionCount
	}
	return p.Keep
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
		plans[i].Binding = ""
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
		if spec.priorityOverlap(other) || other.priorityOverlap(usbPlan{usbPlanSpec: spec}) {
			return spec, nil, E("usb_mirror_plan", 409)
		}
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
	if spec.VPS {
		cfg, binding, e := a.usbVPSConfig("")
		if e != nil {
			return spec, nil, e
		}
		proof["binding"] = binding
		endpoint, err := url.Parse(cfg.URL)
		if err != nil || endpoint.Scheme != "https" || endpoint.User != nil || endpoint.Host == "" {
			return spec, nil, E("usb_vps", 409)
		}
		proof["storage"] = endpoint.Host
	}
	var size int64
	var comparison M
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
			if spec.Kind == "exchange" {
				dest = spec.Path
				if a.svc.dropUSBConflict(v.ID, dest) || !a.files.drivePrivate(v, dest) {
					return spec, nil, E("usb_conflict", 403)
				}
				local := usbSnapshotReader{disk: v, usbSnapshotSource: usbSnapshotSource{Volume: v.ID, Path: dest, Directory: true}}
				localIndex, e := local.index(ctx)
				if e != nil {
					return spec, nil, e
				}
				proof["local"] = localIndex.revision()
				proof["outgoing"] = len(localIndex.Entries)
				if gs(p, "action") == "plan-preview" {
					comparison, e = usbCompareTrees(ctx, reader, local, index, localIndex)
					if e != nil {
						return spec, nil, e
					}
				}
			}
			if size > spec.byteLimit() {
				return spec, nil, E("usb_quota", 409)
			}
			if !v.allows(dest) || a.svc.dropUSBConflict(v.ID, dest) || !a.files.drivePrivate(v, dest) {
				return spec, nil, E("usb_conflict", 403)
			}
			for _, entry := range index.Entries {
				if !v.allows(path.Join(dest, entry.Name)) {
					return spec, nil, invalid
				}
			}
			required := size
			if spec.Resume {
				required *= 2
			}
			if e = dropUSBCheckSpace(parent, required, v.Base != ""); e != nil {
				return spec, nil, e
			}
		}
	}
	return spec, M{"comparison": comparison, "proof": policyRevision(proof), "bytes": size, "count": count, "outgoing": proof["outgoing"], "storage": proof["storage"], "binding": proof["binding"]}, nil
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
		plan := usbPlan{usbPlanSpec: spec, ID: randHex(16), Status: "idle", Binding: gs(preview, "binding")}
		if spec.interval() > 0 {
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
	if plan == nil || q["confirm"] != true || len(q) != 4 && action != "plan-restore" && action != "plan-vps-restore" {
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
		if plan.Hours == 0 && plan.Kind != "exchange" {
			return nil, E("usb_invalid")
		}
		plan.Paused = !plan.Paused
		if !plan.Paused {
			plan.Next = time.Now().Unix()
		}
	case "plan-run", "plan-restore", "plan-vps-restore":
		restore := ""
		if plan.Kind == "shared" || plan.Kind == "exchange" && plan.Paused {
			return nil, E("usb_invalid")
		}
		if action == "plan-restore" || action == "plan-vps-restore" {
			restore = gs(q, "version")
			if len(q) != 5 || !slices.ContainsFunc(plan.Versions, func(v usbVersion) bool { return v.Name == restore && (action == "plan-restore" || v.Remote != "") }) {
				return nil, E("usb_invalid")
			}
			if action == "plan-vps-restore" {
				restore = "vps:" + restore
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
