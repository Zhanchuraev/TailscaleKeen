package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"tailscalekeen/internal/deployment"
	"time"
)

// The private receipt pins the complete Docker ID, manifest and optional
// proxy target. A matching name or label alone never confers ownership.
func (s *worker) known(p deployment.Plan) bool {
	_, err := os.Lstat(filepath.Join(s.dir, p.Project(), "managed"))
	return !os.IsNotExist(err)
}
func readRegular(path string) (string, bool) {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > 65536 {
		return "", false
	}
	b, err := os.ReadFile(path)
	return string(b), err == nil
}
func createOnly(path, body string) bool {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if e != nil {
		return false
	}
	_, e = f.WriteString(body)
	if e == nil {
		e = f.Sync()
	}
	return f.Close() == nil && e == nil
}
func (s *worker) record(ctx context.Context, p deployment.Plan) bool {
	id, e := s.exec(ctx, s.dir, "ps", "--no-trunc", "-q", "--filter", "label=com.docker.compose.project="+p.Project(), "--filter", "label=com.docker.compose.service=headscale")
	if e != nil || !deployment.ValidRevision(id) {
		return false
	}
	return createOnly(filepath.Join(s.dir, p.Project(), "managed"), id+"\n"+p.Digest()+"\n"+s.caddy+"\n")
}
func (s *worker) inspect(ctx context.Context, p deployment.Plan) (id, state string) {
	dir := filepath.Join(s.dir, p.Project())
	if info, e := os.Lstat(dir); e != nil || !info.IsDir() {
		return "", ""
	}
	if raw, ok := readRegular(filepath.Join(dir, "compose.yaml")); !ok || raw != p.Compose() {
		return "", ""
	}
	receipt, ok := readRegular(filepath.Join(dir, "managed"))
	id, rest, _ := strings.Cut(receipt, "\n")
	if !ok || !deployment.ValidRevision(id) || rest != p.Digest()+"\n"+s.caddy+"\n" {
		return "", ""
	}
	const show = `{{.Id}} {{index .Config.Labels "com.docker.compose.project"}} {{index .Config.Labels "com.docker.compose.service"}} {{.State.Status}} {{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}`
	raw, e := s.exec(ctx, s.dir, "container", "inspect", "--format", show, id)
	fields := strings.Fields(raw)
	if e != nil || len(fields) != 5 || fields[0] != id || fields[1] != p.Project() || fields[2] != "headscale" {
		return "", ""
	}
	switch fields[3] {
	case "exited":
		return id, "offline"
	case "running":
		if fields[4] == "healthy" {
			return id, "online"
		}
		return id, "pending"
	}
	return "", ""
}
func caddy(ctx context.Context, dir string, args ...string) (string, error) {
	c := exec.CommandContext(ctx, "caddy", args...)
	c.Dir = dir
	return "", c.Run()
}
func (s *worker) caddyOK() bool {
	if !filepath.IsAbs(s.caddy) || s.reload == nil {
		return false
	}
	text, ok := readRegular(s.caddy)
	if !ok || !strings.Contains("\n"+text+"\n", "\nimport tsk-sites/*.caddy\n") {
		return false
	}
	f, e := os.Lstat(filepath.Join(filepath.Dir(s.caddy), "tsk-sites"))
	return e == nil && f.IsDir() && (runtime.GOOS == "windows" || f.Mode().Perm()&0022 == 0)
}
func (s *worker) site(p deployment.Plan) string {
	return filepath.Join(filepath.Dir(s.caddy), "tsk-sites", p.Project()+".caddy")
}
func (s *worker) proxy(p deployment.Plan) string {
	if s.caddy == "" {
		return "manual"
	}
	if !s.caddyOK() {
		return ""
	}
	path := s.site(p)
	if _, e := os.Lstat(path); os.IsNotExist(e) {
		return "off"
	}
	if raw, ok := readRegular(path); ok && raw == p.Site() {
		return "on"
	}
	return ""
}
func (s *worker) loadSites(ctx context.Context) bool {
	for _, op := range []string{"validate", "reload"} {
		if _, e := s.reload(ctx, filepath.Dir(s.caddy), op, "--config", s.caddy, "--adapter", "caddyfile"); e != nil {
			return false
		}
	}
	return true
}

// Work on a private staging name outside the Caddy import glob. Keep the
// existing approved site if a reload fails. Never rewrite the base file.
func (s *worker) publish(ctx context.Context, p deployment.Plan, on bool) bool {
	path := s.site(p)
	stage := path + ".pending"
	if _, e := os.Lstat(stage); !os.IsNotExist(e) {
		return false
	}
	if on {
		if !createOnly(stage, p.Site()) || os.Link(stage, path) != nil {
			return false
		}
	} else if os.Rename(path, stage) != nil {
		return false
	}
	if s.loadSites(ctx) {
		return os.Remove(stage) == nil
	}
	if on {
		if os.Remove(path) != nil {
			return false
		}
	} else if os.Link(stage, path) != nil {
		return false
	}
	rollback, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if s.loadSites(rollback) {
		os.Remove(stage)
	}
	return false
}
func (s *worker) lifecycle(ctx context.Context, p deployment.Plan, action, revision string, result map[string]string) {
	result["state"] = "inspect"
	id, state := s.inspect(ctx, p)
	proxy := s.proxy(p)
	if id == "" || proxy == "" {
		return
	}
	if proxy != "manual" {
		if _, e := os.Lstat(s.site(p) + ".pending"); !os.IsNotExist(e) {
			return
		}
	}
	digest := sha256.Sum256([]byte(id + "\n" + p.Digest() + "\n" + state + "\n" + proxy))
	current := hex.EncodeToString(digest[:])
	if action == "check" {
		result["state"], result["proxy"], result["revision"] = state, proxy, current
		return
	}
	if current != revision {
		result["state"] = "changed"
		return
	}
	switch action {
	case "https", "unpublish":
		if action == "https" && (proxy != "off" || state != "online") || action == "unpublish" && proxy != "on" {
			return
		}
		if !s.publish(ctx, p, action == "https") {
			result["state"] = "proxy-error"
			return
		}
	case "start", "stop", "restart":
		if (action == "start") != (state == "offline") || action == "stop" && proxy == "on" {
			return
		}
		if _, e := s.exec(ctx, s.dir, "container", action, id); e != nil {
			return
		}
	default:
		return
	}
	s.lifecycle(ctx, p, "check", "", result)
}
