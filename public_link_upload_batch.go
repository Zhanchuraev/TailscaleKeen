package main

// Opt-in receive-only mode. There is no public file listing, path selector,
// arbitrary seek, overwrite, cross-grant or cross-recipient resume operation.
import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	uploadChunkSize int64 = 8 << 20
	uploadIdle            = time.Hour
	uploadParallel        = 2
	uploadPending         = 8
)

func uploadLimits(batch bool) (maxMiB, maxFiles int) {
	if batch {
		return 64 << 10, 256
	}
	return 2048, 16
}

type uploadPart struct {
	op, key, name string
	total, offset int64
}

// Every request, including a status probe, carries the same credentials,
// origin, link token and an unpredictable file key. No keys in URLs.
func (l publicLink) uploadPart(r *http.Request) (uploadPart, bool) {
	var part uploadPart
	if !l.UploadBatch || l.UploadMiB < 1 || r.Method != http.MethodPost || len(r.TransferEncoding) > 0 || len(r.Trailer) > 0 {
		return part, false
	}
	for _, key := range []string{"Content-Encoding", "Content-Range", "Content-Disposition", "Range", "If-Range"} {
		if len(r.Header.Values(key)) != 0 {
			return part, false
		}
	}
	for _, key := range []string{"Origin", "Content-Type", "X-TSK-Upload", "X-TSK-Key", "X-TSK-Name", "X-TSK-Size", "X-TSK-Offset"} {
		if len(r.Header.Values(key)) != 1 {
			return part, false
		}
	}
	if r.Header.Get("Origin") != "https://"+l.Domain || r.Header.Get("Content-Type") != "application/octet-stream" {
		return part, false
	}
	part.op, part.key = r.Header.Get("X-TSK-Upload"), r.Header.Get("X-TSK-Key")
	if !usbIdentity.MatchString(part.key) {
		return part, false
	}
	raw := r.Header.Get("X-TSK-Name")
	if len(raw) > 2800 {
		return part, false
	}
	decoded, e := base64.RawURLEncoding.Strict().DecodeString(raw)
	part.name = string(decoded)
	if e != nil || !usbPathOK(part.name) || !usbPathOK(path.Join(l.Path, l.uploadName(), part.name)) {
		return part, false
	}
	for component := range strings.SplitSeq(part.name, "/") {
		if !dropName(component) || strings.Contains(component, "?") {
			return part, false
		}
	}
	number := func(key string) int64 {
		s := r.Header.Get(key)
		n, e := strconv.ParseInt(s, 10, 64)
		if e != nil || n < 0 || strconv.FormatInt(n, 10) != s {
			return -1
		}
		return n
	}
	part.total, part.offset = number("X-TSK-Size"), number("X-TSK-Offset")
	if part.total < 0 || part.total > int64(l.UploadMiB)<<20 || part.offset < 0 || part.offset%uploadChunkSize != 0 {
		return part, false
	}
	switch part.op {
	case "status", "cancel":
		return part, part.offset == 0 && r.ContentLength == 0
	case "chunk":
		return part, (part.offset < part.total || part.offset == 0 && part.total == 0) && r.ContentLength == min(uploadChunkSize, part.total-part.offset)
	default:
		return part, false
	}
}

// A one-hour checkpoint holds only a pinned USB descriptor, offset and a
// rolling hash. No temporary file or receipt is addressable by a public URL.
type uploadCheckpoint struct {
	Remaining int64  `json:"remaining"`
	Offset    int64  `json:"offset"`
	Proof     string `json:"proof"`
	Done      bool   `json:"done"`
}
type uploadReceipt struct {
	checkpoint uploadCheckpoint
	identity   string
}

type uploadJob struct {
	volume    string
	name, key string
	total     int64
	uploadCheckpoint
	dir   *os.File
	stage *dropUSBStaged
	// The fields below are protected by uploadReceiver.mu.
	busy     bool
	reserved int64
	stop     func() bool
	timer    *time.Timer
}

