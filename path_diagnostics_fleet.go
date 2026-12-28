package main

import (
	"bytes"
	"context"
	"net/netip"
	"slices"
	"strings"
)

// An active route check can only use an advertised private prefix and
// a visible router. Only its tailnet endpoint receives a Tailscale ping.
// The LAN witness address is used in the kernel FIB lookup, never dialled.
func (c fleetExtraCommand) routePath() bool {
	return c.Kind == "topology" && len(c.Params) == 3 && c.Params["action"] == "route" && lanPeerID.MatchString(gs(c.Params, "target")) && fleetNetPrivate(gs(c.Params, "prefix"))
}
func (c fleetExtraCommand) measuresPath() bool { return c.activePath() || c.routePath() }

type routeEvidence struct {
	Path string       `json:"path"`
	Ping topologyPing `json:"ping"`
}

func routeWitness(prefix string) netip.Addr {
	p, err := netip.ParsePrefix(prefix)
	if err != nil || !fleetNetPrivate(prefix) {
		return netip.Addr{}
	}
	if p.Bits() == p.Addr().BitLen() {
		return p.Addr()
	}
	return p.Addr().Next()
}
func routePeerAdvertises(snap M, target, prefix string) bool {
	if !fleetNetPrivate(prefix) || !catalogPeer(snap, target).IsValid() {
		return false
	}
	for _, p := range nativeMaps(snap["peers"]) {
		if idOf(p) == target && gb(p, "Online") && !gb(p, "Expired") && slices.Contains(strList(p["PrimaryRoutes"]), prefix) {
			return true
		}
	}
	return false
}

func routeInbound(snap M, reader string, v6 bool) string {
	if !catalogPeer(snap, reader).IsValid() {
		return ""
	}
	for _, p := range nativeMaps(snap["peers"]) {
		if idOf(p) != reader {
			continue
		}
		for _, s := range strList(p["TailscaleIPs"]) {
			a, err := netip.ParseAddr(s)
			if err == nil && a.Is6() == v6 && (v6 && choiceTailscaleULA.Contains(a) || !v6 && a == catalogPeer(snap, reader)) {
				return a.String()
			}
		}
	}
	return ""
}

func routeLookupEvidence(ctx context.Context, snap M, reader, target, prefix, tun string, run choiceCommand) string {
	witness := routeWitness(prefix)
	if !witness.IsValid() || !netTun.MatchString(tun) {
		return "unknown"
	}
	owner := target == idOf(gm(snap, "self"))
	args := []string{"ip", choiceFamily(prefix), "route", "get", witness.String()}
	if owner {
		if !slices.Contains(strList(gm(snap, "prefs")["AdvertiseRoutes"]), prefix) {
			return "absent"
		}
		from := routeInbound(snap, reader, witness.Is6())
		if from == "" {
			return "unknown"
		}
		args = append(args, "from", from, "iif", tun)
	} else {
		if !routePeerAdvertises(snap, target, prefix) {
			return "absent"
		}
		if !gb(gm(snap, "prefs"), "RouteAll") {
			return "disabled"
		}
		requested, _ := netip.ParsePrefix(prefix)
		for _, peer := range nativeMaps(snap["peers"]) {
			if !gb(peer, "Online") || gb(peer, "Expired") {
				continue
			}
			for _, raw := range strList(peer["PrimaryRoutes"]) {
				p, e := netip.ParsePrefix(raw)
				if e == nil && p.Contains(witness) && (p.Bits() > requested.Bits() || p == requested && idOf(peer) != target) {
					return "overlap"
				}
			}
		}
	}
	text, err := run(ctx, args...)
	if err != nil {
		return "unknown"
	}
	dev := nativeWord(strings.Fields(text), "dev")
	if dev == "" {
		return "unknown"
	}
	if owner {
		if dev == tun {
			return "hairpin"
		}
		return "egress"
	}
	if dev == tun {
		return "tunnel"
	}
	return "other"
}

func decodeRouteEvidence(raw []byte, snap M, source, target, prefix string) (M, error) {
	var result routeEvidence
	bad := E(fleetControlUnknown, 502)
	if !routePeerAdvertises(snap, target, prefix) || !catalogDecode(bytes.NewReader(raw), 512, &result) {
		return nil, bad
	}
	switch result.Path {
	case "unknown", "absent":
	case "tunnel", "other", "disabled", "overlap":
		if source == target {
			return nil, bad
		}
	case "egress", "hairpin":
		if source != target {
			return nil, bad
		}
	default:
		return nil, bad
	}
	if source == target && result.Ping.State != "unknown" {
		return nil, bad
	}
	out, err := topologyMeasurement(jsonBytes(result.Ping), snap, source, target)
	if err != nil {
		return nil, err
	}
	out["prefix"] = prefix
	out["witness"] = routeWitness(prefix).String()
	out["lookup"] = result.Path
	return out, nil
}
