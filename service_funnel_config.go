package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// The daemon owns the Serve configuration. Use its conditional LocalAPI write
// instead of the CLI, which can convert a private listener into a public one.
const (
	funnelChanged = "Настройки Funnel изменились. Обновите список и повторите проверку."
	funnelUnknown = "Результат не подтверждён. Проверьте публичные ссылки на роутере командой tailscale funnel status."
	funnelBusy    = "Порт недоступен для Funnel. Проверьте службы роутера и правила Serve."
	funnelConsent = "Любой пользователь интернета получит доступ к этому приложению без входа в Tailscale."
	funnelInvalid = "Проверьте порт приложения и подтвердите публикацию в интернете."
)

func funnelConfig(td *taildropAPI) (M, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, dropBase+"serve-config", nil)
	resp, err := td.client.Do(req)
	if err != nil {
		return nil, "", E(funnelChanged, 503)
	}
	defer resp.Body.Close()
	tag := resp.Header.Get("ETag")
	var cfg M
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil || resp.StatusCode != http.StatusOK || len(raw) >= 1<<20 || !serviceScopeRE.MatchString(tag) || json.Unmarshal(raw, &cfg) != nil {
		return nil, "", E(funnelChanged, 503)
	}
	if cfg == nil {
		cfg = M{}
	}
	for k, v := range cfg {
		switch k {
		case "TCP", "Web", "AllowFunnel", "Services", "Foreground":
			if _, ok := v.(M); !ok {
				return nil, "", E(funnelChanged, 409)
			}
		default:
			return nil, "", E(funnelChanged, 409)
		}
	}
	return cfg, tag, nil
}

func funnelWrite(td *taildropAPI, cfg M, tag string) error {
	body := jsonBytes(cfg)
	if !serviceScopeRE.MatchString(tag) || len(body) >= 1<<20 {
		return E(funnelChanged, 409)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, dropBase+"serve-config", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("If-Match", tag)
	resp, err := td.client.Do(req)
	if err != nil {
		return E(funnelUnknown, 503)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusPreconditionFailed {
		return E(funnelChanged, 409)
	}
	if resp.StatusCode != http.StatusOK {
		return E(funnelUnknown, 503)
	}
	return nil
}

// A marker in the actual listener prevents us claiming a manually recreated
// proxy even if its address and port exactly match a stale local record.
type funnelRule struct {
	Realm  string `json:"realm"`
	Host   string `json:"host"`
	Port   int    `json:"port"`
	Target int    `json:"target_port"`
	Marker string `json:"marker"`
}

func (r funnelRule) address() string {
	if r.Port == 443 {
		return "https://" + r.Host + "/"
	}
	return "https://" + r.key("Web") + "/"
}
func (r funnelRule) key(k string) string {
	if k == "TCP" {
		return strconv.Itoa(r.Port)
	}
	return net.JoinHostPort(r.Host, strconv.Itoa(r.Port))
}
func (r funnelRule) targetURL() string {
	return "http://127.0.0.1:" + strconv.Itoa(r.Target)
}
func (r funnelRule) entries() M {
	return M{"TCP": M{"HTTPS": true}, "AllowFunnel": true, "Web": M{"Handlers": M{
		"/":                            M{"Proxy": r.targetURL()},
		"/.well-known/tsk-" + r.Marker: M{"Text": "TailscaleKeen"},
	}}}
}

// Reject any other binding on this port, including foreground sessions and
// incomplete configurations. VIP services have their own address space.
func (r funnelRule) matches(cfg M, owned bool) bool {
	for _, raw := range gm(cfg, "Foreground") {
		c, ok := raw.(M)
		if !ok || c["Foreground"] != nil || !r.matches(c, false) {
			return false
		}
	}
	for k, entry := range r.entries() {
		set := gm(cfg, k)
		if cfg[k] != nil && set == nil {
			return false
		}
		if owned && !netEqual(set[r.key(k)], entry) {
			return false
		}
		for addr := range set {
			p := addr
			if k != "TCP" {
				var err error
				_, p, err = net.SplitHostPort(addr)
				if err != nil {
					return false
				}
			}
			port := servePort(p)
			if port == 0 || port == r.Port && (!owned || addr != r.key(k)) {
				return false
			}
		}
	}
	return true
}

func (r funnelRule) change(cfg M, remove bool) (M, error) {
	if !r.matches(cfg, remove) {
		return nil, E(funnelBusy, 409)
	}
	var next M
	if json.Unmarshal(jsonBytes(cfg), &next) != nil || next == nil {
		return nil, E(funnelChanged, 409)
	}
	for k, entry := range r.entries() {
		set := gm(next, k)
		if remove {
			delete(set, r.key(k))
			if len(set) == 0 {
				delete(next, k)
			}
		} else {
			if set == nil {
				set = M{}
				next[k] = set
			}
			set[r.key(k)] = entry
		}
	}
	return next, nil
}

func (s *Service) funnelPath(realm string, port int) string {
	return filepath.Join(s.state, fmt.Sprintf("service-funnel-%s-%d.json", realm, port))
}
func (s *Service) funnelTargetBusy(port int) bool {
	files, err := filepath.Glob(filepath.Join(s.state, "service-funnel-*.json"))
	if err != nil {
		return true
	}
	for _, f := range files {
		var rule funnelRule
		b, e := os.ReadFile(f)
		if e != nil || json.Unmarshal(b, &rule) != nil || rule.Target == port {
			return true
		}
	}
	return false
}
func (s *Service) funnelOwned(r funnelRule, cfg M) (funnelRule, bool) {
	var rule funnelRule
	b, err := os.ReadFile(s.funnelPath(r.Realm, r.Port))
	ok := err == nil && json.Unmarshal(b, &rule) == nil && rule.Realm == r.Realm && rule.Host == r.Host && rule.Port == r.Port &&
		domainPortValid(rule.Target) && planIDRE.MatchString(rule.Marker) && rule.matches(cfg, true)
	return rule, ok
}
