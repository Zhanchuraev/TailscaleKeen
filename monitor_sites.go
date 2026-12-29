package main

import "slices"

// Compare traffic in each direction with the same observer and clock.
// Per-peer throughput is measured usage, not available link capacity.
// The UI selects the sites that appear in My routers from these local rows.
func (h *monitorHistory) siteComparison(peers []M, now int64) []M {
	ids := h.monitoredIDs()
	from := ((now-1)/60 - 59) * 60
	var quality [monitorMaxPeers]qualityBucket
	for i := 1; i <= len(h.points) && len(ids) > 0; i++ {
		p := &h.points[(h.next+monitorCapacity-i)%monitorCapacity]
		if p.at <= from {
			break
		}
		if p.at > now || p.invalid || !p.up {
			continue
		}
		for j := range ids {
			quality[j].add(p.quality(j), -1)
		}
	}
	rows := make([]M, 0, min(len(peers), monitoredDevices))
	for _, p := range peers {
		id := idOf(p)
		if !lanPeerID.MatchString(id) {
			continue
		}
		index := slices.Index(ids, id)
		var q qualityBucket
		if index >= 0 {
			q = quality[index]
		}
		series := h.devices.data[deviceSampleID(h.realm, "tailscale", id)]
		if series == nil && q.sent == 0 {
			continue
		}
		v := q.view()
		delete(v, "at")
		delete(v, "jitter")
		v["id"], v["attempts"] = id, q.sent
		if series != nil {
			var rx, tx, seconds uint64
			for _, b := range series.minutes {
				if t := int64(b.Slot) * 60; t >= from && t < now && b.Seconds > 0 {
					rx += b.RX
					tx += b.TX
					seconds += uint64(b.Seconds)
				}
			}
			if seconds > 0 {
				v["rx"], v["tx"], v["seconds"] = float64(rx)/float64(seconds), float64(tx)/float64(seconds), seconds
			}
		}
		rows = append(rows, v)
		if len(rows) >= monitoredDevices {
			break
		}
	}
	return rows
}

// A local-only hint uses evidence at the interruption, never current state.
// Silence is not proof of an outage, and high load alone isn't a diagnosis.
func (h *monitorHistory) siteHint(at int64) string {
	for _, e := range h.disconnects.rows {
		if e.At != at {
			continue
		}
		switch {
		case slices.Contains(e.Signs, "expired"), slices.Contains(e.Signs, "login"):
			return "login"
		case e.WANLost > 0 && e.WANUp == 0:
			return "uplink"
		case slices.Contains(e.Signs, "process"), slices.Contains(e.Signs, "starting"):
			return "client"
		case slices.Contains(e.Signs, "dns"):
			return "dns"
		case slices.Contains(e.Signs, "derp"):
			return "derp"
		}
	}
	return ""
}
