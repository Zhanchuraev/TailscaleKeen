package main

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

// Extra permissions never follow from a network role. omitzero on the grant
// keeps a legacy access file and its revision unchanged until explicitly edited.
type fleetExtras struct {
	Requests    bool `json:"requests,omitempty"`
	LinkOptions bool `json:"linkOptions,omitempty"`
	Funnel      bool `json:"funnel,omitempty"`
	Replicas    bool `json:"replicas,omitempty"`
	Packages    bool `json:"packages,omitempty"`
	ActivePath  bool `json:"activePath,omitempty"`
	Topology    bool `json:"topology,omitempty"`
	Probe       bool `json:"probe,omitempty"`
	Files       bool `json:"files,omitempty"`
	Publish     bool `json:"publish,omitempty"`
	Services    bool `json:"services,omitempty"`
}
type fleetExtrasKey struct{}
type fleetTopologyKey struct{}
type fleetActivePathKey struct{}
type fleetPublicationKey struct{}

func fleetExtraOwnerOnly(kind string) bool {
	switch kind {
	case "packages", "file-requests", "link-options", "funnel", "replicas":
		return true
	}
	return false
}
func (x fleetExtras) hasPublicationRights() bool {
	return x.Requests || x.LinkOptions || x.Funnel || x.Replicas
}
func (x fleetExtras) addsOwnerRights(old fleetExtras) bool {
	return x.Packages && !old.Packages || x.Requests && !old.Requests || x.LinkOptions && !old.LinkOptions || x.Funnel && !old.Funnel || x.Replicas && !old.Replicas
}

type fleetFilesSource struct{}

func fleetExtraLogName(name string) bool {
	if recoveryLogName(name) {
		return true
	}
	switch name {
	case "fleet_wake", "fleet_install", "fleet_usb_mkdir", "fleet_usb_move", "fleet_usb_prepare", "fleet_usb_send", "fleet_usb_copy", "fleet_usb_stop", "fleet_usb_skip", "fleet_usb_first",
		"fleet_request_change", "fleet_link_options", "fleet_replica_change", "fleet_funnel_change", "fleet_link_create", "fleet_link_access", "fleet_link_revoke", "fleet_service_apply", "fleet_change_failed":
		return true
	}
	return false
}

var fleetLocalExtras = fleetExtras{Probe: true, Files: true, Publish: true, Services: true}

func (x fleetExtras) valid() bool {
	return (!x.ActivePath || x.Topology) && (!x.Publish || x.Files) && (!x.Funnel || x.Services) && (!(x.Requests || x.LinkOptions || x.Replicas) || x.Publish)
}
func (x fleetExtras) covers(next fleetExtras) bool {
	if next.addsOwnerRights(x) {
		return false
	}
	return (!next.ActivePath || x.ActivePath) && (!next.Topology || x.Topology) && (!next.Probe || x.Probe) && (!next.Files || x.Files) && (!next.Publish || x.Publish) && (!next.Services || x.Services)
}
func (x fleetExtras) label() string {
	var names []string
	if x.Packages {
		names = append(names, "Обновление утилит Entware")
	}
	if x.Files {
		names = append(names, "USB и Taildrop")
	}
	if x.Publish {
		names = append(names, "Публичные ссылки")
	}
	if x.Requests {
		names = append(names, "Запросы файлов")
	}
	if x.LinkOptions {
		names = append(names, "Параметры публичных ссылок")
	}
	if x.Replicas {
		names = append(names, "Копии на VPS")
	}
	if x.Funnel {
		names = append(names, "Публичный доступ Funnel")
	}
	if x.Services {
		names = append(names, "Порты и сервисы")
	}
	if x.Probe {
		names = append(names, "Проверка сайтов")
	}
	if x.Topology {
		names = append(names, "Связи на карте")
	}
	if x.ActivePath {
		names = append(names, "Проверка связи с узлами")
	}
	if len(names) == 0 {
		return ""
	}
	return " + " + strings.Join(names, ", ")
}
func (c fleetAccess) extras(id string) fleetExtras {
	for _, g := range c.Grants {
		if g.ID == id {
			return g.Extras
		}
	}
	return fleetExtras{}
}
func (x fleetExtras) allows(kind, role string) bool {
	if !fleetRole(role) || !x.valid() {
		return false
	}
	switch kind {
	case "file-requests":
		return role == "admin" && x.Requests
	case "link-options":
		return role == "admin" && x.LinkOptions
	case "replicas":
		return role == "admin" && x.Replicas
	case "funnel":
		return role == "admin" && x.Funnel
	case "packages":
		return role == "admin" && x.Packages
	case "topology":
		return role == "admin" && x.Topology
	case "files":
		return x.Files
	case "probe":
		return role == "admin" && x.Probe
	case "services":
		return x.Services
	case "journal", "route-sync":
		return role == "admin"
	}
	return false
}

