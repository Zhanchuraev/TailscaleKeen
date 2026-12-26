package main

import (
	"math"
	"net/netip"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// These are response limits, not limits on the routes a router can advertise.
// Keep the summary cheap: do not run NDMC or enumerate neighbours until a
// permitted operator actually opens the router.
const (
	fleetRouteLimit   = 512
	fleetClientLimit  = 256
	fleetOverlapLimit = 128
)

type fleetReport struct {
	Performance     *fleetPerformance `json:"performance,omitempty"`
	Alerts          int               `json:"alerts,omitempty"`
	ClientVersion   string            `json:"client_version"`
	Uptime          int64             `json:"uptime"`
	Load1           *float64          `json:"load1"`
	MemoryTotal     int64             `json:"memory_total"`
	MemoryAvailable int64             `json:"memory_available"`
	Thermal         *thermalSample    `json:"thermal,omitempty"`
	Recovery        *recoverySummary  `json:"recovery,omitempty"`
	AcceptDNS       bool              `json:"accept_dns"`
	AcceptRoutes    bool              `json:"accept_routes"`
	ExitAdvertised  bool              `json:"exit_advertised"`
	ExitSelected    bool              `json:"exit_selected"`
	AllowLAN        bool              `json:"allow_lan"`
	ShieldsUp       bool              `json:"shields_up"`
	NoSNAT          bool              `json:"no_snat"`
	Routes          []string          `json:"routes"`
	RouteCount      int               `json:"route_count"`
	Clients         []fleetClient     `json:"clients,omitempty"`
	ClientCount     int               `json:"client_count"`
	ClientsError    bool              `json:"clients_error"`
}

type fleetClient struct {
	Name    string `json:"name"`
	IP      string `json:"ip"`
	MAC     string `json:"mac"`
	Segment string `json:"segment"`
	Online  bool   `json:"online"`
	Wake    string `json:"wake,omitempty"`
}

func (v *fleetReport) resources(load, mem string) {
	v.Load1 = nil
	if fields := strings.Fields(load); len(fields) > 0 {
		if f, e := strconv.ParseFloat(fields[0], 64); e == nil && f >= 0 && f <= 1e6 {
			v.Load1 = &f
		}
	}
	// No guess from MemFree: it omits reclaimable buffers and cache.
	total, available := int64(-1), int64(-1)
	for line := range strings.SplitSeq(mem, "\n") {
		f := strings.Fields(line)
		if len(f) != 3 || f[2] != "kB" {
			continue
		}
		n, e := strconv.ParseInt(f[1], 10, 40)
		if e != nil || n < 0 {
			continue
		}
		switch f[0] {
		case "MemTotal:":
			total = n * 1024
		case "MemAvailable:":
			available = n * 1024
		}
	}
	v.MemoryTotal, v.MemoryAvailable = 0, 0
	if total > 0 && available >= 0 && available <= total {
		v.MemoryTotal, v.MemoryAvailable = total, available
	}
}

func fleetSummary(snap M) fleetReport {
	p := gm(snap, "prefs")
	ip, e := netip.ParseAddr(gs(p, "ExitNodeIP"))
	v := fleetReport{
		ClientVersion: versionOf(gs(snap, "version")),
		AcceptDNS:     gb(p, "CorpDNS"), AcceptRoutes: gb(p, "RouteAll"),
		ExitSelected: exitSelected(snap) != "" || e == nil && !ip.IsUnspecified() || gs(p, "ExitNodeExpression") != "" || gs(gm(snap, "exit_status"), "ID") != "",
		AllowLAN:     gb(p, "ExitNodeAllowLANAccess"), ShieldsUp: gb(p, "ShieldsUp"), NoSNAT: gb(p, "NoSNAT"),
		Routes: []string{},
	}
	// AllowedIPs also contains peers' assignments. Only the local client's
	// AdvertiseRoutes reflects what this router is configured to publish.
	var lan, other []string
	var exit4, exit6 bool
	for _, raw := range strList(p["AdvertiseRoutes"]) {
		prefix, err := netip.ParsePrefix(raw)
		if err != nil || prefix.Addr().Is4In6() {
			continue
		}
		prefix = prefix.Masked()
		if prefix.Bits() == 0 {
			if prefix.Addr().Is4() {
				exit4 = true
			} else {
				exit6 = true
			}
			continue
		}
		if prefix.Addr().IsPrivate() {
			lan = append(lan, prefix.String())
		} else {
			other = append(other, prefix.String())
		}
	}
	v.ExitAdvertised = exit4 && exit6
	// A large public DNS list must not crowd out local subnets during
	// comparison. Summaries explicitly report when some entries are omitted.
	for _, items := range [][]string{lan, other} {
		sorted := netPrefixSort(items)
		v.RouteCount += len(sorted)
		v.Routes = append(v.Routes, sorted[:min(len(sorted), fleetRouteLimit-len(v.Routes))]...)
	}
	return v
}

// Keep customer-facing names, including Unicode, but never forward URLs,
// credentials in labels, or unusual delimiters to a management peer.
var fleetLabelRE = regexp.MustCompile(`^[\pL\pN\pM _.,()+@#'-]*$`)

func fleetLabel(s string) string {
	s = routerClientLabel(s)
	if len(s) > 160 || !fleetLabelRE.MatchString(s) || catalogPrivateRE.MatchString(s) || secretRE.MatchString(s) {
		return ""
	}
	return s
}

func (v *fleetReport) inventory(rows []routerClient, targets []wakeTarget) {
	v.ClientCount = len(rows)
	v.Clients = make([]fleetClient, 0, min(len(rows), fleetClientLimit))
	// Ambiguous segments require manual selection in the router's own UI.
	byMAC := map[string]wakeTarget{}
	seen := map[string]int{}
	for _, w := range targets {
		seen[w.MAC]++
		byMAC[w.MAC] = w
	}
	for _, r := range rows {
		seen[r.MAC]++
	}
	for _, r := range rows[:min(len(rows), fleetClientLimit)] {
		c := fleetClient{Name: fleetLabel(r.Name), IP: r.IP, MAC: r.MAC, Segment: fleetLabel(r.Segment), Online: r.Online}
		w, ok := byMAC[r.MAC]
		if ok && seen[r.MAC] == 2 && !r.Online && w.State == "offline" && w.IP == r.IP && !w.ManualBridge && (r.Bridge == "" || r.Bridge == w.Bridge) && serviceScopeRE.MatchString(w.ID) {
			c.Wake = w.ID
		}
		v.Clients = append(v.Clients, c)
	}
}

func (s *Service) fleetReport(snap M, detail bool) (fleetReport, error) {
	if gm(snap, "prefs") == nil || idOf(gm(snap, "self")) == "" {
		return fleetReport{}, E("Недостаточно данных Tailscale для сравнения.", 503)
	}
	v := fleetSummary(snap)
	v.Alerts = s.monitorAlertCount(snap)
	v.Uptime = s.uptime()
	load, _ := os.ReadFile("/proc/loadavg")
	mem, _ := os.ReadFile("/proc/meminfo")
	v.resources(string(load), string(mem))
	v.Thermal = routerThermal("/sys/class/thermal")
	status := s.recoverySummary(snap)
	v.Recovery = &status
	v.Performance = s.performanceReport(snap, time.Now())
	if detail {
		rows, e := s.routerClients()
		if e != nil {
			v.ClientsError = true
		} else {
			var targets []wakeTarget
			for _, row := range rows {
				if !row.Online {
					targets, _ = s.wake().list()
					break
				}
			}
			v.inventory(rows, targets)
		}
	}
	if !v.valid(detail) {
		return fleetReport{}, E("Не удалось проверить данные роутера.", 503)
	}
	return v, nil
}

func (v fleetReport) valid(detail bool) bool {
	if v.ClientVersion != "" && !releaseVersionRE.MatchString(v.ClientVersion) ||
		v.Alerts < 0 || v.Alerts > 1<<20 || v.Uptime < 0 || v.Uptime > 1<<40 ||
		v.Load1 != nil && (math.IsNaN(*v.Load1) || *v.Load1 < 0 || *v.Load1 > 1e6) ||
		v.MemoryTotal < 0 || v.MemoryTotal > 1<<50 || v.MemoryAvailable < 0 || v.MemoryAvailable > v.MemoryTotal ||
		v.Thermal != nil && !v.Thermal.valid() ||
		v.Recovery != nil && !v.Recovery.valid() ||
		v.Performance != nil && !v.Performance.valid() ||
		v.Routes == nil || v.RouteCount < 0 || v.RouteCount > 1<<20 || len(v.Routes) != min(v.RouteCount, fleetRouteLimit) {
		return false
	}
	seen := make(map[string]bool, len(v.Routes))
	for _, text := range v.Routes {
		if len(text) > 48 || seen[text] {
			return false
		}
		p, err := netip.ParsePrefix(text)
		if err != nil || p.Bits() == 0 || p.Addr().Is4In6() || p.Masked().String() != text {
			return false
		}
		seen[text] = true
	}
	if !detail || v.ClientsError {
		return v.ClientCount == 0 && len(v.Clients) == 0 && (detail || !v.ClientsError)
	}
	if v.ClientCount < 0 || v.ClientCount > maxRouterClients || len(v.Clients) != min(v.ClientCount, fleetClientLimit) {
		return false
	}
	targets := map[string]bool{}
	macs := map[string]bool{}
	for _, c := range v.Clients {
		if !utf8.ValidString(c.Name) || len(c.Name) > 160 || fleetLabel(c.Name) != c.Name || !utf8.ValidString(c.Segment) || len(c.Segment) > 160 || fleetLabel(c.Segment) != c.Segment || validWakeMAC(c.MAC) == nil {
			return false
		}
		if c.IP != "" {
			ip, e := netip.ParseAddr(c.IP)
			if e != nil || !ip.Is4() || !ip.IsGlobalUnicast() || ip.String() != c.IP {
				return false
			}
		}
		if hasWake, duplicate := macs[c.MAC]; duplicate && (hasWake || c.Wake != "") {
			return false
		}
		macs[c.MAC] = c.Wake != ""
		if c.Wake != "" {
			if !serviceScopeRE.MatchString(c.Wake) || c.Online || targets[c.Wake] {
				return false
			}
			targets[c.Wake] = true
		}
	}
	return true
}

func fleetCompare(local, remote fleetReport) M {
	differences := []string{}
	for _, x := range []struct {
		name    string
		changed bool
	}{
		{"client_version", local.ClientVersion != remote.ClientVersion},
		{"accept_dns", local.AcceptDNS != remote.AcceptDNS},
		{"accept_routes", local.AcceptRoutes != remote.AcceptRoutes},
		{"exit_advertised", local.ExitAdvertised != remote.ExitAdvertised},
		{"exit_selected", local.ExitSelected != remote.ExitSelected},
		{"allow_lan", local.AllowLAN != remote.AllowLAN},
		{"shields_up", local.ShieldsUp != remote.ShieldsUp},
		{"no_snat", local.NoSNAT != remote.NoSNAT},
	} {
		if x.changed {
			differences = append(differences, x.name)
		}
	}
	overlaps := []M{}
	truncated := local.RouteCount > len(local.Routes) || remote.RouteCount > len(remote.Routes)
	// Parse once. Even with many /32 publications work and reply size are bounded.
	prefixes := func(list []string) []netip.Prefix {
		if len(list) > fleetRouteLimit {
			truncated = true
			list = list[:fleetRouteLimit]
		}
		out := make([]netip.Prefix, 0, len(list))
		for _, s := range list {
			if p, e := netip.ParsePrefix(s); e == nil && p.Bits() > 0 {
				out = append(out, p.Masked())
			}
		}
		return out
	}
	a, b := prefixes(local.Routes), prefixes(remote.Routes)
outer:
	for _, p := range a {
		for _, q := range b {
			if !p.Overlaps(q) {
				continue
			}
			if len(overlaps) == fleetOverlapLimit {
				truncated = true
				break outer
			}
			// Equal prefixes may intentionally provide failover. They are reported
			// separately from stricter subprefixes, never treated as a policy change.
			overlaps = append(overlaps, M{"local": p.String(), "remote": q.String(), "duplicate": p == q})
		}
	}
	return M{"differences": differences, "overlaps": overlaps, "truncated": truncated}
}
