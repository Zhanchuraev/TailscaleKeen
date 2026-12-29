package main

import (
	"bufio"
	"errors"
	"io"
	"os"
	"path"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"
)

const (
	usbBad          = "Выберите файл или папку на USB-накопителе."
	usbMissing      = "Накопитель или выбранный путь недоступен. Проверьте подключение и выберите путь заново."
	usbMissingIndex = "В папке сайта нужен файл index.html или index.htm."
	usbEntware      = "share/tsk-public"
	usbPageSize     = 128
	// Linux O_PATH is missing from syscall on amd64. Inspect the inode
	// without opening a device, pipe or other special file for reading.
	usbOPath = 0x200000
)

var (
	usbUUID     = regexp.MustCompile("(?i)^(?:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|[0-9a-f]{4}-[0-9a-f]{4}|[0-9a-f]{16}|[0-9a-f]{32})$")
	usbBlock    = regexp.MustCompile("^/dev/sd[a-z]+[0-9]*$")
	usbIdentity = regexp.MustCompile("^[a-f0-9]{64}$")
)

type usbVolume struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Base          string `json:"base"`
	root, mountID string
}
type usbItem struct {
	Name string `json:"name"`
	Dir  bool   `json:"dir"`
	Size int64  `json:"size"`
}

// A saved grant is to a specific filesystem and scope, never to a drive
// letter. A disk that changes role (data vs. Entware) needs a new grant.
func usbMounts(src io.Reader) ([]usbVolume, error) {
	type candidate struct{ mount, device, dir, id string }
	var found []candidate
	counts := map[string]int{}
	opt := map[string]string{}
	scan := bufio.NewScanner(src)
	scan.Buffer(make([]byte, 4096), 256*1024)
	for scan.Scan() {
		f := strings.Fields(scan.Text())
		sep := slices.Index(f, "-")
		if len(f) < 10 || sep < 6 || len(f) < sep+4 {
			continue
		}
		if f[4] == "/opt" {
			opt[f[2]] = f[3]
		}
		id, ok := strings.CutPrefix(f[4], "/tmp/mnt/")
		if !ok || f[3] != "/" || !usbBlock.MatchString(f[sep+2]) || !usbUUID.MatchString(id) {
			continue
		}
		id = strings.ToLower(id)
		counts[id]++
		found = append(found, candidate{f[0], f[2], f[4], id})
	}
	if scan.Err() != nil {
		return nil, E(usbMissing, 503)
	}
	volumes := []usbVolume{}
	for _, d := range found {
		if counts[d.id] != 1 {
			continue
		}
		v := usbVolume{root: d.dir, mountID: d.mount, Name: "USB · " + strings.ToUpper(d.id[len(d.id)-6:])}
		if root, isOpt := opt[d.device]; isOpt {
			if root != "/" {
				continue
			}
			v.Base = usbEntware
			v.Name += " · Entware"
		}
		v.ID = policyRevision(M{"uuid": d.id, "base": v.Base})
		volumes = append(volumes, v)
	}
	return volumes, nil
}

func usbDisks() ([]usbVolume, error) {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return nil, E(usbMissing, 503)
	}
	defer f.Close()
	return usbMounts(f)
}
func usbFind(volumes []usbVolume, id string) (usbVolume, error) {
	for _, v := range volumes {
		if v.ID == id {
			return v, nil
		}
	}
	return usbVolume{}, E(usbMissing, 409)
}

func usbComponent(name string) bool {
	if name == "" || len(name) > 255 || !utf8.ValidString(name) || strings.HasPrefix(name, ".") ||
		strings.TrimSpace(name) != name || strings.HasSuffix(name, ".") || strings.ContainsAny(name, "/\\:") ||
		strings.IndexFunc(name, func(c rune) bool { return unicode.IsControl(c) || unicode.Is(unicode.Cf, c) }) >= 0 {
		return false
	}
	lower := strings.ToLower(name)
	switch lower {
	case "lost+found", "$recycle.bin", "system volume information", "entware", "opkg", "opt", "tailscale-panel", "tailscalekeen", "tailscaled.state", "tailscale", "xray", "xkeen", "zerotier-one", "id_rsa", "id_ed25519", "authorized_keys", "shadow", "passwd", "credentials", "credentials.json", "auth.json", "wp-config.php":
		return false
	}
	switch path.Ext(lower) {
	case ".pem", ".key", ".p12", ".pfx", ".ovpn", ".conf", ".dpapi", ".kdbx", ".env", ".jks", ".ppk", ".sql", ".sqlite", ".sqlite3", ".db", ".bak", ".php", ".asp", ".aspx", ".cgi", ".sh":
		return false
	}
	return true
}
func usbPathOK(p string) bool {
	if len(p) > 2048 || strings.Count(p, "/") >= 32 {
		return false
	}
	for s := range strings.SplitSeq(p, "/") {
		if !usbComponent(s) {
			return false
		}
	}
	return true
}
func validUSBShare(r shareRule) bool {
	return (r.Kind == "file" || r.Kind == "folder" || r.Kind == "site" || r.Kind == "webdav") && usbIdentity.MatchString(r.Volume) && usbPathOK(r.Path)
}
func (v usbVolume) allows(p string) bool {
	if p == "" {
		return v.Base == ""
	}
	if !usbPathOK(p) {
		return false
	}
	if v.Base != "" {
		return p == v.Base || strings.HasPrefix(p, v.Base+"/")
	}
	// Avoid accidentally publishing an offline Entware installation.
	first, _, _ := strings.Cut(p, "/")
	switch strings.ToLower(first) {
	case "cloud", "cloudusers":
		// The separate cloud accounts are not public-link sources or fleet
		// shares. Do not reserve either name on unrelated USB drives.
		if c, err := homeConfig(); err == nil {
			return path.Dir(c.Root) != v.root
		}
		_, err := os.Lstat(cloudAppDir + "/panel.json")
		return os.IsNotExist(err)
	case "bin", "boot", "dev", "etc", "home", "lib", "lib64", "media", "mnt", "proc", "root", "run", "sbin", "share", "srv", "sys", "tmp", "usr", "var", "www":
		return false
	}
	return true
}

