package main

import (
	"bufio"
	"context"
	"io"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Ephemeral index of current lists. A match is evidence of traffic to an
// address, not proof of the domain, egress policy or application using it.
type trafficList struct {
	series   string
	Selector string `json:"selector,omitempty"`
	Name     string `json:"name"`
	Via      string `json:"via"`
	Flows    int    `json:"flows"`
	Metered  int    `json:"metered"`
	Up       uint64 `json:"up"`
	Down     uint64 `json:"down"`
}
type trafficSources map[netip.Addr]map[*trafficList]bool
type listMeter struct {
	history  *listObservation
	rows     []*trafficList
	byPrefix map[netip.Prefix][]*trafficList
	sources  trafficSources
	size     int
	partial  bool
}

func (m *listMeter) add(name, via string, routes []string) *trafficList {
	row := &trafficList{Name: name, Via: via}
	m.rows = append(m.rows, row)
	if m.byPrefix == nil {
		m.byPrefix = map[netip.Prefix][]*trafficList{}
	}
	for _, route := range routes {
		if m.size >= 32768 {
			m.partial = true
			break
		}
		if p, e := netip.ParsePrefix(route); e == nil && listPrefix(p) {
			p = p.Masked()
			if len(m.byPrefix[p]) >= 32 {
				m.partial = true
				break
			}
			m.byPrefix[p] = append(m.byPrefix[p], row)
			m.size++
		}
	}
	return row
}
func (m *listMeter) scan(ctx context.Context, r io.Reader) M {
	limited := &io.LimitedReader{R: r, N: 4 << 20}
	scanner := bufio.NewScanner(limited)
	ambiguous := 0
	for n := 0; scanner.Scan(); n++ {
		if n >= 16384 || ctx.Err() != nil {
			m.partial = true
			break
		}
		line := scanner.Text()
		pos := strings.Index(line, " src=")
		if pos < 0 {
			continue
		}
		src, rest, ok := strings.Cut(line[pos+5:], " dst=")
		if !ok {
			continue
		}
		ip, err := netip.ParseAddr(src)
		allowed := m.sources[ip]
		if err != nil || len(allowed) == 0 {
			continue
		}
		dst, rest, _ := strings.Cut(rest, " ")
		addr, err := netip.ParseAddr(dst)
		if err != nil {
			continue
		}
		var row *trafficList
		shared := false
		for i := addr.BitLen(); i >= 0; i-- {
			for _, l := range m.byPrefix[netip.PrefixFrom(addr, i).Masked()] {
				if allowed[l] {
					if row != nil && row != l {
						shared = true
					}
					row = l
				}
			}
		}
		if shared {
			ambiguous++
			continue
		}
		if row == nil {
			continue
		}
		row.Flows++
		first, second, ok := strings.Cut(rest, " src=")
		if !ok {
			continue
		}
		a, ok1 := tupleBytes(first)
		b, ok2 := tupleBytes(second)
		if ok1 && ok2 && a <= ^uint64(0)-row.Up && b <= ^uint64(0)-row.Down {
			row.Up += a
			row.Down += b
			row.Metered++
			if m.history != nil {
				m.history.capture(row.series, line[:pos], ip, addr, first, a, b)
			}
		} else if m.history != nil {
			m.history.unmetered++
		}
	}
	if m.history != nil {
		m.history.ambiguous = ambiguous
	}
	return M{"available": true, "rows": m.rows, "ambiguous": ambiguous, "partial": m.partial || scanner.Err() != nil || limited.N <= 0}
}
func tupleBytes(s string) (uint64, bool) {
	_, v, ok := strings.Cut(s, " bytes=")
	if !ok {
		return 0, false
	}
	raw, _, _ := strings.Cut(v, " ")
	n, e := strconv.ParseUint(raw, 10, 64)
	return n, e == nil
}
func (s *Service) trafficIndex(snap, lan M, history bool) *listMeter {
	m := listMeter{sources: trafficSources{}}
	labels := map[string]string{}
	pub := map[*trafficList]bool{}
	cfg, e := s.publicConfig(snap)
	if e != nil || cfg["pending"] != nil {
		m.partial = true
	} else if gb(cfg, "enabled") {
		lists, e := s.listCatalog(snap, cfg, listScope(cfg, s.listReaders(snap)), "")
		if e != nil {
			m.partial = true
		}
		identities := map[string]string{}
		if history {
			for _, row := range nativeMaps(cfg["catalog"]) {
				if gb(row, "enabled") && gs(row, "kind") == "list" {
					name := gs(row, "name")
					identities[name] = listSeriesID(name, gs(row, "policy"), "", strList(row["entries"]))
				}
			}
		}
		for _, l := range lists {
			row := m.add(l.Name, "", l.Routes)
			row.series = identities[l.Name]
			pub[row] = true
		}
	}
	for _, p := range nativeMaps(snap["peers"]) {
		id := idOf(p)
		labels[id] = gs(p, "HostName")
		for _, raw := range strList(p["TailscaleIPs"]) {
			if ip, e := netip.ParseAddr(raw); e == nil {
				m.sources[ip] = pub
			}
		}
	}
	remote := map[string]*trafficList{}
	for _, row := range allowedToolClients(lan) {
		ip, err := netip.ParseAddr(strings.SplitN(row, " ", 2)[0])
		if err != nil {
			continue
		}
		allowed := map[*trafficList]bool{}
		chosen := chosenLists(lan, row)
		for id, keys := range gm(gm(lan, "public_lists"), row) {
			for _, key := range strList(keys) {
				if which := chosen[key]; which != "" && which != id {
					continue
				}
				ref := listRouteKey(id, key)
				if remote[ref] == nil {
					routes := strList(gm(lan, "peer_routes")[ref])
					if len(routes) == 0 {
						continue
					}
					label := labels[id]
					if label == "" {
						label = id
					}
					remote[ref] = m.add(key, label, routes)
					if history {
						remote[ref].series = listSeriesID(key, "", id, routes)
					}
				}
				allowed[remote[ref]] = true
			}
		}
		m.sources[ip] = allowed
	}
	slices.SortFunc(m.rows, func(a, b *trafficList) int {
		if a.Name == b.Name {
			return strings.Compare(a.Via, b.Via)
		}
		return strings.Compare(a.Name, b.Name)
	})
	return &m
}
func (s *Service) listTraffic(ctx context.Context, snap, lan M) M {
	return s.trafficIndex(snap, lan, false).read(ctx)
}
func (m *listMeter) read(ctx context.Context) M {
	if m.partial || len(m.rows) == 0 {
		return M{"available": !m.partial, "partial": m.partial, "rows": []M{}}
	}
	for _, path := range []string{"/proc/net/nf_conntrack", "/proc/net/ip_conntrack"} {
		if f, e := os.Open(path); e == nil {
			defer f.Close()
			bounded, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
			defer cancel()
			return m.scan(bounded, f)
		}
	}
	return M{"available": false}
}
