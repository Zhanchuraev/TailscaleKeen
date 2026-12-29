package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Provisioned on the router, deliberately outside the backup, migration and
// fleet scopes. No form field selects a binary, upstream, mount or credential.
const (
	cloudAppDir = "/opt/etc/usbcloud"
	cloudInit   = "/opt/etc/init.d/S97usbcloud"
)

type homeCloudConfig struct {
	Admin, Password, Owner, Root, UsersDir, URL string
}

func trustedCloudFile(file string, secret bool) ([]byte, error) {
	bad := E("cloud_unavailable", 503)
	f, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, bad
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > 16384 || st.Mode().Perm()&0022 != 0 || secret && st.Mode().Perm()&0077 != 0 {
		return nil, bad
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok || sys.Uid != 0 || sys.Nlink != 1 {
		return nil, bad
	}
	raw, err := io.ReadAll(io.LimitReader(f, 16385))
	if err != nil || len(raw) > 16384 {
		return nil, bad
	}
	return raw, nil
}

func homeCloudTLS() (*tls.Config, error) {
	pem, err := trustedCloudFile(cloudAppDir+"/upstream.crt", false)
	roots := x509.NewCertPool()
	if err != nil || !roots.AppendCertsFromPEM(pem) {
		return nil, E("cloud_unavailable", 503)
	}
	return &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12, ServerName: "127.0.0.1"}, nil
}

func homeConfig() (homeCloudConfig, error) {
	var c homeCloudConfig
	raw, err := trustedCloudFile(cloudAppDir+"/panel.json", true)
	if err != nil || json.Unmarshal(raw, &c) != nil || !c.valid() {
		return homeCloudConfig{}, E("cloud_unavailable", 503)
	}
	return c, nil
}

func (c homeCloudConfig) valid() bool {
	parent := filepath.Dir(c.Root)
	host, https := strings.CutPrefix(c.URL, "https://")
	return https && strings.HasPrefix(host, "cloud.") && linkDomain(host) == host &&
		cloudAccountName.MatchString(c.Owner) && cloudAccountName.MatchString(c.Admin) && c.Owner != c.Admin &&
		len(c.Password) >= 32 && len(c.Password) <= 128 &&
		filepath.Dir(parent) == "/tmp/mnt" && usbUUID.MatchString(filepath.Base(parent)) &&
		c.Root == filepath.Join(parent, "Cloud") && c.UsersDir == filepath.Join(parent, "CloudUsers")
}

func (c homeCloudConfig) disk() (uint64, uint64, error) {
	bad := E("cloud_storage_invalid", 409)
	id, err := trustedCloudFile(cloudAppDir+"/identity", false)
	if err != nil {
		return 0, 0, bad
	}
	inode, err := strconv.ParseUint(strings.TrimSpace(string(id)), 10, 64)
	if err != nil || inode == 0 {
		return 0, 0, bad
	}
	disks, err := usbDisks()
	if err != nil {
		return 0, 0, bad
	}
	for _, v := range disks {
		if v.Base != "" || v.root != filepath.Dir(c.Root) {
			continue
		}
		v.Base = "Cloud" // private grant to the exact provisioned directory
		f, err := v.open("Cloud")
		if err != nil {
			return 0, 0, bad
		}
		defer f.Close()
		var st syscall.Stat_t
		var fs syscall.Statfs_t
		if syscall.Fstat(int(f.Fd()), &st) != nil || st.Ino != inode || st.Uid != cloudAccountID || st.Gid != cloudAccountID || st.Mode&0777 != 0700 || st.Mode&syscall.S_IFMT != syscall.S_IFDIR ||
			syscall.Fstatfs(int(f.Fd()), &fs) != nil || fs.Bsize <= 0 || fs.Bavail > fs.Blocks {
			return 0, 0, bad
		}
		return fs.Blocks * uint64(fs.Bsize), fs.Bavail * uint64(fs.Bsize), nil
	}
	return 0, 0, bad
}

