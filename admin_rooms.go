package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A room is a group of specific tailnet addresses. Headscale stores the
// grants and a HuJSON comment linking them to the node IDs we reviewed.
const adminRoomHeader = "// TailscaleKeen rooms v1 "

var errRoomRoster = errors.New("Изменились адреса или состав устройств. Обновите устройства и заново распределите их по группам.")
var errRoomPolicy = errors.New("Не удалось сверить группы с правилами. Создайте новый черновик изоляции или удалите служебный комментарий для ручного редактирования.")
var errRoomCheck = errors.New("При проверке Headscale изменил правила или комментарий с группами. Сохранение отменено.")
var errRoomSave = errors.New("Headscale вернул изменённые правила или комментарий с группами. Результат сохранения неизвестен. Перечитайте правила на сервере.")

type adminRoomPeer struct {
	ID   string   `json:"id"`
	IPs  []string `json:"ips"`
	Room int      `json:"room"`
}
type adminRoomPlan struct {
	Groups []string        `json:"groups"`
	Peers  []adminRoomPeer `json:"peers"`
	Allow  [][]int         `json:"allow"`
}
type adminRoomGrant struct {
	Src []string `json:"src"`
	Dst []string `json:"dst"`
	IP  []string `json:"ip"`
}

// Match exact host selectors only. Neither approved subnets nor exit routes
// belong here. The controller still checks its own policy syntax and tests.
func (plan adminRoomPlan) grants() ([]adminRoomGrant, error) {
	n := len(plan.Groups)
	if n < 2 || n > 32 || len(plan.Allow) != n || len(plan.Peers) > adminMaxRows {
		return nil, errRoomPolicy
	}
	members := make([][]string, n)
	names := map[string]bool{}
	for _, name := range plan.Groups {
		key := strings.ToLower(name)
		if name == "" || name != strings.TrimSpace(name) || utf8.RuneCountInString(name) > 48 || strings.IndexFunc(name, unicode.IsControl) >= 0 || names[key] {
			return nil, errRoomPolicy
		}
		names[key] = true
	}
	ids, ips := map[string]bool{}, map[string]bool{}
	for _, p := range plan.Peers {
		if !adminNumericID(p.ID) || ids[p.ID] || len(p.IPs) < 1 || len(p.IPs) > 2 || p.Room < -1 || p.Room >= n {
			return nil, errRoomPolicy
		}
		ids[p.ID] = true
		for _, s := range p.IPs {
			a, e := netip.ParseAddr(s)
			if e != nil || !a.IsGlobalUnicast() || a.Zone() != "" || a.Is4In6() || a.String() != s || ips[s] {
				return nil, errRoomPolicy
			}
			ips[s] = true
			if p.Room >= 0 {
				members[p.Room] = append(members[p.Room], netip.PrefixFrom(a, a.BitLen()).String())
			}
		}
	}
	out := make([]adminRoomGrant, n)
	for k, to := range plan.Allow {
		if len(members[k]) == 0 || len(to) >= n || to == nil {
			return nil, errRoomPolicy
		}
		dst := slices.Clone(members[k])
		last := -1
		for _, j := range to {
			if j <= last || j >= n || j == k {
				return nil, errRoomPolicy
			}
			dst = append(dst, members[j]...)
			last = j
		}
		out[k] = adminRoomGrant{members[k], dst, []string{"*"}}
	}
	return out, nil
}

// Only the room builder generates this exact representation. Raw HuJSON from
// the ordinary editor stays opaque. No shortcut past the standard policy
// validation, single-use ticket, policy revision check and backup path.
func readAdminRooms(text string) (*adminRoomPlan, error) {
	if !strings.HasPrefix(text, adminRoomHeader) {
		if strings.Contains(text, adminRoomHeader) {
			return nil, errRoomPolicy
		}
		return nil, nil
	}
	header, body, ok := strings.Cut(text[len(adminRoomHeader):], "\n")
	var plan adminRoomPlan
	if !ok || json.Unmarshal([]byte(header), &plan) != nil || !json.Valid([]byte(body)) {
		return nil, errRoomPolicy
	}
	// Reject duplicate top-level keys rather than silently checking only the
	// final occurrence of "grants" in a hand-edited policy.
	fields := map[string]json.RawMessage{}
	dec := json.NewDecoder(strings.NewReader(body))
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return nil, errRoomPolicy
	}
	for dec.More() {
		token, err := dec.Token()
		k, isKey := token.(string)
		var raw json.RawMessage
		if err != nil || !isKey || fields[k] != nil || dec.Decode(&raw) != nil {
			return nil, errRoomPolicy
		}
		switch k {
		case "groups", "hosts", "tagOwners", "autoApprovers", "tests", "grants":
			fields[k] = raw
		default:
			return nil, errRoomPolicy
		}
	}
	expected, e := plan.grants()
	if e != nil {
		return nil, e
	}
	// Compact the array without losing unknown or duplicated grant fields.
	var actual bytes.Buffer
	if json.Compact(&actual, fields["grants"]) != nil || !bytes.Equal(actual.Bytes(), jsonBytes(expected)) {
		return nil, errRoomPolicy
	}
	return &plan, nil
}

func (a *adminAPI) verifyAdminRooms(plan *adminRoomPlan) error {
	if plan == nil {
		return nil
	}
	roster := make(map[string][]string, len(plan.Peers))
	for _, p := range plan.Peers {
		roster[p.ID] = p.IPs
	}
	err := a.pages(false, func(page adminPage) error {
		if page.Nodes == nil {
			return errRoomRoster
		}
		for _, node := range page.Nodes {
			ips, ok := roster[node.ID]
			if !ok || len(ips) != len(node.Addresses) {
				return errRoomRoster
			}
			current := slices.Clone(node.Addresses)
			slices.Sort(current)
			if !slices.Equal(ips, current) {
				return errRoomRoster
			}
			delete(roster, node.ID)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(roster) != 0 {
		return errRoomRoster
	}
	return nil
}
