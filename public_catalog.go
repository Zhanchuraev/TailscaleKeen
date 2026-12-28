package main

import (
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A catalogue contains inactive as well as active lists. Only its validated
// projection can be used as input to the existing publication transaction.
const (
	catalogBytes   = 512 << 10
	catalogInvalid = "Проверьте названия списков, адреса и повторы."
	catalogLimit   = "Каталог занимает больше 512 КиБ. Уменьшите объём списков."
)

func catalogProjection(raw any) ([]string, error) {
	rows, ok := raw.([]any)
	if !ok || rows == nil {
		return nil, E(catalogInvalid)
	}
	// Measure the same compact UTF-8 JSON the browser sends, including
	// disabled entries. Never derive advertising capacity from the row count.
	if len(jsonBytes(rows)) > catalogBytes {
		return nil, E(catalogLimit)
	}
	index := map[string]bool{}
	seen := map[string]bool{}
	active := []string{}
	for _, item := range rows {
		row, ok := item.(M)
		name, named := row["name"].(string)
		on, toggled := row["enabled"].(bool)
		entries, listed := netStrings(row["entries"])
		fields := 4
		if row["kind"] == "list" {
			fields = 5
			if x, present := row["aaaa"]; present {
				if x != true {
					return nil, E(catalogInvalid)
				}
				fields++
			}
			if x, present := row["ipv6"]; present {
				if x != true {
					return nil, E(catalogInvalid)
				}
				fields++
			}
			if x, present := row["compact"]; present {
				if x != true {
					return nil, E(catalogInvalid)
				}
				fields++
			}
		}
		if !ok || len(row) != fields || !named || !toggled || !listed || len(entries) == 0 ||
			strings.TrimSpace(name) != name || utf8.RuneCountInString(name) > 64 ||
			strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
			return nil, E(catalogInvalid)
		}
		key := ""
		switch row["kind"] {
		case "ipv4":
			if len(entries) != 1 {
				return nil, E(catalogInvalid)
			}
			p, e := netip.ParsePrefix(entries[0])
			if e != nil || !publicPrefix(p) || p.String() != entries[0] {
				return nil, E(catalogInvalid)
			}
			key = "ip:" + entries[0]
		case "list":
			policy, hasPolicy := row["policy"].(string)
			if name == "" || !hasPolicy || (on && policy == "") || policy != "" && policy != "system" && (!strings.HasPrefix(policy, "policy:") || !exitPolicyName.MatchString(strings.TrimPrefix(policy, "policy:"))) {
				return nil, E(catalogInvalid)
			}
			key = "dns:" + strings.ToLower(name)
			unique := map[string]bool{}
			ipv4, ipv6, domain := false, false, false
			for _, value := range entries {
				if unique[value] || !validListEntry(value) {
					return nil, E(catalogInvalid)
				}
				unique[value] = true
				domain = domain || !strings.Contains(value, "/")
				if !strings.Contains(value, ":") {
					ipv4 = true
				} else if gb(row, "ipv6") {
					p, e := netip.ParsePrefix(value)
					if e != nil || !publicV6Prefix(p) {
						return nil, E(ipv6Policy)
					}
					ipv6 = true
				}
			}
			if gb(row, "ipv6") && (!ipv6 || policy != "" && policy != "system") {
				return nil, E(ipv6Policy)
			}
			if gb(row, "aaaa") && (!domain || policy != "" && policy != "system") {
				return nil, E(aaaaPolicy)
			}
			if on && !ipv4 && !ipv6 {
				return nil, E(listV6)
			}
		case "dns":
			if name == "" {
				return nil, E(catalogInvalid)
			}
			unique := map[string]bool{}
			for _, host := range entries {
				if host == "" || siteDomain(host) != host || unique[host] {
					return nil, E(catalogInvalid)
				}
				unique[host] = true
			}
			key = "dns:" + strings.ToLower(name)
		default:
			return nil, E(catalogInvalid)
		}
		if seen[key] {
			return nil, E(catalogInvalid)
		}
		seen[key] = true
		if on {
			for _, v := range entries {
				if strings.Contains(v, ":") && !gb(row, "ipv6") {
					continue
				}
				if !index[v] {
					index[v] = true
					active = append(active, v)
				}

			}
		}
	}
	return active, nil
}

func catalogEntries(payload M) ([]string, error) {
	raw, exists := payload["catalog"]
	if !exists {
		return publicInputs(payload["entries"])
	}
	values, err := catalogProjection(raw)
	if err != nil {
		return nil, err
	}
	supplied, ok := netStrings(payload["entries"])
	if !ok || !slices.Equal(supplied, values) || payload["enabled"] != (len(values) > 0) {
		return nil, E(catalogInvalid)
	}
	return values, nil
}

// Names and counts are sufficient for the review. The previous and next
// effective inputs and exact advertisements are shown separately.
func catalogLabels(raw any) []string {
	labels := []string{}
	rows, _ := raw.([]any)
	for _, x := range rows {
		r := x.(M)
		v := strList(r["entries"])
		label := gs(r, "name")
		if r["kind"] == "ipv4" {
			label = strings.TrimSpace(v[0] + " " + label)
		} else {
			label += " (" + strconv.Itoa(len(v)) + ")"
		}
		if id := gs(r, "policy"); id != "" {
			label += " → " + id
		}
		if gb(r, "ipv6") {
			label += " · IPv6"
		}
		if gb(r, "aaaa") {
			label += " · AAAA"
		}
		if gb(r, "enabled") {
			label = "✓ " + label
		} else {
			label = "– " + label
		}
		labels = append(labels, label)
	}
	return labels
}
