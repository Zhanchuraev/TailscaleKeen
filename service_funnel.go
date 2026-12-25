package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"
)

var funnelPorts = []int{443, 8443, 10000}

type funnelState struct {
	cfg                                M
	host, realm, tag, reason, revision string
	available                          []int
	owned                              []funnelRule
	foreign                            int
}

// Mirror ipn.CheckFunnelAccess for the ports supported by Tailscale Funnel.
// CapMap values may be null. The presence of the CLI alone grants no access.
func funnelAllowed(caps M, port int) bool {
	if _, ok := caps["https"]; !ok {
		return false
	}
	if _, ok := caps["funnel"]; !ok || !slices.Contains(funnelPorts, port) {
		return false
	}
	var allowed string
	for k := range caps {
		const attr = "https://tailscale.com/cap/funnel-ports"
		if !strings.HasPrefix(k, attr) {
			continue
		}
		u, err := url.Parse(k)
		if err != nil || allowed != "" {
			return false
		}
		values, err := url.ParseQuery(u.RawQuery)
		u.RawQuery = ""
		if err != nil || u.String() != attr || len(values["ports"]) != 1 || values.Get("ports") == "" {
			return false
		}
		allowed = values.Get("ports")
	}
	for _, span := range strings.Split(allowed, ",") {
		first, last, isRange := strings.Cut(span, "-")
		p := servePort(first)
		if p > 0 && (!isRange && port == p || isRange && port >= p && port <= servePort(last)) {
			return true
		}
	}
	return false
}

func (s *Service) funnelListenerFree(snap M, port int) bool {
	if lanServiceManagementPort(port, s.lanServicePort()) || s.serviceDomainPortBusy(port) || s.sharePortBusy(snap, port) != nil {
		return false
	}
	c, err := s.lanServiceRead(snap)
	return err == nil && !slices.ContainsFunc(c.Rules, func(r lanServiceRule) bool { return r.Enabled && r.Port == port })
}

func (s *Service) readFunnel(snap M, td *taildropAPI) funnelState {
	f := funnelState{realm: lanPeerRealm(snap), reason: "offline", available: []int{}}
	control := strings.TrimSuffix(gs(gm(snap, "prefs"), "ControlURL"), "/")
	if control == "" {
		return f
	}
	if control != "https://controlplane.tailscale.com" && control != "https://login.tailscale.com" {
		f.reason = "headscale"
		return f
	}
	self, tail := gm(snap, "self"), gm(snap, "tailnet")
	f.host = serveName(gs(self, "DNSName"))
	if idOf(self) == "" || f.host == "" || !strings.HasSuffix(f.host, ".ts.net") {
		return f
	}
	var raw M
	f.reason = "client"
	if td.metadata(context.Background(), "status?peers=false", &raw) != nil ||
		idOf(gm(raw, "Self")) != idOf(self) || serveName(gs(gm(raw, "Self"), "DNSName")) != f.host {
		return f
	}
	var err error
	f.cfg, f.tag, err = funnelConfig(td)
	if err != nil {
		return f
	}
	caps := gm(gm(raw, "Self"), "CapMap")
	_, https := caps["https"]
	suffix := serveName(gs(tail, "MagicDNSSuffix"))
	cert := slices.ContainsFunc(strList(snap["cert_domains"]), func(d string) bool { return serveName(d) == f.host })
	f.reason = ""
	switch {
	case !lanServiceReady(snap):
		f.reason = "offline"
	case !https || !cert || !gb(tail, "MagicDNSEnabled") || suffix == "" || !strings.HasSuffix(f.host, "."+suffix):
		f.reason = "https"
	}
	// A revoked capability prevents publishing. Still allow removing an
	// exact panel-owned rule if the daemon and profile can be verified.
	allowed := false
	for _, port := range funnelPorts {
		r := funnelRule{Realm: f.realm, Host: f.host, Port: port}
		if rule, ok := s.funnelOwned(r, f.cfg); ok {
			f.owned = append(f.owned, rule)
		}
		if f.reason == "" && funnelAllowed(caps, port) {
			allowed = true
			if r.matches(f.cfg, false) && s.funnelListenerFree(snap, port) {
				f.available = append(f.available, port)
			}
		}
	}
	count := func(cfg M) {
		for _, enabled := range gm(cfg, "AllowFunnel") {
			if enabled == true {
				f.foreign++
			}
		}
	}
	count(f.cfg)
	for id := range gm(f.cfg, "Foreground") {
		count(gm(gm(f.cfg, "Foreground"), id))
	}
	f.foreign -= len(f.owned)
	if f.reason == "" && len(f.available) == 0 {
		f.reason = "permission"
		if allowed {
			f.reason = "busy"
		}
	}
	f.revision = policyRevision(M{"realm": f.realm, "host": f.host, "tag": f.tag, "reason": f.reason, "available": f.available, "owned": f.owned})
	return f
}
func (f funnelState) view() M {
	rows := []M{}
	for _, r := range f.owned {
		rows = append(rows, M{"port": r.Port, "target_port": r.Target, "address": r.address()})
	}
	return M{"revision": f.revision, "dns": f.host, "reason": f.reason, "ports": f.available, "rules": rows, "foreign": f.foreign}
}
func (s *Service) serviceFunnelView() (M, error) {
	snap, e := s.ts.snapshot(true)
	if e != nil {
		return nil, e
	}
	return s.readFunnel(snap, newTaildropAPI()).view(), nil
}