type fleetExtraCommand struct {
	Kind   string `json:"kind"`
	Params M      `json:"params"`
}
type fleetExtraResult struct {
	Data  json.RawMessage `json:"data,omitempty"`
	Error string          `json:"error,omitempty"`
}

func (v fleetExtraResult) valid() bool {
	switch v.Error {
	case "denied", "stale", "busy", "failed":
		return len(v.Data) == 0
	case "":
		return len(v.Data) > 1 && len(v.Data) <= 310<<10 && v.Data[0] == '{' && json.Valid(v.Data)
	}
	return false
}
func (c fleetExtraCommand) timeout() time.Duration {
	switch c.Kind {
	case "journal", "route-sync", "probe", "topology":
		return 12 * time.Second
	case "services", "funnel":
		return 70 * time.Second
	default:
		return 100 * time.Second
	}
}
func (c fleetExtraCommand) valid() bool {
	if len(c.Params) > 32 || gs(c.Params, "action") == "" || len(jsonBytes(c.Params)) > 60<<10 {
		return false
	}
	switch c.Kind {
	case "packages":
		return hubPackageRequest(c.Params)
	case "topology":
		return len(c.Params) == 1 && (c.Params["action"] == "paths" || c.Params["action"] == "history" || c.Params["action"] == "history-v2") || c.measuresPath()
	case "probe":
		host := gs(c.Params, "host")
		return len(c.Params) == 2 && (gs(c.Params, "action") == "head" || gs(c.Params, "action") == "sample") && host != "" && len(host) <= 253 && siteDomain(host) == host && proxyWebName(host) == host
	case "files", "services", "route-sync", "file-requests", "link-options", "replicas", "funnel":
		return true // Dedicated dispatchers enforce per-action schemas.
	case "journal":
		return len(c.Params) == 1 && gs(c.Params, "action") == "recent"
	}
	return false
}

