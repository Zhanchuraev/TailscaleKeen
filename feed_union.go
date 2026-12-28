package main

import (
	"context"
	"encoding/json"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type feedSource struct {
	URL    string `json:"url"`
	Format string `json:"format,omitempty"`
	Group  string `json:"group,omitempty"`
}
type feedVersion struct {
	Changed int64    `json:"changed"`
	Entries []string `json:"entries"`
}

func (f routeFeed) parts() []feedSource {
	return append([]feedSource{{f.URL, f.Format, f.Group}}, f.Extra...)
}
func (f routeFeed) validParts() bool {
	if len(f.Extra)+len(f.Exclude) == 0 {
		return true
	}
	if f.Kind != "url" || len(f.Extra) > 3 || len(f.Exclude) > 128 {
		return false
	}
	seen := map[feedSource]bool{}
	for _, p := range f.parts() {
		src := routeFeed{Kind: "url", Names: f.Names, URL: p.URL, Format: p.Format, Group: p.Group}
		if seen[p] || !src.valid("") {
			return false
		}
		seen[p] = true
	}
	if len(f.Exclude) > 0 {
		_, e := parseRouteText([]byte(strings.Join(f.Exclude, "\n")))
		if e != nil {
			return false
		}
		for _, v := range f.Exclude {
			if strings.TrimSpace(v) == "" || strings.ContainsAny(v, "\r\n#") {
				return false
			}
		}
	}
	return true
}

// Split only around explicit holes. Both halves remain within the original CIDR.
func exceptPrefix(p netip.Prefix, cut []netip.Prefix, add func(string) error) error {
	for _, c := range cut {
		if !p.Overlaps(c) {
			continue
		}
		if c.Bits() <= p.Bits() {
			return nil
		}
		a := p.Addr()
		bit := p.Bits()
		if err := exceptPrefix(netip.PrefixFrom(a, bit+1), cut, add); err != nil {
			return err
		}
		b := a.AsSlice()
		b[bit/8] |= 128 >> uint(bit%8)
		a, _ = netip.AddrFromSlice(b)
		return exceptPrefix(netip.PrefixFrom(a, bit+1), cut, add)
	}
	return add(p.String())
}

func mergeRouteValues(inputs [][]string, exclude []string) ([]string, error) {
	var cuts []netip.Prefix
	names := map[string]bool{}
	if len(exclude) > 0 {
		skip, err := parseRouteText([]byte(strings.Join(exclude, "\n")))
		if err != nil {
			return nil, err
		}
		for _, v := range skip {
			if p, e := netip.ParsePrefix(v); e == nil {
				cuts = append(cuts, p)
			} else {
				names[v] = true
			}
		}
	}
	seen := map[string]bool{}
	var out []string
	size := 0
	add := func(v string) error {
		if seen[v] {
			return nil
		}
		size += len(v) + 3
		if size > catalogBytes || !validListEntry(v) {
			return E(routeSyncBudget)
		}
		seen[v] = true
		out = append(out, v)
		return nil
	}
	for _, values := range inputs {
		for _, v := range values {
			if seen[v] {
				continue
			}
			if p, e := netip.ParsePrefix(v); e == nil {
				if err := exceptPrefix(p, cuts, add); err != nil {
					return nil, err
				}
				continue
			}
			drop, broader := false, false
			for name := range names {
				if v == name || strings.HasSuffix(v, "."+name) {
					drop = true
					break
				}
				if strings.HasSuffix(name, "."+v) {
					broader = true
				}
			}
			if drop {
				continue
			}
			if broader {
				return nil, E("Исключение входит в родительский домен списка. Уточните домен или исключите его целиком.")
			}
			if err := add(v); err != nil {
				return nil, err
			}
		}
	}
	if len(out) == 0 {
		return nil, E(routeSyncInvalid)
	}
	return out, nil
}
func collectFeeds(ctx context.Context, f routeFeed, load func(context.Context, routeFeed) ([]routeCopy, error)) ([]routeCopy, error) {
	if len(f.Extra)+len(f.Exclude) == 0 {
		return load(ctx, f)
	}
	if !f.valid("") {
		return nil, E(routeSyncInvalid)
	}
	var sets [][]string
	for _, p := range f.parts() {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		row, e := load(ctx, routeFeed{Kind: "url", Names: f.Names, URL: p.URL, Format: p.Format, Group: p.Group})
		if e != nil {
			return nil, e
		}
		if len(row) != 1 || len(row[0].Entries) == 0 {
			return nil, E(routeFeedFailed)
		}
		sets = append(sets, row[0].Entries)
	}
	entries, err := mergeRouteValues(sets, f.Exclude)
	if err != nil {
		return nil, err
	}
	return []routeCopy{{f.Names[0], entries}}, nil
}

func (d routeDraft) historyValid() bool {
	if len(d.History) > 3 || len(d.History) > 0 && d.Spec.Kind != "url" {
		return false
	}
	for _, h := range d.History {
		if h.Changed < 1 || !validCopies([]routeCopy{{d.Spec.Names[0], h.Entries}}, d.Spec.Names) {
			return false
		}
	}
	return true
}
func (b routeBook) remember(key string, d routeDraft) {
	old := b.Drafts[key]
	if d.Spec.Kind == "url" && len(old.Lists) == 1 {
		d.History = old.History
		if old.Changed > 0 && !slices.Equal(old.Lists[0].Entries, d.Lists[0].Entries) {
			d.History = append([]feedVersion{{old.Changed, old.Lists[0].Entries}}, d.History[:min(2, len(d.History))]...)
		}
	}
	b.Drafts[key] = d
	// Evict the oldest historical copy across all feeds before refusing a
	// current update. Never evict another feed's current settings or entries.
	if size := len(jsonBytes(b)); size > 1<<20 {
		for size > 1<<20 {
			oldest := ""
			var stamp int64
			for id, v := range b.Drafts {
				if n := len(v.History); n > 0 {
					at := v.History[n-1].Changed
					if oldest == "" || at < stamp || at == stamp && id < oldest {
						oldest = id
						stamp = at
					}
				}
			}
			if oldest == "" {
				break
			}
			v := b.Drafts[oldest]
			n := len(v.History) - 1
			size -= len(jsonBytes(v.History[n]))
			v.History = v.History[:n]
			b.Drafts[oldest] = v
		}
	}
}

// Restoring a draft always unbinds it and stops scheduled downloads.
func (b routeBook) restoreFeed(key string, stamp string) error {
	d, ok := b.Drafts[key]
	if ok && d.Spec.Kind == "url" {
		for i, v := range d.History {
			if strconv.Itoa(i) != stamp {
				continue
			}
			d.Spec.Hours = 0
			b.remember(key, routeDraft{Spec: d.Spec, Lists: []routeCopy{{d.Spec.Names[0], v.Entries}}, Changed: time.Now().Unix()})
			return nil
		}
	}
	return E(publicStale, 409)
}

// Keep at most three immutable, previously applied catalogs in RAM, in the
// current network only. No extra copy on flash. An explicit editor review
// and the normal revision check are required to reuse any previous version.
type catalogUndo struct {
	mu       sync.Mutex
	realm    string
	versions []M
}

func (u *catalogUndo) retain(realm string, old, next any) {
	if realm == "" || netEqual(old, next) {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.realm != realm {
		u.realm = realm
		u.versions = nil
	}
	if old == nil {
		return
	}
	encoded := jsonBytes(old)
	if len(encoded) > catalogBytes {
		return
	}
	var rows []any
	if json.Unmarshal(encoded, &rows) != nil || len(rows) == 0 {
		return
	}
	if _, err := catalogProjection(rows); err != nil {
		return
	}
	u.versions = append([]M{{"changed": time.Now().Unix(), "catalog": rows}}, u.versions[:min(2, len(u.versions))]...)
}
func (u *catalogUndo) get(realm string) []M {
	u.mu.Lock()
	defer u.mu.Unlock()
	if realm == "" || u.realm != realm {
		return []M{}
	}
	return append([]M{}, u.versions...)
}
