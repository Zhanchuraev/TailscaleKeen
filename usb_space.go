package main

import (
	"context"
	"io"
	"os"
	"path"
	"sort"
	"syscall"
)

// This bounded, read-only scan runs on explicit request. Files are ranked by
// logical size (sparse files may free less), separately from filesystem usage.
func usbSpace(ctx context.Context, v usbVolume, dir string) (M, error) {
	root, e := v.open(dir)
	if e != nil {
		return nil, e
	}
	defer root.Close()
	var fs syscall.Statfs_t
	info, e := root.Stat()
	if e != nil || !info.IsDir() || syscall.Fstatfs(int(root.Fd()), &fs) != nil || fs.Bsize <= 0 || fs.Bfree > fs.Blocks {
		return nil, E("usb_invalid")
	}
	total, free, used := fs.Blocks*uint64(fs.Bsize), fs.Bavail*uint64(fs.Bsize), (fs.Blocks-fs.Bfree)*uint64(fs.Bsize)
	reserve := uint64(8 << 20)
	if v.Base != "" {
		reserve = 240 << 20
	}
	type file struct {
		Path   string `json:"path"`
		Size   int64  `json:"size"`
		Offset int    `json:"offset"`
	}
	largest := []file{}
	remaining, files, folders := 2048, 0, 0
	partial := false
	var walk func(*os.File, string)
	walk = func(folder *os.File, base string) {
		index := 0
		for {
			if ctx.Err() != nil {
				partial = true
				return
			}
			names, err := folder.Readdirnames(32)
			if err == io.EOF {
				return
			}
			if err != nil {
				partial = true
				return
			}
			for _, name := range names {
				if remaining == 0 || ctx.Err() != nil {
					partial = true
					return
				}
				remaining--
				page := index / usbPageSize * usbPageSize
				index++
				child := path.Join(base, name)
				if !usbComponent(name) || !v.allows(child) {
					continue
				}
				fd, err := syscall.Openat(int(folder.Fd()), name, usbOPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
				if err != nil {
					partial = true
					continue
				}
				st, ok := v.safeFD(fd)
				syscall.Close(fd)
				if !ok {
					continue
				}
				if st.Mode&syscall.S_IFMT == syscall.S_IFDIR {
					folders++
					f, e := v.open(child)
					if e != nil {
						partial = true
						continue
					}
					walk(f, child)
					f.Close()
					continue
				}
				files++
				if len(largest) < 8 || st.Size > largest[7].Size {
					largest = append(largest, file{child, st.Size, page})
					sort.Slice(largest, func(i, j int) bool { return largest[i].Size > largest[j].Size })
					if len(largest) > 8 {
						largest = largest[:8]
					}
				}
			}
		}
	}
	walk(root, dir)
	return M{"total": total, "used": used, "free": free, "reserve": reserve, "available": free - min(free, reserve), "files": files, "folders": folders, "partial": partial, "largest": largest}, nil
}
