package main

import (
	"context"
	"net"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/net/dns/dnsmessage"
)

func (s *Service) encryptedTargets(ctx context.Context, wanted map[dnsAddress]*bridgeDNS) map[dnsAddress]*bridgeDNS {
	if s.updateActive() {
		return wanted
	}
	if files, _ := filepath.Glob(filepath.Join(s.state, "list-tools-*.json")); len(files) == 0 && len(wanted) == 0 {
		return wanted
	}
	snap, e := s.ts.snapshot(false)
	if e != nil || !s.catalogOnline(snap) {
		return wanted
	}
	realm := lanPeerRealm(snap)
	s.tools.config.Lock()
	cfg, e := s.toolSettings(realm)
	if e == nil {
		s.tools.set(realm, cfg)
	}
	s.tools.config.Unlock()
	if e != nil || !cfg.Enabled || ctx.Err() != nil {
		return wanted
	}
	if wanted == nil {
		wanted = map[dnsAddress]*bridgeDNS{}
	}
	key := dnsAddress{"lo", net.JoinHostPort("127.0.0.1", securePort)}
	rev := cfg.stamp()
	wanted[key] = &bridgeDNS{realm: realm, upstreams: cfg.Rules, toolRevision: rev, clients: map[string]clientDNS{"127.0.0.1": {}}}
	if len(cfg.Clients) == 0 || fileExists(filepath.Join(s.state, "lan-access-pending.json")) {
		return wanted
	}
	c := s.lanCurrent()
	if gs(c, "peer_realm") != "" && gs(c, "peer_realm") != realm {
		return wanted
	}
	n := networkRuntime{Service: s, exec: run, hookRoot: "/"}
	addresses, e := n.addresses()
	if e != nil {
		return wanted
	}
	for _, row := range allowedToolClients(c) {
		if !slices.Contains(cfg.Clients, row) {
			continue
		}
		f := strings.Fields(row)
		bridge := lanDevBridge(c, row)
		if len(f) != 2 || !lanBridgeRE.MatchString(bridge) {
			continue
		}
		ip, e := netip.ParseAddr(f[0])
		if e != nil {
			continue
		}
		for _, a := range addresses {
			if a.dev != bridge || !a.addr.Addr().IsPrivate() || !a.addr.Contains(ip) || a.addr.Addr() == ip {
				continue
			}
			k := dnsAddress{bridge, net.JoinHostPort(a.addr.Addr().String(), securePort)}
			if wanted[k] == nil {
				wanted[k] = &bridgeDNS{realm: realm, revision: policyRevision(c), toolRevision: rev, upstreams: cfg.Rules, clients: map[string]clientDNS{}}
			}
			wanted[k].clients[f[0]] = clientDNS{mac: f[1]}
		}
	}
	return wanted
}
func (s *Service) routeDNS(ctx context.Context, cfg *bridgeDNS, client clientDNS, host string, pkt []byte) []byte {
	q, name, ok := resolverQuestion(pkt)
	if !ok {
		return nil
	}
	if len(cfg.upstreams) != 0 {
		s.tools.mu.Lock()
		pool := s.tools.pool
		live := s.tools.realm == cfg.realm && s.tools.revision == cfg.toolRevision
		s.tools.mu.Unlock()
		if !live || s.updateActive() {
			return nil
		}
		r := chooseDNS(cfg.upstreams, name)
		if r == nil {
			return dnsError(pkt, q, dnsmessage.RCodeRefused)
		}
		if pool == nil {
			return nil
		}
		select {
		case pool.slots <- struct{}{}:
			defer func() { <-pool.slots }()
		default:
			return dnsError(pkt, q, dnsmessage.RCodeServerFailure)
		}
		res := pool.encryptedAnswer(ctx, *r, q, pkt)
		s.tools.mu.Lock()
		stillCurrent := s.tools.pool == pool
		s.tools.mu.Unlock()
		if !stillCurrent {
			return nil
		}
		s.tools.observe(cfg.realm, host, name, r.Server, "", len(res) > 3 && res[3]&15 == 0)
		if res == nil {
			return dnsError(pkt, q, dnsmessage.RCodeServerFailure)
		}
		return res
	}
	if client.table == nil {
		return nil
	}
	hit := client.table.Match(name)
	answer, ok := client.table.Answer(ctx, pkt, cfg.dial, listPrefix, listDomain)
	if hit != nil {
		s.tools.observe(cfg.realm, host, name, hit.Peer, hit.List.Name, ok)
	}
	if !ok {
		return nil
	}
	return answer
}
func (s *Service) dnsStatus(running map[dnsAddress]*dnsEndpoint) {
	var ports []string
	for k, ep := range running {
		if conf := ep.current.Load(); conf != nil && len(conf.upstreams) > 0 {
			ports = append(ports, k.addr)
		}
	}
	slices.Sort(ports)
	s.tools.mu.Lock()
	s.tools.ports = ports
	s.tools.mu.Unlock()
}
func smallDNSUDP(a []byte) []byte {
	if len(a) <= 512 {
		return a
	}
	var m dnsmessage.Parser
	h, e := m.Start(a)
	if e != nil {
		return nil
	}
	q, e := m.Question()
	if e != nil {
		return nil
	}
	h.Truncated = true
	reply := dnsmessage.Message{Header: h, Questions: []dnsmessage.Question{q}}
	v, _ := reply.Pack()
	return v
}
