package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const monitorTokenPrefix = "tsk_metrics_"

func (s *Service) monitorTokenFile() string {
	return filepath.Join(s.state, "monitor-token.sha256")
}

// The credential is scoped to the aggregate snapshot, never to the session
// API. The only persisted value is a digest of a random 256-bit secret.
func (s *Service) monitorDigestLocked() []byte {
	f, err := os.OpenFile(s.monitorTokenFile(), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0077 != 0 || fi.Size() != sha256.Size {
		return nil
	}
	data := make([]byte, sha256.Size)
	if _, err := io.ReadFull(f, data); err != nil {
		return nil
	}
	return data
}

func (s *Service) monitorTokenEnabled() bool {
	s.monitor.exportMu.Lock()
	defer s.monitor.exportMu.Unlock()
	return s.monitorDigestLocked() != nil
}

func (s *Service) monitorToken(body M) (M, error) {
	action := gs(body, "action")
	if len(body) != 1 || (action != "create" && action != "rotate" && action != "revoke") {
		return nil, E("Выберите действие с токеном Prometheus")
	}
	s.monitor.exportMu.Lock()
	defer s.monitor.exportMu.Unlock()
	enabled := s.monitorDigestLocked() != nil
	if (enabled && action == "create") || (!enabled && action != "create") {
		return nil, E("Статус токена изменился. Обновите страницу.", 409)
	}
	result := M{"token_enabled": action != "revoke"}
	if action == "revoke" {
		if err := os.Remove(s.monitorTokenFile()); err != nil {
			return nil, E("Не удалось отозвать токен Prometheus", 503)
		}
	} else {
		token := monitorTokenPrefix + b64Token()
		digest := sha256.Sum256([]byte(token))
		if err := nativeAtomic(s.monitorTokenFile(), digest[:], 0600); err != nil {
			return nil, E("Не удалось сохранить токен Prometheus", 503)
		}
		result["token"] = token
	}
	s.event("monitor_export", M{"action": action})
	return result, nil
}

func (s *Service) monitorBearer(r *http.Request) bool {
	// No forwarding headers. Plain HTTP is for trusted LAN/tailnet sockets.
	if r.TLS == nil {
		ip, err := netip.ParseAddr(clientIP(r))
		if err != nil || (!ip.Unmap().IsLoopback() && !adminLocalIP(ip.Unmap())) {
			return false
		}
	}
	headers := r.Header.Values("Authorization")
	if len(headers) != 1 {
		return false
	}
	scheme, token, ok := strings.Cut(headers[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || len(token) != len(monitorTokenPrefix)+43 || !strings.HasPrefix(token, monitorTokenPrefix) {
		return false
	}
	got := sha256.Sum256([]byte(token))
	s.monitor.exportMu.Lock()
	defer s.monitor.exportMu.Unlock()
	return subtle.ConstantTimeCompare(got[:], s.monitorDigestLocked()) == 1
}

func (s *Service) serveMonitorMetrics(w http.ResponseWriter, r *http.Request, authenticated bool) {
	header := w.Header()
	securityHeaders(header)
	header.Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		header.Set("Allow", "GET, HEAD")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if !authenticated && !s.monitorBearer(r) {
		header.Set("WWW-Authenticate", `Bearer realm="monitor"`)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	// Pull from memory only. Scraping does not trigger a network test or CLI.
	body := renderMonitorMetrics(s.monitorExportSnapshot(), time.Now().Unix())
	header.Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	header.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = io.WriteString(w, body)
	}
}

// Metric and label names are fixed. Avoid leaking identities, addresses and
// route prefixes or creating one time series for every device in a tailnet.
func renderMonitorMetrics(sample M, now int64) string {
	var out strings.Builder
	gauge := func(name string, value float64) {
		if value >= 0 && !math.IsInf(value, 0) {
			fmt.Fprintf(&out, "# TYPE tailscalekeen_%s gauge\ntailscalekeen_%s %g\n", name, name, value)
		}
	}
	at, _ := sample["at"].(int64)
	if at > 0 {
		gauge("sample_timestamp_seconds", float64(at))
	}
	if at <= 0 || at > now || now-at > 180 {
		gauge("sample_fresh", 0)
		return out.String()
	}
	gauge("sample_fresh", 1)
	if up, ok := sample["up"].(bool); ok {
		if up {
			gauge("connected", 1)
		} else {
			gauge("connected", 0)
		}
	}
	for _, field := range []struct{ key, name string }{{"online", "peers_online"}, {"total", "peers"}, {"routes", "routes"}} {
		if n, ok := sample[field.key].(int); ok {
			gauge(field.name, float64(n))
		}
	}
	if rx, ok := sample["rx"].(float64); ok {
		gauge("receive_bytes_per_second", rx)
	}
	if tx, ok := sample["tx"].(float64); ok {
		gauge("transmit_bytes_per_second", tx)
	}
	if ms, ok := sample["latency"].(float64); ok {
		gauge("probe_round_trip_seconds", ms/1000)
	}
	if loss, ok := sample["loss"].(float64); ok && loss <= 100 {
		gauge("probe_loss_ratio", loss/100)
	}
	if alerts, ok := sample["alerts"].(map[string]int); ok {
		out.WriteString("# TYPE tailscalekeen_alerts gauge\n")
		for _, kind := range []string{"snapshot", "self", "peer", "peer_unstable", "probe", "route", "dns", "magic", "mtu", "derp", "key_soon", "key_expired", "ha_route", "ha_standby", "ha_probe", "ha_backup_down", "rss_growth"} {
			fmt.Fprintf(&out, "tailscalekeen_alerts{kind=%q} %d\n", kind, alerts[kind])
		}
	}
	paths, _ := sample["paths"].([]M)
	header := false
	for _, path := range monitorPaths {
		for _, row := range paths {
			if gs(row, "path") != path {
				continue
			}
			for _, dir := range []string{"rx", "tx"} {
				n, ok := row[dir].(float64)
				if !ok || n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
					continue
				}
				if !header {
					out.WriteString("# TYPE tailscalekeen_path_bytes_total counter\n")
					header = true
				}
				fmt.Fprintf(&out, "tailscalekeen_path_bytes_total{path=%q,direction=%q} %g\n", path, dir, n)
			}
			break
		}
	}
	return out.String()
}
