package main

import (
	"net/netip"
	"path/filepath"
	"strings"
)

const (
	fleetNetInvalid   = "Проверьте параметры удалённого роутера."
	fleetNetUnchanged = "Выбранные параметры уже действуют."
	fleetNetExit      = "Сначала проверьте резервирование и выбор выхода на самом роутере."
	fleetNetRoutes    = "Укажите частные IPv4 или IPv6 подсети без повторов и пересечений."
	fleetNetLimit     = 128
)

// Only a closed set of client preferences is shared. In particular this
// must never forward raw debug prefs, server addresses or access credentials.
func fleetNetSettings(snap M) M {
	p := gm(snap, "prefs")
	return M{
		"accept_dns": gb(p, "CorpDNS"), "accept_routes": gb(p, "RouteAll"),
		"snat": !gb(p, "NoSNAT"), "stateful": !gb(p, "NoStatefulFiltering"),
		"exit_node": gs(p, "ExitNodeID"), "allow_lan": gb(p, "ExitNodeAllowLANAccess"),
		"advertise_exit": gb(snap, "exit_advertised"),
	}
}

func fleetNetExitLocked(snap, failover M) bool {
	p := gm(snap, "prefs")
	ip, err := netip.ParseAddr(gs(p, "ExitNodeIP"))
	routes := strList(p["AdvertiseRoutes"])
	return gb(failover, "enabled") || gs(p, "ExitNodeExpression") != "" || err == nil && !ip.IsUnspecified() ||
		contains(routes, "0.0.0.0/0") != contains(routes, "::/0")
}

func fleetNetPrivate(raw string) bool {
	p, err := netip.ParsePrefix(raw)
	if err != nil || p.Masked().String() != raw || p.Addr().Is4In6() {
		return false
	}
	if p.Addr().Is4() {
		return lanPrivateRoute(raw)
	}
	return p.Addr().IsPrivate() && p.Bits() >= 7 && !p.Overlaps(netip.MustParsePrefix("fd7a:115c:a1e0::/48"))
}

// The remote subnet editor owns only private subnets. Public, 4via6,
// App Connector and Exit Node announcements are never derived from its text.
func fleetNetRoutesOf(snap M) (private, other []string) {
	private = []string{}
	for _, raw := range publicLive(snap) {
		if fleetNetPrivate(raw) {
			private = append(private, raw)
		} else {
			other = append(other, raw)
		}
	}
	return
}

func fleetNetListID(row M) string {
	return policyRevision(M{"name": gs(row, "name"), "kind": gs(row, "kind")})
}
func fleetNetListAllowed(row M) bool {
	return gs(row, "kind") == "dns" || gs(row, "kind") == "list" && gs(row, "policy") != ""
}

func fleetNetRevision(snap, lan, pub, egress, failover M) string {
	return policyRevision(M{"realm": lanPeerRealm(snap), "prefs": gm(snap, "prefs"), "lan": lanRevision(lan), "publication": pub, "egress": egress, "failover": failover})
}

