//go:build linux && (amd64 || arm64)

package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
)

var whole = regexp.MustCompile("^/dev/sd[a-z]{1,3}$")
var usbBus = regexp.MustCompile("^usb[0-9]+$")

func field(dir, key string) string {
	b, e := os.ReadFile(filepath.Join(dir, key))
	if e != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// O_EXCL on the whole block device refuses busy devices, including a
// disk hosting a mounted partition. Recheck the opened descriptor in sysfs.
func openUSB(path string, write bool) (*os.File, disk, error) {
	var d disk
	if !whole.MatchString(path) {
		return nil, d, fmt.Errorf("choose a whole USB disk, e.g. /dev/sdb")
	}
	mode := os.O_RDONLY
	if write {
		mode = os.O_RDWR
	}
	st, e := os.Lstat(path)
	if e != nil || st.Mode()&(os.ModeDevice|os.ModeCharDevice) != os.ModeDevice {
		return nil, d, fmt.Errorf("not a block device")
	}
	f, e := os.OpenFile(path, mode|syscall.O_EXCL|syscall.O_NOFOLLOW, 0)
	if e != nil {
		return nil, d, e
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
		}
	}()
	fs, e := f.Stat()
	if e != nil || !os.SameFile(st, fs) {
		return nil, d, fmt.Errorf("device changed")
	}
	dev := fs.Sys().(*syscall.Stat_t).Rdev
	major := (dev>>8)&0xfff | (dev>>32)&0xfffff000
	minor := dev&0xff | (dev>>12)&0xffffff00
	sys, e := filepath.EvalSymlinks(fmt.Sprintf("/sys/dev/block/%d:%d", major, minor))
	if e != nil || !strings.HasPrefix(sys, "/sys/devices/") || filepath.Base(sys) != filepath.Base(path) || filepath.Base(filepath.Dir(sys)) != "block" {
		return nil, d, fmt.Errorf("not a whole disk")
	}
	if _, e = os.Lstat(filepath.Join(sys, "partition")); !os.IsNotExist(e) {
		return nil, d, fmt.Errorf("partition rejected")
	}
	holders, e := os.ReadDir(filepath.Join(sys, "holders"))
	if e != nil || len(holders) != 0 {
		return nil, d, fmt.Errorf("disk in use")
	}
	var serial string
	for dir := sys; dir != "/"; dir = filepath.Dir(dir) {
		if usbBus.MatchString(filepath.Base(dir)) {
			break
		}
		if field(dir, "idVendor") != "" && field(dir, "idProduct") != "" {
			serial = field(dir, "serial")
			if serial != "" {
				d.ID = fmt.Sprintf("%x", sha256.Sum256([]byte(field(dir, "idVendor")+":"+field(dir, "idProduct")+":"+serial)))
			}
			break
		}
	}
	if serial == "" {
		return nil, d, fmt.Errorf("expected a USB disk with a hardware serial number")
	}
	d.Sector, _ = strconv.ParseInt(field(sys, "queue/logical_block_size"), 10, 64)
	d.Bytes, e = f.Seek(0, io.SeekEnd)
	if e != nil || !d.valid() || field(sys, "size") != strconv.FormatInt(d.Bytes/512, 10) {
		return nil, d, fmt.Errorf("unexpected disk geometry")
	}
	if _, e = f.Seek(0, io.SeekStart); e != nil {
		return nil, d, e
	}
	ok = true
	return f, d, nil
}
