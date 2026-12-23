package main

import (
	"net/netip"
	"slices"
	"sort"
)

const routeFlag = "--advertise-routes="

// Linux execve counts the terminating NUL in a single argument's 32-page
// budget. Fit even a 4 KiB page kernel. Do not send successive chunks:
// every invocation would replace the complete set of advertisements.
const routeArgBytes = 32 * 4096

func routeArgFits(routes []string) bool {
	n := len(routeFlag) + 1
	for i, route := range routes {
		if i > 0 {
			n++
		}
		n += len(route)
		if n > routeArgBytes {
			return false
		}
	}
	return true
}

func routeSet(values []string) map[string]bool {
	s := make(map[string]bool, len(values))
	for _, v := range values {
		s[v] = true
	}
	return s
}

// Input prefixes are canonical public IPv4s. Look up a prefix and all
// possible ancestors without ever synthesizing a wider advertisement.
func coveringPolicy(byPrefix map[netip.Prefix]string, p netip.Prefix) (string, bool) {
	for bits := p.Bits(); bits >= 14; bits-- {
		if policy, ok := byPrefix[netip.PrefixFrom(p.Addr(), bits).Masked()]; ok {
			return policy, true
		}
	}
	return "", false
}

// Sort and discard contained ranges on a copy. For disjoint CIDRs, a query
// can only intersect the first range starting at/after it or its predecessor.
func routeOverlapCheck(routes []netip.Prefix) func(netip.Prefix) bool {
	sorted := slices.Clone(routes)
	slices.SortFunc(sorted, func(a, b netip.Prefix) int {
		if d := a.Addr().Compare(b.Addr()); d != 0 {
			return d
		}
		return a.Bits() - b.Bits()
	})
	disjoint := sorted[:0]
	for _, p := range sorted {
		if len(disjoint) == 0 || !disjoint[len(disjoint)-1].Contains(p.Addr()) {
			disjoint = append(disjoint, p)
		}
	}
	return func(p netip.Prefix) bool {
		start := p.Masked().Addr()
		i := sort.Search(len(disjoint), func(i int) bool { return !disjoint[i].Addr().Less(start) })
		return i < len(disjoint) && disjoint[i].Overlaps(p) || i > 0 && disjoint[i-1].Overlaps(p)
	}
}
