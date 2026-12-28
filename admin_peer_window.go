package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
)

// During the window the underlying policy is left intact apart from one
// additive host grant. The marker prevents a temporary rule from being
// reapplied as a permanent one from the manual editor or a previous backup.
const adminPeerMarker = "// TailscaleKeen device window v1 "

var errPeerClock = errors.New("Проверьте время на роутере, сервере и устройстве. Для задания нужен работающий планировщик и расхождение часов до минуты.")
var errPeerWindow = errors.New("Выберите два разных подтверждённых устройства и один порт TCP или UDP. Нужны сохранённые правила с ограничением доступа без активного временного разрешения.")

type adminPeerPair struct {
	From     string   `json:"from"`
	To       string   `json:"to"`
	FromIPs  []string `json:"fromIPs"`
	ToIPs    []string `json:"toIPs"`
	Protocol string   `json:"protocol"`
	Port     int      `json:"port"`
}

func (s *adminCareAlert) heartbeat(t time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.beat = t
}

func (s *adminCareAlert) running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	age := time.Since(s.beat)
	return !s.beat.IsZero() && age >= 0 && age <= time.Minute
}

func windowTimeOK(now, other time.Time) bool {
	return !other.Before(now.Add(-time.Minute)) && !other.After(now.Add(time.Minute))
}

func (p adminPeerPair) grant() (adminRoomGrant, error) {
	if !adminNumericID(p.From) || !adminNumericID(p.To) || p.From == p.To || p.Port < 1 || p.Port > 65535 || p.Protocol != "tcp" && p.Protocol != "udp" {
		return adminRoomGrant{}, errPeerWindow
	}
	var grant adminRoomGrant
	seen := map[string]bool{}
	for i, ips := range [][]string{p.FromIPs, p.ToIPs} {
		if len(ips) < 1 || len(ips) > 2 || !slices.IsSorted(ips) {
			return adminRoomGrant{}, errPeerWindow
		}
		var selectors []string
		for _, s := range ips {
			ip, err := netip.ParseAddr(s)
			if err != nil || !ip.IsGlobalUnicast() || ip.Zone() != "" || ip.Is4In6() || ip.String() != s || seen[s] {
				return adminRoomGrant{}, errPeerWindow
			}
			seen[s] = true
			selectors = append(selectors, netip.PrefixFrom(ip, ip.BitLen()).String())
		}
		if i == 0 {
			grant.Src = selectors
		} else {
			grant.Dst = selectors
		}
	}
	grant.IP = []string{p.Protocol + ":" + strconv.Itoa(p.Port)}
	return grant, nil
}

// Verify again at the actual scheduled write, independently of browser state.
// Never let stale addresses or node IDs select replacements.
func (a *adminAPI) verifyWindowPair(p *adminPeerPair) error {
	if _, err := p.grant(); err != nil {
		return err
	}
	targets := map[string][]string{p.From: p.FromIPs, p.To: p.ToIPs}
	seen := map[string]bool{}
	err := a.pages(false, func(page adminPage) error {
		if page.Nodes == nil {
			return errRoomRoster
		}
		for _, n := range page.Nodes {
			if want, ok := targets[n.ID]; ok {
				ips := slices.Clone(n.Addresses)
				slices.Sort(ips)
				if seen[n.ID] || n.Approved == nil || !*n.Approved || n.Expired || !slices.Equal(ips, want) {
					return errRoomRoster
				}
				seen[n.ID] = true
			} else {
				for _, ip := range n.Addresses {
					if slices.Contains(p.FromIPs, ip) || slices.Contains(p.ToIPs, ip) {
						return errRoomRoster
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(seen) != 2 {
		return errRoomRoster
	}
	return nil
}

func addPeerWindow(text string, p *adminPeerPair) (string, string, error) {
	grant, err := p.grant()
	if err != nil || strings.Contains(text, adminPeerMarker) {
		return "", "", errPeerWindow
	}
	plan, err := readAdminRooms(text)
	if err != nil {
		return "", "", err
	}
	if plan != nil {
		source, target := -1, -1
		for _, peer := range plan.Peers {
			if peer.ID == p.From && slices.Equal(peer.IPs, p.FromIPs) {
				source = peer.Room
			}
			if peer.ID == p.To && slices.Equal(peer.IPs, p.ToIPs) {
				target = peer.Room
			}
		}
		if source < 0 || target < 0 || source == target || slices.Contains(plan.Allow[source], target) {
			return "", "", errPeerWindow
		}
		// A transient exception does not belong to the permanent group matrix.
		// Restore the original marker and byte-exact policy at the end.
		text = strings.TrimPrefix(text, adminRoomHeader)
		_, text, _ = strings.Cut(text, "\n")
	}
	if strings.TrimSpace(text) == "" {
		return "", "", errPeerWindow
	}
	body, err := injectHostGrant(text, grant)
	if err != nil {
		return "", "", err
	}
	name := "ID " + p.From + " (" + strings.Join(p.FromIPs, ", ") + ") → ID " + p.To + " (" + strings.Join(p.ToIPs, ", ") + ") · " + grant.IP[0]
	return adminPeerMarker + name + "\n" + body, name, nil
}

// Find the exact byte offset in a length-preserving copy stripped of HuJSON
// comments and trailing commas. Insert in the ORIGINAL to leave other fields,
// comments, rule order and formatting intact. Never narrow implicit allow-all.
func injectHostGrant(text string, grant adminRoomGrant) (string, error) {
	clean, err := careJSON(text)
	if err != nil || !json.Valid(clean) {
		return "", errPeerWindow
	}
	decoder := json.NewDecoder(bytes.NewReader(clean))
	first, _ := decoder.Token()
	if first != json.Delim('{') {
		return "", errPeerWindow
	}
	root := int(decoder.InputOffset())
	seen := map[string]bool{}
	pos := 0
	comma := ""
	for decoder.More() {
		key, err := decoder.Token()
		k, ok := key.(string)
		name := strings.ToLower(k)
		var raw json.RawMessage
		if err != nil || !ok || seen[name] || decoder.Decode(&raw) != nil {
			return "", errPeerWindow
		}
		seen[name] = true
		if name != "acls" && name != "grants" {
			continue
		}
		var rules []struct{ Src, Dst, IP []string }
		if k != name || json.Unmarshal(raw, &rules) != nil || rules == nil {
			return "", errPeerWindow
		}
		for _, r := range rules {
			if slices.Contains(r.Src, "*") && (slices.Contains(r.Dst, "*:*") || slices.Contains(r.Dst, "*") && slices.Contains(r.IP, "*")) {
				return "", errPeerWindow
			}
		}
		if name == "grants" {
			pos = int(decoder.InputOffset()) - len(raw) + 1
			if len(rules) > 0 {
				comma = ","
			}
		}
	}
	encoded := string(jsonBytes(grant))
	if pos == 0 {
		if !seen["acls"] {
			return "", errPeerWindow
		}
		return text[:root] + `"grants":[` + encoded + "]," + text[root:], nil
	}
	return text[:pos] + encoded + comma + text[pos:], nil
}