// Both local and remote calls run with the selected profile pinned. The
// receiving panel checks the caller and its on-disk grant inside answerFleet.
// Never forward an error string, cookie, command output or arbitrary endpoint.
func (s *Service) runFleetExtra(ctx context.Context, snap M, source string, c fleetExtraCommand, rights fleetExtras) *fleetExtraResult {
	failure := &fleetExtraResult{Error: "failed"}
	if !c.valid() || ctx.Err() != nil || s.updateActive() {
		return failure
	}
	var data any
	var err error
	switch c.Kind {
	case "file-requests", "link-options", "replicas", "funnel":
		if !rights.allows(c.Kind, "admin") || !serviceScopeRE.MatchString(lanPeerRealm(snap)) || !lanPeerID.MatchString(source) {
			return &fleetExtraResult{Error: "denied"}
		}
		owner := [2]string{lanPeerRealm(snap), source}
		switch c.Kind {
		case "file-requests":
			data, err = fleetLinkRows(ctx, c.Params, usbDisks, s.publicLinks, true)
		case "link-options":
			data, err = fleetLinkOptions(ctx, c.Params, s.publicLinks)
		case "replicas":
			data, err = s.fleetReplicaAction(ctx, owner, c.Params)
		case "funnel":
			data, err = s.fleetFunnel(ctx, owner, snap, c.Params)
		}
	case "packages":
		if !rights.Packages {
			return &fleetExtraResult{Error: "denied"}
		}
		data, err = s.hubPackages(ctx, c.Params)
	case "topology":
		if !rights.Topology {
			return &fleetExtraResult{Error: "denied"}
		}
		if c.Params["action"] == "history" || c.Params["action"] == "history-v2" {
			data = s.pathHistoryWithRecovery(snap, source, time.Now().Unix(), c.Params["action"] == "history-v2")
			break
		}
		if c.measuresPath() {
			if !rights.ActivePath {
				return &fleetExtraResult{Error: "denied"}
			}
			target := gs(c.Params, "target")
			origin := c.routePath() && target == idOf(gm(snap, "self"))
			addr := catalogPeer(snap, target)
			if !addr.IsValid() && !origin {
				return &fleetExtraResult{Error: "stale"}
			}
			if !s.topologyGate.take(time.Now()) {
				return &fleetExtraResult{Error: "busy"}
			}
			lookup := ""
			if c.routePath() {
				lookup = routeLookupEvidence(ctx, snap, source, target, gs(c.Params, "prefix"), s.tun, choiceExec)
				if origin {
					data = routeEvidence{Path: lookup, Ping: topologyPing{State: "unknown"}}
					break
				}
			}
			socket, e := awgSocket(idOf(gm(snap, "self")))
			if e != nil {
				return failure
			}
			ping := topologyMeasure(probePeerSocket(ctx, socket, addr.String(), 4*time.Second))
			if c.routePath() {
				data = routeEvidence{Path: lookup, Ping: ping}
			} else {
				data = ping
			}
		} else {
			data = topologySnapshot(snap, source)
		}
	case "files":
		if !rights.Files {
			return &fleetExtraResult{Error: "denied"}
		}
		ctx = context.WithValue(ctx, fleetFilesSource{}, [2]string{lanPeerRealm(snap), source})
		data, err = s.fleetFilesAction(ctx, c.Params, rights.Publish)
	case "services":
		if !rights.Services {
			return &fleetExtraResult{Error: "denied"}
		}
		data, err = s.fleetServicesAction(context.WithValue(ctx, fleetServicesSource{}, [2]string{lanPeerRealm(snap), source}), c.Params)
	case "probe":
		if !rights.Probe {
			return &fleetExtraResult{Error: "denied"}
		}
		if gs(c.Params, "action") == "sample" {
			// A HEAD grant never opts a panel into downloading traffic.
			opts, e := s.toolSettings(lanPeerRealm(snap))
			if e != nil || !opts.AllowSample {
				return &fleetExtraResult{Error: "denied"}
			}
			if !s.tools.sampleGate.take(time.Now()) {
				return &fleetExtraResult{Error: "busy"}
			}
			data = sampleWebsite(ctx, gs(c.Params, "host"))
		} else {
			data = diagnoseSite(ctx, gs(c.Params, "host"), snap, s.tun)
		}
	case "route-sync":
		data, err = s.acceptRouteExchange(snap, source, c.Params)
	case "journal":
		realm := monitorRealm(snap)
		_, alerts, events := s.fleetMonitoring(realm)
		data = M{"logs": s.fleetJournalRows(realm, true), "alerts": alerts, "events": events}
	}
	// Record only a fixed event name and profile. Never record the submitted
	// file name, link, password, revision, or the service parameters.
	if c.Params["confirm"] == true {
		event := map[string]string{
			"files/mkdir": "fleet_usb_mkdir", "files/move": "fleet_usb_move", "files/prepare": "fleet_usb_prepare",
			"files/send": "fleet_usb_send", "files/create": "fleet_link_create", "files/revoke": "fleet_link_revoke",
			"files/usb-copy": "fleet_usb_copy", "files/usb-copy-batch": "fleet_usb_copy",
			"files/usb-copy-stop": "fleet_usb_stop", "files/usb-copy-skip": "fleet_usb_skip", "files/usb-copy-first": "fleet_usb_first",
			"files/access":   "fleet_link_access",
			"services/apply": "fleet_service_apply",
		}[c.Kind+"/"+gs(c.Params, "action")]
		switch c.Kind {
		case "file-requests":
			event = "fleet_request_change"
		case "link-options":
			event = "fleet_link_options"
		case "replicas":
			event = "fleet_replica_change"
		case "funnel":
			event = "fleet_funnel_change"
		}
		if event != "" {
			if err != nil {
				event = "fleet_change_failed"
			}
			s.event(event, M{"realm": monitorRealm(snap)})
		}
	}
	if err != nil {
		switch err.Error() {
		case fleetDenied:
			failure.Error = "denied"
		case fleetStale:
			failure.Error = "stale"
		case fleetBusy:
			failure.Error = "busy"
		}
		return failure
	}
	out := &fleetExtraResult{Data: jsonBytes(data)}
	if !out.valid() {
		return failure
	}
	return out
}

