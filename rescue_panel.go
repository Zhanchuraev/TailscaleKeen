package main

// Bare archives never cross the panel HTTP API. The owner chooses a separate,
// offline-capable USB volume and explicitly consents to local private staging.
// Nothing here writes into /opt or runs any program taken from the archive.
import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

const rescueStreamMax = rescueMax + (256 << 20)
const rescueFolder = ".tsk-recovery"

var rescueFile = regexp.MustCompile("^tsk-[0-9]{14}-[a-zA-Z0-9_-]{16}[.]tgz$")
var errRescueIncompatible = errors.New("rescue hardware mismatch")
var errRescueSpace = errors.New("rescue disk too small")

type rescueRuntime struct {
	mu       sync.Mutex
	busy     bool
	status   M
	verified string
}

// A symlink or a bind mount can point /opt at an otherwise normal data
// volume. Check the actual filesystem, not just the mount point name.
func rescueVolumes() ([]usbVolume, error) {
	vols, e := usbDisks()
	if e != nil {
		return nil, e
	}
	var live syscall.Stat_t
	if syscall.Stat("/opt", &live) != nil || live.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		return nil, errRescue
	}
	out := []usbVolume{}
	for _, v := range vols {
		if v.Base != "" {
			continue
		}
		root, e := v.open("")
		if e != nil {
			continue
		}
		st, ok := v.safeFD(int(root.Fd()))
		root.Close()
		if ok && st.Dev != live.Dev {
			out = append(out, v)
		}
	}
	return out, nil
}

func rescueDir(v usbVolume, create bool) (*os.File, error) {
	if v.Base != "" || !usbIdentity.MatchString(v.ID) {
		return nil, errRescue
	}
	root, e := v.open("")
	if e != nil {
		return nil, errRescue
	}
	defer root.Close()
	if create {
		if e = syscall.Mkdirat(int(root.Fd()), rescueFolder, 0700); e != nil && !errors.Is(e, syscall.EEXIST) {
			return nil, errRescue
		}
	}
	dir, e := v.privateSubdir(root, rescueFolder, false)
	if e != nil {
		return nil, errRescue
	}
	st, ok := v.safeFD(int(dir.Fd()))
	if !ok || st.Uid != uint32(os.Geteuid()) || st.Mode&07777 != 0700 {
		dir.Close()
		return nil, errRescue
	}
	return dir, nil
}

