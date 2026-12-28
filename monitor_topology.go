package main

import (
	"bytes"
	"encoding/hex"
	"time"
)

// The authenticated peer receives pair-specific identifiers and a closed
// path vocabulary only. It can correlate IDs it already knows. Do not send
// names, IPs, relay regions, counters or capability maps.
type topologyPoint struct {
	Key   string `json:"key"`
	State string `json:"state"`
}
type topologyReport struct {
	Rows    []topologyPoint `json:"rows"`
	Partial bool            `json:"partial"`
}

func topologyKey(observer, reader, node string) string {
	return policyRevision(M{"observer": observer, "reader": reader, "node": node})[:32]
}

func topologySnapshot(snap M, reader string) topologyReport {
	v := topologyReport{Rows: []topologyPoint{}, Partial: snap["peer_list_complete"] == false}
	observer := idOf(gm(snap, "self"))
	peers, ok := snap["peers"].([]M)
	if !ok || len(peers) > monitorRoutePeerLimit || !gb(snap, "online") || gs(snap, "backend_state") != "Running" {
		v.Partial = true
		return v
	}
	seen := map[string]bool{}
	at := time.Now().Unix()
	for _, peer := range peers {
		id := idOf(peer)
		if id == reader || id == observer {
			continue
		}
		if !lanPeerID.MatchString(id) || seen[id] {
			v.Partial = true
			if seen[id] {
				v.Rows = []topologyPoint{}
				return v
			}
			continue
		}
		seen[id] = true
		state := peerState(at, peer)
		if state == "online" {
			state = monitorActivePath(peer)
			if peer["Active"] == false {
				state = "idle"
			}
		}
		v.Rows = append(v.Rows, topologyPoint{topologyKey(observer, reader, id), state})
	}
	return v
}

func decodeTopology(raw []byte, snap M, source string) (M, error) {
	var v topologyReport
	fail := E(fleetControlUnknown, 502)
	self := idOf(gm(snap, "self"))
	peers, ok := snap["peers"].([]M)
	if source == self || !ok || len(peers) > monitorRoutePeerLimit || !catalogDecode(bytes.NewReader(raw), 310<<10, &v) || v.Rows == nil || len(v.Rows) > monitorRoutePeerLimit {
		return nil, fail
	}
	visible := map[string]string{}
	for _, p := range peers {
		id := idOf(p)
		if !lanPeerID.MatchString(id) {
			v.Partial = true
			continue
		}
		if id == source || id == self {
			continue
		}
		key := topologyKey(source, self, id)
		if visible[key] != "" {
			return nil, fail
		}
		visible[key] = id
	}
	rows := []M{}
	seen := map[string]bool{}
	for _, row := range v.Rows {
		switch row.State {
		case "offline", "expired", "idle", "unknown", "direct", "relay", "derp":
		default:
			return nil, fail
		}
		if len(row.Key) != 32 || seen[row.Key] {
			return nil, fail
		}
		if _, err := hex.DecodeString(row.Key); err != nil {
			return nil, fail
		}
		seen[row.Key] = true
		if id := visible[row.Key]; id != "" {
			rows = append(rows, M{"id": id, "state": row.State})
		}
	}
	return M{"from": source, "epoch": monitorEpoch(snap), "rows": rows, "partial": v.Partial || snap["peer_list_complete"] == false, "at": time.Now().Unix()}, nil
}

func (c fleetExtraCommand) activePath() bool {
	id, ok := c.Params["target"].(string)
	return c.Kind == "topology" && len(c.Params) == 2 && c.Params["action"] == "ping" && ok && lanPeerID.MatchString(id)
}

type topologyPing struct {
	State string   `json:"state"`
	Path  string   `json:"path,omitempty"`
	MS    *float32 `json:"ms,omitempty"`
}

func topologyMeasure(q peerQuality) topologyPing {
	if !q.Tried {
		return topologyPing{State: "unknown"}
	}
	if q.RTT < 0 {
		return topologyPing{State: "timeout"}
	}
	p := topologyPing{State: "ok", MS: &q.RTT}
	if q.Path > 0 && int(q.Path) <= len(monitorPaths) {
		p.Path = monitorPaths[q.Path-1]
	}
	return p
}

func topologyMeasurement(raw []byte, snap M, source, target string) (M, error) {
	var p topologyPing
	fail := E(fleetControlUnknown, 502)
	if !catalogDecode(bytes.NewReader(raw), 256, &p) {
		return nil, fail
	}
	switch p.State {
	case "ok":
		if p.MS == nil || *p.MS < 0 || *p.MS > 60000 || p.Path != "" && peerPathCode(p.Path) == 0 {
			return nil, fail
		}
	case "timeout", "unknown":
		if p.MS != nil || p.Path != "" {
			return nil, fail
		}
	default:
		return nil, fail
	}
	return M{"from": source, "to": target, "epoch": monitorEpoch(snap), "at": time.Now().Unix(), "ping": p}, nil
}
