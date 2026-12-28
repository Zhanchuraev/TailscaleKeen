package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"path"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

// Keep volume IDs and permitted roots identical to the USB manager. A
// missing share/tsk-public must not cause a fallback to the Entware root.
func fleetStorage(ctx context.Context, volumes []usbVolume) (M, error) {
	out := make([]M, 0, len(volumes))
	for _, v := range volumes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row := M{"id": v.ID, "name": v.Name, "base": v.Base}
		out = append(out, row)
		dir, err := v.open(v.Base)
		if err != nil {
			continue
		}
		stat, err := dir.Stat()
		var fs syscall.Statfs_t
		ok := err == nil && stat.IsDir() && syscall.Fstatfs(int(dir.Fd()), &fs) == nil
		dir.Close()
		if err == nil && stat.IsDir() {
			row["readable"] = true
		}
		if !ok || fs.Bsize <= 0 || fs.Blocks == 0 || fs.Bfree > fs.Blocks || fs.Bavail > fs.Bfree || fs.Blocks > ^uint64(0)/uint64(fs.Bsize) {
			continue
		}
		block := uint64(fs.Bsize)
		row["total"] = fs.Blocks * block
		row["used"] = (fs.Blocks - fs.Bfree) * block
		row["free"] = fs.Bavail * block
	}
	return M{"volumes": out}, nil
}

// Search resumes from a bounded stack of directory positions. No cached
// grants, open descriptors, file contents or names persist between calls.
// The cursor is an untrusted hint, never a capability. Reopen from the
// approved mount, verify each directory stamp and repeat the USB checks.
type fleetFilePosition struct {
	Name  string `json:"name"`
	Stamp string `json:"stamp"`
	After int    `json:"after"`
}
type fleetFileCursor struct {
	Scope string              `json:"scope"`
	Stack []fleetFilePosition `json:"stack"`
}
type fleetFileHit struct {
	Path   string `json:"path"`
	Stamp  string `json:"stamp"`
	Offset int    `json:"offset"`
	Size   int64  `json:"size"`
}

const (
	fleetFileBatch      = 20
	fleetFileScan       = 1024
	fleetFileMaxEntries = (1 << 20) + usbPageSize
)

func fleetFileSearch(ctx context.Context, volumes []usbVolume, p M) (M, error) {
	bad := E(fleetStale, 409)
	q, ok := p["query"].(string)
	if !ok || q == "" || len(q) > 255 || !utf8.ValidString(q) || strings.TrimSpace(q) != q || strings.ContainsAny(q, "/\\\x00") || !usbIdentity.MatchString(gs(p, "volume")) {
		return nil, bad
	}
	v, err := usbFind(volumes, gs(p, "volume"))
	if err != nil {
		return nil, err
	}
	q = strings.ToLower(q)
	scope := policyRevision(M{"mount": v.mountID, "volume": v.ID, "base": v.Base, "query": q})
	cur := fleetFileCursor{Scope: scope, Stack: []fleetFilePosition{{}}}
	if token, present := p["cursor"]; present {
		s, valid := token.(string)
		if !valid || s == "" || len(s) > 24<<10 || len(p) != 4 {
			return nil, bad
		}
		raw, err := base64.RawURLEncoding.Strict().DecodeString(s)
		var prev fleetFileCursor
		if err != nil || json.Unmarshal(raw, &prev) != nil || prev.Scope != scope || len(prev.Stack) < 1 || len(prev.Stack) > 32 {
			return nil, bad
		}
		for level, step := range prev.Stack {
			if !usbIdentity.MatchString(step.Stamp) || step.After < 0 || step.After > fleetFileMaxEntries || level == 0 && step.Name != "" || level > 0 && !usbComponent(step.Name) {
				return nil, bad
			}
		}
		cur = prev
	} else if len(p) != 3 {
		return nil, bad
	}
	hits := []fleetFileHit{}
	scanned := 0
	incomplete := false
	deadline := time.Now().Add(1500 * time.Millisecond)
	// Recursion is limited by usbPathOK (32 components) and the validated
	// cursor. Keep the parent position while visiting a child directory.
	var visit func(string, int) (bool, error)
	visit = func(folder string, depth int) (bool, error) {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		f, e := v.open(folder)
		if e != nil {
			return false, bad
		}
		defer f.Close()
		st, safe := v.safeFD(int(f.Fd()))
		if !safe || st.Mode&syscall.S_IFMT != syscall.S_IFDIR {
			return false, bad
		}
		stamp := v.managerStamp(folder, st)
		step := cur.Stack[depth]
		if step.Stamp != "" && step.Stamp != stamp {
			return false, bad
		}
		cur.Stack[depth].Stamp = stamp
		// Directory page offsets count raw names, including entries not
		// visible in the USB manager. They are never exposed as matches.
		var last string
		for left := step.After; left > 0; {
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			items, err := f.Readdirnames(min(usbPageSize, left))
			if err != nil || len(items) == 0 {
				return false, bad
			}
			last = items[len(items)-1]
			left -= len(items)
		}
		if depth+1 < len(cur.Stack) {
			if last != cur.Stack[depth+1].Name {
				return false, bad
			}
			more, e := visit(path.Join(folder, last), depth+1)
			if more || e != nil {
				return more, e
			}
			cur.Stack = cur.Stack[:depth+1]
		}
		for {
			names, e := f.Readdirnames(32)
			if e == io.EOF {
				return false, nil
			}
			if e != nil || len(names) == 0 {
				return false, bad
			}
			for _, name := range names {
				if ctx.Err() != nil {
					return false, ctx.Err()
				}
				if cur.Stack[depth].After >= fleetFileMaxEntries {
					incomplete = true
					return false, nil
				}
				if scanned >= fleetFileScan || len(hits) >= fleetFileBatch || scanned > 0 && time.Now().After(deadline) {
					return true, nil
				}
				scanned++
				pos := cur.Stack[depth].After
				cur.Stack[depth].After++
				if !usbComponent(name) {
					continue
				}
				full := path.Join(folder, name)
				if !v.allows(full) {
					continue
				}
				fd, e := syscall.Openat(int(f.Fd()), name, usbOPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
				if e != nil {
					incomplete = true
					continue
				}
				child, ok := v.safeFD(fd)
				_ = syscall.Close(fd)
				if !ok {
					continue
				}
				if child.Mode&syscall.S_IFMT == syscall.S_IFDIR {
					// At maximum depth no child can be displayed by the manager.
					if depth+1 >= 32 {
						continue
					}
					cur.Stack = append(cur.Stack, fleetFilePosition{Name: name})
					more, err := visit(full, depth+1)
					if more || err != nil {
						return more, err
					}
					cur.Stack = cur.Stack[:depth+1]
				} else if strings.Contains(strings.ToLower(name), q) {
					hits = append(hits, fleetFileHit{full, v.managerStamp(full, child), pos / usbPageSize * usbPageSize, child.Size})
				}
			}
		}
	}
	more, e := visit(v.Base, 0)
	if e != nil {
		return nil, e
	}
	out := M{"matches": hits, "partial": incomplete}
	if more {
		out["cursor"] = base64.RawURLEncoding.EncodeToString(jsonBytes(cur))
	}
	return out, nil
}
