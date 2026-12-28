package main

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	listV6          = "Включите публикацию IPv6 в редакторе списка или добавьте домен либо IPv4."
	listRoutes      = "Список маршрутов не помещается в одну команду Tailscale. Уменьшите объём объявлений."
	listOverlap     = "Один адрес попадает под разные политики. Устраните пересечение списков."
	listUnavailable = "Политика списка недоступна или её параметры изменились. Проверьте подключения роутера."
	listConflict    = "Для отдельных политик списков выберите общий выход «Как настроено в роутере»."
	listFirewall    = "Не удалось безопасно применить правила списков. Проверьте политики и сетевой фильтр роутера."
	listWarning     = "Проверьте адреса и политики. Общие IP могут затронуть другие сайты."
)

// A named list is a draft until associated with a policy and explicitly enabled.
// Leave the narrow, legacy publicInputs contract unchanged for earlier clients.
func listPrefix(p netip.Prefix) bool {
	if !p.IsValid() || !p.Addr().Is4() || p.Bits() < 14 || p != p.Masked() {
		return false
	}
	for _, priv := range []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12"), netip.MustParsePrefix("192.168.0.0/16")} {
		if p.Overlaps(priv) {
			return false
		}
	}
	return !slices.ContainsFunc(lanReserved, p.Overlaps) && !slices.ContainsFunc(publicReserved, p.Overlaps) && p.Addr().IsGlobalUnicast()
}

func validListEntry(value string) bool {
	if value == "" {
		return false
	}
	if p, e := netip.ParsePrefix(value); e == nil {
		if p.String() != value || p != p.Masked() {
			return false
		}
		if p.Addr().Is4() {
			return listPrefix(p)
		}
		// A stored IPv6 prefix is not an advertisement. Apply stricter
		// checks in the catalog before the owner can explicitly enable it.
		return p.Bits() >= 24 && netip.MustParsePrefix("2000::/3").Contains(p.Addr()) && !p.Overlaps(netip.MustParsePrefix("2001:db8::/32"))
	}
	return siteDomain(value) == value && !strings.ContainsAny(value, ":/")
}

func hasLists(raw any) bool {
	rows, _ := raw.([]any)
	for _, x := range rows {
		if r, _ := x.(M); r["kind"] == "list" {
			return true
		}
	}
	return false
}

type listResolution struct {
	routes   []netip.Prefix
	byPolicy M
	answers  publicAnswers
	aaaa     publicAnswers
	missing  []string
}

// A conflict can involve a compacted network covering multiple source rows.
// Find two original entries by witness IP, using the same DNS snapshot as the
// plan. Avoid retaining provenance for every address on the successful path.
type listConflictError struct {
	cause  *Error
	rows   []M
	groups []conflictGroup
}

func (e *listConflictError) Error() string { return e.cause.Error() }
func (e *listConflictError) Unwrap() error { return e.cause }

func describeListOverlap(raw any, answers map[string][]string, witness netip.Addr, a, b string) error {
	fail := E(listOverlap, 409)
	var matches []M
	var overlap netip.Prefix
	address := witness.String()
	for i, item := range raw.([]any) {
		row := item.(M)
		policy := gs(row, "policy")
		if policy == "" {
			policy = "system"
		}
		if !gb(row, "enabled") || policy != a && policy != b || len(matches) > 0 && gs(matches[0], "policy") == policy {
			continue
		}
		for j, entry := range strList(row["entries"]) {
			p, err := netip.ParsePrefix(entry)
			if err != nil && slices.Contains(answers[entry], address) {
				p = netip.PrefixFrom(witness, 32)
			}
			if p.Contains(witness) {
				if p.Bits() > overlap.Bits() {
					overlap = p
				}
				matches = append(matches, M{"row": i, "entry": j, "policy": policy})
				if len(matches) == 2 {
					if overlap.Bits() < 32 {
						address = overlap.String()
					}
					for _, m := range matches {
						m["address"] = address
					}
					return &listConflictError{fail, matches, listConflicts(raw, answers)}
				}
				break
			}
		}
	}
	return fail
}

