package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"path"
	"slices"
	"strings"
	"syscall"
	"time"
)

// A snapshot is an append-only, ordinary directory. It can be opened even
// without the panel. Every path is relative to an authenticated USB volume.
type usbSnapshotSource struct {
	Volume    string `json:"volume"`
	Path      string `json:"path"`
	Directory bool   `json:"directory"`
	Peer      string `json:"peer,omitempty"`
	Realm     string `json:"realm,omitempty"`
}
type usbSnapshotEntry struct {
	Name      string
	Stamp     string
	Size      int64
	Directory bool
}
type usbSnapshotIndex struct {
	Entries []usbSnapshotEntry
	Bytes   int64
	Root    string
}

func (m usbSnapshotIndex) revision() string {
	return policyRevision(M{"tree": m})
}

type usbSnapshotReader struct {
	usbSnapshotSource
	disk  usbVolume
	list  func(context.Context, M) (any, error)
	fetch func(M) usbFetchOpen
}

func (a *App) snapshotReader(src usbSnapshotSource, disks []usbVolume) (usbSnapshotReader, error) {
	r := usbSnapshotReader{usbSnapshotSource: src, list: a.svc.fleetExtraView, fetch: a.svc.usbPeerFetch}
	if src.Peer != "" {
		snap, err := a.svc.ts.snapshot(true)
		if err != nil || !src.Directory || src.Realm == "" || monitorRealm(snap) != src.Realm || idOf(gm(snap, "self")) == src.Peer {
			return r, E("usb_changed", 409)
		}
		return r, nil
	}
	v, e := usbFind(disks, src.Volume)
	if e != nil {
		return r, e
	}
	if !v.allows(src.Path) || src.Path == v.Base {
		return r, E("usb_invalid")
	}
	r.disk = v
	return r, nil
}

type usbSnapshotPage struct {
	Path         string
	Stamp        string `json:"directory_stamp"`
	Entries      []usbManagerItem
	Truncated    bool
	Next, Offset int
}

func (r usbSnapshotReader) page(ctx context.Context, dir string, offset int) (usbSnapshotPage, error) {
	p := M{"volume": r.Volume, "path": dir, "offset": float64(offset)}
	var page usbSnapshotPage
	if r.Peer == "" {
		m, e := usbManagerList([]usbVolume{r.disk}, p)
		if e != nil {
			return page, e
		}
		if gb(m, "setup") {
			return page, E("usb_changed", 409)
		}
		page = usbSnapshotPage{gs(m, "path"), gs(m, "directory_stamp"), m["entries"].([]usbManagerItem), gb(m, "truncated"), m["next"].(int), m["offset"].(int)}
	} else {
		p["action"] = "list"
		data, e := r.list(ctx, M{"kind": "files", "source": r.Peer, "realm": r.Realm, "params": p})
		raw, ok := data.(json.RawMessage)
		if e != nil || !ok || json.Unmarshal(raw, &page) != nil {
			return page, E("usb_source", 409)
		}
	}
	if page.Path != dir || !usbIdentity.MatchString(page.Stamp) || page.Offset != offset || page.Entries == nil || len(page.Entries) > usbPageSize || page.Truncated && page.Next != offset+usbPageSize {
		return page, E("usb_changed", 409)
	}
	return page, nil
}

// Re-enumerate the entire tree after copying. A child file can change without
// touching its parent directory's mtime. Reject inconsistent page boundaries,
// repeated paths and an unexpected file type before touching the destination.
func (r usbSnapshotReader) index(ctx context.Context) (usbSnapshotIndex, error) {
	return r.indexLimit(ctx, dropMax)
}

