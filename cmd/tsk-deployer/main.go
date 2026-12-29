// Command tsk-deployer manages only locally approved projects it created.
// No command line, Docker image, path, YAML, database or API key comes from the panel.
package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"tailscalekeen/internal/deployment"
	"time"
)

type executor func(context.Context, string, ...string) (string, error)
type worker struct {
	dir, key string
	plans    []deployment.Plan
	exec     executor
	manage   bool
	caddy    string
	reload   executor
	mu       sync.Mutex
}

func docker(ctx context.Context, dir string, args ...string) (string, error) {
	c := exec.CommandContext(ctx, "docker", args...)
	c.Dir = dir
	out, err := c.Output()
	return strings.TrimSpace(string(out)), err
}
func allow(raw []byte) ([]deployment.Plan, error) {
	var plans []deployment.Plan
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&plans) != nil || dec.Decode(new(any)) != io.EOF || len(plans) == 0 || len(plans) > 32 {
		return nil, errors.New("invalid plan list")
	}
	for i, p := range plans {
		if !p.Valid() {
			return nil, errors.New("invalid plan")
		}
		for _, q := range plans[:i] {
			if q.Domain == p.Domain || q.Port == p.Port || q.Slot == p.Slot {
				return nil, errors.New("conflict")
			}
		}
	}
	return plans, nil
}
func (s *worker) run(ctx context.Context, p deployment.Plan, apply bool) string {
	project := p.Project()
	dir := filepath.Join(s.dir, project)
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		return "occupied"
	}
	// Never adopt existing containers, bridges or persistent volumes.
	for _, q := range [][]string{
		{"ps", "-aq", "--filter", "label=com.docker.compose.project=" + project},
		{"volume", "ls", "-q", "--filter", "name=^" + project + "_state$"},
		{"network", "ls", "-q", "--filter", "name=^" + project + "_control$"},
	} {
		out, err := s.exec(ctx, s.dir, q...)
		if err != nil {
			return "docker"
		}
		if out != "" {
			return "occupied"
		}
	}
	l, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(p.Port))
	if err != nil {
		return "occupied"
	}
	l.Close()
	if !apply {
		return "ready"
	}
	if os.Mkdir(dir, 0700) != nil {
		return "occupied"
	}
	path := filepath.Join(dir, "compose.yaml")
	if os.WriteFile(path, []byte(p.Compose()), 0600) != nil {
		return "write"
	}
	compose := func(args ...string) bool {
		_, e := s.exec(ctx, dir, append([]string{"compose", "--env-file", os.DevNull, "-f", path, "-p", project}, args...)...)
		return e == nil
	}
	if !compose("config", "--quiet") || !compose("pull", "headscale") {
		return "prepare"
	}
	args := []string{"run", "--rm", "--no-deps", "headscale"}
	if p.Version == "beta" {
		args = append(args, "check", "config")
	} else {
		args = append(args, "configtest")
	}
	if !compose(args...) {
		return "config"
	}
	if !compose("up", "--no-build", "--no-recreate", "-d", "--wait", "--wait-timeout", "90", "headscale") {
		// Preserve the new volume and manifest on failure. Never prune the host.
		stop, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		if _, e := s.exec(stop, dir, "compose", "--env-file", os.DevNull, "-f", path, "-p", project, "stop", "headscale"); e != nil {
			return "inspect"
		}
		return "stopped"
	}
	if s.manage && !s.record(ctx, p) {
		return "inspect"
	}
	return "healthy"
}
func (s *worker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != "POST" || r.URL.RequestURI() != "/tsk-deploy" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Origin") != "" {
		w.WriteHeader(404)
		return
	}
	user, key, ok := r.BasicAuth()
	if !ok || user != "deploy" || len(s.key) < 32 || subtle.ConstantTimeCompare([]byte(key), []byte(s.key)) != 1 {
		w.WriteHeader(403)
		return
	}
	var q struct {
		Plan                     deployment.Plan
		Action, Digest, Revision string
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(&q) != nil || d.Decode(new(any)) != io.EOF || !q.Plan.Valid() || q.Digest != q.Plan.Digest() ||
		!(q.Action == "check" || q.Action == "launch") && !deployment.Lifecycle(q.Action) ||
		deployment.Lifecycle(q.Action) && (!s.manage || !deployment.ValidRevision(q.Revision)) {
		w.WriteHeader(400)
		return
	}
	for _, p := range s.plans {
		if p != q.Plan {
			continue
		}
		if !s.mu.TryLock() {
			w.WriteHeader(409)
			return
		}
		defer s.mu.Unlock()
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Minute)
		defer cancel()
		result := map[string]string{"digest": p.Digest()}
		if deployment.Lifecycle(q.Action) || q.Action == "check" && s.manage && s.known(p) {
			s.lifecycle(ctx, p, q.Action, q.Revision, result)
		} else {
			result["state"] = s.run(ctx, p, q.Action == "launch")
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(result)
		return
	}
	w.WriteHeader(403)
}
func main() {
	dir, key := os.Getenv("TSK_DEPLOY_DIRECTORY"), os.Getenv("TSK_DEPLOY_PASSWORD")
	os.Unsetenv("TSK_DEPLOY_PASSWORD")
	fi, e := os.Lstat(dir)
	if !filepath.IsAbs(dir) || e != nil || !fi.IsDir() || fi.Mode().Perm()&0077 != 0 || len(key) < 32 || len(key) > 128 {
		log.Fatal("expected a private directory and independent deployment password")
	}
	raw, e := os.ReadFile(filepath.Join(dir, "plans.json"))
	plans, err := allow(raw)
	if e != nil || err != nil {
		log.Fatal("check plans.json")
	}
	w := &worker{plans: plans, dir: dir, key: key, exec: docker, manage: os.Getenv("TSK_DEPLOY_MANAGE") == "1", caddy: os.Getenv("TSK_DEPLOY_CADDY"), reload: caddy}
	if w.caddy != "" && (!w.manage || !w.caddyOK()) {
		log.Fatal("check managed Caddyfile and tsk-sites")
	}
	srv := &http.Server{Addr: "127.0.0.1:18199", Handler: w, ReadTimeout: 10 * time.Second, WriteTimeout: 5 * time.Minute, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	log.Fatal(srv.ListenAndServe())
}
