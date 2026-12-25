package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	fleetQueueBusy    = "Обновление роутеров уже выполняется."
	fleetQueueReadErr = "Не удалось прочитать журнал обновлений роутеров. Запуск остановлен."
	fleetQueueSaveErr = "Не удалось сохранить журнал обновлений роутеров. Запуск остановлен."
	fleetHistoryLimit = 20
	fleetQueueMax     = 256 << 10
	fleetQueuePrefix  = "fleet-queue-"
)

// The queue belongs to the panel process, not to a browser session. It never
// holds the local operation lock while waiting for remote installations.
type fleetQueue struct {
	mu      sync.Mutex
	ctx     context.Context
	active  string
	waitID  string
	until   time.Time
	scanned bool
	armed   map[string]fleetClock
}

type fleetClock struct {
	schedule   fleetSchedule
	lastMinute int64
}

type fleetSchedule struct {
	Enabled bool     `json:"enabled"`
	Kind    string   `json:"kind"`
	Days    []int    `json:"days"`
	Time    string   `json:"time"`
	IDs     []string `json:"ids"`
}

type fleetQueueItem struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}
type fleetRun struct {
	Kind      string           `json:"kind"`
	Version   string           `json:"version"`
	Scheduled bool             `json:"scheduled"`
	Started   int64            `json:"started"`
	Status    string           `json:"status"`
	Items     []fleetQueueItem `json:"items"`
}
type fleetJournal struct {
	Realm      string        `json:"realm"`
	Generation string        `json:"generation"`
	Schedule   fleetSchedule `json:"schedule"`
	LastMinute int64         `json:"last_minute"`
	Paused     bool          `json:"paused"`
	History    []fleetRun    `json:"history"`
}

func fleetQueueTargets(kind string, ids []string) bool {
	if (kind != "panel" && kind != "client") || len(ids) == 0 || len(ids) > fleetLimit {
		return false
	}
	for i, id := range ids {
		if !lanPeerID.MatchString(id) || slices.Contains(ids[:i], id) {
			return false
		}
	}
	return true
}
func (c fleetSchedule) valid() bool {
	if !c.Enabled {
		return c.Kind == "" && len(c.Days) == 0 && len(c.IDs) == 0 && c.Time == ""
	}
	if !fleetQueueTargets(c.Kind, c.IDs) || len(c.Days) == 0 || len(c.Days) > 7 || len(c.Time) != 5 {
		return false
	}
	if _, e := time.Parse("15:04", c.Time); e != nil {
		return false
	}
	for i, d := range c.Days {
		if d < 1 || d > 7 || slices.Contains(c.Days[:i], d) {
			return false
		}
	}
	return true
}
func (c fleetSchedule) due(now time.Time) bool {
	t := now.UTC()
	return c.Enabled && t.Format("15:04") == c.Time && slices.Contains(c.Days, (int(t.Weekday())+6)%7+1)
}
func emptyFleetSchedule() fleetSchedule { return fleetSchedule{Days: []int{}, IDs: []string{}} }

func (b *fleetJournal) revision() string {
	return policyRevision(M{"realm": b.Realm, "generation": b.Generation, "schedule": b.Schedule, "paused": b.Paused})
}
func fleetQueueTerminal(v string) bool {
	switch v {
	case "done", "current", "failed", "rolled_back", "denied", "offline", "interrupted", "busy":
		return true
	}
	return false
}
func (b *fleetJournal) running() bool { return len(b.History) > 0 && b.History[0].Status == "running" }
func (b *fleetJournal) valid(realm string) bool {
	// Older journals lost the plan on failure. Accept their empty paused
	// record, but validate a retained plan as strictly as an enabled one.
	plan := b.Schedule
	if b.Paused && plan.Kind != "" {
		plan.Enabled = true
	}
	if b.Realm != realm || !planIDRE.MatchString(b.Generation) || !plan.valid() ||
		b.Paused && b.Schedule.Enabled || b.LastMinute < 0 || b.History == nil || len(b.History) > fleetHistoryLimit {
		return false
	}
	for i, j := range b.History {
		active := i == 0 && j.Status == "running"
		versionOK := releaseVersionRE.MatchString(j.Version) || j.Scheduled && j.Version == "" && j.Status != "done"
		if j.Started <= 0 || !active && !fleetQueueTerminal(j.Status) || !versionOK || len(j.Items) > fleetLimit {
			return false
		}
		ids := make([]string, 0, len(j.Items))
		for _, item := range j.Items {
			if !fleetQueueTerminal(item.Status) && item.Status != "skipped" && !(active && (item.Status == "queued" || item.Status == "running")) {
				return false
			}
			ids = append(ids, item.ID)
		}
		if !fleetQueueTargets(j.Kind, ids) {
			return false
		}
	}
	return true
}
func (s *Service) fleetJournalPath(realm string) string {
	return filepath.Join(s.state, fleetQueuePrefix+realm+".json")
}

