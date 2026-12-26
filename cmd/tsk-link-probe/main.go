// Command tsk-link-probe checks a router's one-time test endpoint from a
// separate VPS. Only explicitly listed Tailscale peers can initiate checks.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type config struct {
	Listen  string              `json:"listen"`
	Tunnel  string              `json:"tunnel"`
	WAN     string              `json:"wan"`
	Clients map[string][]string `json:"clients"`
}

type request struct {
	Domain    string `json:"domain"`
	Challenge string `json:"challenge"`
}

type result struct {
	Result string `json:"result"`
	Proof  string `json:"proof,omitempty"`
}

var (
	token  = regexp.MustCompile("^[A-Za-z0-9_-]{43}$")
	device = regexp.MustCompile("^[A-Za-z0-9_-][A-Za-z0-9_.-]{0,14}$")
	label  = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")
)

func allowedDomain(d string) bool {
	host, port, explicit := strings.Cut(d, ":")
	if explicit {
		p, err := strconv.ParseUint(port, 10, 16)
		if err != nil || p == 0 || p == 443 || strconv.FormatUint(p, 10) != port {
			return false
		}
	}
	if len(host) > 253 || !strings.Contains(host, ".") {
		return false
	}
	for s := range strings.SplitSeq(host, ".") {
		if !label.MatchString(s) {
			return false
		}
	}
	tld := host[strings.LastIndexByte(host, '.')+1:]
	return strings.Trim(tld, "0123456789-") != "" && !slices.Contains([]string{"local", "localhost", "lan", "internal", "invalid", "arpa", "onion", "ts", "home"}, tld)
}

func overlay(ip netip.Addr) bool {
	return netip.MustParsePrefix("100.64.0.0/10").Contains(ip) && ip != netip.MustParseAddr("100.100.100.100")
}

func (c config) valid() bool {
	addr, err := netip.ParseAddrPort(c.Listen)
	if err != nil || !overlay(addr.Addr()) || addr.Port() != 19843 || !device.MatchString(c.Tunnel) ||
		!device.MatchString(c.WAN) || c.Tunnel == c.WAN || c.WAN == "lo" || c.Tunnel == "lo" || len(c.Clients) == 0 {
		return false
	}
	for raw, names := range c.Clients {
		ip, err := netip.ParseAddr(raw)
		if err != nil || !overlay(ip) || ip == addr.Addr() || len(names) == 0 {
			return false
		}
		for _, name := range names {
			if !allowedDomain(name) {
				return false
			}
		}
	}
	return true
}

func decode(r io.Reader, dst any) bool {
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	return d.Decode(dst) == nil && d.Decode(new(any)) == io.EOF
}

type checker struct {
	clients map[string][]string
	check   func(context.Context, request) result
	mu      sync.Mutex
	next    map[string]time.Time
	slots   chan struct{}
}

func (s *checker) acquire(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if now.Before(s.next[ip]) {
		return false
	}
	select {
	case s.slots <- struct{}{}:
		s.next[ip] = now.Add(5 * time.Second)
		return true
	default:
		return false
	}
}

func (s *checker) run(w http.ResponseWriter, r *http.Request) result {
	denied := result{Result: "denied"}
	addr, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || addr.Port() == 0 || r.Method != http.MethodPost || r.RequestURI != "/v1/check" || r.URL.IsAbs() {
		return denied
	}
	ip := addr.Addr().String()
	names := s.clients[ip]
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if len(names) == 0 || err != nil || mt != "application/json" || r.ContentLength > 1024 {
		return denied
	}
	var q request
	if !decode(http.MaxBytesReader(w, r.Body, 1024), &q) || !slices.Contains(names, q.Domain) || !token.MatchString(q.Challenge) {
		return denied
	}
	if !s.acquire(ip) {
		return result{Result: "busy"}
	}
	defer func() { <-s.slots }()
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	return s.check(ctx, q)
}

func (s *checker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(s.run(w, r))
}

func main() {
	path := flag.String("config", "", "path to JSON configuration")
	flag.Parse()
	raw, err := os.Open(*path)
	if err != nil {
		log.Fatal("cannot read configuration")
	}
	var c config
	ok := decode(raw, &c)
	raw.Close()
	if !ok || !c.valid() || flag.NArg() != 0 {
		log.Fatal("invalid configuration")
	}
	lc := net.ListenConfig{Control: bind(c.Tunnel)}
	l, err := lc.Listen(context.Background(), "tcp4", c.Listen)
	if err != nil {
		log.Fatal("cannot bind overlay listener")
	}
	probe := func(ctx context.Context, q request) result {
		return verify(ctx, q, c.WAN, net.DefaultResolver.LookupNetIP, net.InterfaceAddrs)
	}
	h := &checker{clients: c.Clients, check: probe, next: map[string]time.Time{}, slots: make(chan struct{}, 4)}
	srv := http.Server{Handler: h, ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 3 * time.Second, WriteTimeout: 12 * time.Second, MaxHeaderBytes: 4096, ErrorLog: log.New(io.Discard, "", 0)}
	srv.SetKeepAlivesEnabled(false)
	if srv.Serve(l) != nil {
		log.Fatal("listener stopped")
	}
}