func (s *Service) homeCloudRoot() (string, error) {
	cfg, err := homeConfig()
	if err != nil {
		return "", err
	}
	if _, _, err = cfg.disk(); err != nil {
		return "", err
	}
	return cfg.Root, nil
}

// Check the private SFTPGo service independently of the portal and WebDAV.
func cloudBackendReady(ctx context.Context) bool {
	tc, e := homeCloudTLS()
	if e != nil {
		return false
	}
	tr := &http.Transport{TLSClientConfig: tc, MaxResponseHeaderBytes: 16384}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://127.0.0.1:18442/healthz", nil)
	res, e := client.Do(req)
	if e != nil {
		return false
	}
	defer res.Body.Close()
	return cloudHealthOK(res.StatusCode, res.Body)
}

func cloudHealthOK(status int, body io.Reader) bool {
	if status != http.StatusOK {
		return false
	}
	b, err := io.ReadAll(io.LimitReader(body, 17))
	return err == nil && len(b) <= 16 && strings.TrimSpace(string(b)) == "ok"
}

func cloudDomainOK(n linkNative, address string) bool {
	return cloudProxyOK(n, address, "cloud", "18444")
}
func cloudProxyOK(n linkNative, address, label, port string) bool {
	if n.unsupportedCloudPort() || n.access == "" || !strings.HasPrefix(n.hint, "files.") || address != "https://"+label+"."+strings.TrimPrefix(n.hint, "files.") {
		return false
	}
	required := map[string]bool{"upstream https 127.0.0.1 " + port: true, "domain ndns": true, "ssl redirect": true, "security-level public": true}
	in, seen := false, false
	for l := range strings.SplitSeq(n.config, "\n") {
		if !strings.HasPrefix(l, " ") {
			in = l == "ip http proxy "+label
			if in && seen {
				return false
			}
			seen = seen || in
		} else if in {
			part := strings.TrimSpace(l)
			if !required[part] {
				return false
			}
			delete(required, part)
		}
	}
	return seen && len(required) == 0
}

