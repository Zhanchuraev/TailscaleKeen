package main

import (
	"context"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Share one bounded hotspot read between concurrent connections. The cache
// never holds ARP or interface state and never falls back to expired rows.
type lanServiceInventory struct {
	mu   sync.Mutex
	read *lanServiceHotspotRead
}

type lanServiceHotspotRead struct {
	done chan struct{}
	at   time.Time
	rows []routerClient
	err  error
}

func (c *lanServiceInventory) hotspot(ctx context.Context, fetch func() ([]routerClient, error)) ([]routerClient, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	r := c.read
	if r != nil {
		select {
		case <-r.done:
			if time.Since(r.at) >= 5*time.Second {
				r = nil
			}
		default:
		}
	}
	if r == nil {
		r = &lanServiceHotspotRead{done: make(chan struct{})}
		c.read = r
		go func() {
			r.rows, r.err = fetch()
			r.at = time.Now()
			close(r.done)
		}()
	}
	c.mu.Unlock()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-r.done:
		return r.rows, r.err
	}
}

type lanServiceNetwork struct {
	bridges map[string]wakeBridge
	local   map[string]bool // router addresses and hardware addresses on any interface
	arp     map[string]*lanServiceNeighbor
}

type lanServiceNeighbor struct{ ip, mac, bridge string }

// Keep both directions of the binding. A second owner, a moved adapter or
// a duplicate entry must not be resolved by taking the last row.
func lanServiceARP(text string) map[string]*lanServiceNeighbor {
	arp := map[string]*lanServiceNeighbor{}
	for line := range strings.Lines(text) {
		f := strings.Fields(line)
		if len(f) != 6 || f[0] == "IP" || f[2] == "0x0" {
			continue
		}
		h := &lanServiceNeighbor{ip: f[0], mac: strings.ToLower(f[3]), bridge: f[5]}
		if f[1] != "0x1" || (f[2] != "0x2" && f[2] != "0x6") {
			h.bridge = ""
		}
		for _, k := range []string{h.ip, h.mac} {
			if _, duplicate := arp[k]; duplicate {
				arp[k] = nil
			} else {
				arp[k] = h
			}
		}
	}
	return arp
}

func currentLANServiceNetwork() (lanServiceNetwork, error) {
	n := lanServiceNetwork{bridges: map[string]wakeBridge{}, local: map[string]bool{}}
	ifaces, err := net.Interfaces()
	if err != nil {
		return n, err
	}
	for _, iface := range ifaces {
		n.local[iface.HardwareAddr.String()] = true
		if !lanBridgeRE.MatchString(iface.Name) {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			return n, err
		}
		br := wakeBridge{iface: iface}
		for _, a := range addrs {
			p, err := netip.ParsePrefix(a.String())
			if err != nil {
				return n, err
			}
			if p.Addr().Is4() {
				br.subnets = append(br.subnets, p)
			}
		}
		n.bridges[iface.Name] = br
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return n, err
	}
	for _, a := range addrs {
		p, err := netip.ParsePrefix(a.String())
		if err != nil {
			return n, err
		}
		n.local[p.Addr().String()] = true
	}
	f, err := os.Open("/proc/net/arp")
	if err != nil {
		return n, err
	}
	defer f.Close()
	arp, err := io.ReadAll(io.LimitReader(f, maxHotspotOutput+1))
	if err != nil || len(arp) > maxHotspotOutput {
		return n, E(routerClientsUnavailable, 503)
	}
	n.arp = lanServiceARP(string(arp))
	return n, nil
}

