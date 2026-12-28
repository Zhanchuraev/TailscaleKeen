package main

import (
	"bytes"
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
	if action != "check" && action != "launch" || action == "check" && len(p) != 4 || action == "launch" && (len(p) != 6 || p["confirm"] != true) {
		return nil, bad
	}
	base, e := adminOrigin("headscale", gs(p, "base"))
	key := gs(p, "password")
	var plan deployment.Plan
	d := json.NewDecoder(bytes.NewReader(jsonBytes(p["plan"])))
	d.DisallowUnknownFields()
	if e != nil || d.Decode(&plan) != nil || !plan.Valid() || len(key) < 32 || len(key) > 128 || strings.ContainsAny(key, "\r\n") || action == "launch" && gs(p, "digest") != plan.Digest() {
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
	req, e := http.NewRequestWithContext(r.Context(), "POST", base+"/tsk-deploy", bytes.NewReader(jsonBytes(M{"action": action, "plan": plan, "digest": plan.Digest()})))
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
	var reply struct{ State, Digest string }
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1024)).Decode(&reply) != nil || reply.Digest != plan.Digest() {
		return nil, failed
	}
	switch reply.State {
	case "ready", "healthy", "occupied", "docker", "write", "prepare", "config", "stopped", "inspect":
		return M{"state": reply.State, "digest": reply.Digest}, nil
	}
	return nil, failed
}
