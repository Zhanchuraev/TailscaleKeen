package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Rules are scoped to one local Tailscale identity on one control server.
// Never resolve a display name to select a device or grant a permission.
type lanServiceRule struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	MAC        string   `json:"mac"`
	IP         string   `json:"ip"`
	Port       int      `json:"port"`
	TargetPort int      `json:"target_port"`
	Protocol   string   `json:"protocol"`
	Domain     string   `json:"domain"`
	Peers      []string `json:"peers"`
	Enabled    bool     `json:"enabled"`
}
type lanServiceConfig struct {
	Realm string           `json:"realm"`
	Rules []lanServiceRule `json:"rules"`
}

const (
	lanServiceBad     = "Проверьте название, адреса и порты сервиса."
	lanServiceCorrupt = "Не удалось прочитать правила устройств LAN. Файл сохранён без изменений."
	lanServiceChanged = "Список сервисов или сеть изменились. Обновите страницу."
	lanServiceBusy    = "Этот порт занят или зарезервирован. Выберите другой порт Tailscale."
	lanServiceMissing = "Устройство LAN недоступно или его адрес изменился."
	lanServicePeers   = "Выберите от 1 до 64 известных устройств Tailscale с действующими ключами."
	lanServiceBlocked = "Проверьте подключение к Tailscale и разрешение входящих соединений."
	lanServiceStopped = "Порт не открыт. Проверьте конфликты и состояние сети."
	lanServiceLimit   = 64
)

func (s *Service) lanServicePath(realm string) string {
	return filepath.Join(s.state, "lan-services-"+realm+".json")
}
func (c lanServiceConfig) revision() string {
	return policyRevision(M{"realm": c.Realm, "rules": c.Rules})
}
func (c lanServiceConfig) index(id string) int {
	return slices.IndexFunc(c.Rules, func(r lanServiceRule) bool { return r.ID == id })
}
func (r lanServiceRule) valid() bool {
	ip, e := netip.ParseAddr(r.IP)
	if !planIDRE.MatchString(r.ID) || e != nil || !ip.Is4() || !ip.IsPrivate() || validWakeMAC(r.MAC) == nil ||
		r.Port < 1 || r.Port > 65535 || r.TargetPort < 1 || r.TargetPort > 65535 ||
		(r.Protocol != "tcp" && r.Protocol != "https" && r.Protocol != "http") || r.Name == "" ||
		strings.TrimSpace(r.Name) != r.Name || strings.IndexFunc(r.Name, unicode.IsControl) != -1 || utf8.RuneCountInString(r.Name) > 64 {
		return false
	}
	if r.Domain != "" {
		i := strings.LastIndexByte(r.Domain, '.')
		if i <= 0 || strings.Trim(r.Domain[i+1:], "0123456789-") == "" || clientDomain(r.Domain) != r.Domain || serveName(r.Domain) != r.Domain {
			return false
		}
	}
	if len(r.Peers) == 0 || len(r.Peers) > 64 {
		return false
	}
	for i, p := range r.Peers {
		if !lanPeerID.MatchString(p) || (i > 0 && r.Peers[i-1] >= p) {
			return false
		}
	}
	return true
}
func (c lanServiceConfig) validate() error {
	if c.Rules == nil || len(c.Rules) > lanServiceLimit {
		return E(lanServiceCorrupt, 409)
	}
	active := map[int]bool{}
	for i, r := range c.Rules {
		if !r.valid() || c.index(r.ID) != i {
			return E(lanServiceCorrupt, 409)
		}
		if r.Enabled {
			if active[r.Port] {
				return E(lanServiceBusy, 409)
			}
			active[r.Port] = true
		}
	}
	return nil
}
func (s *Service) lanServiceRead(snap M) (lanServiceConfig, error) {
	c := lanServiceConfig{Realm: lanPeerRealm(snap), Rules: []lanServiceRule{}}
	f, e := os.Open(s.lanServicePath(c.Realm))
	if os.IsNotExist(e) {
		return c, nil
	}
	if e != nil {
		return c, E(lanServiceCorrupt, 409)
	}
	defer f.Close()
	const max = 1 << 20
	b, e := io.ReadAll(io.LimitReader(f, max+1))
	var disk lanServiceConfig
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if e != nil || len(b) > max || d.Decode(&disk) != nil || d.Decode(new(any)) != io.EOF || disk.Realm != c.Realm {
		return c, E(lanServiceCorrupt, 409)
	}
	if e = disk.validate(); e != nil {
		return c, e
	}
	return disk, nil
}
func (r lanServiceRule) address(snap M) string {
	host := r.Domain
	if host == "" {
		host = serveName(gs(gm(snap, "self"), "DNSName"))
	}
	if host == "" {
		ip := listIP(gm(snap, "self"))
		if !ip.IsValid() {
			return ""
		}
		host = ip.String()
	}
	addr := host + ":" + strconv.Itoa(r.Port)
	if r.Protocol == "tcp" {
		return addr
	}
	return r.Protocol + "://" + addr
}
func (r lanServiceRule) summary(snap M) string {
	if r.ID == "" {
		return "—"
	}
	state := "○"
	if r.Enabled {
		state = "●"
	}
	return fmt.Sprintf("%s %s · %s → %s:%d", state, r.Name, r.address(snap), r.IP, r.TargetPort)
}