func rescueOpen(v usbVolume, dir *os.File, name string) (*os.File, string, error) {
	if !rescueFile.MatchString(name) {
		return nil, "", errRescue
	}
	fd, e := syscall.Openat(int(dir.Fd()), name, usbOPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if e != nil {
		return nil, "", errRescue
	}
	defer syscall.Close(fd)
	st, ok := v.safeFD(fd)
	if !ok || st.Mode&syscall.S_IFMT != syscall.S_IFREG || st.Uid != uint32(os.Geteuid()) || st.Mode&07777 != 0600 || st.Size <= 0 || st.Size > rescueStreamMax {
		return nil, "", errRescue
	}
	f, e := os.Open(usbFDPath(fd))
	if e != nil {
		return nil, "", errRescue
	}
	return f, v.managerStamp(name, st), nil
}

func rescueFree(dir *os.File) int64 {
	var st syscall.Statfs_t
	if syscall.Fstatfs(int(dir.Fd()), &st) != nil || st.Bsize <= 0 {
		return 0
	}
	return int64(st.Bavail) * int64(st.Bsize)
}

type rescueSink struct {
	f      *os.File
	remain int64
}

func (s *rescueSink) Write(b []byte) (int, error) {
	if int64(len(b)) > s.remain {
		return 0, errRescueSpace
	}
	n, e := s.f.Write(b)
	s.remain -= int64(n)
	return n, e
}

// Publish a name only once a full read-back, including gzip CRC and the
// manifest trailer, succeeds. Link never clobbers an existing file.
func rescueStore(v usbVolume, m rescueInfo, write func(io.Writer) error) (string, error) {
	return rescueArchive(v, m, false, write, nil)
}

func rescueArchive(v usbVolume, m rescueInfo, staged bool, write func(io.Writer) error, report *rescueStats) (string, error) {
	dir, e := rescueDir(v, true)
	if e != nil {
		return "", e
	}
	defer dir.Close()
	base := usbFDPath(int(dir.Fd()))
	name := "tsk-" + time.Now().UTC().Format("20060102150405") + "-" + b64Token()[:16] + ".tgz"
	f, e := os.CreateTemp(base, ".pending-")
	if e != nil {
		return "", e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if e = write(&rescueSink{f, min(int64(rescueStreamMax), rescueFree(dir)-(64<<20))}); e != nil {
		return "", e
	}
	if e = f.Sync(); e != nil {
		return "", e
	}
	if _, e = f.Seek(0, 0); e != nil {
		return "", e
	}
	mode := rescueExact
	if staged {
		mode = rescuePreview
	}
	if _, e = rescueScan(f, m, "", report, mode); e != nil {
		return "", e
	}
	if e = f.Close(); e != nil {
		return "", e
	}
	final := filepath.Join(base, name)
	if os.Link(f.Name(), final) != nil {
		return "", errRescue
	}
	if os.Remove(f.Name()) != nil || dir.Sync() != nil {
		_ = os.Remove(final)
		return "", errRescue
	}
	return name, nil
}

func rescueCatalog(v usbVolume) M {
	rows := []string{}
	result := M{"files": rows, "storage": "empty"}
	dir, e := rescueDir(v, false)
	if e != nil {
		return result
	}
	defer dir.Close()
	names, e := dir.Readdirnames(1025)
	if e != nil && e != io.EOF || len(names) > 1024 {
		return M{"storage": "limit", "files": rows}
	}
	for _, name := range names {
		if !rescueFile.MatchString(name) {
			continue
		}
		f, _, err := rescueOpen(v, dir, name)
		if err == nil {
			f.Close()
			rows = append(rows, name)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(rows)))
	return M{"files": rows, "free": rescueFree(dir), "storage": "ready"}
}

func rescueProcess(v usbVolume, m rescueInfo, name, want string) (M, error) {
	return rescueWizard(v, m, name, want, rescueExact, nil)
}

func rescueWizard(v usbVolume, m rescueInfo, name, want string, mode rescueMode, created *rescueStats) (M, error) {
	return rescueStage(v, m, name, want, mode, created, nil)
}
func rescueStage(v usbVolume, m rescueInfo, name, want string, mode rescueMode, created *rescueStats, selected []string) (M, error) {
	if selected != nil && mode != rescuePortable {
		return nil, errRescue
	}
	if mode == rescuePreview && want != "" || mode == rescuePortable && want == "" {
		return nil, errRescue
	}
	dir, e := rescueDir(v, false)
	if e != nil {
		return nil, e
	}
	defer dir.Close()
	f, stamp, e := rescueOpen(v, dir, name)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	var stats rescueStats
	if created != nil && mode == rescuePreview {
		// Just created and already read back, including every byte and the
		// trailer. A restore always reopens and rescans the archive anyway.
		stats = *created
	} else if _, e = rescueScan(f, m, "", &stats, mode); e != nil {
		return nil, e
	}
	free := rescueFree(dir)
	reserve := int64(stats.Items)*8192 + (64 << 20) + int64(len(stats.Packages))
	needed, portable := stats.Bytes+reserve, stats.SettingsBytes+reserve
	rev := policyRevision(M{"volume": v.ID, "mount": v.mountID, "file": name, "stamp": stamp, "digest": stats.Sum, "model": m.Model, "arch": m.Arch, "firmware": m.Firmware})
	src := stats.Source
	compatible := rescueMatch(src, m)
	canMigrate := stats.Settings > 0 || stats.Packages != ""
	out := M{"file": name, "revision": rev, "bytes": stats.Bytes, "items": stats.Items, "created": stats.Created, "free": free, "needed": needed, "state": "verified", "model": m.Model, "arch": m.Arch, "firmware": m.Firmware,
		"source":     M{"model": src.Model, "arch": src.Arch, "firmware": src.Firmware},
		"compatible": compatible, "ready": compatible && free >= needed,
		"portable": canMigrate, "portableNeeded": portable, "settings": stats.Settings,
		"programs": stats.Programs, "packages": rescuePackageDiff(stats.Packages, rescueLocalPackages())}
	index := rescueIndex(stats)
	out["catalog"] = index
	out["digest"] = stats.Sum
	if want == "" {
		return out, nil
	}
	if want != rev {
		return nil, errRescue
	}
	var scope map[int]bool
	if mode == rescuePortable {
		if !canMigrate {
			return nil, errRescue
		}
		needed = portable
		if selected != nil {
			var amount int64
			var err error
			scope, amount, err = rescueSelect(index, selected)
			if err != nil {
				return nil, err
			}
			needed = reserve + amount
			out["selected"] = len(scope)
			out["selectedBytes"] = amount
		}
	}
	if free < needed {
		return nil, errRescueSpace
	}
	if _, e = f.Seek(0, 0); e != nil {
		return nil, e
	}
	var again rescueStats
	dest, e := rescueScanSubset(f, m, usbFDPath(int(dir.Fd())), &again, mode, scope)
	if e != nil {
		return nil, e
	}
	if again != stats {
		_ = os.RemoveAll(dest)
		return nil, errRescue
	}
	out["state"] = "restored"
	out["readback"] = true
	out["configsOnly"] = mode == rescuePortable
	out["destination"] = rescueFolder + "/" + filepath.Base(dest)
	return out, nil
}

func rescueRun(op string, v usbVolume, name, rev string, selected []string) (M, error) {
	m, e := rescueMachine()
	if e != nil {
		return nil, e
	}
	if op == "create" {
		cfg := rescueCommand("more startup-config")
		src, e := filepath.EvalSymlinks("/opt")
		if e != nil || src == "/" || len(cfg) < 32 || strings.Contains(cfg, "Command::Base error") {
			return nil, errRescue
		}
		var stats rescueStats
		name, e = rescueArchive(v, m, false, func(dst io.Writer) error { return rescueCreate(src, m, []byte(cfg), dst) }, &stats)
		if e != nil {
			return nil, e
		}
		out, e := rescueWizard(v, m, name, "", rescuePreview, &stats)
		if e != nil {
			return nil, e
		}
		out["state"] = "saved"
		return out, nil
	}
	if op == "verify" {
		return rescueWizard(v, m, name, "", rescuePreview, nil)
	}
	if op == "migrate" {
		return rescueStage(v, m, name, rev, rescuePortable, nil, selected)
	}
	return rescueProcess(v, m, name, rev)
}

func (s *Service) rescuePanel(p M) (M, error) {
	r := &s.rescueJobs
	r.mu.Lock()
	defer r.mu.Unlock()
	op := gs(p, "op")
	status := r.status
	if status == nil {
		status = M{"state": "idle"}
	}
	if op == "view" && len(p) == 1 {
		return status, nil
	}
	// A browser may have been closed during a long restore. Allow it to
	// reconnect to the job without allowing any concurrent disk operations.
	options := op == "options" && len(p) == 1
	if (r.busy && !options) || s.updateActive() {
		return nil, E(fleetBusy, 409)
	}
	vols, e := rescueVolumes()
	if e != nil {
		return nil, e
	}
	if options {
		return M{"volumes": vols, "status": status, "image": rescueImageInfo(vols)}, nil
	}
	v, e := usbFind(vols, gs(p, "volume"))
	if e != nil || v.Base != "" {
		return nil, E(usbMissing, 409)
	}
	name, rev := gs(p, "file"), gs(p, "revision")
	var selected []string
	fields := len(p)
	if raw, exists := p["selection"]; exists {
		vals, valid := netStrings(raw)
		if op != "migrate" || !valid || len(vals) == 0 || len(vals) > rescueChoices {
			return nil, E(storeInvalid)
		}
		selected = append([]string(nil), vals...)
		fields--
	}
	switch op {
	case "list":
		if len(p) == 2 {
			return rescueCatalog(v), nil
		}
	case "create":
		if len(p) != 3 || p["confirmed"] != true {
			return nil, E(storeInvalid)
		}
	case "verify":
		if len(p) != 3 || !rescueFile.MatchString(name) {
			return nil, E(storeInvalid)
		}
	case "restore", "migrate":
		if fields != 5 || p["confirmed"] != true || !rescueFile.MatchString(name) || rev == "" || rev != r.verified || name != gs(status, "file") || v.ID != gs(status, "volume") {
			return nil, E(fleetStale, 409)
		}
		if op == "restore" && status["compatible"] != true || op == "migrate" && status["portable"] != true {
			return nil, E(storeInvalid)
		}
	default:
		return nil, E(storeInvalid)
	}
	if op == "list" || os.Geteuid() != 0 {
		return nil, E(storeInvalid)
	}
	if !s.backupStoreMu.TryLock() {
		return nil, E(fleetBusy, 409)
	}
	job := b64Token()
	r.busy, r.verified = true, ""
	r.status = M{"state": "running", "job": job, "op": op, "volume": v.ID, "file": name}
	go func() {
		defer s.backupStoreMu.Unlock()
		out, err := rescueRun(op, v, name, rev, selected)
		if err != nil {
			state := "failed"
			if errors.Is(err, errRescueIncompatible) {
				state = "incompatible"
			}
			if errors.Is(err, errRescueSpace) || errors.Is(err, syscall.ENOSPC) {
				state = "space"
			}
			out = M{"state": state, "file": name}
		}
		out["job"], out["op"], out["volume"] = job, op, v.ID
		r.mu.Lock()
		defer r.mu.Unlock()
		r.busy, r.status = false, out
		if gs(out, "state") == "verified" || gs(out, "state") == "saved" {
			r.verified = gs(out, "revision")
		}
	}()
	return r.status, nil
}
