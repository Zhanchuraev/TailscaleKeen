package main

import (
	"net/netip"
	"regexp"
	"slices"
	"sort"
	"strings"
)

var lanBridgeRE = regexp.MustCompile("^br[0-9]{1,3}$")
var lanMAC = regexp.MustCompile("^(?:[0-9a-f]{2}:){5}[0-9a-f]{2}$")
var lanZT = regexp.MustCompile("^zt[a-zA-Z0-9]+$")

const lanExitAccessRequired = "Включите «Доступ к своей LAN» для выбранного Exit Node"

func lanOff() M {
	return M{"mode": "off", "bridge": "br0", "devices": []string{}, "subnets": []string{}}
}
func lanBridges(m M) []string {
	if x, ok := m["bridges"]; ok {
		return strList(x)
	}
	return []string{gs(m, "bridge")}
}
func validBridges(v any) ([]string, error) {
	b, ok := netStrings(v)
	if !ok || len(b) < 1 || len(b) > 16 {
		return nil, E("Выберите от 1 до 16 сегментов LAN")
	}
	for _, x := range b {
		if !lanBridgeRE.MatchString(x) {
			return nil, E("Выберите от 1 до 16 сегментов LAN")
		}
	}
	return netUnique(b), nil
}
func lanGrants(m M) M {
	if gs(m, "mode") != "selected" {
		return M{}
	}
	if g := gm(m, "grants"); g != nil {
		return g
	}
	g := M{}
	for _, d := range strList(m["devices"]) {
		g[d] = m["subnets"]
	}
	return g
}
func lanNormalize(p M) (M, error) {
	bad := E("Используйте формат «IPv4 MAC» и корректные IPv4-подсети")
	bkey := "bridge"
	if _, ok := p["bridges"]; ok {
		bkey = "bridges"
	}
	for key := range p {
		if key != bkey && key != "mode" && key != "devices" && key != "subnets" && key != "grants" && key != "public_groups" && key != "public_sources" && key != "public_lists" && key != "public_primary" && key != "public_dns" && key != "peer_grants" && key != "device_modes" && key != "limits" && key != "ipv6_grants" && key != "segment_sources" && key != "segment_exclusions" {
			return nil, E("Укажите режим, сегменты LAN, устройства и подсети")
		}
	}
	for _, key := range []string{bkey, "mode", "devices", "subnets"} {
		if _, ok := p[key]; !ok {
			return nil, E("Укажите режим, сегменты LAN, устройства и подсети")
		}
	}
	mode := gs(p, "mode")
	if mode == "off" {
		return lanOff(), nil
	}
	if mode != "selected" && mode != "all" {
		return nil, E("Неизвестный режим доступа")
	}
	raw := p[bkey]
	if bkey == "bridge" {
		raw = []string{gs(p, "bridge")}
	}
	bridges, e := validBridges(raw)
	if e != nil {
		return nil, e
	}
	devices, ok := netStrings(p["devices"])
	subnets, ok2 := netStrings(p["subnets"])
	if !ok || !ok2 || len(devices) > 16 {
		return nil, E(lanSelectionRequired)
	}
	entries := []string{}
	seen := map[netip.Addr]bool{}
	if mode == "selected" {
		if len(devices) == 0 {
			return nil, E("Добавьте хотя бы одно устройство с IPv4 и MAC")
		}
		for _, row := range devices {
			fields := strings.Fields(row)
			if len(fields) != 2 {
				return nil, bad
			}
			a, e := netip.ParseAddr(fields[0])
			mac := strings.ReplaceAll(strings.ToLower(fields[1]), "-", ":")
			if e != nil || !a.Is4() || !lanMAC.MatchString(mac) {
				return nil, bad
			}
			if seen[a] {
				return nil, E("Один IP-адрес должен соответствовать одному устройству")
			}
			seen[a] = true
			entries = append(entries, a.String()+" "+mac)
		}
	}
	nets := []string{}
	for _, s := range subnets {
		x, e := netPrefix(s)
		if e != nil || !x.Addr().Is4() || x.Bits() == 0 || x != x.Masked() {
			return nil, bad
		}
		if (x.Addr().IsMulticast() && x.Bits() >= 4) || (x.Addr().IsLoopback() && x.Bits() >= 8) || (x.Addr().IsLinkLocalUnicast() && x.Bits() >= 16) {
			return nil, bad
		}
		nets = append(nets, x.String())
	}
	nets = netPrefixSort(nets)
	sort.Strings(entries)
	m := M{"mode": mode, "devices": entries, "subnets": nets}
	if raw, present := p["segment_sources"]; present {
		ids, ok := netStrings(raw)
		if !ok || len(ids) > 64 || len(ids) > 0 && (mode != "all" || bkey != "bridges" || len(devices) != 0) {
			return nil, E(lanInvalidPeers)
		}
		for _, id := range ids {
			if !lanPeerID.MatchString(id) {
				return nil, E(lanInvalidPeers)
			}
		}
		if len(ids) > 0 {
			m["segment_sources"] = netUnique(ids)
		}
	}
	if raw, present := p["segment_exclusions"]; present {
		nets, ok := netStrings(raw)
		if !ok || len(nets) > 256 || len(nets) > 0 && !lanSegmentAuto(m) {
			return nil, E("Укажите до 256 частных подсетей IPv4 для исключений автоприёма.")
		}
		for _, rawNet := range nets {
			if !lanPrivateRoute(rawNet) {
				return nil, E("Для исключения укажите адрес частной сети IPv4 с маской.")
			}
		}
		if len(nets) > 0 {
			m["segment_exclusions"] = netPrefixSort(nets)
		}
	}
	if raw, present := p["peer_grants"]; present {
		g, err := lanPeerGrants(raw, entries)
		if err != nil {
			return nil, err
		}
		if len(g) > 0 {
			if mode != "selected" || bkey != "bridges" || p["grants"] == nil {
				return nil, E(lanInvalidPeers)
			}
			m["peer_grants"] = g
		}
	}
	if bkey == "bridges" {
		m[bkey] = bridges
	} else {
		m[bkey] = bridges[0]
	}
	if raw, ok := p["grants"]; ok && mode == "selected" {
		g, yes := raw.(M)
		if !yes || len(g) != len(entries) {
			return nil, E("Укажите список разрешённых подсетей для каждого устройства")
		}
		for i := 1; i < len(nets); i++ {
			a, _ := netPrefix(nets[i-1])
			b, _ := netPrefix(nets[i])
			if a.Overlaps(b) {
				return nil, E("Для индивидуальных правил укажите непересекающиеся подсети")
			}
		}
		allowed := routeSet(nets)
		saved := M{}
		for _, row := range entries {
			v, ok := netStrings(g[row])
			if !ok {
				return nil, E("Укажите список разрешённых подсетей для каждого устройства")
			}
			// The editor submits checked values as entered. Normalize host
			// addresses and dotted masks just like the subnet list above.
			selected := make([]string, len(v))
			for i, item := range v {
				prefix, err := netPrefix(item)
				if err != nil || !allowed[prefix.String()] {
					return nil, E("Разрешения должны ссылаться на подсети из списка выше")
				}
				selected[i] = prefix.String()
			}
			saved[row] = netUnique(selected)
		}
		m["grants"] = saved
	}
	if raw, present := p["device_modes"]; present {
		if err := lanModes(m, raw); err != nil {
			return nil, err
		}
	}
	if raw, present := p["public_sources"]; present {
		if err := lanExternalSources(m, raw); err != nil {
			return nil, err
		}
	}
	if raw, present := p["public_lists"]; present {
		if err := lanListSelectors(m, raw); err != nil {
			return nil, err
		}
	}
	if raw, present := p["public_dns"]; present {
		if err := lanDNSRows(m, raw); err != nil {
			return nil, err
		}
	}
	if raw, present := p["limits"]; present {
		if err := lanLimits(m, raw); err != nil {
			return nil, err
		}
	}
	if raw, present := p["public_groups"]; present {
		// lanApplyGroups validates saved groups as well as the final rows.
		m["public_groups"] = raw
		if err := lanApplyGroups(m); err != nil {
			return nil, err
		}
	}
	if raw, present := p["public_primary"]; present {
		if err := lanPreferences(m, raw, true); err != nil {
			return nil, err
		}
	}
	if raw, present := p["ipv6_grants"]; present {
		if err := parseLAN6(m, raw); err != nil {
			return nil, err
		}
	}
	if len(nets) == 0 && !lanDynamic(m) && !lanDenyOnly(m) && len(gm(m, "ipv6_grants")) == 0 {
		return nil, E(lanSelectionRequired)
	}
	return m, nil
}

