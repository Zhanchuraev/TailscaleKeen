package main

import (
	"net/netip"
	"slices"
	"strings"
)

// Positions in the ordered active input projection. The browser has the
// draft and can link every occurrence of each original name to the editor.
// This avoids sending a quadratic set of pairs when many lists share an IP.
type conflictGroup struct {
	Address string `json:"address"`
	Values  []int  `json:"values"`
}

func listConflicts(raw any, answers publicAnswers) []conflictGroup {
	type source struct {
		index  int
		policy string
		mixed  bool
	}
	refs := map[string]*source{}
	for _, v := range raw.([]any) {
		row := v.(M)
		if !gb(row, "enabled") {
			continue
		}
		policy := gs(row, "policy")
		if policy == "" {
			policy = "system"
		}
		for _, entry := range strList(row["entries"]) {
			if strings.Contains(entry, ":") && !gb(row, "ipv6") {
				continue
			}
			if ref := refs[entry]; ref != nil {
				ref.mixed = ref.mixed || ref.policy != policy
			} else {
				refs[entry] = &source{index: len(refs), policy: policy}
			}
		}
	}
	at := map[netip.Prefix][]*source{}
	for value, ref := range refs {
		if p, err := netip.ParsePrefix(value); err == nil {
			if p.Addr().Is4() {
				at[p] = append(at[p], ref)
			}
		} else {
			for _, ip := range answers[value] {
				p := netip.PrefixFrom(netip.MustParseAddr(ip), 32)
				if a := at[p]; len(a) == 0 || a[len(a)-1] != ref {
					at[p] = append(a, ref)
				}
			}
		}
	}
	groups := []conflictGroup{}
	for p, row := range at {
		var values []int
		conflict := false
		for bits := p.Bits(); bits >= 14; bits-- {
			q := netip.PrefixFrom(p.Addr(), bits).Masked()
			for _, v := range at[q] {
				conflict = conflict || v.mixed || v.policy != row[0].policy
				values = append(values, v.index)
			}
		}
		if !conflict {
			continue
		}
		target := p.String()
		if p.Bits() == 32 {
			target = p.Addr().String()
		}
		slices.Sort(values)
		groups = append(groups, conflictGroup{target, values})
	}
	slices.SortFunc(groups, func(a, b conflictGroup) int { return strings.Compare(a.Address, b.Address) })
	return groups
}
