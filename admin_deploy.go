package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"tailscalekeen/internal/deployment"
	"time"
)

func deployHeadscale(r *http.Request, p M) (M, error) {
	bad, failed := E(fleetNetInvalid), E(storeUnavailable, 502)
	if !adminAllowedRequest(r) || r.URL.RawQuery != "" {
		return nil, E(fleetDenied, 403)
	}
	action := gs(p, "action")
	if action != "check" && action != "launch" && !deployment.Lifecycle(action) ||
		action == "check" && len(p) != 4 || action == "launch" && len(p) != 6 ||
		action != "check" && p["confirm"] != true ||
		deployment.Lifecycle(action) && (len(p) != 7 || !deployment.ValidRevision(gs(p, "revision"))) {
		return nil, bad
	}
	base, e := adminOrigin("headscale", gs(p, "base"))
	key := gs(p, "password")
	var plan deployment.Plan
	d := json.NewDecoder(bytes.NewReader(jsonBytes(p["plan"])))
	d.DisallowUnknownFields()
	if e != nil || d.Decode(&plan) != nil || !plan.Valid() || len(key) < 32 || len(key) > 128 || strings.ContainsAny(key, "\r\n") || action != "check" && gs(p, "digest") != plan.Digest() {
		return nil, bad
	}
	c, e := adminClient(r.Context(), base, net.DefaultResolver.LookupNetIP)
	if e != nil {
		return nil, failed
	}
	defer c.CloseIdleConnections()
	c.Timeout = 5 * time.Minute
	if tr, ok := c.Transport.(*http.Transport); ok {
		tr.ResponseHeaderTimeout = c.Timeout
	}
	request := M{"action": action, "plan": plan, "digest": plan.Digest()}
	if deployment.Lifecycle(action) {
		request["revision"] = gs(p, "revision")
	}
	req, e := http.NewRequestWithContext(r.Context(), "POST", base+"/tsk-deploy", bytes.NewReader(jsonBytes(request)))
	if e != nil {
		return nil, bad
	}
	req.SetBasicAuth("deploy", key)
	req.Header.Set("Content-Type", "application/json")
	res, e := c.Do(req)
	if e != nil {
		return nil, failed
	}
	defer res.Body.Close()
	var reply struct{ State, Digest, Revision, Proxy string }
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1024)).Decode(&reply) != nil || reply.Digest != plan.Digest() {
		return nil, failed
	}
	switch reply.State {
	case "online", "offline", "pending":
		if !deployment.ValidRevision(reply.Revision) || reply.Proxy != "manual" && reply.Proxy != "off" && reply.Proxy != "on" {
			return nil, failed
		}
		out := M{"state": reply.State, "digest": reply.Digest, "revision": reply.Revision, "proxy": reply.Proxy}
		if reply.State == "online" && reply.Proxy == "on" {
			out["verified"] = deploymentHTTPS(r.Context(), plan)
		}
		return out, nil
	case "ready", "healthy", "occupied", "docker", "write", "prepare", "config", "stopped", "inspect", "changed", "proxy-error":
		return M{"state": reply.State, "digest": reply.Digest}, nil
	}
	return nil, failed
}

// Probe from the panel's network independently, without a deployment credential
// or controller token. Issuance is asynchronous; a reload is not proof of TLS.
func deploymentHTTPS(parent context.Context, plan deployment.Plan) bool {
	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()
	base, e := adminOrigin("headscale", "https://"+plan.Domain)
	if e != nil {
		return false
	}
	c, e := adminClient(ctx, base, net.DefaultResolver.LookupNetIP)
	if e != nil {
		return false
	}
	defer c.CloseIdleConnections()
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	path := "/ready"
	if plan.Version == "stable" {
		path = "/health"
	}
	req, e := http.NewRequestWithContext(ctx, "GET", base+path, nil)
	if e != nil {
		return false
	}
	res, e := c.Do(req)
	if e != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == http.StatusOK
}