// This lifetime is exactly that of one immutable grant. A password change,
// revocation or service restart invalidates all its keys and checkpoints.
type uploadGrant struct {
	authMu  sync.Mutex
	authKey [32]byte
	authTag []byte
	until   time.Time
	rate    uploadThrottle
	// Only touched while holding uploadReceiver.mu.
	jobs     map[string]*uploadJob
	receipts map[string]uploadReceipt
}

// Do not run PBKDF2 for every 8 MiB block. Memoize only a successful,
// exact Basic Authorization header with a random per-grant MAC for ten
// minutes in RAM. A miss still takes the existing throttled password path.
func (u *uploadGrant) tag(r *http.Request) []byte {
	mac := hmac.New(sha256.New, u.authKey[:])
	mac.Write([]byte(r.Header.Get("Authorization")))
	return mac.Sum(nil)
}
func (u *uploadGrant) remember(r *http.Request) {
	u.authMu.Lock()
	defer u.authMu.Unlock()
	rand.Read(u.authKey[:])
	u.authTag = u.tag(r)
	u.until = time.Now().Add(10 * time.Minute)
}
func (u *uploadGrant) known(r *http.Request) bool {
	u.authMu.Lock()
	defer u.authMu.Unlock()
	return len(r.Header.Values("Authorization")) == 1 && time.Now().Before(u.until) && hmac.Equal(u.tag(r), u.authTag)
}

type uploadReceiver struct {
	mu      sync.Mutex
	active  int
	waiting map[*uploadJob]bool
	last    atomic.Pointer[uploadNotice]
}

type uploadNotice struct {
	ID    string `json:"id"`
	At    int64  `json:"at"`
	Count int64  `json:"count"`
}

func (u *uploadReceiver) notice() *uploadNotice {
	n := u.last.Load()
	if n != nil && time.Now().Unix()-n.At <= 3600 {
		return n
	}
	return nil
}

func (part uploadPart) identity() string {
	return policyRevision(M{"name": part.name, "size": part.total})
}

// Never hold the inbox lock while taking shares.mu, looking up Taildrive,
// verifying a password or streaming a request body.
func (u *uploadReceiver) begin(s *Service, g *linkGrant, p uploadPart) (*uploadJob, uploadCheckpoint, int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	var empty uploadCheckpoint
	box := &g.inbox
	if g.ctx.Err() != nil || g.link.expired() {
		return nil, empty, 404
	}
	if prior, ok := box.receipts[p.key]; ok {
		if p.op == "status" && prior.identity == p.identity() {
			return nil, prior.checkpoint, 200
		}
		return nil, empty, 409
	}
	if g.link.spent(g.count.Load()) {
		return nil, empty, 404
	}
	j := box.jobs[p.key]
	if j != nil {
		if j.busy {
			return nil, empty, 429
		}
		if j.name != p.name || j.total != p.total {
			return nil, empty, 409
		}
	}
	switch p.op {
	case "status":
		if j != nil {
			return nil, j.uploadCheckpoint, 200
		}
		return nil, empty, 200
	case "cancel":
		if j != nil {
			u.remove(g, j)
		}
		return nil, empty, 204
	}
	if j == nil {
		if p.offset != 0 {
			return nil, empty, 409
		}
		if int64(len(box.jobs))+g.count.Load() >= g.link.Limit || len(box.jobs) >= uploadParallel || len(u.waiting) >= uploadPending {
			return nil, empty, 429
		}
		for _, other := range box.jobs {
			if other.name == p.name {
				return nil, empty, 409
			}
		}
	} else if j.Offset != p.offset {
		return nil, empty, 409
	}
	// The existing USB writer reservation remains exclusive to this group
	// of at most two simultaneous requests. Paused jobs never hold the gate.
	if u.active >= uploadParallel || u.active == 0 && !s.dropSaving.CompareAndSwap(false, true) {
		return nil, empty, 429
	}
	if j == nil {
		j = &uploadJob{volume: g.link.Volume, name: p.name, key: p.key, total: p.total, reserved: p.total}
		if box.jobs == nil {
			box.jobs = map[string]*uploadJob{}
		}
		if u.waiting == nil {
			u.waiting = map[*uploadJob]bool{}
		}
		box.jobs[p.key] = j
		u.waiting[j] = true
		j.stop = context.AfterFunc(g.ctx, func() {
			u.mu.Lock()
			defer u.mu.Unlock()
			if box.jobs[j.key] == j && !j.busy {
				u.remove(g, j)
			}
		})
	}
	if j.timer != nil {
		j.timer.Stop()
		j.timer = nil
	}
	j.busy = true
	u.active++
	return j, empty, 0
}

