package main

import (
	"slices"
	"time"
)

// Capture evidence at the transition, not the current health when a browser
// later opens diagnostics. Gaps never imply a disconnect or a recovery.
type disconnectEvent struct {
	At          int64    `json:"at"`
	Recovered   int64    `json:"recovered,omitempty"`
	Interrupted bool     `json:"interrupted,omitempty"`
	Signs       []string `json:"signs"`
	WANLost     int      `json:"wan_lost,omitempty"`
	CPU         int32    `json:"cpu"`
	RAM         int32    `json:"ram"`
	Temperature int32    `json:"temperature"`
}

type disconnectLog struct {
	previous int64
	up       bool
	instance string
	wan      linkMinute
	rows     []disconnectEvent
}

func (l *linkJournal) statusAt(at int64) linkMinute {
	if len(l.ring) > 0 {
		p := l.ring[(l.pos+len(l.ring)-1)%len(l.ring)]
		if p.at == at {
			return p
		}
	}
	return linkMinute{}
}
func (d *disconnectLog) sample(at int64, snap M, instance string, wan linkMinute, resources performanceSample) {
	usable := false
	switch gs(snap, "backend_state") {
	case "Running":
		_, known := snap["online"].(bool)
		usable = known && snap["online_known"] != false
	case "NeedsLogin", "NeedsMachineAuth", "Stopped", "Starting":
		usable = true
	}
	fresh := d.previous > 0 && at > d.previous && at-d.previous <= 100 && usable
	up := gs(snap, "backend_state") == "Running" && gb(snap, "online")
	if n := len(d.rows); n > 0 && !d.up && d.rows[n-1].Recovered == 0 && !d.rows[n-1].Interrupted {
		if !fresh {
			d.rows[n-1].Interrupted = true
		} else if up {
			d.rows[n-1].Recovered = at
		}
	}
	if fresh && d.up && !up {
		e := disconnectEvent{At: at, CPU: resources.CPU, RAM: resources.RAM, Temperature: resources.Temp}
		mark := func(v string) { e.Signs = append(e.Signs, v) }
		if gm(snap, "prefs")["WantRunning"] == false || gs(snap, "backend_state") == "Stopped" {
			mark("stopped")
		}
		if peerState(at, gm(snap, "self")) == "expired" {
			mark("expired")
		}
		switch gs(snap, "backend_state") {
		case "NeedsLogin", "NeedsMachineAuth":
			mark("login")
		case "Starting":
			mark("starting")
		}
		if instance != "" && d.instance != "" && instance != d.instance {
			mark("process")
		}
		if wan.at == at && d.wan.at == d.previous {
			lost := d.wan.up & wan.known &^ wan.up
			for bits := lost; bits != 0; bits &= bits - 1 {
				e.WANLost++
			}
			if lost != 0 {
				mark("uplink")
			}
		}
		var health monitorEvents
		health.clientHealth(at, snap["health"])
		if health.health["dns"] || health.health["magic"] {
			mark("dns")
		}
		if health.health["derp"] {
			mark("derp")
		}
		if resources.CPU >= 9000 {
			mark("cpu")
		}
		if resources.RAM >= 9000 {
			mark("ram")
		}
		if resources.Temp >= 850 {
			mark("temperature")
		}
		if len(e.Signs) == 0 {
			mark("unknown")
		}
		if len(d.rows) == 32 {
			d.rows = slices.Clone(d.rows[1:])
		}
		d.rows = append(d.rows, e)
	}
	d.previous, d.up, d.instance, d.wan = at, up, instance, wan
	if !usable {
		d.previous = 0
	}
}
func (d *disconnectLog) view(start, now int64) []disconnectEvent {
	events := []disconnectEvent{}
	for i := len(d.rows) - 1; i >= 0; i-- {
		e := d.rows[i]
		if e.At < start || e.At > now {
			continue
		}
		if e.Recovered == 0 && now-d.previous > 100 {
			e.Interrupted = true
		}
		events = append(events, e)
	}
	return events
}

func (h *monitorHistory) observeDiagnostics(t time.Time, snap M, ticks performanceTicks, panel int64, resources performanceSample) {
	if len(h.points) == 0 {
		return
	}
	at := t.Unix()
	last := h.points[(h.next+monitorCapacity-1)%monitorCapacity]
	// Compare the client's own primary route count. A platform without
	// e.g. an IPv6 kernel table can still provide a complete peer map.
	last.routes = memoryRouteCount(snap)
	h.memory.sample(at, ticks.instance, panel, last, &h.events)
	h.presence.sample(at, snap)
	h.disconnects.sample(at, snap, ticks.instance, h.links.statusAt(at), resources)
}
