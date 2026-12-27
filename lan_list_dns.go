package main

import (
	"context"
	"encoding/binary"
	"io"
	"maps"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"tailscalekeen/internal/peerfeed"
	"tailscalekeen/internal/sitedns"
)

// The optional split DNS endpoint does not intercept port 53. It is
// addressed explicitly by a LAN client's conditional DNS forwarder.
const lanDNSPort = "42588"

type clientDNS struct {
	mac   string
	table *sitedns.Table
}
type bridgeDNS struct {
	realm, toolRevision string
	upstreams           []dnsRule
	revision            string
	dial                peerfeed.Dial
	clients             map[string]clientDNS
}
type dnsEndpoint struct {
	current atomic.Pointer[bridgeDNS]
	stop    context.CancelFunc
}
type dnsAddress struct{ bridge, addr string }

func lanDNSRows(c M, raw any) error {
	clients, ok := netStrings(raw)
	if !ok || len(clients) > 16 {
		return E(listChoiceInvalid)
	}
	for _, row := range clients {
		if len(gm(gm(c, "public_lists"), row)) == 0 || !slices.Contains(strList(c["devices"]), row) || lanDeviceMode(c, row) == "deny" {
			return E(listChoiceInvalid)
		}
	}
	if len(clients) > 0 {
		c["public_dns"] = netUnique(clients)
	}
	return nil
}
func clientTable(c, snap M, row string, lists map[string][]peerfeed.List) *sitedns.Table {
	table := &sitedns.Table{Until: time.Now().Add(60 * time.Second)}
	choices := chosenLists(c, row)
	// A domain-only list can start without any granted IPs. Select one
	// catalog for DNS learning, but give it no additional address grants.
	if len(gm(c, "public_primary")) > 0 {
		selected := gm(gm(c, "public_lists"), row)
		candidates := map[string]string{}
		for id, raw := range selected {
			if !listPeer(snap, id).IsValid() {
				continue
			}
			have := map[string]bool{}
			for _, l := range lists[id] {
				have[l.Key] = true
			}
			for _, k := range strList(raw) {
				want := gs(gm(c, "public_primary"), k)
				if want == "" || choices[k] != "" || !have[k] || !slices.Contains(strList(selected[want]), k) {
					continue
				}
				if old := candidates[k]; old == "" || id == want || old != want && id < old {
					candidates[k] = id
				}
			}
		}
		for k, id := range candidates {
			choices[k] = id
		}
	}
	for id, raw := range gm(gm(c, "public_lists"), row) {
		keys := slices.DeleteFunc(slices.Clone(strList(raw)), func(k string) bool { return choices[k] != "" && choices[k] != id })
		if len(keys) == 0 {
			continue
		}
		ip := listPeer(snap, id)
		if !ip.IsValid() {
			return nil
		}
		found := 0
		for _, l := range lists[id] {
			if !slices.Contains(keys, l.Key) {
				continue
			}
			found++
			advertised := make(map[netip.Prefix]bool, len(l.Routes))
			for _, raw := range l.Routes {
				if p, e := netip.ParsePrefix(raw); e == nil && listPrefix(p) {
					advertised[p] = true
				}
			}
			var grants []netip.Prefix
			for _, route := range strList(gm(c, "peer_routes")[listRouteKey(id, l.Key)]) {
				if prefix, e := netip.ParsePrefix(route); e == nil && listPrefix(prefix) {
					for bits := prefix.Bits(); bits >= 14; bits-- {
						if advertised[netip.PrefixFrom(prefix.Addr(), bits).Masked()] {
							grants = append(grants, prefix)
							break
						}
					}
				}
			}
			table.Add(sitedns.Binding{Peer: id, IP: ip, List: l, Allowed: grants})
		}
		// The catalog validator guarantees unique keys. A missing list may
		// contain a narrower suffix than a different peer's parent domain.
		if found != len(keys) {
			return nil
		}
	}
	return table
}
func (s *Service) dnsTargets(ctx context.Context) map[dnsAddress]*bridgeDNS {
	c := s.lanCurrent()
	if gs(c, "mode") != "selected" || len(strList(c["public_dns"])) == 0 || s.updateActive() || fileExists(filepath.Join(s.state, "lan-access-pending.json")) {
		return nil
	}
	snap, e := s.ts.snapshot(false)
	if e != nil || lanPeerRealm(snap) != gs(c, "peer_realm") || !gb(gm(snap, "prefs"), "RouteAll") {
		return nil
	}
	n := networkRuntime{Service: s, exec: run, hookRoot: "/"}
	addresses, e := n.addresses()
	if e != nil {
		return nil
	}
	wanted := selectedKeys(c)
	lists := querySelections(ctx, wanted, func(ctx context.Context, id string) ([]peerfeed.List, error) {
		return remoteLists(ctx, s.tun, snap, id)
	})
	// Each result belongs to this refresh. Prepare it once, before sharing
	// immutable slices between client tables.
	for _, catalog := range lists {
		for _, list := range catalog {
			slices.Sort(list.Domains)
		}
	}
	endpoints := map[dnsAddress]*bridgeDNS{}
	for _, row := range strList(c["public_dns"]) {
		fields := strings.Fields(row)
		bridge := lanDevBridge(c, row)
		if len(fields) != 2 || !lanBridgeRE.MatchString(bridge) || !lanMAC.MatchString(fields[1]) || lanDeviceMode(c, row) == "deny" {
			continue
		}
		ip, e := netip.ParseAddr(fields[0])
		if e != nil || !ip.IsPrivate() || !ip.Is4() {
			continue
		}
		table := clientTable(c, snap, row, lists)
		if table.Empty() {
			continue
		}
		for _, a := range addresses {
			if a.dev != bridge || !a.addr.Contains(ip) || !a.addr.Addr().IsPrivate() || a.addr.Addr() == ip {
				continue
			}
			key := dnsAddress{bridge, net.JoinHostPort(a.addr.Addr().String(), lanDNSPort)}
			if endpoints[key] == nil {
				endpoints[key] = &bridgeDNS{realm: lanPeerRealm(snap), revision: policyRevision(c), dial: listDialer(s.tun, snap), clients: map[string]clientDNS{}}
			}
			endpoints[key].clients[ip.String()] = clientDNS{fields[1], table}
		}
	}
	return endpoints
}
func arpMatches(body, ip, bridge, mac string) bool {
	for _, line := range strings.Split(body, "\n") {
		f := strings.Fields(line)
		if len(f) == 6 && f[0] == ip && f[5] == bridge && strings.EqualFold(f[3], mac) && (f[2] == "0x2" || f[2] == "0x6") {
			return true
		}
	}
	return false
}
func (s *Service) startListDNS(parent context.Context, key dnsAddress, initial *bridgeDNS) *dnsEndpoint {
	if !lanBridgeRE.MatchString(key.bridge) && (key.bridge != "lo" || key.addr != "127.0.0.1:"+securePort) {
		return nil
	}
	lc := net.ListenConfig{Control: listSocket(key.bridge)}
	u, e := lc.ListenPacket(parent, "udp4", key.addr)
	if e != nil {
		return nil
	}
	l, e := lc.Listen(parent, "tcp4", key.addr)
	if e != nil {
		u.Close()
		return nil
	}
	ctx, cancel := context.WithCancel(parent)
	context.AfterFunc(ctx, func() { u.Close(); l.Close() })
	endpoint := &dnsEndpoint{stop: cancel}
	endpoint.current.Store(initial)
	handle := func(a net.Addr, pkt []byte) []byte {
		cfg := endpoint.current.Load()
		host, _, e := net.SplitHostPort(a.String())
		if e != nil || cfg == nil {
			return nil
		}
		client, ok := cfg.clients[host]
		if !ok {
			return nil
		}
		if key.bridge != "lo" {
			arp, err := os.ReadFile("/proc/net/arp")
			if err != nil || !arpMatches(string(arp), host, key.bridge, client.mac) || cfg.revision != policyRevision(s.lanCurrent()) {
				return nil
			}
		}
		snap, e := s.ts.snapshot(false)
		if e != nil || lanPeerRealm(snap) != cfg.realm || !s.catalogOnline(snap) {
			return nil
		}
		answer := s.routeDNS(ctx, cfg, client, host, pkt)
		if endpoint.current.Load() != cfg {
			return nil
		}
		return answer
	}
	slots := make(chan struct{}, 8)
	go func() {
		buf := make([]byte, 4097)
		for {
			n, remote, err := u.ReadFrom(buf)
			if err != nil {
				return
			}
			if n < 12 || n > 4096 {
				continue
			}
			select {
			case slots <- struct{}{}:
				msg := slices.Clone(buf[:n])
				go func() {
					defer func() { <-slots }()
					if a := handle(remote, msg); a != nil {
						_, _ = u.WriteTo(smallDNSUDP(a), remote)
					}
				}()
			default:
			}
		}
	}()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			select {
			case slots <- struct{}{}:
				go func() {
					defer func() { c.Close(); <-slots }()
					c.SetDeadline(time.Now().Add(4 * time.Second))
					var hdr [2]byte
					if _, e := io.ReadFull(c, hdr[:]); e != nil {
						return
					}
					n := binary.BigEndian.Uint16(hdr[:])
					if n < 12 || n > 4096 {
						return
					}
					msg := make([]byte, n)
					if _, e := io.ReadFull(c, msg); e != nil {
						return
					}
					ans := handle(c.RemoteAddr(), msg)
					if ans == nil {
						return
					}
					binary.BigEndian.PutUint16(hdr[:], uint16(len(ans)))
					_, _ = c.Write(append(hdr[:], ans...))
				}()
			default:
				c.Close()
			}
		}
	}()
	return endpoint
}

func (s *Service) watchListDNS(ctx context.Context) {
	s.tools.mu.Lock()
	wake := make(chan struct{}, 1)
	s.tools.wake = wake
	s.tools.mu.Unlock()
	running := map[dnsAddress]*dnsEndpoint{}
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		wanted := s.encryptedTargets(ctx, s.dnsTargets(ctx))
		for k, current := range running {
			if wanted[k] == nil {
				current.stop()
				delete(running, k)
			}
		}
		for k, v := range wanted {
			if current := running[k]; current != nil {
				old := current.current.Load()
				if old == nil || v.toolRevision == "" || old.realm != v.realm || old.revision != v.revision || old.toolRevision != v.toolRevision || !maps.Equal(old.clients, v.clients) {
					current.current.Store(v)
				}
			} else if ep := s.startListDNS(ctx, k, v); ep != nil {
				running[k] = ep
			}
		}
		s.dnsStatus(running)
		select {
		case <-wake:
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
