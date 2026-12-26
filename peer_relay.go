package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Relay preferences belong to the current Tailscale profile. Never serialize
// unfiltered LocalAPI replies (they can contain keys and physical endpoints).
const (
	relayOff         = -1 // 0 is an enabled server on a random port
	relayGrant       = "tailscale.com/cap/relay"
	relayStale       = "Сеть или настройки Peer Relay изменились. Обновите данные."
	relayUnavailable = "Не удалось проверить Peer Relay в локальном клиенте Tailscale."
	relayMismatch    = "Права Peer Relay не совпадают с выбором. Проверьте правила сервера."
)

type relayPeer struct {
	ID   string `json:"id"`
	IP   string `json:"ip"`
	Name string `json:"name"`
}

type relayCounters struct {
	Bytes   *uint64 `json:"BytesTx"`
	Packets *uint64 `json:"PacketsTx"`
}
type relaySessions struct {
	UDPPort  *uint16
	Sessions []struct{ Client1, Client2 relayCounters }
}

func readRelaySessions(ctx context.Context, td *taildropAPI) (relaySessions, bool) {
	var raw struct{ UDPPort, Sessions json.RawMessage }
	var sessions relaySessions
	ok := td.metadata(ctx, "debug-peer-relay-sessions", &raw) == nil &&
		json.Unmarshal(raw.UDPPort, &sessions.UDPPort) == nil && json.Unmarshal(raw.Sessions, &sessions.Sessions) == nil &&
		(sessions.UDPPort != nil || len(sessions.Sessions) == 0)
	return sessions, ok
}

// The sessions endpoint counts overlay payload sent by each client once.
// Never mistake a peer-relayed *client* connection for traffic forwarded here.
func (v relaySessions) totals() M {
	var b, p uint64
	for _, s := range v.Sessions {
		for _, c := range []relayCounters{s.Client1, s.Client2} {
			if c.Bytes == nil || c.Packets == nil || *c.Bytes > ^uint64(0)-b || *c.Packets > ^uint64(0)-p {
				return nil
			}
			b += *c.Bytes
			p += *c.Packets
		}
	}
	return M{"bytes": b, "packets": p}
}

var relayMetric = regexp.MustCompile(`^tailscaled_peer_relay_forwarded_(bytes|packets)_total\{transport_in="(udp[46])",\s*transport_out="(udp[46])"\}\s+([0-9]+)$`)

func parseRelayMetrics(text string) M {
	totals := map[string]uint64{}
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		if !strings.HasPrefix(line, "tailscaled_peer_relay_forwarded_") {
			continue
		}
		m := relayMetric.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			return nil
		}
		value, e := strconv.ParseUint(m[4], 10, 64)
		key := m[1] + m[2] + m[3]
		if e != nil || seen[key] || value > ^uint64(0)-totals[m[1]] {
			return nil
		}
		totals[m[1]] += value
		seen[key] = true
	}
	if len(seen) != 8 {
		return nil
	}
	return M{"bytes": totals["bytes"], "packets": totals["packets"]}
}

func readRelayMetrics(ctx context.Context, td *taildropAPI) M {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", dropBase+"usermetrics", nil)
	resp, e := td.client.Do(req)
	if e != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	const max = 256 << 10
	data, e := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if e != nil || len(data) > max {
		return nil
	}
	return parseRelayMetrics(string(data))
}

type relayPrefs struct {
	ControlURL                 string
	RelayServerPort            *uint16
	RelayServerStaticEndpoints []string
}

func (p relayPrefs) port() int {
	if p.RelayServerPort == nil {
		return relayOff
	}
	return int(*p.RelayServerPort)
}

type relayStatus struct {
	BackendState string
	Self         struct {
		ID           string
		Online       bool
		TailscaleIPs []string
		CapMap       map[string]json.RawMessage
	}
	Peer map[string]struct {
		ID, HostName string
		TailscaleIPs []string
	}
}

func relayAddress(ips []string) string {
	if len(ips) == 0 {
		return ""
	}
	ip, e := netip.ParseAddr(ips[0])
	if e != nil || !ip.IsGlobalUnicast() || ip.Is4In6() || ip.Zone() != "" {
		return ""
	}
	return ip.String()
}

func (v relayStatus) devices() ([]relayPeer, bool) {
	peers := make([]relayPeer, 0, len(v.Peer))
	self := relayAddress(v.Self.TailscaleIPs)
	ids := map[string]bool{v.Self.ID: true}
	ips := map[string]bool{self: true}
	for _, p := range v.Peer {
		ip := relayAddress(p.TailscaleIPs)
		// WhoIs and tailscaled both use the first matching address family.
		// Don't infer grants when this profile has mixed address ordering.
		if !dropID.MatchString(p.ID) || ids[p.ID] || ip == "" || ips[ip] || strings.Contains(ip, ":") != strings.Contains(self, ":") {
			return nil, false
		}
		ids[p.ID] = true
		ips[ip] = true
		peers = append(peers, relayPeer{p.ID, ip, p.HostName})
	}
	sort.Slice(peers, func(i, j int) bool { return peers[i].ID < peers[j].ID })
	return peers, true
}