// The caller holds queue.mu. No destinations, access keys, remote errors or
// network credentials are persisted. Only stable IDs and fixed states go to disk.
func (s *Service) saveFleetJournal(b *fleetJournal) error {
	if !serviceScopeRE.MatchString(b.Realm) || !b.valid(b.Realm) || writeJSON(s.fleetJournalPath(b.Realm), b) != nil {
		return E(fleetQueueSaveErr, 500)
	}
	s.fleet.queue.track(b)
	return nil
}
func (q *fleetQueue) track(b *fleetJournal) {
	if !b.Schedule.Enabled {
		delete(q.armed, b.Realm)
		return
	}
	if q.armed == nil {
		q.armed = make(map[string]fleetClock)
	}
	q.armed[b.Realm] = fleetClock{b.Schedule, b.LastMinute}
}
func (s *Service) readFleetJournal(realm string) (*fleetJournal, error) {
	if !serviceScopeRE.MatchString(realm) {
		return nil, E(fleetStale, 409)
	}
	path := s.fleetJournalPath(realm)
	fi, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return &fleetJournal{Realm: realm, Schedule: emptyFleetSchedule(), History: []fleetRun{}}, nil
	}
	fail := E(fleetQueueReadErr, 409)
	if e != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0077 != 0 || fi.Size() > fleetQueueMax {
		return nil, fail
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, fail
	}
	defer f.Close()
	var b fleetJournal
	if !catalogDecode(f, fleetQueueMax, &b) || !b.valid(realm) {
		return nil, fail
	}
	q := &s.fleet.queue
	if b.running() && q.active != realm {
		// An upgrade of this panel can outlive the process that started it.
		// Wait for the detached worker's final receipt, never resubmit a command.
		if s.updateActive() {
			q.scanned = false
			return &b, nil
		}
		run := &b.History[0]
		last := &run.Items[len(run.Items)-1]
		status := "interrupted"
		if last.Status == "running" && run.Version != "" {
			recovered := s.fleetRecoveredLocal(realm, last.ID, run.Kind, run.Version, run.Started)
			if recovered == "done" || recovered == "rolled_back" {
				status = recovered
			}
		}
		b.finish(status)
		if e := s.saveFleetJournal(&b); e != nil {
			return nil, e
		}
	}
	return &b, nil
}
func (b *fleetJournal) finish(status string) {
	job := &b.History[0]
	job.Status = status
	for i, item := range job.Items {
		switch item.Status {
		case "queued":
			job.Items[i].Status = "skipped"
		case "running":
			job.Items[i].Status = status
		}
	}
	if b.Schedule.Enabled && (status == "interrupted" || status == "failed" || status == "rolled_back") {
		b.Paused = true
		b.Schedule.Enabled = false
		b.Generation = randHex(16)
	}
}
func (s *Service) fleetQueueView(realm string) (M, error) {
	q := &s.fleet.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	b, e := s.readFleetJournal(realm)
	if e != nil {
		return nil, e
	}
	view := M{"realm": realm, "revision": b.revision(), "schedule": b.Schedule, "paused": b.Paused, "history": b.History, "busy": q.active != "" || b.running()}
	if left := time.Until(q.until); q.active == realm && left > 0 {
		view["waiting_id"] = q.waitID
		view["retry_after"] = int((left + time.Second - 1) / time.Second)
	}
	return view, nil
}
func (s *Service) fleetSetSchedule(realm, revision string, c fleetSchedule) error {
	q := &s.fleet.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	b, e := s.readFleetJournal(realm)
	if e != nil {
		return e
	}
	if !c.valid() || b.revision() != revision {
		return E(fleetStale, 409)
	}
	if q.active != "" || b.running() {
		return E(fleetQueueBusy, 409)
	}
	if !c.Enabled {
		c = emptyFleetSchedule()
	}
	c.IDs = slices.Clone(c.IDs)
	c.Days = slices.Clone(c.Days)
	b.Schedule, b.Generation, b.Paused = c, randHex(16), false
	// Arming during the matching minute never counts as a "run now" request.
	b.LastMinute = time.Now().Unix() / 60
	return s.saveFleetJournal(b)
}
func (s *Service) fleetStartQueue(realm, kind, version string, ids []string) error {
	if !fleetQueueTargets(kind, ids) || !releaseVersionRE.MatchString(version) {
		return E(fleetStale, 409)
	}
	return s.startFleetRun(realm, kind, version, ids, time.Now())
}