func lanServiceParams(p M, id string) (lanServiceRule, error) {
	var r lanServiceRule
	for _, k := range []string{"operation", "revision", "id", "name", "domain", "protocol", "mac", "ip"} {
		if _, ok := p[k].(string); !ok {
			return r, E(lanServiceBad)
		}
	}
	if len(p) != 12 {
		return r, E(lanServiceBad)
	}
	if _, ok := p["enabled"].(bool); !ok {
		return r, E(lanServiceBad)
	}
	if e := json.Unmarshal(jsonBytes(p), &r); e != nil {
		return r, E(lanServiceBad)
	}
	r.ID = id
	r.Name = strings.TrimSpace(r.Name)
	r.Domain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(r.Domain)), ".")
	r.MAC = strings.ToLower(r.MAC)
	if len(r.Peers) == 0 || len(r.Peers) > 64 {
		return r, E(lanServicePeers)
	}
	slices.Sort(r.Peers)
	if !r.valid() {
		return r, E(lanServiceBad)
	}
	return r, nil
}

// The plan supplies a proposed ID once. Rebuild the change from the original
// input under the job lock, including the operator's optimistic revision.
func (c lanServiceConfig) change(p M, newID string) (lanServiceConfig, lanServiceRule, lanServiceRule, error) {
	var before, after lanServiceRule
	id, ok := p["id"].(string)
	op := gs(p, "operation")
	i := c.index(id)
	if !ok || gs(p, "revision") != c.revision() || (i < 0 && (id != "" || op != "save")) {
		return c, before, after, E(lanServiceChanged, 409)
	}
	out := lanServiceConfig{Realm: c.Realm, Rules: slices.Clone(c.Rules)}
	if i >= 0 {
		before = c.Rules[i]
	}
	switch op {
	case "remove":
		if len(p) != 3 {
			return c, before, after, E(lanServiceBad)
		}
		out.Rules = slices.Delete(out.Rules, i, i+1)
	case "toggle":
		on, ok := p["enabled"].(bool)
		if !ok || len(p) != 4 || on == before.Enabled {
			return c, before, after, E(lanServiceChanged, 409)
		}
		after = before
		after.Enabled = on
		out.Rules[i] = after
	case "save":
		if i < 0 {
			if len(c.Rules) >= lanServiceLimit {
				return c, before, after, E("Можно сохранить до 64 сервисов LAN.")
			}
			id = newID
		}
		var err error
		after, err = lanServiceParams(p, id)
		if err != nil {
			return c, before, after, err
		}
		if i < 0 {
			out.Rules = append(out.Rules, after)
		} else {
			out.Rules[i] = after
		}
	default:
		return c, before, after, E(lanServiceBad)
	}
	return out, before, after, out.validate()
}

func (s *Service) checkServeAgainstLAN(snap M, c serveChange) error {
	if c.rule.Service != "" || c.op == "remove" {
		return nil
	}
	if e := s.sharePortBusy(snap, c.rule.Port); e != nil {
		return e
	}
	cfg, e := s.lanServiceRead(snap)
	if e != nil {
		return e
	}
	for _, r := range cfg.Rules {
		if r.Enabled && r.Port == c.rule.Port {
			return E(lanServiceBusy, 409)
		}
	}
	return nil
}