func (r usbSnapshotReader) indexLimit(ctx context.Context, limit int64) (usbSnapshotIndex, error) {
	var out usbSnapshotIndex
	if !r.Directory {
		if r.Peer != "" {
			return out, E("usb_invalid")
		}
		f, e := r.disk.open(r.Path)
		if e != nil {
			return out, e
		}
		defer f.Close()
		st, ok := r.disk.safeFD(int(f.Fd()))
		if !ok || st.Mode&syscall.S_IFMT != syscall.S_IFREG || st.Size < 0 || st.Size > dropMax || !dropName(path.Base(r.Path)) {
			return out, E("usb_invalid")
		}
		out.Root = r.disk.managerStamp(r.Path, st)
		out.Entries = []usbSnapshotEntry{{path.Base(r.Path), out.Root, st.Size, false}}
		out.Bytes = st.Size
		return out, nil
	}
	seen := map[string]bool{}
	pages := 0
	var scan func(string, string) error
	scan = func(rel, expected string) error {
		dir := path.Join(r.Path, rel)
		for offset := 0; ; {
			pages++
			if pages > usbTreeLimit+16 || ctx.Err() != nil {
				return E("usb_archive", 409)
			}
			page, e := r.page(ctx, dir, offset)
			if e != nil {
				return e
			}
			if expected == "" {
				expected = page.Stamp
				out.Root = expected
			}
			if expected != page.Stamp {
				return E("usb_changed", 409)
			}
			for _, row := range page.Entries {
				name := path.Join(rel, row.Name)
				if !usbComponent(row.Name) || !usbPathOK(path.Join(r.Path, name)) || !usbIdentity.MatchString(row.Stamp) || seen[name] || len(seen) >= usbTreeLimit {
					return E("usb_archive", 409)
				}
				seen[name] = true
				if row.Dir {
					row.Size = 0
				} else if row.Size < 0 || row.Size > limit-out.Bytes || !dropName(row.Name) {
					return E("usb_archive", 409)
				}
				out.Entries = append(out.Entries, usbSnapshotEntry{name, row.Stamp, row.Size, row.Dir})
				out.Bytes += row.Size
				if row.Dir {
					if e = scan(name, row.Stamp); e != nil {
						return e
					}
				}
			}
			if !page.Truncated {
				break
			}
			offset = page.Next
		}
		return nil
	}
	err := scan("", "")
	slices.SortFunc(out.Entries, func(a, b usbSnapshotEntry) int { return strings.Compare(a.Name, b.Name) })
	return out, err
}

func (r usbSnapshotReader) open(ctx context.Context, row usbSnapshotEntry) (io.ReadCloser, error) {
	file := r.Path
	if r.Directory {
		file = path.Join(file, row.Name)
	}
	if r.Peer == "" {
		f, st, e := r.disk.managerOpen(file, row.Stamp)
		if e != nil {
			return nil, e
		}
		if !st.Mode().IsRegular() || st.Size() != row.Size {
			f.Close()
			return nil, E("usb_changed", 409)
		}
		return f, nil
	}
	open := r.fetch(M{"source": r.Peer, "realm": r.Realm, "volume": r.Volume, "path": file, "stamp": row.Stamp, "size": int(row.Size)})
	if open == nil {
		return nil, errUSBSource
	}
	f, n, tag, e := open(ctx, 0, -1, "")
	if e != nil {
		return nil, e
	}
	if n != row.Size || tag != row.Stamp {
		f.Close()
		return nil, errUSBSource
	}
	return f, nil
}

type usbSnapshotStream struct {
	io.Reader
	io.Closer
}

func (a *App) copySnapshot(ctx context.Context, r usbSnapshotReader, index usbSnapshotIndex, v usbVolume, dest string, match string, job *usbFetchJob, resume ...usbPlan) (string, error) {
	return a.writeUSBSnapshot(ctx, r, index, v, dest, match, job, nil, resume...)
}

type usbFolderCheckpoint struct {
	user, key, hint, expected string
}

func (a *App) resumeUSBTree(ctx context.Context, v usbVolume, dest string, index usbSnapshotIndex, r usbSnapshotReader, user string, p M, job *usbFetchJob) error {
	name := path.Base(dest)
	key := usbCheckpointPath(a.svc.state, user, r.Realm, v.ID, usbManagerParent(dest), name, p)
	hint, e := sealAdminToken(a.svc.state, usbHintScope(key, r.Realm), string(jsonBytes(M{"name": name, "total": index.Bytes, "peer": p["peer"]})))
	if user == "" || e != nil || hint == "" {
		return E("usb_checkpoint", 409)
	}
	_, e = a.writeUSBSnapshot(ctx, r, index, v, dest, "", job, &usbFolderCheckpoint{user, key, hint, gs(p, "resume_stamp")})
	return e
}