// A query is shared by every list containing the name. Never infer all
// subdomains from an A record or expand an address to a wider prefix.
func resolveLists(ctx context.Context, raw any, lookup routeLookup, refresh bool) (listResolution, error) {
	r := listResolution{byPolicy: M{}, answers: publicAnswers{}}
	entries, err := catalogProjection(raw)
	if err != nil {
		return r, err
	}
	names := make([]string, 0, len(entries))
	for _, v := range entries {
		if !strings.Contains(v, "/") {
			names = append(names, v)
		}
	}
	type reply struct {
		ip  []netip.Addr
		v6  []netip.Addr
		err error
	}
	aaaa := aaaaNames(raw)
	if len(aaaa) > 0 {
		r.aaaa = publicAnswers{}
	}
	results := make([]reply, len(names))
	// Do not retain an unbounded product of names and DNS answer sets on
	// an embedded device. A cancelled batch never reaches the apply path.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var answerBytes atomic.Int64
	var wg sync.WaitGroup
	jobs := make(chan int, len(names))
	for i := range names {
		jobs <- i
	}
	close(jobs)
	for range min(8, len(names)) {
		wg.Go(func() {
			for i := range jobs {
				if ctx.Err() != nil {
					return
				}
				ips, e := lookup(ctx, "ip4", names[i]+".")
				// netip.Addr holds two words of address data and a zone pointer.
				if len(ips) > 64 || answerBytes.Add(int64(len(ips))*24) > 2<<20 {
					cancel()
					return
				}
				var v6 []netip.Addr
				if aaaa[names[i]] {
					addrs, err := lookup(ctx, "ip6", names[i]+".")
					if len(addrs) > 64 || answerBytes.Add(int64(len(addrs))*24) > 2<<20 {
						cancel()
						return
					}
					if err == nil {
						v6 = addrs
					}
				}
				results[i] = reply{ip: ips, v6: v6, err: e}
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return r, E(publicDNS, 409)
	}
	for i, name := range names {
		a := results[i]
		for _, ip := range a.v6 {
			if ip.Zone() != "" || !publicV6Prefix(netip.PrefixFrom(ip, 128)) {
				return r, E(publicDNS, 409)
			}
			r.aaaa[name] = append(r.aaaa[name], ip.String())
		}
		r.answers[name] = nil
		if a.err != nil || len(a.ip) == 0 {
			if len(a.v6) == 0 {
				r.missing = append(r.missing, name)
			}
			continue
		}
		for _, ip := range a.ip {
			if !publicPrefix(netip.PrefixFrom(ip.Unmap(), 32)) {
				return r, E(publicDNS, 409)
			}
			r.answers[name] = append(r.answers[name], ip.Unmap().String())
		}
	}
	type target struct {
		prefix netip.Prefix
		policy string
	}
	pool := map[netip.Prefix]string{}
	for _, x := range raw.([]any) {
		row := x.(M)
		if !gb(row, "enabled") {
			continue
		}
		policy := gs(row, "policy")
		if policy == "" {
			policy = "system"
		}
		var adjacent map[netip.Prefix]bool
		if gb(row, "compact") {
			adjacent = map[netip.Prefix]bool{}
		}
		anyValid := false
		for _, entry := range strList(row["entries"]) {
			if strings.Contains(entry, ":") {
				if gb(row, "ipv6") {
					// Static IPv6 stays out of the IPv4 compactor and policy marks.
					pool[netip.MustParsePrefix(entry)] = "system"
					anyValid = true
				}
				continue
			}
			var ips []netip.Prefix
			if p, e := netip.ParsePrefix(entry); e == nil {
				ips = []netip.Prefix{p}
			} else {
				if gb(row, "aaaa") {
					for _, ip := range r.aaaa[entry] {
						pool[netip.PrefixFrom(netip.MustParseAddr(ip), 128)] = "system"
						anyValid = true
					}
				}
				for _, ip := range r.answers[entry] {
					ips = append(ips, netip.PrefixFrom(netip.MustParseAddr(ip), 32))
				}
			}
			for _, p := range ips {
				if adjacent != nil {
					adjacent[p] = true
					anyValid = true
					continue
				}
				if prior, ok := pool[p]; ok && prior != policy {
					return r, describeListOverlap(raw, r.answers, p.Addr(), prior, policy)
				}
				pool[p] = policy
				anyValid = true
			}
		}
		if adjacent != nil {
			compactIPv4(adjacent)
			for p := range adjacent {
				if prior, ok := pool[p]; ok && prior != policy {
					return r, describeListOverlap(raw, r.answers, p.Addr(), prior, policy)
				}
				pool[p] = policy
			}
		}
		if !refresh && !anyValid {
			return r, E(publicDNS, 409)
		}
	}
	var sorted []target
	for p, pol := range pool {
		sorted = append(sorted, target{p, pol})
	}
	slices.SortFunc(sorted, func(a, b target) int {
		if a.prefix.Bits() != b.prefix.Bits() {
			return a.prefix.Bits() - b.prefix.Bits()
		}
		return a.prefix.Addr().Compare(b.prefix.Addr())
	})
	// Shortest masks first. Only parents of the current prefix can cover it.
	// Avoid scanning thousands of unrelated hosts for each DNS answer.
	kept := make(map[netip.Prefix]string)
	bytesLeft := routeArgBytes - len(routeFlag)
	for _, t := range sorted {
		if owner, ok := coveringPolicy(kept, t.prefix); ok {
			if owner != t.policy {
				return r, describeListOverlap(raw, r.answers, t.prefix.Addr(), owner, t.policy)
			}
			continue
		}
		// Each CIDR costs one separator (the last costs the trailing NUL).
		// Remaining prefixes can no longer absorb these shorter networks.
		cidr := t.prefix.String()
		bytesLeft -= len(cidr) + 1
		if bytesLeft < 0 {
			return listResolution{}, E(listRoutes, 409)
		}
		kept[t.prefix] = t.policy
		r.routes = append(r.routes, t.prefix)
		if t.policy != "system" {
			routes, _ := r.byPolicy[t.policy].([]string)
			r.byPolicy[t.policy] = append(routes, cidr)
		}
	}
	return r, nil
}

// Only combine two complete sibling prefixes within the same list.
// Never bridge holes, list boundaries or excluded address space.
func compactIPv4(set map[netip.Prefix]bool) {
	var levels [33][]netip.Prefix
	for p := range set {
		if p.Addr().Is4() && p.Bits() > 14 {
			levels[p.Bits()] = append(levels[p.Bits()], p)
		}
	}
	for b := 32; b > 14; b-- {
		for _, p := range levels[b] {
			if !set[p] {
				continue
			}
			raw := p.Addr().As4()
			raw[(b-1)/8] ^= 1 << (7 - (b-1)%8)
			sibling := netip.PrefixFrom(netip.AddrFrom4(raw), b)
			if !set[sibling] {
				continue
			}
			parent := netip.PrefixFrom(p.Addr(), b-1).Masked()
			if !listPrefix(parent) {
				continue
			}
			delete(set, p)
			delete(set, sibling)
			if !set[parent] {
				set[parent] = true
				levels[b-1] = append(levels[b-1], parent)
			}
		}
	}
}

// Export the same exact union to list consumers, without merging
// different lists or expanding a child to an entire owned parent.
func compactListRoutes(routes []string) []string {
	set := map[netip.Prefix]bool{}
	for _, v := range routes {
		p, err := netip.ParsePrefix(v)
		if err != nil || !listPrefix(p) {
			return routes
		}
		set[p] = true
	}
	compactIPv4(set)
	out := make([]string, 0, len(set))
	for p := range set {
		covered := false
		for i := p.Bits() - 1; i >= 14; i-- {
			if set[netip.PrefixFrom(p.Addr(), i).Masked()] {
				covered = true
				break
			}
		}
		if !covered {
			out = append(out, p.String())
		}
	}
	slices.Sort(out)
	return out
}

func (r listResolution) bind(record, preview M) {
	after := gm(record, "route_after")
	if len(r.byPolicy) > 0 {
		after["policies"] = r.byPolicy
	}
	if len(r.missing) > 0 {
		after["missing"] = r.missing
	}
	if preview != nil {
		preview["message"] = listWarning
		if len(r.missing) > 0 {
			preview["changes"] = append(preview["changes"].([]M), M{"name": "Без ответа DNS", "before": []string{}, "after": r.missing})
		}
	}
}
