package main

import (
	"context"
	"encoding/json"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"tailscalekeen/internal/peerfeed"
)

const securePort = "42587"

type probeRule struct {
	Sites   []string `json:"sites,omitempty"`
	Speed   bool     `json:"speed,omitempty"`
	Key     string   `json:"key"`
	Host    string   `json:"host"`
	Primary string   `json:"primary"`
	Backup  string   `json:"backup"`
	Others  []string `json:"others,omitempty"`
	Smart   bool     `json:"smart,omitempty"`
}
type resolverSettings struct {
	AllowSample bool        `json:"allowSample,omitempty"`
	Enabled     bool        `json:"enabled"`
	Journal     bool        `json:"journal"`
	Rules       []dnsRule   `json:"rules"`
	Clients     []string    `json:"clients"`
	Checks      []probeRule `json:"checks"`
}
type toolRuntime struct {
	sampleGate      routeSampleGate
	pool            *dnsPool
	mu              sync.Mutex
	config          sync.Mutex
	realm, revision string
	logging         bool
	journal         []M
	totals          map[string]uint64
	usage           map[string]*listUsage
	health          map[string]sourceHealth
	ports           []string
	wake            chan struct{}
}
type sourceHealth struct {
	Measurements map[string][]siteMeasure `json:"measurements,omitempty"`
	Times        map[string]routeTiming   `json:"times,omitempty"`
	Selected     string                   `json:"selected,omitempty"`
	Challenger   string                   `json:"challenger,omitempty"`
	Main         string                   `json:"main"`
	Next         string                   `json:"backup"`
	Errors       int                      `json:"errors"`
	Success      int                      `json:"success"`
	Switched     bool                     `json:"switched"`
	Last         int64                    `json:"last"`
	PrimaryMS    int64                    `json:"primary_ms"`
	BackupMS     int64                    `json:"backup_ms"`
	Lead         int                      `json:"lead"`
}

