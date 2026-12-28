package main

import (
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

// Pin the directory descriptor until after commit/discard. The preferred
// Linux O_TMPFILE path never exposes a partially written or cancelled file.
type dropUSBStaged struct {
	file   *os.File
	parent int
	temp   string
}

func dropUSBStage(parent int, anonymous bool) (*dropUSBStaged, error) {
	const flags = syscall.O_WRONLY | syscall.O_CLOEXEC | syscall.O_NOFOLLOW
	if anonymous {
		// O_TMPFILE is not exported by syscall on all supported architectures.
		const tmpFile = 0x400000 | syscall.O_DIRECTORY
		fd, e := syscall.Openat(parent, ".", flags|tmpFile, 0600)
		switch e {
		case nil:
			return &dropUSBStaged{file: os.NewFile(uintptr(fd), usbFDPath(fd)), parent: parent}, nil
		case syscall.EOPNOTSUPP, syscall.EINVAL, syscall.EISDIR, syscall.ENOENT:
		default:
			return nil, e
		}
	}
	// Filesystems such as FAT have no anonymous inodes. The hidden temporary
	// name is generated here and never selectable by the USB sharing APIs.
	name := ".tsk-" + randHex(16) + ".partial"
	fd, e := syscall.Openat(parent, name, flags|syscall.O_CREAT|syscall.O_EXCL, 0600)
	if e != nil {
		return nil, e
	}
	return &dropUSBStaged{file: os.NewFile(uintptr(fd), usbFDPath(fd)), parent: parent, temp: name}, nil
}

func (t *dropUSBStaged) namedInode(st syscall.Stat_t) bool {
	fd, e := syscall.Openat(t.parent, t.temp, usbOPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if e != nil {
		return false
	}
	defer syscall.Close(fd)
	var saved syscall.Stat_t
	return syscall.Fstat(fd, &saved) == nil && saved.Dev == st.Dev && saved.Ino == st.Ino && saved.Mode&syscall.S_IFMT == syscall.S_IFREG
}
func (t *dropUSBStaged) discard() {
	if t.temp != "" {
		var st syscall.Stat_t
		if syscall.Fstat(int(t.file.Fd()), &st) == nil && t.namedInode(st) {
			_ = syscall.Unlinkat(t.parent, t.temp)
		}
	}
	_ = t.file.Close()
}

// linkat and renameat2 with RENAME_NOREPLACE provide atomic no-clobber
// publication, including when a destination appears during the transfer.
// Never fall back to an ordinary rename on older kernels.
func (t *dropUSBStaged) commit(name string, size int64) error {
	defer runtime.KeepAlive(t.file)
	fd := int(t.file.Fd())
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return err
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFREG || st.Size != size {
		return syscall.EIO
	}
	to, err := syscall.BytePtrFromString(name)
	if err != nil {
		return err
	}
	var errno syscall.Errno
	if t.temp == "" {
		if st.Nlink != 0 {
			return syscall.EIO
		}
		from, _ := syscall.BytePtrFromString(usbFDPath(fd))
		const atSymlinkFollow = 0x400
		_, _, errno = syscall.Syscall6(syscall.SYS_LINKAT, 0, uintptr(unsafe.Pointer(from)), uintptr(t.parent), uintptr(unsafe.Pointer(to)), atSymlinkFollow, 0)
	} else {
		if st.Nlink != 1 || !t.namedInode(st) {
			return syscall.EIO
		}
		if err := usbRenameNew(t.parent, t.temp, t.parent, name); err != nil {
			return err
		}
	}
	if errno != 0 {
		return errno
	}
	t.temp = ""
	return nil
}

// Both directories must be pinned descriptors on the selected USB volume.
// Never emulate RENAME_NOREPLACE with a check followed by plain rename.
func usbRenameNew(oldDir int, oldName string, newDir int, newName string) error {
	const renameNoReplace = 1
	return usbRenameFlags(oldDir, oldName, newDir, newName, renameNoReplace)
}

func usbRenameFlags(oldDir int, oldName string, newDir int, newName string, flags uintptr) error {
	from, err := syscall.BytePtrFromString(oldName)
	if err != nil {
		return err
	}
	to, err := syscall.BytePtrFromString(newName)
	if err != nil {
		return err
	}
	// The frozen Go syscall package lacks SYS_RENAMEAT2 on linux/amd64.
	var renameat2 uintptr
	switch runtime.GOARCH {
	case "arm64":
		renameat2 = 276
	case "amd64":
		renameat2 = 316
	default:
		return syscall.ENOSYS
	}
	_, _, errno := syscall.Syscall6(renameat2, uintptr(oldDir), uintptr(unsafe.Pointer(from)), uintptr(newDir), uintptr(unsafe.Pointer(to)), flags, 0)
	if errno != 0 {
		return errno
	}
	return nil
}