func (s *Service) fleetExtraView(ctx context.Context, p M) (any, error) {
	id := gs(p, "source")
	cmd := fleetExtraCommand{Kind: gs(p, "kind"), Params: gm(p, "params")}
	if len(p) != 4 || !cmd.valid() || !lanPeerID.MatchString(id) {
		return nil, E(fleetStale, 409)
	}
	if !s.profileGate.TryRLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.profileGate.RUnlock()
	snap, err := s.ts.snapshot(cmd.Kind != "probe")
	if err != nil || !s.catalogOnline(snap) || !lanServiceReady(snap) || gs(p, "realm") != lanPeerRealm(snap) {
		return nil, E(fleetStale, 409)
	}
	ctx, cancel := context.WithTimeout(ctx, cmd.timeout()+3*time.Second)
	defer cancel()
	var out *fleetExtraResult
	self := idOf(gm(snap, "self"))
	target := gs(cmd.Params, "target")
	if cmd.routePath() && !routePeerAdvertises(snap, target, gs(cmd.Params, "prefix")) {
		return nil, E(fleetStale, 409)
	}
	if cmd.activePath() && (target == id || (target != self && !catalogPeer(snap, target).IsValid())) {
		return nil, E(fleetStale, 409)
	}
	if id == self {
		rights := fleetLocalExtras
		if cmd.measuresPath() {
			rights.Topology, rights.ActivePath = true, true
		}
		rights.Packages = true
		rights.Requests, rights.LinkOptions, rights.Replicas, rights.Funnel = true, true, true, true
		out = s.runFleetExtra(ctx, snap, id, cmd, rights)
	} else {
		addr := catalogPeer(snap, id)
		if !addr.IsValid() {
			return nil, E(fleetStale, 409)
		}
		q := fleetRequestFor(snap, id, "extra", "")
		q.Extra = &cmd
		reply, err := fleetHTTP(ctx, snap, s.tun, addr, fleetPort, q)
		if err != nil {
			return nil, E(fleetControlUnknown, 502)
		}
		if reply.Status == "locked" || reply.Result == nil || (cmd.Kind == "topology" || fleetExtraOwnerOnly(cmd.Kind)) && reply.Role != "admin" {
			return nil, E(fleetDenied, 403)
		}
		out = reply.Result
	}
	after, err := s.ts.snapshot(true)
	if err != nil || ctx.Err() != nil || !s.catalogOnline(after) || !lanServiceReady(after) || lanPeerRealm(after) != lanPeerRealm(snap) || idOf(gm(after, "self")) != self || id != self && catalogPeer(after, id) != catalogPeer(snap, id) {
		return nil, E(fleetControlUnknown, 409)
	}
	switch out.Error {
	case "":
		if cmd.Kind == "topology" {
			if cmd.Params["action"] == "history" || cmd.Params["action"] == "history-v2" {
				return decodePathHistory(out.Data, after, id, time.Now().Unix())
			}
			if cmd.measuresPath() {
				if target != self && catalogPeer(snap, target) != catalogPeer(after, target) {
					return nil, E(fleetStale, 409)
				}
				if cmd.routePath() {
					return decodeRouteEvidence(out.Data, after, id, target, gs(cmd.Params, "prefix"))
				}
				return topologyMeasurement(out.Data, after, id, target)
			}
			return decodeTopology(out.Data, after, id)
		}
		return out.Data, nil
	case "denied":
		return nil, E(fleetDenied, 403)
	case "busy":
		return nil, E(fleetBusy, 409)
	case "stale":
		return nil, E(fleetStale, 409)
	default:
		return nil, E(fleetControlUnknown, 409)
	}
}