func relayRead(ctx context.Context, td *taildropAPI, snap M) (M, error) {
	var p relayPrefs
	var st relayStatus
	own := gm(snap, "self")
	if td.metadata(ctx, "prefs", &p) != nil || td.metadata(ctx, "status?peers=true", &st) != nil {
		return nil, E(relayUnavailable, 503)
	}
	self := relayAddress(st.Self.TailscaleIPs)
	if p.ControlURL == "" || p.ControlURL != gs(gm(snap, "prefs"), "ControlURL") || st.Self.ID == "" || st.Self.ID != idOf(own) || self == "" || self != relayAddress(strList(own["TailscaleIPs"])) || st.BackendState != gs(snap, "backend_state") || st.Self.Online != gb(snap, "online") {
		return nil, E(relayStale, 409)
	}
	peers, complete := st.devices()
	_, blocked := st.Self.CapMap["disable-relay-server"]
	sessions, ok := readRelaySessions(ctx, td)
	active := ok && sessions.UDPPort != nil && int(*sessions.UDPPort) == p.port()
	url := strings.TrimSuffix(p.ControlURL, "/")
	view := M{"epoch": monitorEpoch(snap), "self": self, "port": p.port(), "endpoints": len(p.RelayServerStaticEndpoints), "supported": ok, "listening": ok && sessions.UDPPort != nil, "active": active, "blocked": blocked, "complete": complete, "peers": peers, "cloud": url == "https://controlplane.tailscale.com" || url == "https://login.tailscale.com", "online": st.BackendState == "Running" && st.Self.Online}
	view["revision"] = policyRevision(view)
	if ok {
		view["sessions"] = len(sessions.Sessions)
		if active {
			view["traffic"] = sessions.totals()
		}
	}
	return view, nil
}

// Pin one socket for the entire transaction, including postchecks and undo.
// Do not fall back to another daemon if the selected socket disappears.
func relayClient(ctx context.Context, snap M, paths ...string) (*taildropAPI, error) {
	if len(paths) == 0 {
		paths = []string{"/var/run/tailscale/tailscaled.sock", "/opt/var/run/tailscale/tailscaled.sock", "/var/run/tailscaled.sock"}
	}
	for _, path := range paths {
		initial, err := os.Stat(path)
		if err != nil || initial.Mode()&os.ModeSocket == 0 {
			continue
		}
		td := newTaildropAPI()
		td.client.Transport.(*http.Transport).DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			conn, e := (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "unix", path)
			if e != nil {
				return nil, e
			}
			current, e := os.Stat(path)
			if e != nil || !os.SameFile(initial, current) {
				conn.Close()
				return nil, E(relayStale, 409)
			}
			return conn, nil
		}
		var st relayStatus
		if td.metadata(ctx, "status?peers=false", &st) == nil && st.Self.ID != "" && st.Self.ID == idOf(gm(snap, "self")) {
			var p relayPrefs
			if td.metadata(ctx, "prefs", &p) == nil && p.ControlURL != "" && p.ControlURL == gs(gm(snap, "prefs"), "ControlURL") {
				return td, nil
			}
		}
	}
	return nil, E(relayUnavailable, 503)
}

func (s *Service) peerRelayView() (M, error) {
	if !s.profileGate.TryRLock() {
		return nil, E(recoveryBusy, 409)
	}
	defer s.profileGate.RUnlock()
	snap, e := s.ts.snapshot(false)
	if e != nil || monitorRealm(snap) == "" {
		return nil, E(relayUnavailable, 503)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	td, e := relayClient(ctx, snap)
	if e != nil {
		return nil, e
	}
	v, e := relayRead(ctx, td, snap)
	if e == nil && gb(v, "active") {
		v["metrics"] = readRelayMetrics(ctx, td)
	}
	return v, e
}

// Inspect every visible peer, including offline ones. No ACL writer is used.
// The source of truth is the server grant as delivered to this relay.
func relayAllowed(ctx context.Context, td *taildropAPI, v M) ([]string, error) {
	peers, ok := v["peers"].([]relayPeer)
	if !ok || !gb(v, "complete") || !gb(v, "online") {
		return nil, E(relayUnavailable, 409)
	}
	ids := []string{}
	for _, p := range peers {
		var w struct {
			Node struct {
				StableID            string
				UnsignedPeerAPIOnly bool
				Addresses           []string
			}
			CapMap map[string]json.RawMessage
		}
		if td.metadata(ctx, "whois?addr="+url.QueryEscape(p.IP), &w) != nil || w.Node.StableID != p.ID || len(w.Node.Addresses) == 0 {
			return nil, E(relayUnavailable, 409)
		}
		addr, e := netip.ParsePrefix(w.Node.Addresses[0])
		if e != nil || !addr.IsSingleIP() || addr.Addr().String() != p.IP {
			return nil, E(relayUnavailable, 409)
		}
		if _, ok := w.CapMap[relayGrant]; ok && !w.Node.UnsignedPeerAPIOnly {
			ids = append(ids, p.ID)
		}
	}
	return ids, nil
}