func (n lanServiceNetwork) matches(row routerClient, requireARP bool) bool {
	ip, err := netip.ParseAddr(row.IP)
	if !row.Online || err != nil || !ip.Is4() || !ip.IsPrivate() || validWakeMAC(row.MAC) == nil ||
		n.local[row.IP] || n.local[row.MAC] {
		return false
	}
	br, ok := wakeSegment(ip, n.bridges)
	if !ok || row.Bridge != br.iface.Name {
		return false
	}
	for _, p := range br.subnets {
		if p.Contains(ip) && !lanPrivateRoute(p.Masked().String()) {
			return false
		}
	}
	a, byIP := n.arp[row.IP]
	b, byMAC := n.arp[row.MAC]
	if !byIP && !byMAC {
		return !requireARP
	}
	return a != nil && a == b && a.ip == row.IP && a.mac == row.MAC && a.bridge == row.Bridge
}

func (n lanServiceNetwork) clients(rows []routerClient) []routerClient {
	count := make(map[string]int, len(rows)*2)
	for _, row := range rows {
		count[row.IP]++
		count[row.MAC]++
	}
	out := []routerClient{}
	for _, row := range rows {
		if count[row.IP] == 1 && count[row.MAC] == 1 && n.matches(row, false) {
			out = append(out, row)
		}
	}
	return out
}

func (s *Service) lanServiceClients() ([]routerClient, error) {
	rows, err := s.lanInventory.hotspot(context.Background(), s.routerClients)
	if err != nil {
		return nil, err
	}
	n, err := currentLANServiceNetwork()
	if err != nil {
		return nil, E(routerClientsUnavailable, 503)
	}
	return n.clients(rows), nil
}

func lanServiceClient(rows []routerClient, ip, mac string) (routerClient, bool) {
	var match routerClient
	addr, err := netip.ParseAddr(ip)
	if err != nil || !addr.Is4() || !addr.IsPrivate() || validWakeMAC(mac) == nil {
		return match, false
	}
	for _, row := range rows {
		if row.IP != ip && row.MAC != mac {
			continue
		}
		if match.Online || !row.Online || row.IP != ip || row.MAC != mac {
			return routerClient{}, false
		}
		match = row
	}
	return match, match.Online
}

func lanServiceClientOK(rows []routerClient, ip, mac string) bool {
	_, ok := lanServiceClient(rows, ip, mac)
	return ok
}

func (s *Service) lanServiceDial(ctx context.Context, ip, mac string, port int) (net.Conn, error) {
	if port < 1 || port > 65535 {
		return nil, E("Некорректный порт LAN.")
	}
	rows, err := s.lanInventory.hotspot(ctx, s.routerClients)
	if err != nil {
		return nil, err
	}
	row, ok := lanServiceClient(rows, ip, mac)
	if !ok {
		return nil, E(lanServiceMissing, 409)
	}
	return dialLANServiceClient(ctx, row, port, currentLANServiceNetwork, dialLANServiceBridge)
}

func dialLANServiceClient(ctx context.Context, row routerClient, port int, network func() (lanServiceNetwork, error),
	dial func(context.Context, string, string) (net.Conn, error)) (net.Conn, error) {
	n, err := network()
	if err != nil || !n.matches(row, false) {
		return nil, E(lanServiceMissing, 409)
	}
	// A cold ARP cache may need the TCP handshake. Do not expose the socket
	// to the relay until the kernel confirms the exact IP, MAC and bridge.
	conn, err := dial(ctx, row.Bridge, net.JoinHostPort(row.IP, strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	n, err = network()
	if err != nil || !n.matches(row, true) || ctx.Err() != nil {
		conn.Close()
		return nil, E(lanServiceMissing, 409)
	}
	return conn, nil
}

func dialLANServiceBridge(ctx context.Context, bridge, target string) (net.Conn, error) {
	d := net.Dialer{Timeout: 4 * time.Second, Control: func(network, addr string, raw syscall.RawConn) error {
		if err := listSocket(bridge)(network, addr, raw); err != nil {
			return err
		}
		// Even a route through a gateway on the same bridge is ineligible.
		var optErr error
		if err := raw.Control(func(fd uintptr) {
			optErr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_DONTROUTE, 1)
		}); err != nil {
			return err
		}
		return optErr
	}}
	return d.DialContext(ctx, "tcp4", target)
}
