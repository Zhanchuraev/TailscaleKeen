package main

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	maxCloudShares = 16
	sharedPrefix   = "/Shared-"
)

var (
	cloudHomeID    = regexp.MustCompile(`^(?:tsk-[a-z0-9][a-z0-9_-]{2,31}|team)-[a-f0-9]{32}$`)
	cloudShareName = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} _.-]{0,47}$`)
	cloudRevision  = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// Raw SFTPGo paths and permissions stay local. The ID is random and is
// accepted only for a managed mount already listed on the owner's account.
type cloudGrant struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Access string `json:"access"`
	Quota  int64  `json:"quota"`
}
type cloudVirtualFolder struct {
	Name    string `json:"name"`
	Mapped  string `json:"mapped_path"`
	Virtual string `json:"virtual_path"`
	Subpath string `json:"subpath"`
	Quota   int64  `json:"quota_size"`
	Files   int64  `json:"quota_files"`
	FS      struct {
		Provider int `json:"provider"`
	} `json:"filesystem"`
}

func cloudPermissions(mode string) []string {
	switch mode {
	case "read":
		return []string{"list", "download"}
	case "write":
		return []string{"list", "download", "upload", "overwrite", "create_dirs", "copy", "chtimes"}
	case "full":
		return []string{"list", "download", "upload", "overwrite", "rename", "delete", "create_dirs", "copy", "chtimes"}
	}
	return nil
}

func cloudAccessMode(rights []string) string {
	if slices.Contains(rights, "*") {
		return "full"
	}
	for _, m := range []string{"read", "write", "full"} {
		want := cloudPermissions(m)
		if len(rights) != len(want) {
			continue
		}
		good := true
		for _, v := range want {
			if !slices.Contains(rights, v) {
				good = false
				break
			}
		}
		if good {
			return m
		}
	}
	return "custom"
}

func cloudOptionsOK(p M) bool {
	_, ok := p["dav"].(bool)
	_, links := p["shareLinks"].(bool)
	return ok && links && cloudPermissions(gs(p, "access")) != nil
}
func validCloudQuota(p M) bool {
	n, ok := p["quotaGiB"].(float64)
	return ok && n >= 0 && n <= 1048576 && n == float64(int(n))
}
func validShareName(n string) bool {
	return cloudShareName.MatchString(n) && strings.TrimSpace(n) == n && !strings.HasSuffix(n, ".") && !strings.Contains(n, "..")
}
func validateCloudAccess(p M) error {
	invalid := E(cloudUserInvalid)
	if !cloudRevision.MatchString(gs(p, "revision")) {
		return invalid
	}
	switch gs(p, "action") {
	case "rights":
		if len(p) == 8 && cloudOptionsOK(p) && validCloudQuota(p) {
			return nil
		}
	case "remove-user":
		if len(p) == 5 && gs(p, "match") == gs(p, "username") {
			return nil
		}
	case "share-create":
		if len(p) == 6 && validShareName(gs(p, "name")) && validCloudQuota(p) {
			return nil
		}
	case "share-grant":
		if len(p) == 6 && cloudAccountIDPattern.MatchString(gs(p, "id")) && cloudPermissions(gs(p, "access")) != nil {
			return nil
		}
	case "share-revoke":
		if len(p) == 5 && cloudAccountIDPattern.MatchString(gs(p, "id")) {
			return nil
		}
	}
	return invalid
}

func (cfg homeCloudConfig) managedFolders(row cloudAccountRecord) bool {
	if len(row.Virtual) > maxCloudShares {
		return false
	}
	paths := map[string]bool{}
	ids := map[string]bool{}
	for _, v := range row.Virtual {
		id, ok := strings.CutPrefix(v.Name, "tsk-team-")
		label, isVirtual := strings.CutPrefix(v.Virtual, sharedPrefix)
		k := strings.ToLower(v.Virtual)
		if !ok || !isVirtual || !cloudAccountIDPattern.MatchString(id) || !validShareName(label) || paths[k] || ids[id] ||
			v.Mapped != filepath.Join(cfg.UsersDir, "team-"+id) || v.Subpath != "" || v.FS.Provider != 0 || v.Quota < 0 || v.Files != 0 ||
			cloudAccessMode(row.Permissions[v.Virtual]) == "custom" {
			return false
		}
		paths[k] = true
		ids[id] = true
	}
	return true
}

func projectCloudAccount(row cloudAccountRecord, owner bool) homeCloudUser {
	u := homeCloudUser{createdAt: row.CreatedAt, Username: row.Name, Owner: owner, Enabled: row.Status == 1, Used: max(0, row.Used), Quota: max(0, row.Quota), LastLogin: max(0, row.LastLogin),
		Access: cloudAccessMode(row.Permissions["/"]), DAV: !slices.Contains(row.Filters.Denied, "DAV"), ShareLinks: !slices.Contains(row.Filters.Web, "shares-disabled"), Grants: []cloudGrant{}}
	for _, v := range row.Virtual {
		u.Grants = append(u.Grants, cloudGrant{ID: strings.TrimPrefix(v.Name, "tsk-team-"), Name: strings.TrimPrefix(v.Virtual, sharedPrefix), Access: cloudAccessMode(row.Permissions[v.Virtual]), Quota: v.Quota})
	}
	slices.SortFunc(u.Grants, func(x, y cloudGrant) int { return strings.Compare(x.Name, y.Name) })
	// Changes in consumed storage or login time must not invalidate an edit.
	u.Revision = policyRevision(M{"id": row.ID, "name": row.Name, "dir": row.Dir, "enabled": u.Enabled, "quota": u.Quota, "acl": u.Access, "shares": u.Grants, "dav": u.DAV, "links": u.ShareLinks})
	return u
}
func cloudSetFilters(filters M, denied, web []string, p M) {
	flag := func(src []string, k string, allowed bool) []string {
		out := []string{}
		for _, s := range src {
			if s != k {
				out = append(out, s)
			}
		}
		if !allowed {
			out = append(out, k)
		}
		return out
	}
	filters["denied_protocols"] = flag(denied, "DAV", gb(p, "dav"))
	filters["web_client"] = flag(web, "shares-disabled", gb(p, "shareLinks"))
}

func (a *cloudUserAPI) updateRights(p M, row cloudAccountRecord, user M) error {
	perms := row.Permissions
	if perms == nil {
		perms = map[string][]string{}
	}
	// Keep the owner's actual platform permissions, including custom ones.
	if row.Name == a.cfg.Owner {
		if gs(p, "access") != "full" {
			return E(cloudUserConflict, 409)
		}
	} else {
		perms["/"] = cloudPermissions(gs(p, "access"))
		user["permissions"] = perms
	}
	filters, _ := user["filters"].(M)
	if filters == nil {
		filters = M{}
	}
	cloudSetFilters(filters, row.Filters.Denied, row.Filters.Web, p)
	user["filters"] = filters
	user["quota_size"] = int64(p["quotaGiB"].(float64)) << 30
	return nil
}

func (a *cloudUserAPI) updateShare(ctx context.Context, p M, row cloudAccountRecord, user M, list []homeCloudUser) error {
	conflict := E(cloudUserConflict, 409)
	unavailable := E(cloudUserUnavailable, 502)
	storage := E(cloudUserStorage, 409)
	if len(list) == 0 || !list[0].Owner || !a.cfg.validUserStorage() {
		return conflict
	}
	mode, action, id := gs(p, "access"), gs(p, "action"), gs(p, "id")
	if (action == "share-create") != (row.Name == a.cfg.Owner) {
		return conflict
	}
	perms := row.Permissions
	if len(perms["/"]) == 0 {
		return conflict
	}
	// Re-send only the virtual mount references. Do not copy upstream keys,
	// provider data, paths or quotas from the client.
	mounts := []M{}
	var g cloudGrant
	found := false
	for _, f := range list[0].Grants {
		if f.ID == id {
			g = f
			found = true
		}
	}
	if action == "share-create" {
		g = cloudGrant{ID: randHex(16), Name: gs(p, "name"), Quota: int64(p["quotaGiB"].(float64)) << 30}
		mode = "full"
	} else if !found {
		return conflict
	}
	virtual := sharedPrefix + g.Name
	remote := "tsk-team-" + g.ID
	local := "team-" + g.ID
	linked := false
	for _, v := range row.Virtual {
		if v.Name == remote {
			if v.Virtual != virtual || v.Quota != g.Quota {
				return conflict
			}
			linked = true
			continue
		}
		if strings.EqualFold(v.Virtual, virtual) {
			return conflict
		}
		mounts = append(mounts, M{"name": v.Name, "virtual_path": v.Virtual, "quota_files": 0, "quota_size": v.Quota})
	}
	if action == "share-revoke" {
		if !linked {
			return conflict
		}
		delete(perms, virtual)
	} else {
		if len(mounts) >= maxCloudShares {
			return conflict
		}
		if !linked {
			if _, exists := perms[virtual]; exists {
				return conflict
			}
			// Never hide an existing directory or file under the new mount.
			if _, e := os.Lstat(filepath.Join(row.Dir, strings.TrimPrefix(virtual, "/"))); !os.IsNotExist(e) {
				return E("cloud_folder_busy", 409)
			}
		}
		mapped := filepath.Join(a.cfg.UsersDir, local)
		if action == "share-create" {
			if e := a.cfg.reserveHome(local); e != nil {
				return e
			}
			body := M{"name": remote, "mapped_path": mapped, "filesystem": M{"provider": 0}}
			// A lost response leaves a private, unlinked folder. Never retry a write
			// or remove a folder which could already be in use.
			if a.call(ctx, "POST", "folders", body, nil) != 201 {
				return unavailable
			}
		}
		var check cloudVirtualFolder
		if a.call(ctx, "GET", "folders/"+remote, nil, &check) != 200 {
			return unavailable
		}
		if check.Name != remote || check.Mapped != mapped || check.FS.Provider != 0 || !trustedCloudDir(mapped, cloudAccountID, 0700) {
			return storage
		}
		mounts = append(mounts, M{"name": remote, "virtual_path": virtual, "quota_files": 0, "quota_size": g.Quota})
		perms[virtual] = cloudPermissions(mode)
	}
	user["virtual_folders"] = mounts
	user["permissions"] = perms
	return nil
}
func cloudAccessApplied(p M, u homeCloudUser) bool {
	switch gs(p, "action") {
	case "password":
		return true
	case "remove-user":
		return false
	case "rights":
		return u.ShareLinks == gb(p, "shareLinks") && u.DAV == gb(p, "dav") && (u.Owner || u.Access == p["access"]) && u.Quota == int64(p["quotaGiB"].(float64))<<30
	case "share-create":
		for _, g := range u.Grants {
			if g.Name == p["name"] && g.Access == "full" && g.Quota == int64(p["quotaGiB"].(float64))<<30 {
				return true
			}
		}
		return false
	case "share-grant", "share-revoke":
		for _, g := range u.Grants {
			if g.ID == p["id"] {
				return p["action"] == "share-grant" && p["access"] == g.Access
			}
		}
		return p["action"] == "share-revoke"
	case "create":
		if gs(p, "access") != "" && (u.Access != p["access"] || u.ShareLinks != gb(p, "shareLinks") || u.DAV != gb(p, "dav")) {
			return false
		}
	}
	return u.Enabled == (p["action"] != "disable")
}