func (s *Service) funnelTargetFree(p int) bool {
	if !domainPortValid(p) || p == s.lanServicePort() || s.serviceDomainPortBusy(p) || s.shares.reserves(p) {
		return false
	}
	// Administrative and infrastructure endpoints common on Entware.
	switch p {
	case 1080, 2375, 2376, 3128, 3306, 5432, 5900, 6379, 8081, 8443, 8888, 9090, 9091, 10000, 19999:
		return false
	}
	if s.reboot != nil && s.reboot.ports != nil {
		ports := s.reboot.ports
		ports.mu.Lock()
		defer ports.mu.Unlock()
		if ports.servers[p] != nil {
			return false
		}
	}
	return true
}

func funnelNumber(v any) int {
	switch v.(type) {
	case int, float64:
		return servePort(fmt.Sprint(v))
	}
	return 0
}

func (s *Service) funnelChange(p M, f funnelState) (funnelRule, bool, error) {
	port := funnelNumber(p["port"])
	bad := E(funnelInvalid)
	if f.revision == "" || gs(p, "revision") != f.revision {
		return funnelRule{}, false, E(funnelChanged, 409)
	}
	switch gs(p, "operation") {
	case "publish":
		target := funnelNumber(p["target_port"])
		if len(p) != 5 || p["public"] != true || target == 0 {
			return funnelRule{}, false, bad
		}
		if f.reason != "" || !slices.Contains(f.available, port) || target == port || !s.funnelTargetFree(target) {
			return funnelRule{}, false, E(funnelBusy, 409)
		}
		return funnelRule{Realm: f.realm, Host: f.host, Port: port, Target: target}, false, nil
	case "remove":
		if len(p) == 3 {
			for _, r := range f.owned {
				if r.Port == port {
					return r, true, nil
				}
			}
		}
	}
	return funnelRule{}, false, bad
}

func (s *Service) planServiceFunnel(p, snap, record, preview M) error {
	f := s.readFunnel(snap, newTaildropAPI())
	r, remove, err := s.funnelChange(p, f)
	if err != nil {
		return err
	}
	before, after := "—", r.targetURL()
	preview["message"] = funnelConsent
	if remove {
		before, after = after, before
		preview["message"] = "Публичная ссылка перестанет работать. Приложение на роутере продолжит работу."
	}
	preview["changes"] = []M{{"name": r.address(), "before": before, "after": after}}
	record["funnel_revision"] = f.revision
	return nil
}

// A wildcard listener is also reachable via 127.0.0.1. Exclude such
// services, including router administration moved to a custom port.
func funnelLoopbackListener(table io.Reader, port int) bool {
	scanner := bufio.NewScanner(table)
	expected := fmt.Sprintf("%08X:%04X", binary.NativeEndian.Uint32([]byte{127, 0, 0, 1}), port)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) >= 4 && fields[3] == "0A" && fields[1] == expected {
			return true
		}
	}
	return false
}

// Only contact the explicitly confirmed local HTTP port. Never follow a
// redirect or use a proxy from the environment, and never expose its response.
func funnelHTTPReady(r funnelRule) bool {
	table, err := os.Open("/proc/net/tcp")
	if err != nil {
		return false
	}
	defer table.Close()
	if !funnelLoopbackListener(table, r.Target) {
		return false
	}
	tr := &http.Transport{DisableKeepAlives: true, MaxResponseHeaderBytes: 32768}
	c := http.Client{Timeout: 3 * time.Second, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Head(r.targetURL() + "/")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 500 && resp.Header.Get("X-NDM-Realm") == "" && resp.Header.Get("X-RCI-Error") == ""
}

func (s *Service) applyServiceFunnel(record M) (any, error) {
	snap, e := s.ts.snapshot(true)
	if e != nil {
		return nil, e
	}
	if gs(record, "realm") != lanPeerRealm(snap) {
		return nil, E(funnelChanged, 409)
	}
	td := newTaildropAPI()
	f := s.readFunnel(snap, td)
	r, remove, e := s.funnelChange(gm(record, "params"), f)
	if e != nil {
		return nil, e
	}
	if f.revision != gs(record, "funnel_revision") {
		return nil, E(funnelChanged, 409)
	}
	if !remove && !funnelHTTPReady(r) {
		return nil, E("Проверьте, что приложение слушает именно 127.0.0.1 и отвечает по HTTP. Публичная ссылка не создана.", 409)
	}
	if err := s.commitFunnel(td, f, r, remove); err != nil {
		return nil, err
	}
	s.ts.invalidate()
	return M{"ok": true}, nil
}

func (s *Service) commitFunnel(td *taildropAPI, f funnelState, r funnelRule, remove bool) error {
	if !remove {
		r.Marker = randHex(16)
	}
	next, err := r.change(f.cfg, remove)
	if err != nil {
		return err
	}
	path := s.funnelPath(r.Realm, r.Port)
	if !remove {
		// Write before making the service public. A timeout must not leave the
		// operator unable to revoke a rule already accepted by tailscaled.
		if writeJSON(path, r) != nil {
			return E(funnelChanged, 500)
		}
		if !s.funnelTargetFree(r.Target) {
			_ = os.Remove(path)
			return E(funnelBusy, 409)
		}
	}
	err = funnelWrite(td, next, f.tag)
	if apiErr, ok := asError(err); ok && apiErr.Status == 409 {
		if !remove {
			_ = os.Remove(path)
		}
		return err
	}
	after, _, readErr := funnelConfig(td)
	if readErr != nil {
		return E(funnelUnknown, 503)
	}
	if !netEqual(next, after) {
		if err != nil {
			return err
		}
		return E(funnelUnknown, 503)
	}
	if remove {
		if e := os.Remove(path); e != nil && !os.IsNotExist(e) {
			return E(funnelUnknown, 500)
		}
	}
	return nil
}
