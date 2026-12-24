package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Only a regular Entware executable below the installed /opt tree. Never
// resolve nginx in PATH or follow a link to the router's web server.
func domainNginxBinary() string {
	root, err := filepath.EvalSymlinks("/opt")
	if err != nil || root == "/usr" || root == "/" {
		return ""
	}
	system, _ := os.Stat("/usr/sbin/nginx")
	for _, dir := range []string{"sbin", "bin"} {
		path := filepath.Join("/opt", dir, "nginx")
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil || resolved != filepath.Join(root, dir, "nginx") {
			continue
		}
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 || info.Mode().Perm()&0022 != 0 || system != nil && os.SameFile(system, info) {
			continue
		}
		if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Uid == 0 && st.Nlink == 1 {
			return path
		}
	}
	return ""
}

// A private UNIX socket is the only nginx listener. All filenames are
// relative to the child's private working directory and prefix. Hostnames
// and decimal port numbers have already passed the exact rules validator.
func domainNginxConfig(c serviceDomainConfig) (string, error) {
	if err := c.validate(); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(`daemon off;
master_process off;
pid isolated.pid;
error_log stderr warn;
events { worker_connections 64; }
http {
 access_log off;
 server_tokens off;
 server_names_hash_bucket_size 512;
 client_body_temp_path body;
 proxy_temp_path proxy;
 fastcgi_temp_path fastcgi;
 scgi_temp_path scgi;
 uwsgi_temp_path uwsgi;
 client_max_body_size 32m;
 proxy_connect_timeout 3s;
 proxy_read_timeout 20s;
 proxy_buffering off;
 proxy_request_buffering off;
 proxy_http_version 1.1;
 proxy_set_header Host $http_host;
 proxy_set_header Connection close;
 proxy_ignore_headers X-Accel-Redirect;
 server { listen unix:proxy.sock default_server; server_name _; return 421; }
`)
	for _, r := range c.Rules {
		if r.Enabled {
			fmt.Fprintf(&b, " server { listen unix:proxy.sock; server_name %s; location / { proxy_pass http://127.0.0.1:%d; } }\n", r.Domain, r.TargetPort)
		}
	}
	b.WriteString("}\n")
	return b.String(), nil
}

type domainNginxChild struct {
	dir, socket string
	cmd         *exec.Cmd
	done        chan struct{}
}

func (child *domainNginxChild) alive() bool {
	select {
	case <-child.done:
		return false
	default:
		return true
	}
}

func (child *domainNginxChild) close() {
	if child == nil {
		return
	}
	if child.cmd != nil && child.cmd.Process != nil {
		_ = child.cmd.Process.Kill()
		<-child.done
	}
	_ = os.RemoveAll(child.dir)
}

func startDomainNginx(c serviceDomainConfig) (*domainNginxChild, error) {
	bin := domainNginxBinary()
	config, err := domainNginxConfig(c)
	if err != nil {
		return nil, err
	}
	failed := E(domainNginx, 409)
	if bin == "" {
		return nil, failed
	}
	dir, err := os.MkdirTemp("/tmp", "tsk-nginx-")
	if err != nil {
		return nil, failed
	}
	child := &domainNginxChild{dir: dir, socket: filepath.Join(dir, "proxy.sock"), done: make(chan struct{})}
	started := false
	defer func() {
		if !started {
			child.close()
		}
	}()
	if os.WriteFile(filepath.Join(dir, "nginx.conf"), []byte(config), 0600) != nil {
		return nil, failed
	}
	command := func(ctx context.Context, args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, bin, append([]string{"-p", dir + "/", "-c", "nginx.conf", "-e", "stderr"}, args...)...)
		cmd.Dir = dir
		cmd.Env = []string{"LANG=C", "PATH=/opt/bin:/opt/sbin"}
		cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
		return cmd
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if command(ctx, "-t").Run() != nil {
		return nil, failed
	}
	cmd := command(context.Background())
	if cmd.Start() != nil {
		return nil, failed
	}
	child.cmd = cmd
	go func() { _ = cmd.Wait(); close(child.done) }()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && child.alive() {
		conn, err := net.DialTimeout("unix", child.socket, 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			started = true
			return child, nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	return nil, failed
}