func (a *App) writeUSBSnapshot(ctx context.Context, r usbSnapshotReader, index usbSnapshotIndex, v usbVolume, dest string, match string, job *usbFetchJob, folder *usbFolderCheckpoint, resume ...usbPlan) (string, error) {
	// Record the digest while streaming. During recovery the same ordering and
	// length-framed names make truncated, edited or swapped versions fail closed.
	hash := sha256.New()
	var digest string
	if job != nil {
		job.mu.Lock()
		job.total = index.Bytes
		job.mu.Unlock()
	}
	var cache usbSnapshotCache
	defer cache.close()
	cacheSum := sha256.New()
	// Empty folders do not allocate a stream cache. Check the directory
	// grant separately for all automatic pulls, including empty trees.
	validGrant := func() bool {
		if folder == nil || job.auto == nil {
			return true
		}
		dir, e := v.open(usbManagerParent(dest))
		if e != nil {
			return false
		}
		defer dir.Close()
		return usbQueueDirectory(v, dir) == job.auto.Directory && a.usbQueueOwnerOK(job.auto, folder.user)
	}
	limit := dropMax
	if folder != nil {
		limit = usbPeerMax
	}
	err := a.usbNewTree(ctx, v, dest, func(w *usbTreeWriter) error {
		if folder != nil {
			if !validGrant() {
				return E("usb_changed", 409)
			}
			w.peerPull = true
			cache.key = folder.key
			if index.Bytes == 0 {
				if folder.expected != "" {
					return E("usb_checkpoint", 409)
				}
			} else if err := a.fillSnapshotBytes(ctx, &cache, r, index, v, job, usbManagerParent(dest), folder.hint, folder.expected); err != nil {
				return err
			}
		} else if len(resume) == 1 && resume[0].Resume && match == "" && index.Bytes > 0 {
			if e := a.fillSnapshotCache(ctx, &cache, resume[0], r, index, v, job); e != nil {
				return e
			}
		}
		for _, row := range index.Entries {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			hash.Write(jsonBytes([]any{row.Name, row.Directory, row.Size}))
			hash.Write([]byte{0})
			e := w.add(row.Name, row.Directory, row.Size, func() (io.ReadCloser, error) {
				if cache.file != nil {
					return io.NopCloser(io.TeeReader(io.LimitReader(cache.file, row.Size), io.MultiWriter(hash, cacheSum))), nil
				}
				f, e := r.open(ctx, row)
				if e != nil {
					return nil, e
				}
				return usbSnapshotStream{io.TeeReader(f, hash), f}, nil
			})
			if e != nil {
				return e
			}
			if job != nil && cache.file == nil {
				job.mu.Lock()
				job.received += row.Size
				job.mu.Unlock()
			}
		}
		digest = hex.EncodeToString(hash.Sum(nil))
		if cache.file != nil && hex.EncodeToString(cacheSum.Sum(nil)) != cache.digest {
			return E("usb_checkpoint", 409)
		}
		if match != "" && match != digest {
			return E("usb_changed", 409)
		}
		after, e := r.indexLimit(ctx, limit)
		if !validGrant() {
			return E("usb_changed", 409)
		}
		if e != nil || after.revision() != index.revision() || r.Peer != "" && a.svc.usbRealm() != r.Realm {
			return E("usb_changed", 409)
		}
		return nil
	})
	if folder != nil {
		job.mu.Lock()
		if job.phase == "stopping" {
			cache.keep = false
		}
		job.mu.Unlock()
	}
	if err == nil {
		cache.keep = false
	}
	return digest, err
}

func usbSnapshotName(plan usbPlan, now time.Time) string {
	return plan.Label + "-" + now.UTC().Format("20060102-150405") + "-" + randHex(4)
}
func usbSnapshotSufficient(v usbVolume, dir string, n int64) error {
	f, e := v.open(dir)
	if e != nil {
		return e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.IsDir() {
		return E("usb_changed", 409)
	}
	return dropUSBCheckSpace(f, n, v.Base != "")
}
func usbVersionOutput(ctx context.Context, v usbVolume, dir string, version usbVersion) string {
	r := usbSnapshotReader{disk: v, usbSnapshotSource: usbSnapshotSource{Volume: v.ID, Path: path.Join(dir, version.Name), Directory: true}}
	index, e := r.index(ctx)
	if e != nil || len(index.Entries) != version.Count || index.Bytes != version.Bytes {
		return ""
	}
	return index.revision()
}