// Comparing mnt_id at each step also catches bind mounts of the same
// filesystem, which a comparison of st_dev alone cannot distinguish.
func usbFDPath(fd int) string { return "/proc/self/fd/" + strconv.Itoa(fd) }
func usbMountID(fd int) string {
	data, e := os.ReadFile("/proc/self/fdinfo/" + strconv.Itoa(fd))
	if e == nil {
		for line := range strings.SplitSeq(string(data), "\n") {
			if id, ok := strings.CutPrefix(line, "mnt_id:"); ok {
				return strings.TrimSpace(id)
			}
		}
	}
	return ""
}
func (v usbVolume) safeFD(fd int) (syscall.Stat_t, bool) {
	var st syscall.Stat_t
	if v.mountID == "" || syscall.Fstat(fd, &st) != nil || usbMountID(fd) != v.mountID {
		return st, false
	}
	mode := st.Mode & syscall.S_IFMT
	return st, mode == syscall.S_IFDIR || (mode == syscall.S_IFREG && st.Nlink == 1)
}

// Walk from the validated mount one component at a time. Never reopen an
// unchecked pathname. Pin the final inode for the complete response.
func (v usbVolume) open(p string) (*os.File, error) {
	bad := E(usbMissing, 409)
	if !v.allows(p) {
		return nil, bad
	}
	const flags = usbOPath | syscall.O_NOFOLLOW | syscall.O_CLOEXEC
	fd, e := syscall.Open(v.root, flags|syscall.O_DIRECTORY, 0)
	if e != nil {
		return nil, bad
	}
	defer func() { _ = syscall.Close(fd) }()
	if _, ok := v.safeFD(fd); !ok {
		return nil, bad
	}
	root, e := os.Readlink(usbFDPath(fd))
	if e != nil {
		return nil, bad
	}
	if p != "" {
		for s := range strings.SplitSeq(p, "/") {
			next, err := syscall.Openat(fd, s, flags, 0)
			if err != nil {
				return nil, bad
			}
			_ = syscall.Close(fd)
			fd = next
			if _, ok := v.safeFD(fd); !ok {
				return nil, bad
			}
		}
	}
	read, e := syscall.Open(usbFDPath(fd), syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC|syscall.O_NOCTTY, 0)
	if e != nil {
		return nil, bad
	}
	// Deny alternate names on case-insensitive filesystems, and a moved
	// or deleted object if the directory changed while walking the path.
	resolved, e := os.Readlink(usbFDPath(read))
	if _, ok := v.safeFD(read); !ok || e != nil || resolved != path.Join(root, p) {
		syscall.Close(read)
		return nil, bad
	}
	return os.NewFile(uintptr(read), usbFDPath(read)), nil
}