func cloudProbe(ctx context.Context, port string) bool {
	tc, e := homeCloudTLS()
	if e != nil {
		return false
	}
	tr := &http.Transport{TLSClientConfig: tc, MaxResponseHeaderBytes: 16384}
	defer tr.CloseIdleConnections()
	c := &http.Client{Transport: tr, Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://127.0.0.1:"+port+"/", nil)
	res, e := c.Do(req)
	if e != nil {
		return false
	}
	defer res.Body.Close()
	if port == "18444" {
		return res.StatusCode == 200 && res.Header.Get("X-Cloud-Portal") == "1"
	}
	return res.StatusCode == 401 && strings.HasPrefix(strings.ToLower(res.Header.Get("WWW-Authenticate")), "basic ")
}

func cloudService(ctx context.Context, action string) bool {
	if action != "start" && action != "stop" && action != "status" {
		return false
	}
	if _, e := trustedCloudFile(cloudInit, false); e != nil {
		return false
	}
	x, cancel := context.WithTimeout(ctx, 13*time.Second)
	defer cancel()
	cmd := exec.CommandContext(x, cloudInit, action)
	cmd.Env = []string{"PATH=/opt/bin:/opt/sbin:/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C"}
	cmd.WaitDelay = time.Second
	return cmd.Run() == nil
}

func (s *Service) homeCloud(ctx context.Context, p M) (M, error) {
	action := gs(p, "action")
	switch action {
	case "sync-view", "sync-save", "sync-run":
		if action != "sync-view" && s.updateActive() {
			return nil, E("cloud_busy", 409)
		}
		return s.cloudSync(ctx, p)
	case "dav":
		if _, ok := p["enabled"].(bool); !ok || !gb(p, "confirm") || len(p) != 3 {
			return nil, E("cloud_invalid")
		}
	case "start", "stop":
		if !gb(p, "confirm") || len(p) != 2 {
			return nil, E("cloud_invalid")
		}
	default:
		if err := checkCloudUserAction(p); err != nil {
			return nil, err
		}
	}
	if !s.cloudMu.TryLock() {
		return nil, E("cloud_busy", 409)
	}
	defer s.cloudMu.Unlock()
	blank := M{"installed": false, "running": false, "managed": false, "ready": false, "url": "", "path": "", "free": 0, "total": 0, "users": []homeCloudUser{}}
	if _, err := os.Lstat(cloudAppDir + "/panel.json"); os.IsNotExist(err) {
		if action == "view" {
			return blank, nil
		}
		return nil, E("cloud_install", 409)
	}
	cfg, e := homeConfig()
	if e != nil {
		return nil, e
	}
	total, free, storage := cfg.disk()
	running := cloudService(ctx, "status")
	if action != "view" {
		if s.updateActive() {
			return nil, E("cloud_busy", 409)
		}
		if storage != nil && action != "stop" && !(action == "dav" && !gb(p, "enabled")) {
			return nil, storage
		}
	}
	switch action {
	case "start", "stop":
		if (action == "start") == running {
			return nil, E("cloud_changed", 409)
		}
		if !cloudService(ctx, action) {
			return nil, E("cloud_unavailable", 503)
		}
		if action == "start" {
			for i := 0; i < 20 && !cloudBackendReady(ctx); i++ {
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(250 * time.Millisecond):
				}
			}
		}
		running = cloudService(ctx, "status")
		if running != (action == "start") {
			return nil, E("cloud_unavailable", 503)
		}
		p = M{"action": "view"}
	}
	backend := running && storage == nil && cloudBackendReady(ctx)
	n := routerAt(s, "/").linkNative()
	davURL := strings.Replace(cfg.URL, "https://cloud.", "https://dav.", 1)
	domain := cloudDomainOK(n, cfg.URL)
	davMapped := cloudProxyOK(n, davURL, "dav", "18445")
	const marker = cloudAppDir + "/dav.enabled"
	b, _ := trustedCloudFile(marker, false)
	enabled := strings.TrimSpace(string(b)) == davURL
	if action == "dav" {
		if gb(p, "enabled") {
			if !davMapped || !backend || !cloudProbe(ctx, "18443") {
				return nil, E("cloud_unavailable", 503)
			}
			if !enabled {
				if nativeAtomic(marker, []byte(davURL+"\n"), 0644) != nil {
					return nil, E("cloud_unavailable", 503)
				}
				if !cloudProbe(ctx, "18445") {
					_ = os.Remove(marker)
					return nil, E("cloud_unavailable", 503)
				}
			}
			enabled = true
		} else {
			if err := os.Remove(marker); err != nil && !os.IsNotExist(err) {
				return nil, E("cloud_unavailable", 503)
			}
			enabled = false
		}
		p = M{"action": "view"}
	}
	davReady := enabled && davMapped && backend && cloudProbe(ctx, "18445") && cloudProbe(ctx, "18443")
	users := []homeCloudUser{}
	managed := false
	if backend {
		list, err := cfg.users(ctx, p)
		if err != nil && p["action"] != "view" {
			return nil, err
		}
		if err == nil {
			users = list
			managed = true
		}
	} else if p["action"] != "view" || action == "start" {
		return nil, E("cloud_unavailable", 503)
	}
	portalReady := domain && backend && cloudProbe(ctx, "18444")
	return M{"installed": true, "running": running, "ready": portalReady, "portal": portalReady, "davAvailable": davMapped, "davEnabled": enabled, "davReady": davReady, "davURL": davURL + "/", "managed": managed, "domain": domain, "storage": storage == nil,
		"url": cfg.URL + "/", "path": "USB / Cloud", "free": free, "total": total, "users": users}, nil
}
