package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// The cloud validation endpoint also accepts arrays of tests for the active
// policy. Only submit draft policy objects; syntax and tests belong to Tailscale.
func cloudObject(s string) bool {
	for {
		s = strings.TrimSpace(s)
		switch {
		case strings.HasPrefix(s, "//"):
			_, s, _ = strings.Cut(s, "\n")
		case strings.HasPrefix(s, "/*"):
			_, s, _ = strings.Cut(s[2:], "*/")
		default:
			return strings.HasPrefix(s, "{") && utf8.ValidString(s)
		}
	}
}

var cloudETagRE = regexp.MustCompile(`^"[a-zA-Z0-9._:-]{1,160}"$`)
var errCloudPermissions = errors.New("У токена недостаточно прав для этой операции.")

const cloudBase = "/tailnet/-/"

func (a *adminAPI) cloudPolicy(text, rev string, validate bool) (doc adminPolicyDocument, issues []M, err error) {
	path, method := cloudBase+"acl", http.MethodGet
	writing := text != "" && !validate
	if text != "" {
		if !cloudETagRE.MatchString(a.aclETag) || policyRevision(M{"etag": a.aclETag})[:32] != rev || !cloudObject(text) {
			return doc, nil, errPolicyMismatch
		}
		method = http.MethodPost
		if validate {
			path += "/validate"
		}
	}
	req, err := http.NewRequestWithContext(a.ctx, method, a.base+path, strings.NewReader(text))
	if err != nil {
		return doc, nil, errAdminRequest
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	req.Header.Set("Accept", "application/hujson")
	if validate {
		req.Header.Set("Accept", "application/json")
	}
	if text != "" {
		req.Header.Set("Content-Type", "application/hujson")
	}
	if writing {
		req.Header.Set("If-Match", a.aclETag)
	}
	resp, err := a.do(req)
	if err != nil {
		if writing {
			return doc, nil, errPolicyUnknown
		}
		return doc, nil, errAdminInvalid
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
	case 409, 412:
		return doc, nil, errPolicyMismatch
	case 401, 403:
		return doc, nil, errCloudPermissions
	case 400, 422:
		if validate {
			return doc, []M{{"message": "Tailscale · HuJSON / ACL / tests"}}, nil
		}
		return doc, nil, errPolicyCheck
	default:
		if writing {
			return doc, nil, errPolicyUnknown
		}
		return doc, nil, errAdminInvalid
	}
	raw, e := io.ReadAll(io.LimitReader(resp.Body, adminPolicyLimit+1))
	if e != nil || len(raw) > adminPolicyLimit || a.containsPolicySecret(string(raw)) {
		if writing {
			return doc, nil, errPolicyUnknown
		}
		return doc, nil, errAdminInvalid
	}
	doc.Mode = "database" // writable provider, same guarded editor and encrypted undo
	if validate {
		body := bytes.TrimSpace(raw)
		if len(body) == 0 {
			return doc, nil, nil
		}
		var result map[string]json.RawMessage
		if json.Unmarshal(body, &result) != nil || result == nil {
			return doc, nil, errAdminInvalid
		}
		if len(result) == 0 {
			return doc, nil, nil
		}
		var message string
		if json.Unmarshal(result["message"], &message) != nil || message == "" || len(message) > 512 || a.containsPolicySecret(message) {
			message = "Tailscale · HuJSON / ACL / tests"
		}
		return doc, []M{{"message": message}}, nil
	}
	if writing {
		// Not all POST responses provide a fresh ETag. The caller must GET
		// again and compare both the document and its revision before success.
		return doc, nil, nil
	}
	value := string(raw)
	tag := resp.Header.Get("ETag")
	if !cloudETagRE.MatchString(tag) || !cloudObject(value) || strings.ContainsRune(value, 0) {
		return doc, nil, errAdminInvalid
	}
	a.aclETag = tag
	doc.Policy = &value
	doc.Revision = policyRevision(M{"etag": tag})[:32]
	return doc, nil, nil
}

type cloudHook struct {
	ID      string   `json:"endpointId"`
	URL     string   `json:"endpointUrl"`
	Events  []string `json:"subscriptions"`
	Changed string   `json:"lastModified"`
}

var cloudEvents = []string{"nodeCreated", "nodeNeedsApproval", "nodeApproved", "nodeKeyExpiringInOneDay", "nodeKeyExpired", "nodeDeleted", "nodeSigned", "nodeNeedsSignature", "policyUpdate", "userCreated", "userNeedsApproval", "userSuspended", "userRestored", "userDeleted", "userApproved", "userRoleUpdated", "subnetIPForwardingNotEnabled", "exitNodeIPForwardingNotEnabled"}

func (h cloudHook) summary() (M, error) {
	u, e := url.Parse(h.URL)
	if e != nil || u.Host == "" || !adminCloudID.MatchString(h.ID) || len(h.Events) > 64 {
		return nil, errAdminInvalid
	}
	return M{"id": h.ID, "host": u.Host, "events": h.Events, "changed": h.Changed, "revision": policyRevision(M{"hook": h})[:32]}, nil
}

func (a *adminAPI) cloudTools(q adminRequest) (any, error) {
	switch q.Action {
	case "cloudAudit", "cloudTraffic":
		return a.cloudLog(q)
	case "cloudStatus":
		if q.Name != "configuration" && q.Name != "network" {
			return nil, errAdminRequest
		}
		var output struct {
			Last    string `json:"lastActivity"`
			Entries int64  `json:"numEntriesSent"`
			Size    int64  `json:"numBytesSent"`
			Failed  int64  `json:"numFailedRequests"`
			Total   int64  `json:"numTotalRequests"`
		}
		if e := a.call("GET", cloudBase+"logging/"+q.Name+"/stream/status", nil, "", &output); e != nil {
			return nil, e
		}
		return output, nil
	case "cloudHooks":
		var out struct{ Webhooks []cloudHook }
		if e := a.call("GET", cloudBase+"webhooks", nil, "", &out); e != nil {
			return nil, e
		}
		rows := []M{}
		if len(out.Webhooks) > 256 {
			return nil, errAdminSize
		}
		for _, h := range out.Webhooks {
			row, e := h.summary()
			if e != nil {
				return nil, e
			}
			rows = append(rows, row)
		}
		return M{"hooks": rows, "events": cloudEvents}, nil
	}
	if q.Expect != q.Action {
		return nil, errAdminRequest
	}
	if q.Action == "cloudCreate" || q.Action == "cloudUpdate" {
		if len(q.Events) == 0 || len(q.Events) > len(cloudEvents) {
			return nil, errAdminRequest
		}
		for i, name := range q.Events {
			if !slices.Contains(cloudEvents, name) || slices.Contains(q.Events[:i], name) {
				return nil, errAdminRequest
			}
		}
	}
	if q.Action == "cloudCreate" {
		u, e := url.Parse(q.Endpoint)
		if e != nil || len(q.Endpoint) > 2048 || a.containsPolicySecret(q.Endpoint) || u.User != nil || u.Fragment != "" {
			return nil, errAdminRequest
		}
		if _, e = adminOrigin("headscale", u.Scheme+"://"+u.Host); e != nil {
			return nil, errAdminRequest
		}
		var out struct {
			cloudHook
			Secret string `json:"secret"`
		}
		if e = a.call("POST", cloudBase+"webhooks", M{"endpointUrl": q.Endpoint, "subscriptions": q.Events}, "", &out); e != nil {
			return nil, e
		}
		if !adminCloudID.MatchString(out.ID) || len(out.Secret) > 4096 {
			return nil, errAdminUnknown
		}
		// The signing secret is only available to the owner at creation time.
		return M{"ok": true, "id": out.ID, "signing": out.Secret}, nil
	}
	if !adminCloudID.MatchString(q.ID) || !adminPolicyRevision.MatchString(q.Revision) {
		return nil, errAdminRequest
	}
	path := "/webhooks/" + q.ID
	var before cloudHook
	if e := a.call("GET", path, nil, "", &before); e != nil {
		return nil, e
	}
	summary, e := before.summary()
	if e != nil || before.ID != q.ID || gs(summary, "revision") != q.Revision {
		return nil, errAdminConflict
	}
	switch q.Action {
	case "cloudUpdate":
		e = a.call("PATCH", path, M{"subscriptions": q.Events}, "", nil)
	case "cloudDelete":
		e = a.call("DELETE", path, nil, "", nil)
	case "cloudTest":
		e = a.call("POST", path+"/test", nil, "", nil)
	default:
		return nil, errAdminRequest
	}
	if e != nil {
		return nil, e
	}
	return M{"ok": true}, nil
}

type cloudAuditEntry struct {
	EventTime, Origin, Action string
	Actor                     struct{ LoginName, DisplayName, ID string }
	Target                    struct{ Type, ID string }
}
type cloudFlow struct {
	Src, Dst         string
	Proto            string
	TxBytes, RxBytes int64
}
type cloudFlowEntry struct {
	Start, End, NodeID                                          string
	VirtualTraffic, SubnetTraffic, ExitTraffic, PhysicalTraffic []cloudFlow
}

func (a *adminAPI) cloudLog(q adminRequest) (any, error) {
	if q.Minutes != 5 && q.Minutes != 60 && q.Minutes != 1440 {
		return nil, errAdminRequest
	}
	end := time.Now().UTC().Truncate(time.Second)
	start := end.Add(-time.Duration(q.Minutes) * time.Minute)
	search := "?" + url.Values{"start": {start.Format(time.RFC3339)}, "end": {end.Format(time.RFC3339)}}.Encode()
	const maxRows = 250
	rows := []M{}
	truncated := false
	if q.Action == "cloudAudit" {
		var data struct{ Logs []cloudAuditEntry }
		if e := a.call("GET", cloudBase+"logging/configuration"+search, nil, "", &data); e != nil {
			return nil, e
		}
		for i := len(data.Logs) - 1; i >= 0; i-- {
			if len(rows) >= maxRows {
				truncated = true
				break
			}
			x := data.Logs[i]
			rows = append(rows, M{"time": x.EventTime, "actor": firstNonEmptyCloud(x.Actor.LoginName, x.Actor.DisplayName, x.Actor.ID), "action": x.Action, "target": strings.TrimSpace(x.Target.Type + " " + x.Target.ID), "origin": x.Origin})
		}
	} else {
		var data struct{ Logs []cloudFlowEntry }
		if e := a.call("GET", cloudBase+"logging/network"+search, nil, "", &data); e != nil {
			return nil, e
		}
	outer:
		for i := len(data.Logs) - 1; i >= 0; i-- {
			x := data.Logs[i]
			for j, flows := range [][]cloudFlow{x.VirtualTraffic, x.SubnetTraffic, x.ExitTraffic, x.PhysicalTraffic} {
				for _, f := range flows {
					if len(rows) >= maxRows {
						truncated = true
						break outer
					}
					rows = append(rows, M{"time": x.Start, "node": x.NodeID, "type": []string{"Tailscale", "LAN", "Exit Node", "WAN"}[j], "proto": f.Proto, "src": f.Src, "dst": f.Dst, "rx": f.RxBytes, "tx": f.TxBytes})
				}
			}
		}
	}
	return M{"rows": rows, "truncated": truncated}, nil
}
func firstNonEmptyCloud(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