// An empty kind is reserved for the internal timer. The schedule and minute
// are rechecked under the same lock that persists the claim before any I/O.
func (s *Service) startFleetRun(realm, kind, version string, ids []string, now time.Time) error {
	q := &s.fleet.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	if e := s.checkReboot("fleet-run", false); e != nil {
		return e
	}
	if q.active != "" || q.ctx == nil || q.ctx.Err() != nil || s.updateActive() {
		return E(fleetQueueBusy, 409)
	}
	b, e := s.readFleetJournal(realm)
	if e != nil {
		return e
	}
	if b.running() {
		return E(fleetQueueBusy, 409)
	}
	if !b.claim(kind, version, ids, now) {
		return nil
	}
	if e = s.saveFleetJournal(b); e != nil {
		return e
	}
	q.active = realm
	go s.driveFleet(q.ctx, b, s.fleetQueueVersion, s.fleetQueuePeer)
	return nil
}
func (b *fleetJournal) claim(kind, version string, ids []string, now time.Time) bool {
	scheduled := kind == ""
	minute := now.Unix() / 60
	if scheduled {
		if !b.Schedule.due(now) || b.LastMinute >= minute {
			return false
		}
		kind, ids = b.Schedule.Kind, b.Schedule.IDs
	}
	job := fleetRun{Kind: kind, Version: version, Scheduled: scheduled, Started: now.Unix(), Status: "running"}
	for _, id := range ids {
		job.Items = append(job.Items, fleetQueueItem{id, "queued"})
	}
	b.History = append([]fleetRun{job}, b.History[:min(len(b.History), fleetHistoryLimit-1)]...)
	b.LastMinute = max(b.LastMinute, minute)
	if b.Generation == "" {
		b.Generation = randHex(16)
	}
	return true
}

func (s *Service) driveFleet(ctx context.Context, b *fleetJournal, resolve func(string, string) (string, error), peer func(context.Context, string, string, string, string) string) {
	q := &s.fleet.queue
	defer func() {
		q.mu.Lock()
		q.active = ""
		q.mu.Unlock()
	}()
	run := &b.History[0]
	if !run.Scheduled {
		// Manual enqueue runs inside Jobs. Wait for the short local job
		// to publish its receipt before targeting the coordinator.
		select {
		case <-ctx.Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
	} else {
		if ctx.Err() != nil {
			return
		}
		version, e := resolve(b.Realm, run.Kind)
		if e != nil || !releaseVersionRE.MatchString(version) {
			b.finish("failed")
		} else {
			run.Version = version
		}
	}
	for i := range run.Items {
		if !b.running() {
			break
		}
		if ctx.Err() != nil {
			return
		}
		item := &run.Items[i]
		item.Status = "running"
		q.mu.Lock()
		e := s.saveFleetJournal(b)
		if e != nil {
			q.scanned = false
		}
		q.mu.Unlock()
		if e != nil {
			return
		}
		status := peer(ctx, b.Realm, item.ID, run.Kind, run.Version)
		if ctx.Err() != nil {
			return
		}
		if !fleetQueueTerminal(status) {
			status = "failed"
		}
		item.Status = status
		if status != "done" && status != "current" {
			b.finish(status)
			break
		}
		if i == len(run.Items)-1 {
			b.finish("done")
		}
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if s.saveFleetJournal(b) != nil {
		q.scanned = false
	}
}

func (s *Service) watchFleet(ctx context.Context) {
	q := &s.fleet.queue
	q.mu.Lock()
	q.ctx = ctx
	q.mu.Unlock()
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		s.tickFleet(time.Now())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (s *Service) fleetDue(now time.Time) bool {
	q := &s.fleet.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.scanned {
		if s.updateActive() {
			return false
		}
		files, e := filepath.Glob(filepath.Join(s.state, fleetQueuePrefix+"*.json"))
		if e != nil {
			return false
		}
		q.scanned = true
		clear(q.armed)
		for _, path := range files {
			realm := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(path), fleetQueuePrefix), ".json")
			if b, e := s.readFleetJournal(realm); e == nil {
				q.track(b)
			}
		}
	}
	if q.active != "" {
		return false
	}
	for _, c := range q.armed {
		if c.lastMinute < now.Unix()/60 && c.schedule.due(now) {
			return true
		}
	}
	return false
}
func (s *Service) tickFleet(now time.Time) {
	if s.checkReboot("fleet-run", false) != nil || !s.fleetDue(now) || !s.profileGate.TryRLock() {
		return
	}
	defer s.profileGate.RUnlock()
	snap, e := s.ts.snapshot(true)
	if e == nil && s.catalogOnline(snap) {
		_ = s.startFleetRun(lanPeerRealm(snap), "", "", nil, time.Now())
	}
}
