package main

import (
	"context"
	"encoding/json"
	"net"
	"net/netip"
	"path/filepath"
	"slices"
	"tailscalekeen/internal/peerfeed"
	"time"
)

// A DNS request needs only its exact named list. The configuration is
// validated by publicConfig and includes unique normalized names. Materialize
// a complete catalog only for enumeration, never for a single lookup.
func (s *Service) listCatalog(snap, cfg M, scope, key string) ([]peerfeed.List, error) {
	addresses := s.publicDNS.forPublication(cfg)
	rows, _ := cfg["catalog"].([]any)
	merged, _ := s.learnedCatalog(cfg, scope)
	var result []peerfeed.List
	live := routeSet(publicLive(snap))
	owned := slices.DeleteFunc(slices.Clone(strList(cfg["owned"])), func(v string) bool { return !live[v] })
	routes := peerfeed.Index(owned, listPrefix)
	remaining := peerfeed.MaxCatalogBytes - 1
	for i, item := range rows {
		row, _ := item.(M)
		if !gb(row, "enabled") || gs(row, "kind") != "list" {
			continue
		}
		if key != "" && key != peerfeed.Key(gs(row, "name")) {
			continue
		}
		if len(result) >= peerfeed.MaxLists {
			return nil, peerfeed.Err
		}
		roots := routeSet(strList(row["entries"]))
		l := routes.NewList(gs(row, "name"), strList(merged[i].(M)["entries"]), addresses)
		if gb(row, "compact") {
			l.Routes = compactListRoutes(l.Routes)
		}
		// Never publish other readers' query history.
		l.Domains = slices.DeleteFunc(l.Domains, func(host string) bool { return !roots[host] })
		// Shared, wide prefixes can expand to thousands of narrower primary
		// routes. Stop at the aggregate budget before retaining more lists.
		encoded, err := json.Marshal(l)
		remaining -= len(encoded) + 1
		if err != nil || remaining < 0 {
			return nil, peerfeed.Err
		}
		result = append(result, l)
	}
	return result, nil
}

func leaseScope(scope string, entries []string, snap M) string {
	// A refresh itself changes AdvertiseRoutes. This must not evict DNS
	// answers for every other list, nor change an existing answer mid-TTL.
	self, prefs := gm(snap, "self"), gm(snap, "prefs")
	return policyRevision(M{"scope": scope, "entries": entries, "realm": lanPeerRealm(snap), "addresses": self["TailscaleIPs"], "dns": gs(self, "DNSName"), "corpDNS": gb(prefs, "CorpDNS"), "routes": gb(prefs, "RouteAll"), "exit": gs(prefs, "ExitNodeID")})
}

func (s *Service) listReply(ctx context.Context, realm string, remote net.Addr, q peerfeed.Request) (peerfeed.Reply, error) {
	none := peerfeed.Reply{}
	a, e := netip.ParseAddrPort(remote.String())
	if e != nil || !a.Addr().Is4() || s.updateActive() {
		return none, peerfeed.Err
	}
	caller := listCaller(ctx, remote.String())
	if caller == "" {
		return none, peerfeed.Err
	}
	snap, e := s.ts.snapshot(false)
	if e != nil || lanPeerRealm(snap) != realm || idOf(gm(snap, "self")) != q.Target || listPeer(snap, caller) != a.Addr() {
		return none, peerfeed.Err
	}
	ids := s.listReaders(snap)
	if !slices.Contains(ids, caller) {
		return none, peerfeed.Err
	}
	cfg, e := s.publicConfig(snap)
	if e != nil || !gb(cfg, "enabled") || cfg["pending"] != nil {
		return none, peerfeed.Err
	}
	scope := listScope(cfg, ids)
	lists, e := s.listCatalog(snap, cfg, scope, q.Key)
	if e != nil || ctx.Err() != nil {
		return none, peerfeed.Err
	}
	var answer []netip.Addr
	var until time.Time
	reply, e := peerfeed.Respond(ctx, q, q.Target, lists, listPrefix, listDomain, func(ctx context.Context, d string) ([]netip.Addr, error) {
		if cached := s.publicLeases.live(leaseScope(scope, strList(cfg["entries"]), snap), d); len(cached) > 0 {
			return cached, nil
		}
		ips, ttl, err := lookupTTL(ctx, "ip4", d)
		answer = ips
		until = time.Now().Add(ttl)
		return ips, err
	}, nil)
	if e != nil || ctx.Err() != nil {
		return none, peerfeed.Err
	}
	after, e := s.publicConfig(snap)
	if e != nil || !gb(after, "enabled") || after["pending"] != nil || listScope(after, s.listReaders(snap)) != scope {
		return none, peerfeed.Err
	}
	if q.Domain != "" {
		for _, entry := range lists {
			if entry.Key == q.Key {
				s.tools.observe(realm, caller, q.Domain, "Tailscale", entry.Name, len(reply.IPv4) > 0)
				break
			}
		}
		root := slices.ContainsFunc(lists, func(l peerfeed.List) bool { return l.Key == q.Key && slices.Contains(l.Domains, q.Domain) })
		learned := !root && s.sharing.discovered.Learn(scope, q.Key, q.Domain)
		// Register only configured names and in-budget subdomains. A response
		// is never served until its route appears in the committed catalog.
		wake := learned
		if root || learned || s.sharing.discovered.Has(scope, q.Key, q.Domain) {
			observed := s.publicLeases.observe(leaseScope(scope, strList(cfg["entries"]), snap), q.Domain+".", answer, until)
			wake = wake || observed && len(reply.IPv4) < len(answer)
		}
		if wake {
			select {
			case s.publicWake <- struct{}{}:
			default:
			}
		}
	}
	return reply, nil
}
func (s *Service) shareTarget() (string, string) {
	if files, _ := filepath.Glob(filepath.Join(s.state, "list-readers-*.json")); len(files) == 0 || s.updateActive() {
		return "", ""
	}
	snap, e := s.ts.snapshot(false)
	if e != nil || len(s.listReaders(snap)) == 0 || !gb(snap, "online") || gs(snap, "backend_state") != "Running" {
		return "", ""
	}
	cfg, e := s.publicConfig(snap)
	if e != nil || !gb(cfg, "enabled") || !hasLists(cfg["catalog"]) {
		return "", ""
	}
	ip := listIP(gm(snap, "self"))
	if !ip.IsValid() {
		return "", ""
	}
	return lanPeerRealm(snap), net.JoinHostPort(ip.String(), peerfeed.Port)
}
func (s *Service) watchLists(ctx context.Context) {
	var current string
	var stop context.CancelFunc
	defer func() {
		if stop != nil {
			stop()
		}
	}()
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		realm, address := s.shareTarget()
		if current != realm+address || s.sharing.listening.Load() == nil {
			if stop != nil {
				stop()
				stop = nil
			}
			s.sharing.listening.Store(nil)
			current = ""
			if address != "" {
				lc := net.ListenConfig{Control: listSocket(s.tun)}
				if ln, e := lc.Listen(ctx, "tcp4", address); e == nil {
					sub, cancel := context.WithCancel(ctx)
					stop = cancel
					current = realm + address
					marker := &realm
					s.sharing.listening.Store(marker)
					go func() {
						defer s.sharing.listening.CompareAndSwap(marker, nil)
						peerfeed.Serve(sub, ln, func(ctx context.Context, addr net.Addr, q peerfeed.Request) (peerfeed.Reply, error) {
							return s.listReply(ctx, realm, addr, q)
						}, listDomain)
					}()
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