func (c resolverSettings) valid() bool {
	if len(c.Checks) > 8 || len(c.Clients) > 16 || len(c.Rules) > 48 || c.Enabled && len(c.Rules) == 0 || c.Clients == nil || c.Rules == nil || c.Checks == nil {
		return false
	}
	seen := map[string]bool{}
	for _, r := range c.Rules {
		if !r.valid() || seen[r.Domain] {
			return false
		}
		seen[r.Domain] = true
	}
	for _, client := range c.Clients {
		f := strings.Fields(client)
		if len(f) != 2 || client != strings.Join(f, " ") || !lanMAC.MatchString(f[1]) || seen[client] {
			return false
		}
		if ip, e := netip.ParseAddr(f[0]); e != nil || !ip.Is4() || !ip.IsPrivate() {
			return false
		}
		seen[client] = true
	}
	for _, r := range c.Checks {
		if !r.validSites() || !peerfeed.ValidKey(r.Key) || seen[r.Key] || !lanPeerID.MatchString(r.Primary) || !r.allowed(nil) {
			return false
		}
		seen[r.Key] = true
	}
	return true
}
func (c resolverSettings) stamp() string { return policyRevision(M{"tools": c}) }
func (s *Service) toolsPath(realm string) string {
	return filepath.Join(s.state, "list-tools-"+realm+".json")
}
func (s *Service) toolSettings(realm string) (resolverSettings, error) {
	c := resolverSettings{Clients: []string{}, Checks: []probeRule{}, Rules: []dnsRule{}}
	if !serviceScopeRE.MatchString(realm) {
		return c, E(fleetStale, 409)
	}
	path := s.toolsPath(realm)
	info, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return c, nil
	}
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 65536 {
		return c, E(dnsSettingsBad)
	}
	f, e := os.Open(path)
	if e != nil {
		return c, E(dnsSettingsBad)
	}
	defer f.Close()
	if !catalogDecode(f, 65536, &c) || !c.valid() {
		return c, E(dnsSettingsBad)
	}
	return c, nil
}
func (t *toolRuntime) set(realm string, c resolverSettings) {
	rev := c.stamp()
	t.mu.Lock()
	defer t.mu.Unlock()
	if realm != t.realm || rev != t.revision {
		if t.pool != nil {
			t.pool.close()
		}
		t.pool = newDNSPool()
		t.realm = realm
		t.revision = rev
		t.logging = c.Journal
		t.journal = nil
		t.totals = map[string]uint64{}
		t.usage = nil
		t.ports = nil
		t.health = map[string]sourceHealth{}
	}
}
func (t *toolRuntime) observe(realm, device, host, via, list string, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.realm == "" && realm != "" {
		t.realm = realm
		t.revision = resolverSettings{Clients: []string{}, Checks: []probeRule{}, Rules: []dnsRule{}}.stamp()
		t.totals = map[string]uint64{}
		t.usage = nil
		t.health = map[string]sourceHealth{}
		t.pool = newDNSPool()
	}
	if t.realm != realm || realm == "" {
		return
	}
	if list != "" && (len(t.totals) < 1024 || t.totals[list] != 0) {
		t.totals[list]++
		if t.usage == nil {
			t.usage = map[string]*listUsage{}
		}
		if t.usage[list] == nil {
			t.usage[list] = &listUsage{}
		}
		t.usage[list].add(time.Now().Unix(), ok)
	}
	if t.logging {
		if len(t.journal) == 128 {
			copy(t.journal, t.journal[1:])
			t.journal = t.journal[:127]
		}
		t.journal = append(t.journal, M{"at": time.Now().Unix(), "device": device, "host": host, "via": via, "list": list, "ok": ok})
	}
}
func allowedToolClients(c M) []string {
	var out []string
	if gs(c, "mode") == "selected" {
		for _, row := range strList(c["devices"]) {
			if lanDeviceMode(c, row) != "deny" {
				out = append(out, row)
			}
		}
	}
	return out
}
func checkPairs(c M) map[string][]string {
	options := map[string][]string{}
	for _, v := range gm(c, "public_lists") {
		row, _ := v.(M)
		for key := range gm(c, "public_primary") {
			id := gs(gm(c, "public_primary"), key)
			if !slices.Contains(strList(row[id]), key) {
				continue
			}
			for other, values := range row {
				if other != id && slices.Contains(strList(values), key) {
					options[key] = append(options[key], other)
				}
			}
		}
	}
	for k, v := range options {
		options[k] = netUnique(v)
	}
	return options
}
func (s *Service) listTools(ctx context.Context, p M) (M, error) {
	if !s.profileGate.TryRLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.profileGate.RUnlock()
	snap, e := s.ts.snapshot(false)
	if e != nil || !s.catalogOnline(snap) {
		return nil, E(fleetOffline, 409)
	}
	realm := lanPeerRealm(snap)
	if gs(p, "realm") != realm {
		return nil, E(fleetStale, 409)
	}
	if !s.tools.config.TryLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.tools.config.Unlock()
	c, e := s.toolSettings(realm)
	if e != nil {
		return nil, e
	}
	s.tools.set(realm, c)
	lan := s.lanCurrent()
	if gs(lan, "peer_realm") != "" && gs(lan, "peer_realm") != realm {
		lan = nil
	}
	clients, pairs := allowedToolClients(lan), checkPairs(lan)
	rev := policyRevision(M{"realm": realm, "settings": c, "lan": lanRevision(lan)})
	op := gs(p, "op")
	if op != "view" && gs(p, "revision") != rev {
		return nil, E(fleetStale, 409)
	}
	switch op {
	case "view":
		labels := M{}
		for _, peer := range nativeMaps(snap["peers"]) {
			labels[idOf(peer)] = gs(peer, "HostName")
		}
		s.tools.mu.Lock()
		defer s.tools.mu.Unlock()
		return M{"revision": rev, "settings": c, "clients": clients, "primary": lan["public_primary"], "peers": labels, "pairs": pairs, "ports": slices.Clone(s.tools.ports), "health": maps.Clone(s.tools.health), "recent": slices.Clone(s.tools.journal), "totals": maps.Clone(s.tools.totals), "usage": s.tools.listUsage(time.Now().Unix())}, nil
	case "traffic":
		if len(p) != 3 {
			return nil, E(dnsSettingsBad)
		}
		return s.listTraffic(ctx, snap, lan), nil
	case "traffic_history":
		hours := map[string]int64{"day": 24, "week": 168, "month": 720}[gs(p, "period")]
		selector, single := p["selector"].(string)
		if hours == 0 || single && (!serviceScopeRE.MatchString(selector) || len(p) != 5) || !single && len(p) != 4 {
			return nil, E(dnsSettingsBad)
		}
		index := s.trafficIndex(snap, lan, true)
		if single {
			index.rows = slices.DeleteFunc(index.rows, func(row *trafficList) bool { return row.series != selector })
			if len(index.rows) != 1 {
				return nil, E(fleetStale, 409)
			}
		}
		s.monitor.historyMu.Lock()
		defer s.monitor.historyMu.Unlock()
		h := s.bindMonitor(realm)
		return h.lists.view(time.Now().Unix(), hours, index, h.archive), nil
	case "compare":
		k, host, id := gs(p, "key"), gs(p, "host"), gs(p, "backup")
		primary := gs(gm(lan, "public_primary"), k)
		r := probeRule{Key: k, Primary: primary, Host: host, Backup: id}
		expected := 6
		if raw, exists := p["others"]; exists {
			others, valid := lanGroupStrings(raw)
			if !valid {
				return nil, E(dnsSettingsBad)
			}
			r.Others = others
			expected++
		}
		if raw, exists := p["sites"]; exists {
			extra, valid := netStrings(raw)
			if !valid || len(extra) == 0 {
				return nil, E(dnsSettingsBad)
			}
			r.Sites = extra
			expected++
		}
		if _, exists := p["speed"]; exists {
			if !gb(p, "speed") {
				return nil, E(dnsSettingsBad)
			}
			r.Speed = true
			expected++
		}
		if len(p) != expected || !r.validSites() || !r.eligible(pairs[k]) {
			return nil, E(dnsSettingsBad)
		}
		times, measurements := r.measureAll(ctx, r.sources(), s.measureProbe(realm))
		return M{"primary": times[primary], "backup": times[id], "times": times, "measurements": measurements}, nil
	case "clear":
		if len(p) != 4 || !gb(p, "confirm") {
			return nil, E(dnsSettingsBad)
		}
		s.tools.mu.Lock()
		s.tools.journal = nil
		s.tools.totals = map[string]uint64{}
		s.tools.usage = nil
		s.tools.mu.Unlock()
	case "save":
		var next resolverSettings
		if len(p) != 5 || !gb(p, "confirm") || !catalogDecode(strings.NewReader(string(jsonBytes(p["settings"]))), 65536, &next) || !next.valid() {
			return nil, E(dnsSettingsBad)
		}
		for _, row := range next.Clients {
			if !slices.Contains(clients, row) {
				return nil, E(fleetStale, 409)
			}
		}
		for _, r := range next.Checks {
			if r.Primary != gs(gm(lan, "public_primary"), r.Key) || !r.eligible(pairs[r.Key]) {
				return nil, E(fleetStale, 409)
			}
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if e = writeJSON(s.toolsPath(realm), next); e != nil {
			return nil, E(fleetSaveError)
		}
		if got, err := s.toolSettings(realm); err != nil || !netEqual(got, next) {
			return nil, E(fleetSaveError)
		}
		s.tools.set(realm, next)
		s.tools.mu.Lock()
		select {
		case s.tools.wake <- struct{}{}:
		default:
		}
		s.tools.mu.Unlock()
	case "test":
		host := gs(p, "host")
		if !validWebName(host) || len(p) != 4 {
			return nil, E(dnsSettingsBad)
		}
		v := diagnoseSite(ctx, host, snap, s.tun)
		if r := chooseDNS(c.Rules, host); r != nil && c.Enabled {
			v["resolver"] = r.Server
		}
		cfg, err := s.publicConfig(snap)
		if err != nil {
			return nil, err
		}
		var matches []string
		ip, _ := netip.ParseAddr(gs(v, "ip"))
		for _, row := range nativeMaps(cfg["catalog"]) {
			if !gb(row, "enabled") {
				continue
			}
			for _, entry := range strList(row["entries"]) {
				prefix, e := netip.ParsePrefix(entry)
				if e == nil && prefix.Contains(ip) || host == entry || strings.HasSuffix(host, "."+entry) {
					matches = append(matches, gs(row, "name"))
					break
				}
			}
		}
		v["lists"] = matches
		return v, nil
	default:
		return nil, E(dnsSettingsBad)
	}
	return M{"saved": true}, nil
}

func (s *Service) probeSource(ctx context.Context, realm, id, host string) string {
	data, e := s.fleetExtraView(ctx, M{"realm": realm, "source": id, "kind": "probe", "params": M{"action": "head", "host": host}})
	if e != nil {
		return "unknown"
	}
	raw, ok := data.(json.RawMessage)
	var reply struct {
		Status int
		Stage  string
	}
	if !ok || json.Unmarshal(raw, &reply) != nil {
		return "unknown"
	}
	if reply.Stage == "done" && reply.Status >= 200 && reply.Status < 400 {
		return "ok"
	}
	if reply.Stage == "restricted" || reply.Stage == "" {
		return "unknown"
	}
	return "failed"
}
func healthStep(h sourceHealth, a, b string, now int64) sourceHealth {
	if now-h.Last > 300 || h.Last > now {
		h = sourceHealth{}
	}
	h.Main = a
	h.Next = b
	h.Last = now
	if a == "failed" && b == "ok" {
		h.Errors = min(h.Errors+1, 2)
	} else {
		h.Errors = 0
	}
	if a == "ok" {
		h.Success = min(h.Success+1, 2)
	} else {
		h.Success = 0
	}
	if h.Errors >= 2 {
		h.Switched = true
	}
	if h.Success >= 2 || b != "ok" || a == "unknown" {
		h.Switched = false
	}
	return h
}
func (s *Service) watchToolProbes(ctx context.Context) {
	ticker := time.NewTimer(90 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.probeLists(ctx)
			ticker.Reset(90 * time.Second)
		}
	}
}
func (s *Service) probeLists(ctx context.Context) {
	if paths, _ := filepath.Glob(filepath.Join(s.state, "list-tools-*.json")); len(paths) == 0 {
		return
	}
	snap, e := s.ts.snapshot(false)
	if e != nil {
		return
	}
	realm := lanPeerRealm(snap)
	c, e := s.toolSettings(realm)
	if e != nil || len(c.Checks) == 0 {
		return
	}
	rev := c.stamp()
	probe := s.measureProbe(realm)
	for _, r := range c.Checks {
		lan := s.lanCurrent()
		if gs(lan, "peer_realm") != realm || gs(gm(lan, "public_primary"), r.Key) != r.Primary {
			continue
		}
		s.tools.mu.Lock()
		valid := s.tools.revision == rev && s.tools.realm == realm
		s.tools.mu.Unlock()
		if !valid || ctx.Err() != nil {
			return
		}
		times, measurements := r.measureAll(ctx, checkPairs(lan)[r.Key], probe)
		if ctx.Err() != nil {
			return
		}
		s.tools.mu.Lock()
		if s.tools.revision == rev && s.tools.realm == realm {
			old := s.tools.health[r.Key]
			h := r.choose(old, times, measurements, time.Now().Unix())
			h.Measurements = measurements
			s.tools.health[r.Key] = h
		}
		s.tools.mu.Unlock()
	}
}
func (s *Service) markStandby(c, routes M) {
	realm := gs(c, "peer_realm")
	if s == nil || realm == "" || len(gm(c, "public_primary")) == 0 || gb(routes, "!overflow") {
		return
	}
	cfg, err := s.toolSettings(realm)
	if err != nil {
		return
	}
	rev := cfg.stamp()
	s.tools.mu.Lock()
	defer s.tools.mu.Unlock()
	if s.tools.realm != realm || s.tools.revision != rev {
		return
	}
	pairs := checkPairs(c)
	for _, r := range cfg.Checks {
		h := s.tools.health[r.Key]
		id := r.Backup
		if len(r.Others) > 0 {
			id = h.Selected
			if !slices.Contains(r.sources()[1:], id) {
				continue
			}
		}
		if age := time.Since(time.Unix(h.Last, 0)); h.Switched && age >= 0 && age < 240*time.Second && gs(gm(c, "public_primary"), r.Key) == r.Primary && slices.Contains(pairs[r.Key], id) && slices.ContainsFunc(strList(routes[listRouteKey(id, r.Key)]), namedPublicRoute) {
			routes["!standby:"+r.Key] = []string{id}
		}
	}
}

// Already under toolRuntime.mu. Keep counters, not a second query log.
type listUsage struct {
	last     int64
	failures uint64
	buckets  [24]struct {
		hour     int64
		requests uint64
	}
}

func (v *listUsage) add(at int64, ok bool) {
	if at <= 0 {
		return
	}
	v.last = at
	if !ok {
		v.failures++
	}
	hr := at / 3600
	b := &v.buckets[hr%24]
	if b.hour != hr {
		b.hour = hr
		b.requests = 0
	}
	b.requests++
}
func (t *toolRuntime) listUsage(now int64) M {
	result := M{}
	for name, v := range t.usage {
		var n uint64
		for _, b := range v.buckets {
			if age := now/3600 - b.hour; age >= 0 && age < 24 {
				n += b.requests
			}
		}
		result[name] = M{"last": v.last, "failed": v.failures, "recent": n}
	}
	return result
}
