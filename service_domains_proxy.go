package main

import (
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type serviceDomains struct {
	mu               sync.Mutex
	current          *domainServer
	reserved, staged atomic.Pointer[serviceDomainConfig]
	closed           bool
}

type domainServer struct {
	config   serviceDomainConfig
	listener *net.TCPListener
	server   *http.Server
	cancel   context.CancelFunc
	stopped  chan struct{}
	nginx    *domainNginxChild
}

func (r *domainServer) matches(c serviceDomainConfig) bool {
	if r == nil || r.config.revision() != c.revision() {
		return false
	}
	select {
	case <-r.stopped:
		return false
	default:
	}
	return r.nginx == nil || r.nginx.alive()
}

func (d *serviceDomains) stop() {
	if r := d.current; r != nil {
		r.cancel()
		_ = r.server.Close()
		_ = r.listener.Close()
		<-r.stopped
		r.nginx.close()
		d.current = nil
	}
	d.reserved.Store(nil)
}

func (s *Service) pauseServiceDomains() func() {
	d := &s.domains
	d.mu.Lock()
	d.stop()
	return func() {
		s.ts.invalidate()
		d.mu.Unlock()
	}
}

// A prospective configuration must own its socket before it is committed.
// On an in-place edit duplicate our own listening socket. Existing requests
// are cancelled when switching handlers, including on a rule revocation.
func (d *serviceDomains) listen(port int) (*net.TCPListener, error) {
	if r := d.current; r != nil && r.config.Port == port {
		f, err := r.listener.File()
		if err != nil {
			return nil, err
		}
		defer f.Close()
		ln, err := net.FileListener(f)
		if err != nil {
			return nil, err
		}
		return ln.(*net.TCPListener), nil
	}
	return net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
}

// Caller holds d.mu. Never displace an existing proxy on a failed edit.
func (s *Service) replaceServiceDomains(c serviceDomainConfig, commit func() error) error {
	d := &s.domains
	if d.closed {
		return E(domainChanged, 409)
	}
	d.staged.Store(&c)
	defer d.staged.Store(nil)
	if err := s.validateServiceDomains(c); err != nil {
		return err
	}
	if !c.enabled() {
		if err := commit(); err != nil {
			return err
		}
		d.stop()
		return nil
	}
	ln, err := d.listen(c.Port)
	if err != nil {
		return E(domainBusy, 409)
	}
	var child *domainNginxChild
	socket := ""
	if c.Engine == "nginx" {
		child, err = startDomainNginx(c)
		if err != nil {
			_ = ln.Close()
			return err
		}
		socket = child.socket
	}
	if err = commit(); err != nil {
		_ = ln.Close()
		child.close()
		return err
	}
	d.stop()
	ctx, cancel := context.WithCancel(context.Background())
	srv := &http.Server{
		Handler: domainHandler(c, socket), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 20 * time.Second, MaxHeaderBytes: 16 << 10,
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	r := &domainServer{config: c, listener: ln, server: srv, cancel: cancel, stopped: make(chan struct{}), nginx: child}
	d.current = r
	d.reserved.Store(&c)
	go func() {
		defer close(r.stopped)
		_ = srv.Serve(&limitListener{Listener: ln, sem: make(chan struct{}, 16)})
	}()
	return nil
}

func (s *Service) syncServiceDomains() {
	d := &s.domains
	d.mu.Lock()
	defer d.mu.Unlock()
	files, _ := filepath.Glob(filepath.Join(s.state, "service-domains-*.json"))
	if d.closed || len(files) == 0 || s.updateActive() {
		d.stop()
		return
	}
	snap, err := s.ts.snapshot(false)
	if err != nil || !lanServiceReady(snap) {
		d.stop()
		return
	}
	c, err := s.serviceDomainRead(snap)
	if err != nil || !c.enabled() || s.validateServiceDomains(c) != nil {
		d.stop()
		return
	}
	if d.current.matches(c) {
		return
	}
	// On an out-of-band change there is no previous grant to preserve.
	d.stop()
	_ = s.replaceServiceDomains(c, func() error { return nil })
}

func (s *Service) watchServiceDomains(ctx context.Context) {
	d := &s.domains
	timer := time.NewTicker(5 * time.Second)
	defer timer.Stop()
	defer func() {
		d.mu.Lock()
		d.closed = true
		d.stop()
		d.mu.Unlock()
	}()
	for ctx.Err() == nil {
		s.syncServiceDomains()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}

// The same guard precedes both engines. Neither an absolute request URI nor
// arbitrary proxy identity headers or trailers can influence a destination.
func domainHandler(c serviceDomainConfig, socket string) http.Handler {
	targets := map[string]string{}
	for _, r := range c.Rules {
		if r.Enabled {
			targets[r.Domain] = domainAddress(r.TargetPort)
		}
	}
	dial := net.Dialer{Timeout: 3 * time.Second}
	transport := &http.Transport{DisableKeepAlives: true, DisableCompression: true,
		ResponseHeaderTimeout: 20 * time.Second, MaxResponseHeaderBytes: 32 << 10,
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			if socket != "" {
				return dial.DialContext(ctx, "unix", socket)
			}
			return dial.DialContext(ctx, "tcp4", addr)
		}}
	proxy := &httputil.ReverseProxy{
		Transport: transport, ErrorLog: log.New(io.Discard, "", 0),
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "Bad gateway", http.StatusBadGateway)
		},
		Rewrite: func(p *httputil.ProxyRequest) {
			host, _, _ := strings.Cut(p.In.Host, ":")
			out := p.Out
			out.URL.Scheme = "http"
			out.URL.Host = targets[strings.ToLower(host)]
			out.Host = strings.ToLower(p.In.Host)
			out.Trailer = nil
			for name := range out.Header {
				switch http.CanonicalHeaderKey(name) {
				case "Accept", "Accept-Encoding", "Accept-Language", "Authorization", "Cache-Control", "Content-Encoding", "Content-Type", "Cookie",
					"If-Match", "If-None-Match", "If-Modified-Since", "If-Unmodified-Since", "If-Range", "Origin", "Pragma", "Range", "Referer",
					"User-Agent", "X-Csrf-Token", "X-Xsrf-Token", "X-Requested-With", "Access-Control-Request-Headers", "Access-Control-Request-Method":
				default:
					delete(out.Header, name)
				}
			}
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, port, colon := strings.Cut(r.Host, ":")
		if targets[strings.ToLower(host)] == "" || colon && servePort(port) == 0 {
			http.Error(w, "Misdirected request", http.StatusMisdirectedRequest)
			return
		}
		if r.Method == "CONNECT" || r.Method == "TRACE" || r.URL.IsAbs() || r.URL.Host != "" || r.URL.User != nil ||
			!strings.HasPrefix(r.RequestURI, "/") || strings.HasPrefix(r.RequestURI, "//") || r.Header.Get("Upgrade") != "" || len(r.Trailer) > 0 {
			http.Error(w, "Invalid HTTP request", http.StatusBadRequest)
			return
		}
		proxy.ServeHTTP(w, r)
	})
}