type lanAddress struct {
	dev  string
	addr netip.Prefix
}

func (n *networkRuntime) addresses() ([]lanAddress, error) {
	out, e := n.output(true, "ip", "-4", "-o", "addr", "show")
	if e != nil {
		return nil, e
	}
	var v []lanAddress
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) > 3 && f[2] == "inet" {
			// iproute2 puts the mask on the peer for point-to-point links:
			// "inet LOCAL peer REMOTE/N". Keep both in the overlap check,
			// but never use a remote endpoint as a local bridge or source.
			if len(f) > 4 && f[4] == "peer" {
				local, err := netPrefix(f[3])
				if err != nil || !local.Addr().Is4() || len(f) < 6 || lanBridgeRE.MatchString(f[1]) {
					return nil, E("Некорректный адрес интерфейса IPv4")
				}
				peer, err := netPrefix(f[5])
				if err != nil || !peer.Addr().Is4() || peer.Bits() == 0 {
					return nil, E("Некорректный адрес интерфейса IPv4")
				}
				v = append(v, lanAddress{f[1], local}, lanAddress{"", peer.Masked()})
				continue
			}
			a, e := netip.ParsePrefix(f[3])
			if e != nil || !a.Addr().Is4() {
				return nil, E("Некорректный адрес интерфейса IPv4")
			}
			v = append(v, lanAddress{f[1], a})
		}
	}
	return v, nil
}
func (n *networkRuntime) neighbors(bridge string) (map[string]string, error) {
	if !lanBridgeRE.MatchString(bridge) {
		return nil, E("Укажите LAN-интерфейс, например br0")
	}
	out, e := n.output(true, "ip", "-4", "neigh", "show", "dev", bridge)
	if e != nil {
		return nil, e
	}
	peers := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(strings.ToLower(line))
		if len(f) < 3 || f[1] != "lladdr" || !lanMAC.MatchString(f[2]) {
			continue
		}
		ip, e := netip.ParseAddr(f[0])
		if e == nil && ip.Is4() {
			peers[f[0]] = f[2]
		}
	}
	return peers, nil
}
func lanField(section, key string) string {
	for _, l := range strings.Split(section, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(l), ":")
		if ok && k == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
func lanLabel(v string) string {
	a := []rune(v)
	if len(a) > 80 {
		a = a[:80]
	}
	return string(a)
}
func (n *networkRuntime) hosts(raw any) ([]M, error) {
	if raw == nil {
		raw = []string{"br0"}
	}
	bridges, e := validBridges(raw)
	if e != nil {
		return nil, e
	}
	hotspot, e := n.output(false, "ndmc", "-c", "show ip hotspot")
	if e != nil {
		return nil, e
	}
	names := map[string]string{}
	for _, sec := range regexp.MustCompile(`(?m)^\s*host:\s*$`).Split(hotspot, -1) {
		names[strings.ToLower(lanField(sec, "mac"))] = lanLabel(lanField(sec, "name"))
	}
	out := []M{}
	for _, b := range bridges {
		hosts, e := n.neighbors(b)
		if e != nil {
			return nil, e
		}
		ips := netSorted(hosts)
		sort.Slice(ips, func(i, j int) bool {
			a, _ := netip.ParseAddr(ips[i])
			z, _ := netip.ParseAddr(ips[j])
			return a.Less(z)
		})
		for i, ip := range ips {
			if i == 128 {
				break
			}
			mac := hosts[ip]
			name := names[mac]
			if name == "" {
				name = ip
			}
			out = append(out, M{"ip": ip, "mac": mac, "bridge": b, "name": name})
		}
	}
	return out, nil
}
func (n *networkRuntime) segments() ([]M, error) {
	rows, e := n.addresses()
	if e != nil {
		return nil, e
	}
	networks := map[string][]string{}
	for _, r := range rows {
		if lanBridgeRE.MatchString(r.dev) {
			networks[r.dev] = append(networks[r.dev], r.addr.Masked().String())
		}
	}
	info, e := n.output(false, "ndmc", "-c", "show interface")
	if e != nil {
		return nil, e
	}
	names := map[string]string{}
	for _, sec := range regexp.MustCompile("(?m)^Interface, name = ").Split(info, -1) {
		id := lanField(sec, "id")
		if !strings.HasPrefix(id, "Bridge") {
			continue
		}
		b := "br" + id[6:]
		s := lanField(sec, "description")
		if s == "" {
			s = lanField(sec, "interface-name")
		}
		if s != "" {
			names[b] = lanLabel(s)
		}
	}
	v := []M{}
	for _, b := range netSorted(networks) {
		name := names[b]
		if name == "" {
			name = b
		}
		v = append(v, M{"id": b, "name": name, "networks": netPrefixSort(networks[b])})
	}
	return v, nil
}
func lanDevBridge(c M, row string) string {
	if _, ok := c["bridges"]; ok {
		return gs(gm(c, "device_bridges"), row)
	}
	return gs(c, "bridge")
}
func (n *networkRuntime) lanWanted(params, snap, prior M) (M, error) {
	c, e := lanNormalize(params)
	if e != nil {
		return nil, e
	}
	if _, present := params["limits"]; !present && len(gm(prior, "limits")) > 0 && gs(c, "mode") != "off" {
		return nil, E("Обновите страницу и проверьте ограничения устройств", 409)
	}
	if gs(c, "mode") == "off" {
		return c, nil
	}
	if lanSegmentAuto(prior) && (params["segment_sources"] == nil || lanSegmentAuto(c) && prior["segment_exclusions"] != nil && params["segment_exclusions"] == nil) {
		return nil, E(lanGroupsStale, 409)
	}
	if _, present := params["ipv6_grants"]; !present && len(gm(prior, "ipv6_grants")) > 0 {
		return nil, E(lan6Invalid, 409)
	}
	// A stale editor must not replace the group policy with a snapshot of
	// effective recipients. Removal always includes an explicit empty array.
	if _, ok := params["public_groups"]; !ok && prior["public_groups"] != nil {
		return nil, E(lanGroupsStale, 409)
	}
	if _, present := params["public_primary"]; !present && gs(c, "mode") == "selected" && prior["public_primary"] != nil {
		if err := lanPreferences(c, prior["public_primary"], false); err != nil {
			return nil, err
		}
	}
	base := lanGroupBase(prior)
	if c["bridges"] == nil && prior["bridges"] != nil {
		return nil, E("Обновите страницу и проверьте выбранные сегменты", 409)
	}
	if gs(c, "mode") == "selected" && c["grants"] == nil && prior["grants"] != nil {
		return nil, E("Обновите страницу и проверьте индивидуальные разрешения", 409)
	}
	if _, present := params["public_dns"]; !present && gs(c, "mode") == "selected" && len(strList(base["public_dns"])) > 0 {
		return nil, E(listChoiceInvalid, 409)
	}
	if _, present := params["public_lists"]; !present && gs(c, "mode") == "selected" && len(gm(base, "public_lists")) > 0 {
		return nil, E(listChoiceInvalid, 409)
	}
	if _, present := params["public_sources"]; !present && gs(c, "mode") == "selected" && len(gm(base, "public_sources")) > 0 {
		return nil, E(lanInvalidExternal, 409)
	}
	if _, present := params["peer_grants"]; !present && gs(c, "mode") == "selected" && len(gm(prior, "peer_grants")) > 0 {
		return nil, E("Обновите страницу и проверьте автоматические правила", 409)
	}
	if gs(c, "mode") == "selected" && prior["device_modes"] != nil && c["device_modes"] == nil {
		return nil, E("Обновите страницу и проверьте режимы доступа", 409)
	}
	if gs(snap, "backend_state") != "Running" || !gb(snap, "online") {
		return nil, E("Сначала подключите роутер к сети Tailscale")
	}
	prefs := gm(snap, "prefs")
	if !lanDenyOnly(c) && gs(prefs, "ExitNodeID") != "" && !gb(prefs, "ExitNodeAllowLANAccess") {
		return nil, E(lanExitAccessRequired, 409)
	}
	addresses, e := n.addresses()
	if e != nil {
		return nil, e
	}
	local := []netip.Prefix{}
	lan := map[string][]string{}
	zt := []string{}
	for _, r := range addresses {
		local = append(local, r.addr.Masked())
		lan[r.dev] = append(lan[r.dev], r.addr.Masked().String())
		if lanZT.MatchString(r.dev) {
			zt = append(zt, r.addr.Addr().String())
		}
	}
	local = lanWithAdvertised(local, prefs)
	if lanSegmentAuto(c) {
		if err := n.bindSegmentSources(c, snap, prior, addresses); err != nil {
			return nil, err
		}
	} else if lanDynamic(c) {
		if e := lanBindPeers(c, snap, prior, local, n.tun); e != nil {
			return nil, e
		}
	}
	for _, s := range strList(c["subnets"]) {
		x, _ := netPrefix(s)
		for _, net := range local {
			if x.Overlaps(net) {
				return nil, E("Подсеть пересекается с подключённой или объявленной сетью: " + s)
			}
		}
	}
	bridges := lanBridges(c)
	networks := M{}
	seen := map[string][]netip.Prefix{}
	sources := M{}
	hosts := map[string]map[string]string{}
	for _, b := range bridges {
		prefixes := netPrefixSort(lan[b])
		if len(prefixes) == 0 {
			return nil, E("У сегмента " + b + " отсутствует IPv4")
		}
		for _, s := range prefixes {
			x, _ := netPrefix(s)
			for other, ns := range seen {
				if other != b {
					for _, net := range ns {
						if x.Overlaps(net) {
							return nil, E("IPv4-подсети выбранных сегментов пересекаются")
						}
					}
				}
			}
			seen[b] = append(seen[b], x)
		}
		networks[b] = prefixes
		if len(strList(c["devices"])) > 0 {
			hosts[b], e = n.neighbors(b)
			if e != nil {
				return nil, e
			}
		}
	}
	for _, d := range strList(c["devices"]) {
		parts := strings.Fields(d)
		a, _ := netip.ParseAddr(parts[0])
		bridge := ""
		for _, b := range bridges {
			for _, x := range seen[b] {
				if x.Contains(a) {
					bridge = b
					break
				}
			}
		}
		if bridge == "" {
			return nil, E("Устройство находится за другим интерфейсом: " + parts[0])
		}
		observed := hosts[bridge][parts[0]]
		saved := slices.Contains(strList(prior["devices"]), d) && lanDevBridge(prior, d) == bridge
		if observed != parts[1] && (observed != "" || !saved) {
			return nil, E("Роутер пока не подтвердил пару IP и MAC для " + parts[0])
		}
		sources[d] = bridge
	}
	// A source-only subscription on a router already accepting routes doesn't
	// need to change how the router itself reaches its ZeroTier peers.
	if lanDenyOnly(c) || (len(strList(c["subnets"])) == 0 && (lanSegmentAuto(c) || gb(prefs, "RouteAll") && len(strList(prior["zero_tier_sources"])) == 0)) {
		zt = nil
	}
	c["zero_tier_sources"] = netUnique(zt)
	if c["bridges"] != nil {
		c["lan_sources_by_bridge"] = networks
		c["device_bridges"] = sources
	} else {
		c["lan_sources"] = networks[bridges[0]]
	}
	if err := n.validateLAN6(c, prior, snap); err != nil {
		return nil, err
	}
	if err := lanCheckCapacity(c); err != nil {
		return nil, err
	}
	return c, nil
}
func (n *networkRuntime) lanPreview(params M) (M, error) {
	snap, e := n.ts.snapshot(true)
	if e != nil {
		return nil, e
	}
	prior := n.lanCurrent()
	wanted, e := n.lanWanted(params, snap, prior)
	if e != nil {
		return nil, e
	}
	mode := map[string]string{"off": "Выключено", "selected": "По устройствам", "all": "Все устройства выбранных сегментов"}
	diff := []M{}
	add := func(k string, old, new any) {
		if !netEqual(old, new) {
			diff = append(diff, M{"name": k, "before": old, "after": new})
		}
	}
	add("Доступ из LAN", mode[gs(prior, "mode")], mode[gs(wanted, "mode")])
	shown := func(c M) []string {
		if gs(c, "mode") == "off" {
			return []string{}
		}
		return lanBridges(c)
	}
	add("Сегменты LAN", shown(prior), shown(wanted))
	add("Подсети", prior["subnets"], wanted["subnets"])
	if lanSegmentAuto(prior) || lanSegmentAuto(wanted) {
		add("Доверенные источники сегментов", segmentSourceLabels(prior, snap), segmentSourceLabels(wanted, snap))
		add("Исключения автоприёма", strList(prior["segment_exclusions"]), strList(wanted["segment_exclusions"]))
		add("Частные подсети сегментов", segmentDestinations(prior), segmentDestinations(wanted))
	}
	if wanted["bridges"] != nil && prior["bridges"] == nil && len(lanManagedSubnets(wanted)) > 0 {
		add("Через Tailscale из остальных сегментов", "По системным правилам", "Закрыто к указанным подсетям")
	}
	lanGroupPreview(prior, wanted, snap, add)
	for _, k := range netUnique(append(netSorted(gm(prior, "public_primary")), netSorted(gm(wanted, "public_primary"))...)) {
		add("Приоритет списка · "+k, gs(gm(prior, "public_primary"), k), gs(gm(wanted, "public_primary"), k))
	}
	before, after := lanGrants(prior), lanGrants(wanted)
	for _, row := range netUnique(append(netSorted(before), netSorted(after)...)) {
		add("Режим доступа · "+row, lanModeName(prior, row), lanModeName(wanted, row))
		if gm(prior, "limits")[row] != nil || gm(wanted, "limits")[row] != nil {
			add("Ограничения IPv4 · "+row, lanLimitLabel(prior, row), lanLimitLabel(wanted, row))
		}
		a, z := before[row], after[row]
		if a == nil {
			a = []string{}
		}
		if z == nil {
			z = []string{}
		}
		add(row, a, z)
		add("IPv6 / 4via6 · "+row, gm(prior, "ipv6_grants")[row], gm(wanted, "ipv6_grants")[row])
		add("Источники подсетей · "+row, lanPeerLabels(prior, row, snap), lanPeerLabels(wanted, row, snap))
		add("Маршруты внешних адресов · "+row, lanExternalLabel(prior, row, snap), lanExternalLabel(wanted, row, snap))
		add("Автоматические подсети · "+row, lanPeerDestinations(prior, row), lanPeerDestinations(wanted, row))
		add("Списки · "+row, listFilterLabels(prior, row), listFilterLabels(wanted, row))
		add("DNS · 42588 · "+row, slices.Contains(strList(prior["public_dns"]), row), slices.Contains(strList(wanted["public_dns"]), row))
	}
	return M{"changes": diff, "commands": [][]string{}, "message": "Проверьте выбранные сегменты и разрешённые подсети.", "revision": lanRevision(prior)}, nil
}
