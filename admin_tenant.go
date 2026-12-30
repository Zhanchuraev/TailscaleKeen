package main

import (
	"errors"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Only allow-listed metadata is decoded, including during read-before-write.
// In particular an invite URL, credential or log destination path isn't a label.
type adminMember struct {
	ID      string `json:"id"`
	Login   string `json:"loginName"`
	Type    string `json:"type"`
	Role    string `json:"role"`
	Status  string `json:"status"`
	Devices int    `json:"deviceCount"`
}

type adminAuthMeta struct {
	ID      string `json:"id"`
	Kind    string `json:"keyType"`
	Expires string `json:"expires"`
	Created string `json:"created"`
	Invalid bool   `json:"invalid"`
	Revoked string `json:"revoked"`
}

type adminTenantInvite struct {
	ID       string `json:"id"`
	Email    string `json:"email"`
	Accepted bool   `json:"accepted"`
	Multi    bool   `json:"multiUse"`
	Exit     bool   `json:"allowExitNode"`
	Role     string `json:"role"`
	Created  string `json:"created"`
}

type adminLogTarget struct {
	Destination string `json:"destinationType"`
	URL         string `json:"url"`
	User        string `json:"user,omitempty"`
	Token       string `json:"token,omitempty"`
	Compression string `json:"compressionFormat"`
	Period      int    `json:"uploadPeriodMinutes"`
}

func (a *adminAPI) tenantTools(q adminRequest) (any, error) {
	switch q.Action {
	case "memberView", "shareList", "memberInvites", "authKeys", "authDetails", "postureView", "streamView":
	default:
		if q.Expect != q.Action {
			return nil, errAdminRequest
		}
	}
	switch q.Action {
	case "streamView", "streamSet", "streamStop":
		return a.manageStream(q)
	case "memberInvites", "memberInvite", "memberCancel", "shareList", "shareInvite", "shareCancel":
		return a.manageInvites(q)
	case "authKeys", "authDetails", "authIssue", "authRevoke":
		return a.manageAuth(q)
	}
	if !adminCloudID.MatchString(q.ID) {
		return nil, errAdminRequest
	}
	if q.Action == "postureView" {
		return a.devicePosture(q.ID)
	}
	var u adminMember
	path := "/users/" + q.ID
	if e := a.call("GET", path, nil, "", &u); e != nil {
		return nil, e
	}
	if u.ID != q.ID || u.Login == "" {
		return nil, errAdminInvalid
	}
	rev := policyRevision(M{"user": u})
	if q.Action == "memberView" {
		return M{"member": u, "revision": rev}, nil
	}
	if rev != q.Revision || u.Type != "member" || u.Role == "owner" || u.Role == "" {
		return nil, errAdminConflict
	}
	var body any
	active := u.Status == "active" || u.Status == "idle"
	switch {
	case q.Action == "memberRole" && active && u.Role != q.Name && slices.Contains([]string{"member", "auditor", "admin", "it-admin", "billing-admin", "network-admin"}, q.Name):
		path += "/role"
		body = M{"role": q.Name}
	case q.Action == "memberApprove" && u.Status == "needs-approval":
		path += "/approve"
	case q.Action == "memberSuspend" && active:
		path += "/suspend"
	case q.Action == "memberRestore" && u.Status == "suspended":
		path += "/restore"
	default:
		return nil, errAdminRequest
	}
	return M{"ok": true}, a.call("POST", path, body, "", nil)
}

func (a *adminAPI) manageInvites(q adminRequest) (any, error) {
	device := strings.HasPrefix(q.Action, "share")
	path, prefix := cloudBase+"user-invites", "/user-invites/"
	if device {
		if !adminCloudID.MatchString(q.ID) {
			return nil, errAdminRequest
		}
		path, prefix = "/device/"+q.ID+"/device-invites", "/device-invites/"
	}
	// Always re-read the device-specific list. An ID from another device cannot
	// be used to cancel an invitation from the current view.
	var entries []adminTenantInvite
	if e := a.call("GET", path, nil, "", &entries); e != nil {
		return nil, e
	}
	if entries == nil || len(entries) > adminMaxRows {
		return nil, errAdminInvalid
	}
	seen := map[string]bool{}
	found := false
	for _, v := range entries {
		if !adminCloudID.MatchString(v.ID) || seen[v.ID] {
			return nil, errAdminInvalid
		}
		seen[v.ID] = true
		if v.ID == q.UserID && !v.Accepted && !v.Multi {
			found = true
		}
	}
	rev := policyRevision(M{"path": path, "entries": entries})
	if q.Action == "shareList" || q.Action == "memberInvites" {
		return M{"entries": entries, "revision": rev}, nil
	}
	if q.Revision != rev {
		return nil, errAdminConflict
	}
	if q.Action == "memberCancel" || q.Action == "shareCancel" {
		if !found {
			return nil, errAdminConflict
		}
		return M{"ok": true}, a.call("DELETE", prefix+q.UserID, nil, "", nil)
	}
	if q.Email == nil || len(*q.Email) > 254 || a.containsPolicySecret(*q.Email) {
		return nil, errAdminRequest
	}
	addr, e := mail.ParseAddress(*q.Email)
	if e != nil || addr.Address != *q.Email || addr.Name != "" {
		return nil, errAdminRequest
	}
	for _, v := range entries {
		if strings.EqualFold(v.Email, *q.Email) {
			return nil, errAdminConflict
		}
	}
	invite := M{"email": *q.Email}
	if device {
		invite["allowExitNode"] = false
		invite["multiUse"] = false
	} else {
		invite["role"] = "member"
	}
	return M{"ok": true}, a.call("POST", path, []M{invite}, "", nil)
}

var adminAuthLabel = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9 -]{0,49}$`)

// Fetch capabilities for an active auth key from this account only. The API
// can also return credentials, free text and tag names. Never proxy these.
func (a *adminAPI) authDetails(path, id string) (any, error) {
	var detail struct {
		adminAuthMeta
		Capabilities struct {
			Devices struct {
				Create *struct {
					Reusable, Ephemeral, Preauthorized *bool
					Tags                               []string
				}
			}
		}
	}
	if err := a.call("GET", path+"/"+id, nil, "", &detail); err != nil {
		return nil, err
	}
	c := detail.Capabilities.Devices.Create
	if detail.ID != id || detail.Kind != "auth" || detail.Invalid || detail.Revoked != "" || c == nil {
		return nil, errAdminConflict
	}
	return M{"id": id, "ephemeral": c.Ephemeral, "reusable": c.Reusable, "preauthorized": c.Preauthorized, "tagCount": len(c.Tags)}, nil
}

func (a *adminAPI) manageAuth(q adminRequest) (any, error) {
	path := cloudBase + "keys"
	var data struct{ Keys []adminAuthMeta }
	if e := a.call("GET", path+"?all=false", nil, "", &data); e != nil {
		return nil, e
	}
	if data.Keys == nil || len(data.Keys) > adminMaxRows {
		return nil, errAdminInvalid
	}
	seen := map[string]bool{}
	eligible := false
	var old adminAuthMeta
	replacementOK := false
	for _, key := range data.Keys {
		if !adminCloudID.MatchString(key.ID) || seen[key.ID] {
			return nil, errAdminInvalid
		}
		seen[key.ID] = true
		if key.Kind == "auth" && !key.Invalid && key.Revoked == "" {
			if key.ID == q.ID {
				eligible, old = true, key
			}
			if key.ID == q.ReplacementID && key.ID != q.ID {
				exp, e := time.Parse(time.RFC3339, key.Expires)
				replacementOK = e == nil && exp.After(time.Now())
			}
		}
	}
	rev := policyRevision(M{"keys": data.Keys})
	if q.Action == "authKeys" {
		return M{"keys": data.Keys, "revision": rev}, nil
	}
	if q.Revision != rev || q.ID != "" && !eligible {
		return nil, errAdminConflict
	}
	if q.Action == "authDetails" {
		if !eligible {
			return nil, errAdminRequest
		}
		return a.authDetails(path, q.ID)
	}
	// Bind the second confirmation to this account and old key metadata,
	// without persisting or returning the replacement secret again.
	proof := func(id string) string {
		return policyRevision(M{"purpose": "auth-replacement", "session": q.policyCtx.session, "token": a.token, "old": old, "new": id})
	}
	if q.Action == "authRevoke" {
		if (q.ReplacementID != "" || q.RotationProof != "") && (!replacementOK || q.RotationProof != proof(q.ReplacementID)) {
			return nil, errAdminConflict
		}
		if !eligible {
			return nil, errAdminRequest
		}
		return M{"ok": true}, a.call("DELETE", path+"/"+q.ID, nil, "", nil)
	}
	// Rotation is intentionally non-destructive. Never clone the old key's
	// privileges or revoke it before the replacement is safely in use.
	if q.Days < 1 || q.Days > 90 {
		return nil, errAdminRequest
	}
	label := "TailscaleKeen"
	if q.Name != "" {
		if !adminAuthLabel.MatchString(q.Name) || strings.Contains(strings.ToLower(q.Name), "tskey-") || strings.Contains(strings.ToLower(q.Name), "hskey-") {
			return nil, errAdminRequest
		}
		label = q.Name
	}
	body := M{"keyType": "auth", "description": label, "expirySeconds": 86400 * q.Days,
		"capabilities": M{"devices": M{"create": M{"ephemeral": q.Ephemeral, "reusable": false, "preauthorized": false}}}}
	var issued struct{ ID, Key string }
	if e := a.call("POST", path, body, "", &issued); e != nil {
		return nil, e
	}
	if !adminCloudID.MatchString(issued.ID) || seen[issued.ID] || !strings.HasPrefix(issued.Key, "tskey-auth-") || !validAdminToken(issued.Key) {
		return nil, errAdminUnknown
	}
	result := M{"id": issued.ID, "issued": issued.Key}
	if eligible {
		result["rotationProof"] = proof(issued.ID)
	}
	return result, nil
}

func (a *adminAPI) devicePosture(id string) (any, error) {
	var data struct {
		Attributes M
		Expiries   map[string]string
	}
	if e := a.call("GET", "/device/"+id+"/attributes", nil, "", &data); e != nil {
		return nil, e
	}
	if data.Attributes == nil || len(data.Attributes) > 512 {
		return nil, errAdminInvalid
	}
	rows := []M{}
	for k, v := range data.Attributes {
		switch val := v.(type) {
		case bool, float64:
		case string:
			if len(val) > 512 || strings.Contains(val, "tskey-") || strings.Contains(val, "hskey-") {
				return nil, errAdminInvalid
			}
		default:
			return nil, errAdminInvalid
		}
		if len(k) > 256 {
			return nil, errAdminInvalid
		}
		expired := false
		if when := data.Expiries[k]; when != "" {
			end, e := time.Parse(time.RFC3339, when)
			if e != nil {
				return nil, errAdminInvalid
			}
			expired = !end.After(time.Now())
		}
		rows = append(rows, M{"attribute": k, "value": v, "expires": data.Expiries[k], "expired": expired})
	}
	return M{"rows": rows}, nil
}

func (a *adminAPI) manageStream(q adminRequest) (any, error) {
	if q.Name != "network" && q.Name != "configuration" {
		return nil, errAdminRequest
	}
	path := cloudBase + "logging/" + q.Name + "/stream"
	var cfg struct {
		DestinationType, URL, User, CompressionFormat, S3Bucket, S3Region, S3KeyPrefix string
		UploadPeriodMinutes                                                            int
	}
	e := a.call("GET", path, nil, "", &cfg)
	if e != nil && !errors.Is(e, errAdminNotFound) {
		return nil, e
	}
	host := ""
	if cfg.URL != "" {
		u, err := url.Parse(cfg.URL)
		if err != nil || u.Host == "" {
			return nil, errAdminInvalid
		}
		host = u.Host
	}
	if cfg.DestinationType == "" && (cfg.URL != "" || cfg.S3Bucket != "") {
		return nil, errAdminInvalid
	}
	missing := errors.Is(e, errAdminNotFound)
	rev := policyRevision(M{"stream": cfg, "type": q.Name, "missing": missing})
	if q.Action == "streamView" {
		return M{"revision": rev, "unconfirmed": missing, "destination": cfg.DestinationType, "host": host, "period": cfg.UploadPeriodMinutes, "compression": cfg.CompressionFormat}, nil
	}
	if q.Revision != rev {
		return nil, errAdminConflict
	}
	allowed := []string{"elastic", "splunk", "panther", "cribl", "crowdstrike", "datadog", "axiom"}
	if cfg.DestinationType != "" && !slices.Contains(allowed, cfg.DestinationType) {
		return nil, errAdminRequest
	}
	if q.Action == "streamStop" {
		if cfg.DestinationType == "" {
			return nil, errAdminConflict
		}
		return M{"ok": true}, a.call("DELETE", path, nil, "", nil)
	}
	d := q.Stream
	if d == nil || !slices.Contains(allowed, d.Destination) || !slices.Contains([]string{"none", "gzip", "zstd"}, d.Compression) || d.Period < 0 || d.Period > 1440 || len(d.User) > 256 || len(d.URL) > 2048 || !validAdminToken(d.Token) {
		return nil, errAdminRequest
	}
	for _, v := range []string{d.User, d.URL, d.Token} {
		if a.containsPolicySecret(v) || strings.Contains(v, "tskey-") || strings.Contains(v, "hskey-") || strings.ContainsAny(v, "\r\n\x00") {
			return nil, errAdminRequest
		}
	}
	u, e := url.Parse(d.URL)
	if e != nil || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.ForceQuery || u.Scheme != "https" || a.containsPolicySecret(u.Path) {
		return nil, errAdminRequest
	}
	if _, e = adminOrigin("headscale", u.Scheme+"://"+u.Host); e != nil {
		return nil, errAdminRequest
	}
	return M{"ok": true}, a.call("PUT", path, d, "", nil)
}
