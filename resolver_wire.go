package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

const dnsSettingsBad = "Проверьте домены, адрес DNS-сервера и выбранные устройства."

type dnsRule struct {
	Domain string `json:"domain"`
	Server string `json:"server"`
	IP     string `json:"ip"`
}

func validWebName(host string) bool {
	return host != "" && proxyWebName(host) == host && siteDomain(host) == host
}
func (r dnsRule) valid() bool {
	if r.Domain != "." && !validWebName(r.Domain) {
		return false
	}
	ip, e := netip.ParseAddr(r.IP)
	if e != nil || ip.Zone() != "" || !proxyPublicWebIP(ip) || ip.String() != r.IP {
		return false
	}
	u, e := url.Parse(r.Server)
	if e != nil || !validWebName(u.Host) || u.User != nil || u.Host != u.Hostname() || len(r.Server) > 320 || strings.ContainsAny(r.Server, "?#%\\ \r\n\t") {
		return false
	}
	return r.Server == "tls://"+u.Host || u.Scheme == "https" && strings.HasPrefix(u.Path, "/") && publicDownloadURL(r.Server)
}
func chooseDNS(rules []dnsRule, name string) *dnsRule {
	if !validWebName(name) {
		return nil
	}
	var best *dnsRule
	for i, r := range rules {
		if (r.Domain == "." || r.Domain == name || strings.HasSuffix(name, "."+r.Domain)) && (best == nil || len(r.Domain) > len(best.Domain)) {
			best = &rules[i]
		}
	}
	return best
}
func resolverQuestion(msg []byte) (dnsmessage.Question, string, bool) {
	var p dnsmessage.Parser
	h, e := p.Start(msg)
	if e != nil || len(msg) > 4096 || h.Response || h.OpCode != 0 || h.Truncated || binary.BigEndian.Uint16(msg[4:]) != 1 || binary.BigEndian.Uint32(msg[6:]) != 0 {
		return dnsmessage.Question{}, "", false
	}
	q, e := p.Question()
	if e != nil || q.Class != dnsmessage.ClassINET || q.Type == 255 || q.Type == 251 || q.Type == 252 {
		return q, "", false
	}
	name := strings.ToLower(strings.TrimSuffix(q.Name.String(), "."))
	return q, name, listDomain(name)
}
func wireReply(msg []byte, id uint16, q dnsmessage.Question, orig []byte) []byte {
	var p dnsmessage.Parser
	h, e := p.Start(msg)
	if e != nil || !h.Response || h.OpCode != 0 || h.ID != id || binary.BigEndian.Uint16(msg[4:]) != 1 || len(msg) > 4096 {
		return nil
	}
	rq, e := p.Question()
	if e != nil || !strings.EqualFold(q.Name.String(), rq.Name.String()) || q.Type != rq.Type || rq.Class != q.Class {
		return nil
	}
	if p.SkipAllQuestions() != nil || p.SkipAllAnswers() != nil || p.SkipAllAuthorities() != nil || p.SkipAllAdditionals() != nil {
		return nil
	}
	copy(msg[:2], orig[:2])
	return msg
}
func dnsError(packet []byte, q dnsmessage.Question, rcode dnsmessage.RCode) []byte {
	m := dnsmessage.Message{Header: dnsmessage.Header{ID: binary.BigEndian.Uint16(packet), Response: true, RecursionAvailable: true, RecursionDesired: true, RCode: rcode}, Questions: []dnsmessage.Question{q}}
	v, _ := m.Pack()
	return v
}