func (u *uploadReceiver) remove(g *linkGrant, j *uploadJob) {
	delete(g.inbox.jobs, j.key)
	delete(u.waiting, j)
	j.stop()
	if j.timer != nil {
		j.timer.Stop()
	}
	if j.stage != nil {
		j.stage.discard()
	}
	if j.dir != nil {
		j.dir.Close()
	}
}

func (u *uploadReceiver) space(j *uploadJob, entware bool) bool {
	u.mu.Lock()
	var need int64
	for job := range u.waiting {
		if job.volume == j.volume {
			need += job.reserved
		}
	}
	u.mu.Unlock()
	return dropUSBCheckSpace(j.dir, need, entware) == nil
}

func (u *uploadReceiver) finish(s *Service, g *linkGrant, p uploadPart, j *uploadJob, status int, keep bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.active--
	if u.active == 0 {
		s.dropSaving.Store(false)
	}
	j.busy = false
	if status == http.StatusCreated {
		if g.inbox.receipts == nil {
			g.inbox.receipts = make(map[string]uploadReceipt)
		}
		g.inbox.receipts[p.key] = uploadReceipt{j.uploadCheckpoint, p.identity()}
		prev := u.notice()
		n := int64(1)
		if prev != nil {
			n += prev.Count
		}
		u.last.Store(&uploadNotice{ID: randHex(12), Count: n, At: time.Now().Unix()})
	}
	if !keep || g.ctx.Err() != nil || g.link.expired() {
		u.remove(g, j)
		return
	}
	j.reserved = j.total - j.Offset
	var timer *time.Timer
	timer = time.AfterFunc(min(uploadIdle, time.Until(time.Unix(g.link.Expires, 0))), func() {
		u.mu.Lock()
		defer u.mu.Unlock()
		if g.inbox.jobs[j.key] == j && !j.busy && j.timer == timer {
			u.remove(g, j)
		}
	})
	j.timer = timer
}

func uploadProof(previous string, block []byte) string {
	var pair [sha256.Size * 2]byte
	if previous != "" {
		hex.Decode(pair[:sha256.Size], []byte(previous))
	}
	copy(pair[sha256.Size:], block)
	sum := sha256.Sum256(pair[:])
	return hex.EncodeToString(sum[:])
}

func (s *Service) receiveUploadPart(v usbVolume, root *os.File, h *linkServer, g *linkGrant, w http.ResponseWriter, r *http.Request, caller func(linkOrigin, *http.Request) bool) {
	part, ok := g.link.uploadPart(r)
	if !ok || s.fleet.files == nil || !v.allows(path.Join(g.link.Path, g.link.uploadName(), part.name)) {
		http.NotFound(w, r)
		return
	}
	u := &s.shares.public.inbox
	job, checkpoint, status := u.begin(s, g, part)
	if job != nil {
		keep := false
		func() {
			defer func() { u.finish(s, g, part, job, status, keep) }()
			status, keep = s.uploadBlock(v, root, h, g, w, r, caller, job)
		}()
	}
	if status == http.StatusOK {
		w.Header().Set("Content-Type", "application/json")
		checkpoint.Remaining = max(int64(0), g.link.Limit-g.count.Load())
		_ = json.NewEncoder(w).Encode(checkpoint)
		return
	}
	if status == http.StatusTooManyRequests {
		w.Header().Set("Retry-After", "2")
	}
	w.WriteHeader(status)
}
