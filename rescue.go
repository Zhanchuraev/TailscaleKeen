package main

// Owner-only binary pipes over SSH. Never expose a bare system archive to
// HTTP, put credentials on argv, restore to a running /opt, or start a service.
import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type rescueInfo struct {
	Format                int
	Model, Arch, Firmware string
	Created               int64
}

var errRescue = errors.New("rescue failed: check model, firmware, media, archive and free space")

const rescueMax = 16 << 30

func rescueCLI(args []string) error {
	if os.Geteuid() != 0 {
		return errRescue
	}
	create := len(args) == 2 && args[0] == "create" && args[1] == "--stdout"
	verify := len(args) == 1 && args[0] == "verify"
	restore := len(args) == 2 && args[0] == "restore"
	stage := len(args) == 2 && args[0] == "stage" && usbIdentity.MatchString(args[1])
	if !create && !verify && !restore && !stage {
		return errors.New("use rescue create --stdout | rescue verify | rescue stage USB_ID | rescue restore /tmp/mnt/DRIVE")
	}
	pipe := os.Stdin
	if create {
		pipe = os.Stdout
	}
	if st, e := pipe.Stat(); e != nil || st.Mode()&os.ModeCharDevice != 0 {
		return errRescue
	}
	v, err := rescueMachine()
	if err != nil {
		return err
	}
	if stage {
		volumes, e := rescueVolumes()
		if e != nil {
			return errRescue
		}
		vol, e := usbFind(volumes, args[1])
		if e != nil {
			return errRescue
		}
		// Staging can carry a different model's archive to the wizard. It
		// must still pass the full stream check before getting a name.
		name, e := rescueArchive(vol, v, true, func(dst io.Writer) error {
			n, e := io.Copy(dst, io.LimitReader(os.Stdin, rescueStreamMax+1))
			if e != nil || n > rescueStreamMax {
				return errRescue
			}
			return nil
		}, nil)
		if e != nil {
			return errRescue
		}
		fmt.Fprintln(os.Stderr, name)
		return nil
	}
	if create {
		cfg := rescueCommand("more startup-config")
		if len(cfg) < 32 || strings.Contains(cfg, "Command::Base error") {
			return errRescue
		}
		src, e := filepath.EvalSymlinks("/opt")
		if e != nil || src == "/" {
			return errRescue
		}
		if e = rescueCreate(src, v, []byte(cfg), os.Stdout); e != nil {
			return errRescue
		}
		return nil
	}
	dest := ""
	if restore {
		dest = filepath.Clean(args[1])
		if !strings.HasPrefix(dest, "/tmp/mnt/") || filepath.Dir(dest) != "/tmp/mnt" || dest != args[1] {
			return errRescue
		}
		resolved, e := filepath.EvalSymlinks(dest)
		if e != nil || resolved != dest {
			return errRescue
		}
		volume, e := os.Open(dest)
		if e != nil {
			return errRescue
		}
		defer volume.Close()
		system, e := os.Open("/opt")
		if e != nil {
			return errRescue
		}
		defer system.Close()
		parent, e := os.Open("/tmp/mnt")
		if e != nil {
			return errRescue
		}
		defer parent.Close()
		id := usbMountID(int(volume.Fd()))
		if id == "" || id == usbMountID(int(system.Fd())) || id == usbMountID(int(parent.Fd())) {
			return errRescue
		}
	}
	dir, e := rescueRead(os.Stdin, v, dest)
	if e != nil {
		return errRescue
	}
	fmt.Fprintln(os.Stdout, "Verified", v.Arch, v.Model, v.Firmware, dir)
	return nil
}

func rescueSymlink(name, target string) (string, bool) {
	if target == "" || strings.ContainsAny(target, "\\\x00") || len(target) > 2048 {
		return "", false
	}
	dst := path.Clean(target)
	if path.IsAbs(target) {
		if !strings.HasPrefix(target, "/opt/") {
			return "", false
		}
		dst = strings.TrimPrefix(dst, "/")
	} else {
		dst = path.Join(path.Dir(name), target)
	}
	if !strings.HasPrefix(dst, "opt/") || !fs.ValidPath(dst) {
		return "", false
	}
	rel, e := filepath.Rel(filepath.FromSlash(path.Dir(name)), filepath.FromSlash(dst))
	return filepath.ToSlash(rel), e == nil
}