// An explicit bootstrap address avoids resolving an upstream through itself.
// Only a fresh single question leaves the router, never ECS or local options.
func (pool *dnsPool) encryptedAnswer(parent context.Context, r dnsRule, q dnsmessage.Question, orig []byte) []byte {
	if !r.valid() {
		return nil
	}
	ctx, cancel := context.WithTimeout(parent, 2900*time.Millisecond)
	defer cancel()
	id := binary.BigEndian.Uint16(randBytesDNS())
	query := dnsmessage.Message{Header: dnsmessage.Header{ID: id, RecursionDesired: true}, Questions: []dnsmessage.Question{q}}
	wire, e := query.Pack()
	if e != nil {
		return nil
	}
	u, _ := url.Parse(r.Server)
	config := &tls.Config{ServerName: u.Host, MinVersion: tls.VersionTLS12, ClientSessionCache: pool.sessions}
	var body []byte
	if u.Scheme == "tls" {
		if !dnsRemote(r.IP) {
			return nil
		}
		dial := tls.Dialer{Config: config}
		c, e := dial.DialContext(ctx, "tcp", net.JoinHostPort(r.IP, "853"))
		if e != nil {
			return nil
		}
		defer c.Close()
		stop := context.AfterFunc(ctx, func() { c.Close() })
		defer stop()
		deadline, _ := ctx.Deadline()
		c.SetDeadline(deadline)
		buf := binary.BigEndian.AppendUint16(nil, uint16(len(wire)))
		if _, e = c.Write(append(buf, wire...)); e != nil {
			return nil
		}
		if _, e = io.ReadFull(c, buf); e != nil {
			return nil
		}
		n := binary.BigEndian.Uint16(buf)
		if n < 12 || n > 4096 {
			return nil
		}
		body = make([]byte, n)
		if _, e = io.ReadFull(c, body); e != nil {
			return nil
		}
	} else {
		tr := pool.transport(r, config)
		if tr == nil {
			return nil
		}
		req, e := http.NewRequestWithContext(ctx, "POST", r.Server, bytes.NewReader(wire))
		if e != nil {
			return nil
		}
		req.Header.Set("Accept", "application/dns-message")
		req.Header.Set("Content-Type", "application/dns-message")
		res, e := tr.RoundTrip(req)
		if e != nil {
			return nil
		}
		defer res.Body.Close()
		mt, _, e := mime.ParseMediaType(res.Header.Get("Content-Type"))
		if res.StatusCode != 200 || e != nil || mt != "application/dns-message" {
			return nil
		}
		body, e = io.ReadAll(io.LimitReader(res.Body, 4097))
		if e != nil {
			return nil
		}
	}
	return wireReply(body, id, q, orig)
}
func randBytesDNS() []byte { var b [2]byte; rand.Read(b[:]); return b[:] }

type dnsPool struct {
	mu       sync.Mutex
	closed   bool
	slots    chan struct{}
	sessions tls.ClientSessionCache
	clients  map[string]*http.Transport
}

func newDNSPool() *dnsPool {
	return &dnsPool{slots: make(chan struct{}, 8), sessions: tls.NewLRUClientSessionCache(16), clients: map[string]*http.Transport{}}
}
func (p *dnsPool) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	for _, c := range p.clients {
		c.CloseIdleConnections()
	}
}
func dnsRemote(ip string) bool {
	a, e := net.InterfaceAddrs()
	if e != nil {
		return false
	}
	for _, v := range a {
		if p, e := netip.ParsePrefix(v.String()); e == nil && p.Addr().Unmap().String() == ip {
			return false
		}
	}
	return true
}
func (p *dnsPool) transport(r dnsRule, config *tls.Config) *http.Transport {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	key := r.IP + " " + config.ServerName
	if tr := p.clients[key]; tr != nil {
		return tr
	}
	tr := &http.Transport{TLSClientConfig: config, MaxConnsPerHost: 4, MaxIdleConnsPerHost: 1, IdleConnTimeout: 15 * time.Second, DisableCompression: true, MaxResponseHeaderBytes: 16384, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		if !dnsRemote(r.IP) {
			return nil, errShareTarget
		}
		var d net.Dialer
		return d.DialContext(ctx, "tcp", net.JoinHostPort(r.IP, "443"))
	}}
	p.clients[key] = tr
	return tr
}
