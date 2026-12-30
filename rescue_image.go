package main

// Estimate the offline image size without opening a block device. Only kernel
// mount IDs are accepted; a second partition is not a second disk.
import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type rescueMount struct{ disk, fs string }

func rescueDevices(in io.Reader) (string, map[string]rescueMount) {
	scan := bufio.NewScanner(in)
	scan.Buffer(make([]byte, 4096), 256*1024)
	disks := map[string]rescueMount{}
	opt := ""
	seen := false
	for scan.Scan() {
		f := strings.Fields(scan.Text())
		sep := slices.Index(f, "-")
		if len(f) < 10 || sep < 6 || len(f) < sep+4 {
			continue
		}
		name := f[sep+2]
		device := ""
		if usbBlock.MatchString(name) {
			device = strings.TrimRight(filepath.Base(name), "0123456789")
		}
		if f[4] == "/opt" {
			if seen {
				return "", nil
			}
			seen = true
			opt = device
		}
		if strings.HasPrefix(f[4], "/tmp/mnt/") && device != "" {
			disks[f[0]] = rescueMount{device, f[sep+1]}
		}
	}
	if scan.Err() != nil {
		return "", nil
	}
	return opt, disks
}
func imageCapacity(sectors string) int64 {
	n, e := strconv.ParseInt(strings.TrimSpace(sectors), 10, 64)
	// Keep image bytes exactly representable in the browser.
	if e != nil || n < 1 || n >= 1<<44 {
		return 0
	}
	return n * 512
}
func imageSpace(size, free int64, source string, target rescueMount) string {
	switch {
	case size <= 0 || source == "" || target.disk == "":
		return "unknown"
	case target.disk == source:
		return "same"
	case (target.fs == "vfat" || target.fs == "msdos" || target.fs == "fat") && size >= (1<<32):
		return "fat"
	case free < size+(64<<20):
		return "space"
	default:
		return "capacity"
	}
}
func rescueImageInfo(vols []usbVolume) M {
	file, e := os.Open("/proc/self/mountinfo")
	if e != nil {
		return nil
	}
	defer file.Close()
	source, disks := rescueDevices(file)
	if source == "" {
		return nil
	}
	path := filepath.Join("/sys/class/block", source)
	resolved, e := filepath.EvalSymlinks(path)
	if e != nil || !strings.Contains(resolved, "/usb") || filepath.Base(resolved) != source {
		return nil
	}
	raw, e := os.ReadFile(filepath.Join(path, "size"))
	size := imageCapacity(string(raw))
	if e != nil || size == 0 {
		return nil
	}
	targets := M{}
	for _, v := range vols {
		root, e := v.open("")
		if e != nil {
			continue
		}
		free := rescueFree(root)
		root.Close()
		targets[v.ID] = M{"state": imageSpace(size, free, source, disks[v.mountID]), "free": free}
	}
	return M{"bytes": size, "targets": targets}
}
