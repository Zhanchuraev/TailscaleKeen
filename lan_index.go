package main

import (
	"net/netip"
	"slices"
)

// Count each saved CIDR, including repeats across different lists or
// subscriptions. A compact remote catalog can expand into many /32 grants.
const lanPeerRouteBytes = 512 << 10

type lanPeerBudget int

func (b *lanPeerBudget) charge(route string) bool {
	*b += lanPeerBudget(len(route) + 3) // quotes and comma
	return *b <= lanPeerRouteBytes
}

type lanOwnedPrefix struct {
	prefix        netip.Prefix
	foreignParent bool
}

// Primary routes are canonical IPv4 CIDRs. In prefix order every child
// follows its parent, so unrelated /32s never require a pairwise scan.
// Keep ambiguous and locally excluded announcements in conflict detection,
// even though they cannot grant access themselves.
func lanOwnedRoutes(owners map[netip.Prefix]string, excluded []netip.Prefix) map[string][]lanOwnedPrefix {
	prefixes := make([]netip.Prefix, 0, len(owners))
	for p := range owners {
		prefixes = append(prefixes, p)
	}
	slices.SortFunc(prefixes, netip.Prefix.Compare)
	foreignParent := make([]bool, len(prefixes))
	local := routeOverlapCheck(excluded)
	byPeer := map[string][]lanOwnedPrefix{}
	for i, p := range prefixes {
		id := owners[p]
		foreignChild := false
		for j := i + 1; j < len(prefixes) && p.Contains(prefixes[j].Addr()); j++ {
			if owners[prefixes[j]] != id {
				foreignParent[j] = true
				foreignChild = true
			}
		}
		if id != "" && !foreignChild && !local(p) {
			byPeer[id] = append(byPeer[id], lanOwnedPrefix{p, foreignParent[i]})
		}
	}
	return byPeer
}

// Per-device manual grants are normalized and disjoint by lanNormalize.
// An exact match is allowed; a different, overlapping grant is not.
func lanManualConflict(manual []string) func(netip.Prefix) bool {
	fixed := make([]netip.Prefix, 0, len(manual))
	exact := make(map[netip.Prefix]bool, len(manual))
	for _, s := range manual {
		if p, e := netPrefix(s); e == nil {
			fixed = append(fixed, p)
			exact[p] = true
		}
	}
	overlaps := routeOverlapCheck(fixed)
	return func(p netip.Prefix) bool { return !exact[p] && overlaps(p) }
}
