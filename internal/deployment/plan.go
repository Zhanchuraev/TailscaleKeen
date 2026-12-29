// Package deployment builds fixed, data-only, version-pinned Headscale projects.
package deployment

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
)

type Plan struct {
	Name    string `json:"name"`
	Domain  string `json:"domain"`
	Version string `json:"version"`
	Port    int    `json:"port"`
	Slot    int    `json:"slot"`
}

var namePattern = regexp.MustCompile("^[a-z]([a-z0-9-]{0,22}[a-z0-9])?$")
var labelPattern = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")
var suffixPattern = regexp.MustCompile("^[a-z][a-z0-9-]*$")

func (p Plan) Valid() bool {
	if !namePattern.MatchString(p.Name) || p.Port < 1024 || p.Port > 65535 || p.Slot < 1 || p.Slot > 8191 || len(p.Domain) > 245 || p.Version != "beta" && p.Version != "stable" {
		return false
	}
	labels := strings.Split(p.Domain, ".")
	if len(labels) < 2 || !suffixPattern.MatchString(labels[len(labels)-1]) {
		return false
	}
	for _, label := range labels {
		if !labelPattern.MatchString(label) {
			return false
		}
	}
	for _, blocked := range []string{"localhost", "local", "internal", "onion", "invalid", "ts.net", "tailscale.com"} {
		if strings.HasSuffix("."+p.Domain, "."+blocked) {
			return false
		}
	}
	return true
}
func (p Plan) Project() string {
	suffix := "v0"
	if p.Version == "stable" {
		suffix = "v1"
	}
	return fmt.Sprintf("tsk-hs-%s-%d-%s", p.Name, p.Slot, suffix)
}
func (p Plan) Digest() string {
	sum := sha256.Sum256([]byte(p.Compose()))
	return hex.EncodeToString(sum[:])
}
func Lifecycle(action string) bool {
	switch action {
	case "start", "stop", "restart", "https", "unpublish":
		return true
	}
	return false
}

func ValidRevision(v string) bool {
	b, err := hex.DecodeString(v)
	return err == nil && len(b) == sha256.Size && hex.EncodeToString(b) == v
}

func (p Plan) Site() string {
	if !p.Valid() {
		return ""
	}
	return fmt.Sprintf("https://%s {\n\treverse_proxy 127.0.0.1:%d\n}\n", p.Domain, p.Port)
}

func (p Plan) Compose() string {
	if !p.Valid() {
		return ""
	}
	image := "docker.io/headscale/headscale:0.30.0-beta.1@sha256:0262ab94c6fc367abbc71781f2c28258357ffb939ea1c9d028ef14a7a5738151"
	health := `["CMD", "headscale", "debug", "health"]`
	if p.Version == "stable" {
		image = "docker.io/headscale/headscale:0.29.9@sha256:283bc78297214ae91da36c90ac0ee71c81a98afc2d47e0f4bd1eecde049ae1c8"
		health = `["CMD", "headscale", "health"]`
	}
	return fmt.Sprintf(`name: %v
services:
  headscale:
    image: %v
    restart: unless-stopped
    read_only: true
    security_opt: ["no-new-privileges:true"]
    tmpfs: ["/tmp", "/var/run/headscale"]
    ports: ["127.0.0.1:%v:8080"]
    volumes: ["state:/var/lib/headscale"]
    networks: [control]
    configs:
      - source: instance
        target: /etc/headscale/config.yaml
    command: ["serve"]
    healthcheck:
      test: %v
      interval: 30s
      timeout: 5s
      retries: 3
networks:
  control: {}
volumes:
  state: {}
configs:
  instance:
    content: |
      server_url: "https://%v"
      listen_addr: "0.0.0.0:8080"
      metrics_listen_addr: "127.0.0.1:9090"
      noise:
        private_key_path: /var/lib/headscale/noise_private.key
      prefixes:
        v4: "%v"
        v6: "%v"
        allocation: sequential
      derp:
        server:
          enabled: false
        urls: ["https://controlplane.tailscale.com/derpmap/default"]
      database:
        type: sqlite
        sqlite:
          path: /var/lib/headscale/db.sqlite
          write_ahead_log: true
      policy:
        mode: database
      dns:
        magic_dns: true
        base_domain: "nodes.%v"
        override_local_dns: false
      unix_socket: /var/run/headscale/headscale.sock
      logtail:
        enabled: false
`, p.Project(), image, p.Port, health, p.Domain, fmt.Sprintf("100.%d.%d.0/24", 64+p.Slot/256, p.Slot%256), fmt.Sprintf("fd7a:115c:a1e0:%x::/64", p.Slot), p.Domain)
}
