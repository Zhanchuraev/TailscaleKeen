package main

import (
	"crypto/sha256"
	"encoding/hex"
	"go/version"
	"net/http"
	"path"
	"runtime"
	"strings"
	"time"
)

type publicArchiveRequest struct {
	mode, root, revision, mask string
	partial                    bool
}

// A picker URL contains one relative root, a snapshot ID and a bounded bitset.
// Clients cannot send absolute paths or trigger multiple independent scans.
func parseArchiveRequest(child string, r *http.Request) (string, publicArchiveRequest, bool) {
	var req publicArchiveRequest
	fail := func() (string, publicArchiveRequest, bool) { return "", req, false }
	mode, rest, sub := strings.Cut(child, "/")
	switch mode {
	case "zip", "browse":
		if sub && rest == "" {
			return fail()
		}
		req.root = rest
	case "pick":
		var ok bool
		req.root, rest, ok = strings.Cut(rest, "/")
		if !ok || req.root == "" {
			return fail()
		}
		if req.root == "-" {
			req.root = ""
		}
		req.revision, req.mask, ok = strings.Cut(rest, "/")
		if !ok || len(req.revision) != 64 || len(req.mask) == 0 || len(req.mask) > publicZipLimit/4 || len(req.mask)%2 != 0 {
			return fail()
		}
		for _, x := range []string{req.revision, req.mask} {
			if _, e := hex.DecodeString(x); e != nil || strings.ToLower(x) != x {
				return fail()
			}
		}
	default:
		return child, req, true
	}
	req.mode = mode
	if len(r.Header.Values("Range"))+len(r.Header.Values("If-Range")) != 0 {
		tag, offset := suffixRange(r)
		if mode == "browse" || tag == "" || offset <= 0 {
			return fail()
		}
		req.partial = true
	}
	if req.root == "" {
		return "", req, true
	}
	// parseLinkChild applies the ordinary one-segment Base64 and USB policy.
	return "0/" + req.root, req, true
}

func (a *publicZipPlan) revision() string {
	h := sha256.New()
	for _, entry := range a.entries {
		// Fixed-width stamp covers path, mount, mode, inode, size, mtime and ctime.
		h.Write([]byte(entry.stamp))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (a *publicZipPlan) selectEntries(mask string) bool {
	bits, err := hex.DecodeString(mask)
	n := len(a.entries)
	if err != nil || n <= 1 || len(bits) != (n+7)/8 || bits[0]&1 != 0 ||
		(n%8 != 0 && bits[len(bits)-1]>>(n%8) != 0) {
		return false
	}
	// Parents precede children in sorted path order. Only walk direct-parent
	// relationships, including when names share prefixes ("abc" and "abc-2").
	dirs := make(map[string]bool)
	out := a.entries[:1]
	a.total = 0
	for i, entry := range a.entries[1:] {
		id := i + 1
		if bits[id/8]&(1<<(id%8)) == 0 && !dirs[path.Dir(entry.file)] {
			continue
		}
		if entry.dir {
			dirs[entry.file] = true
		} else {
			a.total += entry.size
		}
		out = append(out, entry)
	}
	a.entries = out
	return len(out) > 1
}

// Encoded size of archive/zip Store with data descriptors, no comments, and
// the optional UT timestamp. Go 1.27 writes only the necessary ZIP64 fields.
// Keep the boundary test against the stdlib when updating the pinned toolchain.
func (a *publicZipPlan) zipSize(base string) int64 {
	const max32 = 1<<32 - 1
	var offset, central int64
	compact := version.Compare(runtime.Version(), "go1.27") >= 0
	for _, e := range a.entries {
		name := int64(len(e.file) - len(base))
		if !time.Unix(e.modified, 0).UTC().IsZero() {
			name += 9
		}
		payload := e.size
		if e.dir {
			name++
			payload = 0
		}
		central += 46 + name
		if offset >= max32 || payload >= max32 {
			if compact {
				central += 4
				if payload >= max32 {
					central += 16
				}
				if offset >= max32 {
					central += 8
				}
			} else {
				central += 28
			}
		}
		offset += 30 + name + payload
		if !e.dir {
			offset += 16
			if payload > max32 || (!compact && payload == max32) {
				offset += 8
			}
		}
	}
	total := offset + central + 22
	if offset >= max32 || central >= max32 || len(a.entries) >= 65535 {
		total += 76
	}
	return total
}

// Replay the prefix locally to reconstruct checksums and the central directory.
// No temporary files and no discarded bytes in quota, traffic or speed counters.
type publicZipSuffix struct {
	out  *linkWriter
	skip int64
}

func (w *publicZipSuffix) Write(p []byte) (int, error) {
	n := min(w.skip, int64(len(p)))
	w.skip -= n
	if int(n) == len(p) {
		return int(n), nil
	}
	written, err := w.out.Write(p[n:])
	return int(n) + written, err
}
