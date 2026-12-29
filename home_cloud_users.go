package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

// Only this projection leaves the owner-only endpoint. SFTPGo responses can
// include authentication metadata, absolute paths and unrelated accounts.
type homeCloudUser struct {
	createdAt   int64
	Username    string             `json:"username"`
	Owner       bool               `json:"owner"`
	Enabled     bool               `json:"enabled"`
	Used        int64              `json:"used"`
	Quota       int64              `json:"quota"`
	Revision    string             `json:"revision"`
	Access      string             `json:"access"`
	DAV         bool               `json:"dav"`
	ShareLinks  bool               `json:"shareLinks"`
	LastLogin   int64              `json:"lastLogin"`
	Grants      []cloudGrant       `json:"grants"`
	Connections []cloudAccessEvent `json:"connections,omitempty"`
	Recent      []cloudAccessEvent `json:"recent,omitempty"`
	History     bool               `json:"history,omitempty"`
}

const (
	cloudAccountID       = 40101
	cloudMaxAccounts     = 1000
	cloudUserInvalid     = "cloud_users_invalid"
	cloudUserUnavailable = "cloud_users_unavailable"
	cloudUserConflict    = "cloud_user_conflict"
	cloudUserStorage     = "cloud_storage_invalid"
)

var (
	cloudAccountName      = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{2,31}$`)
	cloudAccountIDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)
	cloudHashPrefix       = regexp.MustCompile(`^(\$|\{(MD5|SHA256|SHA512)\})`)
)

func checkCloudUserAction(p M) error {
	invalid := E(cloudUserInvalid)
	action, name := gs(p, "action"), gs(p, "username")
	if (action == "view" || action == "activity") && len(p) == 1 {
		return nil
	}
	if !gb(p, "confirm") {
		return invalid
	}
	if !cloudAccountName.MatchString(name) {
		return E("cloud_login_invalid")
	}
	switch action {
	case "rights", "remove-user", "share-create", "share-grant", "share-revoke":
		return validateCloudAccess(p)
	case "enable", "disable":
		if len(p) != 3 {
			return invalid
		}
	case "create", "password":
		pw := gs(p, "password")
		// Avoid SFTPGo's hash-import syntax and bcrypt's 72-byte ceiling.
		if !utf8.ValidString(pw) || utf8.RuneCountInString(pw) < 10 || len(pw) > 72 ||
			pw != strings.TrimSpace(pw) || strings.IndexFunc(pw, unicode.IsControl) >= 0 ||
			cloudHashPrefix.MatchString(pw) || strings.EqualFold(name, pw) {
			return E("cloud_password_invalid")
		}
		n := 4
		if _, ok := p["access"]; ok {
			if action != "create" || !cloudOptionsOK(p) {
				return invalid
			}
			n += 3
		}
		if _, ok := p["quotaGiB"]; ok {
			if action != "create" || !validCloudQuota(p) {
				return invalid
			}
			n++
		}
		if len(p) != n {
			return invalid
		}
	default:
		return invalid
	}
	return nil
}

type cloudUserAPI struct {
	cfg   homeCloudConfig
	http  *http.Client
	token string
}

func (cfg homeCloudConfig) users(ctx context.Context, p M) ([]homeCloudUser, error) {
	tlsCfg, err := homeCloudTLS()
	if err != nil || tlsCfg == nil {
		return nil, E(cloudUserUnavailable, 503)
	}
	d := &net.Dialer{Timeout: 2 * time.Second}
	tr := &http.Transport{DialContext: d.DialContext, MaxResponseHeaderBytes: 16384, DisableCompression: true, TLSClientConfig: tlsCfg}
	defer tr.CloseIdleConnections()
	return cfg.cloudAccounts(ctx, p, tr)
}

func (cfg homeCloudConfig) cloudAccounts(ctx context.Context, p M, tr http.RoundTripper) ([]homeCloudUser, error) {
	if err := checkCloudUserAction(p); err != nil {
		return nil, err
	}
	if cfg.Admin == "" || cfg.Password == "" || !cloudAccountName.MatchString(cfg.Owner) {
		return nil, E(cloudUserUnavailable, 503)
	}
	// Service.homeCloud holds cloudMu across configuration, service and user changes.
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	api := cloudUserAPI{cfg: cfg, http: &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	var login struct {
		Token string `json:"access_token"`
	}
	if api.call(ctx, "GET", "token", nil, &login) != 200 || login.Token == "" || len(login.Token) > 8192 {
		return nil, E(cloudUserUnavailable, 502)
	}
	api.token = login.Token
	list, taken, err := api.list(ctx, gs(p, "username"))
	if err != nil || p["action"] == "view" {
		return list, err
	}
	if p["action"] == "activity" {
		return api.activity(ctx, list)
	}
	if p["action"] == "create" {
		if taken || gs(p, "username") == cfg.Admin {
			return nil, E(cloudUserConflict, 409)
		}
		err = api.create(ctx, p)
	} else {
		err = api.change(ctx, p, list)
	}
	if err != nil {
		return nil, err
	}
	list, taken, err = api.list(ctx, gs(p, "username"))
	if err != nil {
		return nil, err
	}
	for _, u := range list {
		if u.Username != p["username"] {
			continue
		}
		if cloudAccessApplied(p, u) {
			return list, nil
		}
		return nil, E(cloudUserUnavailable, 502)
	}
	if p["action"] == "remove-user" && !taken {
		return list, nil
	}
	return nil, E(cloudUserUnavailable, 502)
}

// No proxy from the environment, redirects or URLs supplied by a caller.
// Neither bearer tokens nor upstream errors are returned to the browser.
func (a *cloudUserAPI) call(ctx context.Context, method, path string, body M, out any) int {
	var src io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return 0
		}
		src = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://127.0.0.1:18442/api/v2/"+path, src)
	if err != nil {
		return 0
	}
	if a.token == "" {
		req.SetBasicAuth(a.cfg.Admin, a.cfg.Password)
	} else {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	if src != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	if resp.StatusCode == 200 && out != nil {
		const max = 1 << 20
		b, e := io.ReadAll(io.LimitReader(resp.Body, max+1))
		defer clear(b)
		if e != nil || len(b) > max || json.Unmarshal(b, out) != nil {
			return 0
		}
	}
	return resp.StatusCode
}

type cloudAccountRecord struct {
	CreatedAt   int64               `json:"created_at"`
	Name        string              `json:"username"`
	Dir         string              `json:"home_dir"`
	Status      int                 `json:"status"`
	Used        int64               `json:"used_quota_size"`
	Quota       int64               `json:"quota_size"`
	ID          int64               `json:"id"`
	LastLogin   int64               `json:"last_login"`
	Permissions map[string][]string `json:"permissions"`
	Filters     struct {
		Denied []string `json:"denied_protocols"`
		Web    []string `json:"web_client"`
	} `json:"filters"`
	Virtual []cloudVirtualFolder `json:"virtual_folders"`
	Groups  []json.RawMessage    `json:"groups"`
	FS      struct {
		Provider int `json:"provider"`
	} `json:"filesystem"`
}

func (cfg homeCloudConfig) managedAccount(row cloudAccountRecord) bool {
	if !cloudAccountName.MatchString(row.Name) || row.Status < 0 || row.Status > 1 || row.FS.Provider != 0 || !cfg.managedFolders(row) || len(row.Groups) > 0 {
		return false
	}
	if row.Name == cfg.Owner {
		return row.Dir != "" && row.Dir == cfg.Root
	}
	prefix := filepath.Join(cfg.UsersDir, "tsk-"+row.Name+"-")
	suffix, ok := strings.CutPrefix(row.Dir, prefix)
	return ok && cloudAccountIDPattern.MatchString(suffix)
}

func (a *cloudUserAPI) list(ctx context.Context, target string) ([]homeCloudUser, bool, error) {
	list := make([]homeCloudUser, 0)
	found, owner := false, false
	seen := map[string]bool{}
	for offset := 0; ; offset += 100 {
		var rows []cloudAccountRecord
		if a.call(ctx, "GET", "users?limit=100&offset="+strconv.Itoa(offset), nil, &rows) != 200 || len(rows) > 100 || offset+len(rows) > cloudMaxAccounts {
			return nil, false, E(cloudUserUnavailable, 502)
		}
		for _, row := range rows {
			if seen[row.Name] {
				return nil, false, E(cloudUserUnavailable, 502)
			}
			seen[row.Name] = true
			if row.Name == target {
				found = true
			}
			if !a.cfg.managedAccount(row) {
				continue
			}
			own := row.Name == a.cfg.Owner
			owner = owner || own
			list = append(list, projectCloudAccount(row, own))
		}
		if len(rows) < 100 {
			break
		}
	}
	if !owner {
		return nil, false, E(cloudUserUnavailable, 502)
	}
	slices.SortFunc(list, func(x, y homeCloudUser) int {
		if x.Owner != y.Owner {
			if x.Owner {
				return -1
			}
			return 1
		}
		return strings.Compare(x.Username, y.Username)
	})
	return list, found || len(seen) >= cloudMaxAccounts, nil
}

// Reject symlinks in every component and require the provisioned USB layout.
// The root-only parent prevents the file server from replacing user homes.
func trustedCloudDir(path string, id uint32, mode os.FileMode) bool {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return false
	}
	for cur := path; cur != "/"; cur = filepath.Dir(cur) {
		fi, err := os.Lstat(cur)
		if err != nil || !fi.IsDir() {
			return false
		}
		if cur == path {
			st, ok := fi.Sys().(*syscall.Stat_t)
			if !ok || st.Nlink < 2 || st.Uid != id || st.Gid != id || fi.Mode().Perm() != mode ||
				fi.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
				return false
			}
		}
	}
	return true
}

func (cfg homeCloudConfig) validUserStorage() bool {
	return cfg.Root != cfg.UsersDir && filepath.Dir(cfg.Root) == filepath.Dir(cfg.UsersDir) && trustedCloudDir(cfg.Root, cloudAccountID, 0700) && trustedCloudDir(cfg.UsersDir, 0, 0711)
}

func (a *cloudUserAPI) create(ctx context.Context, p M) error {
	name := gs(p, "username")
	dir := "tsk-" + name + "-" + randHex(16)
	if err := a.cfg.reserveHome(dir); err != nil {
		return err
	}
	path := filepath.Join(a.cfg.UsersDir, dir)
	q, _ := p["quotaGiB"].(float64)
	access := gs(p, "access")
	if access == "" {
		access = "full"
	}
	filters := M{"web_client": []string{"publickey-change-disabled", "tls-cert-change-disabled", "api-key-auth-change-disabled", "info-change-disabled", "password-reset-disabled"}}
	cloudSetFilters(filters, nil, filters["web_client"].([]string), p)
	body := M{"username": name, "status": 1, "home_dir": path, "password": p["password"], "quota_size": int64(q) << 30, "max_sessions": 12,
		"permissions": M{"/": cloudPermissions(access)},
		"filesystem":  M{"provider": 0},
		"filters":     filters}
	switch a.call(ctx, "POST", "users", body, nil) {
	case 201:
		return nil
	case 400, 409:
		a.cfg.discardEmptyHome(dir)
		return E(cloudUserConflict, 409)
	default:
		// The operation may have succeeded before the reply was lost.
		return E(cloudUserUnavailable, 502)
	}
}

func (cfg homeCloudConfig) usersRoot(dir string) (*os.Root, error) {
	bad := E(cloudUserStorage, 409)
	if !cfg.validUserStorage() || !cloudHomeID.MatchString(dir) {
		return nil, bad
	}
	d, err := os.OpenRoot(cfg.UsersDir)
	if err != nil {
		return nil, bad
	}
	// Pin the provisioned parent before any filesystem mutation. A USB remount
	// must not cause an account to refer to a different directory.
	parent, err := d.Stat(".")
	current, currentErr := os.Lstat(cfg.UsersDir)
	if err != nil || currentErr != nil || !os.SameFile(parent, current) || !cfg.validUserStorage() {
		d.Close()
		return nil, bad
	}
	return d, nil
}
func (cfg homeCloudConfig) discardEmptyHome(dir string) {
	d, err := cfg.usersRoot(dir)
	if err != nil {
		return
	}
	defer d.Close()
	if trustedCloudDir(filepath.Join(cfg.UsersDir, dir), cloudAccountID, 0700) {
		_ = d.Remove(dir)
	}
}
func (cfg homeCloudConfig) reserveHome(dir string) error {
	bad := E(cloudUserStorage, 409)
	d, err := cfg.usersRoot(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	if d.Mkdir(dir, 0700) != nil {
		return bad
	}
	// Operate on the directory descriptor, never chown a path following a link.
	f, err := d.OpenFile(dir, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY, 0)
	if err != nil {
		_ = d.Remove(dir)
		return bad
	}
	defer f.Close()
	path := filepath.Join(cfg.UsersDir, dir)
	child, err := f.Stat()
	named, namedErr := os.Lstat(path)
	if err != nil || namedErr != nil || !os.SameFile(child, named) || !cfg.validUserStorage() ||
		f.Chown(cloudAccountID, cloudAccountID) != nil || !trustedCloudDir(path, cloudAccountID, 0700) {
		_ = d.Remove(dir)
		return bad
	}
	return nil
}

func (a *cloudUserAPI) change(ctx context.Context, p M, list []homeCloudUser) error {
	name, action := gs(p, "username"), gs(p, "action")
	conflict := E(cloudUserConflict, 409)
	if name == a.cfg.Owner && action != "password" && action != "rights" && action != "share-create" {
		return conflict
	}
	path := "users/" + name
	// SFTPGo PUT replaces the object. Preserve the server's restrictions, quota
	// and other settings, never merge arbitrary fields from the caller.
	var user M
	code := a.call(ctx, "GET", path, nil, &user)
	if code == 404 {
		return conflict
	}
	if code != 200 {
		return E(cloudUserUnavailable, 502)
	}
	var row cloudAccountRecord
	raw, err := json.Marshal(user)
	if err != nil || json.Unmarshal(raw, &row) != nil || row.Name != name || !a.cfg.managedAccount(row) {
		return conflict
	}
	if action != "disable" && action != "enable" && action != "password" && projectCloudAccount(row, name == a.cfg.Owner).Revision != gs(p, "revision") {
		return E("cloud_changed", 409)
	}
	if action != "disable" && (!trustedCloudDir(row.Dir, cloudAccountID, 0700) || name != a.cfg.Owner && !a.cfg.validUserStorage()) {
		return E(cloudUserStorage, 409)
	}
	delete(user, "password")
	switch action {
	case "password":
		user["password"] = p["password"]
	case "enable":
		user["status"] = 1
	case "disable":
		user["status"] = 0
	case "remove-user":
		// Requiring a prior disable also disconnects clients. Removing a
		// record never removes its home directory or shared files.
		if row.Status != 0 {
			return conflict
		}
		if a.call(ctx, "DELETE", path, nil, nil) != 200 {
			return E(cloudUserUnavailable, 502)
		}
		return nil
	case "rights":
		if err := a.updateRights(p, row, user); err != nil {
			return err
		}
	case "share-create", "share-grant", "share-revoke":
		if err := a.updateShare(ctx, p, row, user, list); err != nil {
			return err
		}
	default:
		return conflict
	}
	if a.call(ctx, "PUT", path+"?disconnect=1", user, nil) != 200 {
		return E(cloudUserUnavailable, 502)
	}
	return nil
}