func (v usbVolume) items(f *os.File, p string, offset int) ([]usbItem, bool, error) {
	return v.filteredItems(f, p, offset, nil)
}
func (v usbVolume) filteredItems(f *os.File, p string, offset int, hidden func(string) bool) ([]usbItem, bool, error) {
	defer runtime.KeepAlive(f)
	for remaining := offset; remaining > 0; {
		names, e := f.Readdirnames(min(usbPageSize, remaining))
		if e != nil || len(names) == 0 {
			return nil, false, E(usbMissing, 409)
		}
		remaining -= len(names)
	}
	names, e := f.Readdirnames(usbPageSize + 1)
	if e != nil && !errors.Is(e, io.EOF) {
		return nil, false, E(usbMissing, 409)
	}
	rows := []usbItem{}
	for _, name := range names[:min(len(names), usbPageSize)] {
		if !usbComponent(name) || hidden != nil && hidden(path.Join(p, name)) || !v.allows(path.Join(p, name)) {
			continue
		}
		fd, err := syscall.Openat(int(f.Fd()), name, usbOPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		if err != nil {
			continue
		}
		st, ok := v.safeFD(fd)
		_ = syscall.Close(fd)
		if ok {
			rows = append(rows, usbItem{name, st.Mode&syscall.S_IFMT == syscall.S_IFDIR, st.Size})
		}
	}
	slices.SortFunc(rows, func(a, b usbItem) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return rows, len(names) > usbPageSize, nil
}

func (s *Service) shareUSBList(p M) (M, error) {
	volumes, e := usbDisks()
	if e != nil {
		return nil, e
	}
	return usbBrowse(volumes, p)
}

// An explicit request can only create one empty private directory under
// Entware's existing share directory. No client-supplied path or chmod.
func prepareUSBDirectory(p M) (M, error) {
	if len(p) != 2 || p["confirm"] != true || !usbIdentity.MatchString(gs(p, "volume")) {
		return nil, E(usbBad)
	}
	volumes, e := usbDisks()
	if e != nil {
		return nil, e
	}
	v, e := usbFind(volumes, gs(p, "volume"))
	if e != nil {
		return nil, e
	}
	if err := v.prepare(); err != nil {
		return nil, err
	}
	return M{"ok": true}, nil
}
func (v usbVolume) prepare() error {
	bad := E("Не удалось создать папку. Проверьте накопитель Entware и права на запись.", 409)
	if v.Base != usbEntware {
		return bad
	}
	const flags = usbOPath | syscall.O_CLOEXEC | syscall.O_DIRECTORY | syscall.O_NOFOLLOW
	root, e := syscall.Open(v.root, flags, 0)
	if e != nil {
		return bad
	}
	defer syscall.Close(root)
	if _, ok := v.safeFD(root); !ok {
		return bad
	}
	dir, e := syscall.Openat(root, "share", flags, 0)
	if e != nil {
		return bad
	}
	defer syscall.Close(dir)
	if _, ok := v.safeFD(dir); !ok {
		return bad
	}
	if err := syscall.Mkdirat(dir, "tsk-public", 0700); err != nil {
		return bad
	}
	f, err := v.open(usbEntware)
	if err != nil {
		return bad
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.IsDir() {
		return bad
	}
	return nil
}
func usbBrowse(volumes []usbVolume, p M) (M, error) {
	bad := E(usbBad)
	id, vOK := p["volume"].(string)
	dir, pOK := p["path"].(string)
	offset := 0
	if value, present := p["offset"]; present {
		pos, ok := value.(float64)
		if !ok || pos < 0 || pos > 1<<20 || pos != float64(int(pos)) || int(pos)%usbPageSize != 0 || len(p) != 3 {
			return nil, bad
		}
		offset = int(pos)
	} else if len(p) != 2 {
		return nil, bad
	}
	if !vOK || !pOK {
		return nil, bad
	}
	result := M{"volumes": volumes, "path": dir, "entries": []usbItem{}, "truncated": false, "offset": offset, "next": 0, "setup": false}
	if id == "" {
		if dir != "" || offset != 0 {
			return nil, bad
		}
		return result, nil
	}
	v, e := usbFind(volumes, id)
	if e != nil {
		return nil, e
	}
	if dir == "" {
		dir = v.Base
		result["path"] = dir
	}
	f, e := v.open(dir)
	if e != nil {
		if v.Base != "" && dir == v.Base {
			result["setup"] = true
			return result, nil
		}
		return nil, e
	}
	defer f.Close()
	fi, e := f.Stat()
	if e != nil || !fi.IsDir() {
		return nil, bad
	}
	rows, more, e := v.items(f, dir, offset)
	if e != nil {
		return nil, e
	}
	result["entries"] = rows
	result["truncated"] = more
	if more {
		result["next"] = offset + usbPageSize
	}
	return result, nil
}
func (v usbVolume) index(dir string) (*os.File, error) {
	for _, name := range []string{"index.html", "index.htm"} {
		if f, e := v.open(dir + "/" + name); e == nil {
			if info, err := f.Stat(); err == nil && info.Mode().IsRegular() {
				return f, nil
			}
			f.Close()
		}
	}
	return nil, E(usbMissingIndex, 409)
}
func (s *Service) validateUSBShare(r shareRule) error {
	volumes, e := usbDisks()
	if e != nil {
		return e
	}
	v, e := usbFind(volumes, r.Volume)
	if e != nil {
		return e
	}
	return v.validate(r)
}
func (v usbVolume) validate(r shareRule) error {
	if !validUSBShare(r) || v.ID != r.Volume {
		return E(usbBad)
	}
	f, e := v.open(r.Path)
	if e != nil {
		return e
	}
	defer f.Close()
	fi, e := f.Stat()
	if e != nil || fi.IsDir() != (r.Kind != "file") {
		return E(usbBad)
	}
	if r.Kind == "site" {
		index, e := v.index(r.Path)
		if e != nil {
			return e
		}
		index.Close()
	}
	return nil
}
