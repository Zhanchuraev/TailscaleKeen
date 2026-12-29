package main

import (
	"context"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// A client preference never authorizes a client or a destination. Bind it
// to the same IP, bridge and MAC as the independent device-access grant.
type choiceClient struct {
	choicePreference
	MAC      string        `json:"mac"`
	Target   string        `json:"target"`
	Failover bool          `json:"failover"`
	Nested   string        `json:"nested,omitempty"`
	Monitor  choiceMonitor `json:"monitor,omitzero"`
}

type choicePaths struct{ ts, zt string }

func (a choicePaths) device(mode string) string {
	switch mode {
	case "ts":
		return a.ts
	case "zt":
		return a.zt
	}
	return ""
}
func choiceAlternate(mode string) string {
	if mode == "ts" {
		return "zt"
	}
	return "ts"
}
func choiceKey(prefix, source, bridge string) string { return prefix + "|" + source + "|" + bridge }
func choiceParts(key string) (string, string, string) {
	prefix, rest, lan := strings.Cut(key, "|")
	if !lan {
		return key, "all", "lo"
	}
	ip, br, _ := strings.Cut(rest, "|")
	a, e := netip.ParseAddr(ip)
	if e != nil || a.Zone() != "" || a.Is4In6() || !a.IsGlobalUnicast() || a.String() != ip || !lanBridgeRE.MatchString(br) || !choicePrefix(prefix) || choiceFamily(prefix) != choiceFamily(ip) || a.Is6() && choiceTailscaleULA.Contains(a) {
		return "", "", ""
	}
	return prefix, ip, br
}
func (cfg *choiceState) count() int { return len(cfg.Saved) + len(cfg.LAN) + len(cfg.Groups) }
func (cfg *choiceState) clients() map[string]choiceClient {
	t := cfg.Trial
	if t == nil || t.Group != "" || len(t.Clients) == 0 {
		return cfg.LAN
	}
	m := make(map[string]choiceClient)
	maps.Copy(m, cfg.LAN)
	for key, mac := range t.Clients {
		if t.Next.Mode == "auto" {
			delete(m, key)
		} else {
			m[key] = choiceClient{t.Next, mac, t.Target, t.Failover, t.Nested, t.Monitor}
		}
	}
	return m
}
func (cfg *choiceState) validClients() bool {
	if cfg.count() > choiceMaxRules || !cfg.validGroups() {
		return false
	}
	if t := cfg.Trial; t != nil {
		if !t.Monitor.valid(t.Failover) || t.Monitor.TCP != 0 && (len(t.Clients) == 0 || t.Next.Mode == "auto") || len(t.Clients) > choiceMaxRules || t.Group == "" && len(t.Clients) > 16 || t.Failover && (len(t.Clients) == 0 || t.Next.Mode == "auto") {
			return false
		}
		for k, mac := range t.Clients {
			dst, _, br := choiceParts(k)
			if dst != t.Prefix || br == "lo" || !lanMAC.MatchString(mac) {
				return false
			}
		}
		for k, m := range t.Prior {
			if t.Clients[k] == "" || m != "" && len(choiceSelector(k, m)) == 0 {
				return false
			}
		}
	}
	for _, clients := range []map[string]choiceClient{cfg.LAN, cfg.clients()} {
		if len(clients)+len(cfg.Saved)+len(cfg.groups()) > choiceMaxRules {
			return false
		}
		probes := map[choiceProbe]bool{}
		for key, g := range cfg.groups() {
			if g.Failover {
				dst, _, _ := strings.Cut(key, "|")
				probes[choiceProbe{dst, g.Device, g.Target, g.Mode, g.Monitor}] = true
			}
		}
		for k, c := range clients {
			dst, _, br := choiceParts(k)
			if !c.Monitor.valid(c.Failover) || br == "lo" || c.Nested != "" && !validNestedPair(dst, c.Nested) || !choiceTarget(dst, c.Target) || !choiceValidPref(c.choicePreference) || !lanMAC.MatchString(c.MAC) {
				return false
			}
			if c.Failover {
				probes[c.probe(dst)] = true
			}
		}
		if len(probes) > 8 {
			return false
		}
	}
	return true
}

func (v *choiceScan) clientGrants() map[string]string {
	if v.grants != nil {
		return v.grants
	}
	v.grants = map[string]string{}
	c := v.lan
	if gs(c, "mode") != "selected" || lanDynamic(c) && gs(c, "peer_realm") != v.realm {
		return v.grants
	}
	// Match the exact Tailscale grant. When Tailscale owns the parent,
	// project this grant only onto the narrower, verified intersection.
	scopes := map[string][]string{}
	for dst := range v.paths {
		ts := dst
		if row, ok := v.nested[dst]; ok {
			ts = row.TS
		}
		scopes[ts] = append(scopes[ts], dst)
		if ts != dst {
			scopes[dst] = append(scopes[dst], dst)
		}
	}
	rows := strList(c["devices"])
	v.sources6 = choiceLAN6(c)
	for _, v6 := range v.sources6 {
		for _, grant := range v6.routes {
			for _, prefix := range scopes[grant] {
				key := choiceKey(prefix, v6.address, v6.bridge)
				if _, _, br := choiceParts(key); br != "" {
					v.grants[key] = v6.mac
				}
			}
		}
	}
	for _, s := range lanSources(c) {
		row := s.address + " " + s.mac
		if !slices.Contains(rows, row) || !lanMAC.MatchString(s.mac) || lanDeviceMode(c, row) == "deny" || !slices.Contains(lanBridges(c), s.bridge) {
			continue
		}
		for _, grant := range s.routes {
			for _, prefix := range scopes[grant] {
				key := choiceKey(prefix, s.address, s.bridge)
				if _, _, br := choiceParts(key); br != "" {
					if prior, seen := v.grants[key]; seen && prior != s.mac {
						v.grants[key] = ""
					} else {
						v.grants[key] = s.mac
					}
				}
			}
		}
	}
	return v.grants
}
func (v *choiceScan) setAccess(c M) { v.lan = c; v.grants = nil }
func (v *choiceScan) clientMode(key string, c choiceClient, cfg *choiceState) string {
	dst, _, _ := choiceParts(key)
	if v.deferred6[key] || v.clientGrants()[key] != c.MAC || c.Nested != v.pair(dst) {
		return ""
	}
	if t := cfg.Trial; !c.Failover || t != nil && t.Clients[key] != "" {
		if v.routerDevice(dst) == c.Device {
			return v.selectorMode(dst, c.Mode)
		}
		return ""
	}
	paths := v.paths[dst]
	if paths.zt != "" && paths.zt != c.Device {
		return ""
	}
	mode, ok := v.overrides[key]
	if !ok {
		mode = cfg.Owned[key]
	}
	if m := choiceBase(mode); paths.device(m) != "" {
		return v.selectorMode(dst, m)
	}
	return ""
}
func (cfg *choiceState) clientInfo(v *choiceScan, rt *pathChoiceRuntime, live choiceLive, result M) {
	clients := map[string][]M{}
	grants := v.clientGrants()
	for _, key := range netSorted(grants) {
		dst, ip, br := choiceParts(key)
		mac := grants[key]
		if v.routerDevice(dst) == "" || mac == "" {
			continue
		}
		clients[dst] = append(clients[dst], M{"key": key, "ip": ip, "bridge": br, "mac": mac, "group": v.groupOf(key)})
	}
	result["clients"] = clients
	var saved []M
	effective := cfg.effective(v)
	for _, key := range netSorted(effective) {
		c := effective[key]
		dst, ip, br := choiceParts(key)
		active := cfg.Owned[key]
		if active != live.entries[key] {
			active = ""
		}
		h := rt.health[c.probe(dst)]
		saved = append(saved, M{"key": key, "inherited": cfg.LAN[key].MAC == "", "prefix": dst, "ip": ip, "mac": c.MAC, "bridge": br, "mode": c.Mode, "active": choiceBase(active), "target": c.Target, "failover": c.Failover, "primary_up": h.Primary, "backup_up": h.Backup, "checked": h.Checked, "monitor": c.Monitor, "primary_ms": h.PrimaryMS, "backup_ms": h.BackupMS, "primary_device": v.paths[dst].device(c.Mode), "backup_device": v.paths[dst].device(choiceAlternate(c.Mode)), "advantage": h.stronger, "samples": h.streak})
		if active == "" && cfg.LAN[key].MAC != "" && (grants[key] != c.MAC || v.routerDevice(dst) != c.Device || v.pair(dst) != c.Nested) {
			gm(result, "inactive")[key] = c.Mode
		}
	}
	result["client_rules"] = saved
}
func choiceForwardDevice(ctx context.Context, run choiceCommand, key, target string) string {
	_, ip, br := choiceParts(key)
	if br == "" || br == "lo" {
		return ""
	}
	text, err := run(ctx, "ip", choiceFamily(ip), "route", "get", target, "from", ip, "iif", br)
	if err != nil {
		return ""
	}
	return nativeWord(strings.Fields(text), "dev")
}
func (m choiceMonitor) measure(ctx context.Context, run choiceCommand, target, dev string) int {
	if !netTun.MatchString(dev) && (!lanZT.MatchString(dev) || len(dev) > 15) {
		return 0
	}
	start := time.Now()
	if m.TCP != 0 {
		if !choiceTCP(ctx, target, dev, m.TCP) {
			return 0
		}
		return max(1, int(time.Since(start).Milliseconds()))
	}
	bin := "ping"
	if choiceFamily(target) == "-6" {
		bin = "ping6"
	}
	out, e := run(ctx, bin, "-n", "-c", "1", "-W", "1", "-I", dev, target)
	if e != nil {
		return 0
	}
	return choiceLatency(out, time.Since(start))
}
func (t *choiceTrial) verifyClients(ctx context.Context, run choiceCommand, v *choiceScan) bool {
	paths := v.paths[t.Prefix]
	required := paths.device(t.Next.Mode)
	for k, mac := range t.Clients {
		if v.clientGrants()[k] != mac || t.Next.Mode != "auto" && !choiceNeighbor6(ctx, run, k, mac) {
			return false
		}
		dev := choiceForwardDevice(ctx, run, k, t.Target)
		if dev == "" || required != "" && dev != required || dev != paths.ts && dev != paths.zt {
			return false
		}
	}
	if required == "" {
		return true
	}
	return t.Monitor.measure(ctx, run, t.Target, required) > 0 && (!t.Failover || t.Monitor.measure(ctx, run, t.Target, paths.device(choiceAlternate(t.Next.Mode))) > 0)
}
func (p *pathChoiceRuntime) previewClients(ctx context.Context, run choiceCommand, v *choiceScan, cfg *choiceState, data M, owner string) (M, error) {
	keys, ok := lanGroupStrings(data["clients"])
	backup, bok := data["failover"].(bool)
	dst, mode, target := gs(data, "prefix"), gs(data, "mode"), gs(data, "target")
	group := ""
	if gs(data, "action") == "preview_group" {
		group = gs(data, "group")
		prior := cfg.Groups[dst+"|"+group]
		if !validChoiceGroup(group) || mode == "auto" && prior.Mode == "" || prior.Mode != "" && (prior.Nested != v.pair(dst) || prior.Device != v.routerDevice(dst)) {
			return nil, E("invalid_request")
		}
		keys, ok = netSorted(cfg.members(v, dst, group)), true
	}
	if !ok || len(keys) == 0 || len(keys) > choiceMaxRules || group == "" && len(keys) > 16 || !bok || backup && mode == "auto" {
		return nil, E("invalid_request")
	}
	monitor, valid := choiceMonitorRequest(data, backup)
	if !valid || mode == "auto" && monitor.TCP != 0 {
		return nil, E("invalid_request")
	}
	trial := choiceTrial{Monitor: monitor, Nested: v.pair(dst), Group: group, ID: randHex(16), Owner: owner, Target: target, Prefix: dst, Next: choicePreference{mode, v.routerDevice(dst)}, Clients: map[string]string{}, Failover: backup}
	trial.Prior = map[string]string{}
	paths := v.paths[dst]
	var routes []M
	for _, k := range keys {
		prefix, ip, bridge := choiceParts(k)
		mac := v.clientGrants()[k]
		old := cfg.LAN[k]
		if mac == "" || prefix != dst || mode != "auto" && !choiceNeighbor6(ctx, run, k, mac) || trial.Clients[k] != "" || group == "" && mode == "auto" && old.Mode == "" || old.Mode != "" && (old.MAC != mac || old.Device != trial.Next.Device || old.Nested != trial.Nested) {
			return nil, E("path_changed", 409)
		}
		trial.Clients[k] = mac
		trial.Prior[k] = cfg.Owned[k]
		dev := choiceForwardDevice(ctx, run, k, target)
		if dev == "" {
			return nil, E("path_rule", 409)
		}
		routes = append(routes, M{"ip": ip, "bridge": bridge, "before": dev, "after": paths.device(mode)})
	}
	test := *cfg
	test.Trial = &trial
	test.Realm = v.realm
	if mode != "auto" {
		targets := test.effective(v)
		for key := range cfg.effective(v) {
			if targets[key].MAC == "" {
				return nil, E("path_limit", 409)
			}
		}
		for _, key := range keys {
			if targets[key].MAC != trial.Clients[key] {
				return nil, E("path_limit", 409)
			}
		}
	} else if group == "" {
		// Resetting a device override may reveal an inherited rule.
		targets := test.effective(v)
		for i, k := range keys {
			if inherited, ok := targets[k]; ok {
				routes[i]["after"] = paths.device(inherited.Mode)
			}
		}
	}
	if !test.validClients() {
		return nil, E("path_limit", 409)
	}
	var primaryMS, backupMS int
	if mode != "auto" {
		primaryMS = monitor.measure(ctx, run, target, paths.device(mode))
	}
	if backup {
		backupMS = monitor.measure(ctx, run, target, paths.device(choiceAlternate(mode)))
	}
	if mode != "auto" && primaryMS == 0 || backup && backupMS == 0 {
		if monitor.TCP != 0 {
			return nil, E("path_service", 409)
		}
		return nil, E("path_target", 409)
	}
	p.plan = &choicePlan{revision: gs(data, "revision"), ticket: randHex(16), at: time.Now(), trial: trial}
	return M{"ticket": p.plan.ticket, "routes": routes, "primary_ms": primaryMS, "backup_ms": backupMS, "backup": paths.device(choiceAlternate(mode))}, nil
}