func rescuePath(p string) bool {
	if !fs.ValidPath(p) || len(p) > 2048 || strings.ContainsAny(p, "\\:\x00") || strings.Count(p, "/") > 48 {
		return false
	}
	for _, prefix := range []string{"opt/bin", "opt/sbin", "opt/etc", "opt/lib", "opt/lib64", "opt/share", "opt/usr", "opt/var/lib/opkg"} {
		if p == prefix || strings.HasPrefix(p, prefix+"/") {
			return true
		}
	}
	return false
}

func rescueCreate(src string, v rescueInfo, startup []byte, dst io.Writer) error {
	root, e := os.OpenRoot(src)
	if e != nil {
		return e
	}
	defer root.Close()
	gz, e := gzip.NewWriterLevel(dst, gzip.BestSpeed)
	if e != nil {
		return e
	}
	z := tar.NewWriter(gz)
	digest := sha256.New()
	buf := make([]byte, 64<<10)
	count := 0
	var total int64
	add := func(h *tar.Header, r io.Reader) error {
		count++
		if count > 60000 || h.Size < 0 || h.Size > rescueMax-total {
			return errRescue
		}
		total += h.Size
		if e := z.WriteHeader(h); e != nil {
			return e
		}
		if e := rescueHeaderDigest(digest, h); e != nil {
			return e
		}
		if h.Size > 0 {
			n, e := io.CopyBuffer(io.MultiWriter(z, digest), io.LimitReader(r, h.Size), buf)
			if e != nil || n != h.Size {
				return errRescue
			}
		}
		return nil
	}
	meta, _ := json.Marshal(v)
	if e = add(&tar.Header{Name: "router.json", Mode: 0600, Typeflag: tar.TypeReg, Size: int64(len(meta))}, bytes.NewReader(meta)); e != nil {
		return e
	}
	if e = add(&tar.Header{Name: "startup-config.txt", Mode: 0600, Typeflag: tar.TypeReg, Size: int64(len(startup))}, bytes.NewReader(startup)); e != nil {
		return e
	}
	for _, top := range []string{"bin", "sbin", "etc", "lib", "lib64", "share", "usr", "var/lib/opkg"} {
		if _, e := root.Lstat(top); errors.Is(e, fs.ErrNotExist) {
			continue
		} else if e != nil {
			return e
		}
		e = fs.WalkDir(root.FS(), top, func(n string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if n == usbEntware || n == "share/.tsk-recovery" {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			name := "opt/" + n
			if !rescuePath(name) {
				return errRescue
			}
			info, e := d.Info()
			if e != nil {
				return e
			}
			h := &tar.Header{Name: name, Mode: int64(info.Mode().Perm()), Typeflag: tar.TypeReg}
			if info.IsDir() {
				h.Typeflag = tar.TypeDir
				return add(h, nil)
			}
			if info.Mode()&os.ModeSymlink != 0 {
				target, e := root.Readlink(n)
				if e != nil {
					return e
				}
				link, ok := rescueSymlink(name, target)
				if !ok {
					return nil
				}
				h.Typeflag, h.Linkname = tar.TypeSymlink, link
				return add(h, nil)
			}
			if !info.Mode().IsRegular() {
				return nil
			}
			h.Size = info.Size()
			f, e := root.Open(n)
			if e != nil {
				return e
			}
			defer f.Close()
			st, e := f.Stat()
			if e != nil || !os.SameFile(info, st) {
				return errRescue
			}
			if e = add(h, f); e != nil {
				return e
			}
			st, e = f.Stat()
			if e != nil || info.Size() != st.Size() || !info.ModTime().Equal(st.ModTime()) {
				return errRescue
			}
			return nil
		})
		if e != nil {
			return e
		}
	}
	if count <= 2 {
		return errRescue
	}
	if e = z.WriteHeader(&tar.Header{Name: "archive.sha256", Mode: 0600, Typeflag: tar.TypeReg, Size: 64}); e != nil {
		return e
	}
	if _, e = fmt.Fprintf(z, "%x", digest.Sum(nil)); e != nil {
		return e
	}
	if e = z.Close(); e != nil {
		return e
	}
	return gz.Close()
}

func rescueHeaderDigest(dst io.Writer, h *tar.Header) error {
	return json.NewEncoder(dst).Encode([]any{h.Name, h.Mode, h.Size, h.Typeflag, h.Linkname})
}

// Always extract into an unpublished, new directory. Validate each member and
// the complete stream before creating any symlinks or reporting success.
func rescueRead(src io.Reader, v rescueInfo, parent string) (string, error) {
	return rescueInspect(src, v, parent, nil)
}

type rescueStats struct {
	Bytes         int64
	Items         int
	Created       int64
	Sum           string
	Source        rescueInfo
	Packages      string
	Settings      int
	SettingsBytes int64
	Index         string // bounded metadata, never file contents
	Programs      int
}

func rescueInspect(src io.Reader, v rescueInfo, parent string, stats *rescueStats) (string, error) {
	return rescueScan(src, v, parent, stats, rescueExact)
}

func rescueScan(src io.Reader, v rescueInfo, parent string, stats *rescueStats, mode rescueMode) (string, error) {
	return rescueScanSubset(src, v, parent, stats, mode, nil)
}

// Scope is generated from verified archive indexes only. The caller cannot
// supply a destination path. A partial selection still checks the entire tar.
func rescueScanSubset(src io.Reader, v rescueInfo, parent string, stats *rescueStats, mode rescueMode, scope map[int]bool) (string, error) {
	var entries []rescueEntry
	if scope != nil && (mode != rescuePortable || len(scope) == 0 || len(scope) > rescueChoices) {
		return "", errRescue
	}
	selected := 0
	if mode < rescueExact || mode > rescuePortable || mode == rescuePreview && parent != "" {
		return "", errRescue
	}
	var report rescueStats
	var dir string
	var root *os.Root
	ok := false
	if parent != "" {
		var e error
		dir, e = os.MkdirTemp(parent, ".tsk-rescue-")
		if e != nil {
			return "", e
		}
		defer func() {
			if !ok {
				_ = os.RemoveAll(dir)
			}
		}()
		info, e := os.Stat(dir)
		if e != nil || info.Mode().Perm()&0077 != 0 {
			return "", errRescue
		}
		root, e = os.OpenRoot(dir)
		if e != nil {
			return "", e
		}
		defer root.Close()
	}
	gz, e := gzip.NewReader(src)
	if e != nil {
		return "", e
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	digest := sha256.New()
	buf := make([]byte, 64<<10)
	seen := map[string]byte{}
	links := map[string]string{}
	var total int64
	for i := 0; i <= 60000; i++ {
		h, e := tr.Next()
		if e != nil || h.Size < 0 || h.Size > rescueMax-total || h.Mode < 0 || h.Mode > 0777 || seen[h.Name] != 0 {
			return "", errRescue
		}
		if h.Name == "archive.sha256" {
			if i < 3 || h.Typeflag != tar.TypeReg || h.Size != 64 {
				return "", errRescue
			}
			b, e := io.ReadAll(tr)
			if e != nil || string(b) != fmt.Sprintf("%x", digest.Sum(nil)) {
				return "", errRescue
			}
			if _, e = tr.Next(); e != io.EOF {
				return "", errRescue
			}
			if n, e := gz.Read(buf[:1]); n != 0 || e != io.EOF {
				return "", errRescue
			}
			if scope != nil && selected != len(scope) {
				return "", errRescue
			}
			if root != nil {
				for n, target := range links {
					if root.Symlink(target, n) != nil {
						return "", errRescue
					}
				}
				if report.Packages != "" {
					if e := rescueWriteChecked(root, "entware-packages.tsv", 0600, strings.NewReader(report.Packages), buf); e != nil {
						return "", e
					}
				}
			}
			if stats != nil {
				if report.Settings > 0 && len(entries) == report.Settings {
					b, err := json.Marshal(entries)
					if err != nil {
						return "", errRescue
					}
					report.Index = string(b)
				}
				report.Items = i
				report.Bytes = total
				report.Sum = string(b)
				*stats = report
			}
			ok = true
			return dir, nil
		}
		if i == 0 && (h.Name != "router.json" || h.Typeflag != tar.TypeReg || h.Size > 4096) || i == 1 && (h.Name != "startup-config.txt" || h.Typeflag != tar.TypeReg || h.Size < 32 || h.Size > 4<<20) || i >= 2 && !rescuePath(h.Name) {
			return "", errRescue
		}
		// The creator walks parent directories first. Reject conflicting
		// trees in preview as well, including children beneath a symlink.
		if base := path.Dir(h.Name); rescuePath(base) && seen[base] != tar.TypeDir {
			return "", errRescue
		}
		seen[h.Name] = h.Typeflag
		total += h.Size
		if e = rescueHeaderDigest(digest, h); e != nil {
			return "", e
		}
		config := rescueSetting(h)
		if config {
			report.Settings++
			report.SettingsBytes += h.Size
			if report.Settings <= rescueChoices && rescueVisibleName(h.Name) {
				entries = append(entries, rescueEntry{report.Settings, h.Name, h.Size})
			}
			if scope != nil {
				config = scope[report.Settings]
				if config {
					selected++
				}
			}
		}
		write := root != nil && (mode == rescueExact || config)
		if write && path.Dir(h.Name) != "." {
			if e = root.MkdirAll(path.Dir(h.Name), 0700); e != nil {
				return "", e
			}
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if h.Size != 0 {
				return "", errRescue
			}
			if write {
				if e = root.Mkdir(h.Name, 0700); e != nil {
					return "", e
				}
			}
		case tar.TypeSymlink:
			target, valid := rescueSymlink(h.Name, h.Linkname)
			if !valid || h.Size != 0 || target != h.Linkname {
				return "", errRescue
			}
			if write {
				links[h.Name] = target
			}
		case tar.TypeReg:
			if h.Mode&0111 != 0 && (strings.HasPrefix(h.Name, "opt/bin/") || strings.HasPrefix(h.Name, "opt/sbin/")) {
				report.Programs++
			}
			var dest io.Writer = digest
			var meta bytes.Buffer
			status := (h.Name == "opt/lib/opkg/status" || h.Name == "opt/var/lib/opkg/status") && h.Size <= rescueStatusLimit
			if i == 0 || status {
				dest = io.MultiWriter(dest, &meta)
			}
			if write {
				if e = rescueWriteChecked(root, h.Name, 0600|fs.FileMode(h.Mode)&0100, io.TeeReader(tr, dest), buf); e != nil {
					return "", e
				}
			} else if n, err := io.CopyBuffer(dest, tr, buf); err != nil || n != h.Size {
				return "", errRescue
			}
			if status && (report.Packages == "" || h.Name == "opt/lib/opkg/status") {
				if list := rescuePackages(meta.String()); list != "" {
					report.Packages = list
				}
			}
			if i == 0 {
				var m rescueInfo
				if json.Unmarshal(meta.Bytes(), &m) != nil || m.Format != 1 || !rescueMachineValid(m) {
					return "", errRescue
				}
				if mode == rescueExact && !rescueMatch(m, v) {
					if stats != nil {
						return "", errRescueIncompatible
					}
					return "", errRescue
				}
				report.Created, report.Source = m.Created, m
			}
		default:
			return "", errRescue
		}
	}
	return "", errRescue
}

func rescueCommand(cmd string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	b, e := exec.CommandContext(ctx, "ndmc", "-c", cmd).Output()
	if e != nil || len(b) > 4<<20 {
		return ""
	}
	return string(b)
}
func rescueMachine() (rescueInfo, error) {
	v := rescueInfo{Format: 1, Arch: runtime.GOARCH, Created: time.Now().Unix()}
	for line := range strings.SplitSeq(rescueCommand("show version"), "\n") {
		k, s, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		switch k {
		case "model":
			v.Model = strings.TrimSpace(s)
		case "title":
			v.Firmware = strings.TrimSpace(s)
		case "device", "hw_id":
			if v.Model == "" {
				v.Model = strings.TrimSpace(s)
			}
		}
	}
	if v.Model == "" || v.Firmware == "" {
		return rescueInfo{}, errRescue
	}

	return v, nil
}