func (s *Service) fleetNetworkView(snap M) M {
	lan := s.lanCurrent()
	pub, err := s.publicConfig(snap)
	egress := readJSON(filepath.Join(s.state, "egress.json"))
	failover := readJSON(s.exitPath())
	routes, _ := fleetNetRoutesOf(snap)
	locked := err != nil || pub["pending"] != nil || len(routes) > fleetNetLimit || gb(gm(gm(snap, "prefs"), "AppConnector"), "Advertise")
	if len(routes) > fleetNetLimit {
		routes = []string{}
	}
	exits, lists := []M{}, []M{}
	for _, peer := range peersOf(snap) {
		id := gs(peer, "ID")
		if gb(peer, "ExitNodeOption") && lanPeerID.MatchString(id) && len(exits) < fleetNetLimit {
			exits = append(exits, M{"id": id, "name": fleetLabel(gs(peer, "HostName")), "online": gb(peer, "Online") && !gb(peer, "Expired")})
		}
	}
	for _, row := range nativeMaps(pub["catalog"]) {
		if len(lists) == fleetNetLimit {
			break
		}
		if row["kind"] != "list" && row["kind"] != "dns" {
			continue
		}
		name := fleetNetListLabel(row)
		if name == "" {
			continue
		}
		lists = append(lists, M{"id": fleetNetListID(row), "name": name, "enabled": gb(row, "enabled"), "policy": fleetLabel(strings.TrimPrefix(gs(row, "policy"), "policy:")), "available": pub["pending"] == nil && fleetNetListAllowed(row)})
	}
	view := M{"revision": fleetNetRevision(snap, lan, pub, egress, failover), "settings": fleetNetSettings(snap),
		"exits": exits, "failover": fleetNetExitLocked(snap, failover), "routes": routes, "routes_locked": locked,
		"devices": fleetNetDevices(lan), "lists": lists}
	if !lanDynamic(lan) || gs(lan, "peer_realm") == lanPeerRealm(snap) {
		view["access"] = fleetLANAccess(lan)
	}
	return view
}

func fleetNetBooleans(m M, keys ...string) bool {
	for _, key := range keys {
		if _, ok := m[key].(bool); !ok {
			return false
		}
	}
	return true
}

func fleetNetworkValid(m M) bool {
	fields := 8
	if _, ok := m["access"]; ok {
		fields++
		if !fleetLANAccessValid(gm(m, "access"), nativeMaps(m["devices"])) {
			return false
		}
	}
	if len(m) != fields || !serviceScopeRE.MatchString(gs(m, "revision")) || !fleetNetBooleans(m, "failover", "routes_locked") {
		return false
	}
	p := gm(m, "settings")
	id, ok := p["exit_node"].(string)
	if !ok || id != "" && !lanPeerID.MatchString(id) || len(p) != 7 || !fleetNetBooleans(p, "accept_dns", "accept_routes", "snat", "stateful", "allow_lan", "advertise_exit") {
		return false
	}
	routes, ok := netStrings(m["routes"])
	if !ok || routes == nil || len(routes) > fleetNetLimit || len(routeSet(routes)) != len(routes) {
		return false
	}
	for _, r := range routes {
		if !fleetNetPrivate(r) {
			return false
		}
	}
	for _, key := range []string{"devices", "exits", "lists"} {
		rows := nativeMaps(m[key])
		switch v := m[key].(type) {
		case []M:
			if v == nil {
				return false
			}
		case []any:
			if v == nil || len(v) != len(rows) {
				return false
			}
		default:
			return false
		}
		if len(rows) > fleetNetLimit || key == "devices" && len(rows) > 16 {
			return false
		}
		seen := map[string]bool{}
		for _, row := range rows {
			id := gs(row, "id")
			name, ok := row["name"].(string)
			// A device label is the IPv4 part of the enrolled identifier,
			// checked below. Free-form labels must not contain addresses.
			if seen[id] || !ok || key != "devices" && fleetLabel(name) != name {
				return false
			}
			seen[id] = true
			switch key {
			case "exits":
				if len(row) != 3 || !lanPeerID.MatchString(id) || !fleetNetBooleans(row, "online") {
					return false
				}
			case "lists":
				policy, ok := row["policy"].(string)
				if len(row) != 5 || !ok || fleetLabel(policy) != policy || !serviceScopeRE.MatchString(id) || !fleetNetBooleans(row, "enabled", "available") {
					return false
				}
			case "devices":
				ip, mac, _ := strings.Cut(id, " ")
				addr, e := netip.ParseAddr(ip)
				if len(row) != 7 || e != nil || !addr.Is4() || ip != name || !lanMAC.MatchString(mac) || !fleetNetBooleans(row, "external", "grouped", "filtered", "limited") {
					return false
				}
				switch gs(row, "mode") {
				case "manual", "all", "peers", "mixed", "deny":
				default:
					return false
				}
			}
		}
	}
	return true
}
