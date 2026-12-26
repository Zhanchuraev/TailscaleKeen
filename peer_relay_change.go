package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

type relayChange struct {
	Epoch    string   `json:"epoch"`
	Revision string   `json:"revision"`
	Action   string   `json:"action"`
	Port     *int     `json:"port"`
	IDs      []string `json:"ids"`
	Confirm  bool     `json:"confirm"`
}

func relayDecode(m M, panelPort int) (relayChange, bool) {
	var c relayChange
	if !catalogDecode(bytes.NewReader(jsonBytes(m)), 64<<10, &c) || c.Epoch == "" || c.Revision == "" {
		return c, false
	}
	if c.Action == "inspect" {
		return c, len(m) == 3 && c.Port == nil && c.IDs == nil && !c.Confirm
	}
	if c.Action != "apply" || len(m) != 6 || c.Port == nil || !c.Confirm || c.IDs == nil {
		return c, false
	}
	port := *c.Port
	if port == relayOff {
		return c, len(c.IDs) == 0
	}
	if port < 1024 || port > 65535 || port == 41641 || port == 3478 || port == 9993 || lanServiceManagementPort(port, panelPort) || len(c.IDs) == 0 {
		return c, false
	}
	slices.Sort(c.IDs)
	for i, id := range c.IDs {
		if !dropID.MatchString(id) || i > 0 && id == c.IDs[i-1] {
			return c, false
		}
	}
	return c, true
}

// Check both kernel tables before asking tailscaled to bind. Do not bind a
// temporary listener, change INPUT rules or attempt NAT port mapping here.
func relayUDPFree(r io.Reader, port int) bool {
	scan := bufio.NewScanner(r)
	if !scan.Scan() || !strings.Contains(scan.Text(), "local_address") {
		return false
	}
	for scan.Scan() {
		f := strings.Fields(scan.Text())
		if len(f) < 2 {
			return false
		}
		_, hex, ok := strings.Cut(f[1], ":")
		p, err := strconv.ParseUint(hex, 16, 16)
		if !ok || err != nil || int(p) == port {
			return false
		}
	}
	return scan.Err() == nil
}

func relayPortFree(port int) bool {
	for _, file := range []string{"/proc/net/udp", "/proc/net/udp6"} {
		f, e := os.Open(file)
		if file == "/proc/net/udp6" && os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return false
		}
		ok := relayUDPFree(f, port)
		f.Close()
		if !ok {
			return false
		}
	}
	return true
}

func relayWrite(ctx context.Context, td *taildropAPI, port int) bool {
	body := M{"RelayServerPortSet": true, "RelayServerPort": nil}
	if port != relayOff {
		body["RelayServerPort"] = port
	}
	req, _ := http.NewRequestWithContext(ctx, "PATCH", dropBase+"prefs", bytes.NewReader(jsonBytes(body)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := td.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func relayCanEnable(v M) bool {
	return gb(v, "supported") && gb(v, "online") && !gb(v, "blocked") && gb(v, "complete") && v["endpoints"] == 0
}

func relayMatch(ctx context.Context, td *taildropAPI, v M, ids []string) bool {
	if !relayCanEnable(v) || len(ids) == 0 {
		return false
	}
	allowed, e := relayAllowed(ctx, td, v)
	return e == nil && slices.Equal(allowed, ids)
}

// Do not restore an active relay after a failed stop. Only undo our own
// off → on transition, scoped to the unchanged node, server and exact port.
func relayUndo(td *taildropAPI, snap M, port int) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	var st relayStatus
	var p relayPrefs
	if td.metadata(ctx, "prefs", &p) != nil || p.ControlURL != gs(gm(snap, "prefs"), "ControlURL") || td.metadata(ctx, "status?peers=false", &st) != nil || st.Self.ID != idOf(gm(snap, "self")) {
		return false
	}
	if p.port() != relayOff && (p.port() != port || !relayWrite(ctx, td, relayOff)) {
		return false
	}
	check, e := relayRead(ctx, td, snap)
	return e == nil && check["port"] == relayOff && gb(check, "supported") && !gb(check, "listening")
}

func relayRun(ctx context.Context, td *taildropAPI, snap M, c relayChange, free func(int) bool) (M, error) {
	v, e := relayRead(ctx, td, snap)
	if e != nil {
		return nil, e
	}
	if c.Epoch != v["epoch"] || c.Revision != v["revision"] {
		return nil, E(relayStale, 409)
	}
	if c.Action == "inspect" {
		ids, e := relayAllowed(ctx, td, v)
		if e != nil {
			return nil, e
		}
		check, e := relayRead(ctx, td, snap)
		if e != nil || check["revision"] != c.Revision {
			return nil, E(relayStale, 409)
		}
		check["allowed"] = ids
		return check, nil
	}
	port := *c.Port
	start := port != relayOff
	if !gb(v, "supported") || start != (v["port"] == relayOff) {
		return nil, E(relayStale, 409)
	}
	if start {
		if gb(v, "listening") || !relayMatch(ctx, td, v, c.IDs) {
			return nil, E(relayMismatch, 409)
		}
		if !free(port) {
			return nil, E("UDP-порт занят или недоступен для проверки.", 409)
		}
	}
	// Another Tailscale client can edit preferences outside our locks.
	latest, e := relayRead(ctx, td, snap)
	if e != nil || latest["revision"] != c.Revision || ctx.Err() != nil {
		return nil, E(relayStale, 409)
	}
	written := relayWrite(ctx, td, port)
	if written {
		for attempt := 0; attempt < 5; attempt++ {
			if attempt > 0 {
				time.Sleep(120 * time.Millisecond)
			}
			check, e := relayRead(ctx, td, snap)
			if e != nil || check["port"] != port || !gb(check, "supported") {
				break
			}
			if gb(check, "listening") != start {
				continue
			}
			if start && (!gb(check, "active") || !netEqual(check["peers"], v["peers"]) || !relayMatch(ctx, td, check, c.IDs)) {
				break
			}
			return check, nil
		}
	}
	if start && relayUndo(td, snap, port) {
		return nil, E("Запуск Peer Relay не подтверждён. Проверено, что ретранслятор выключен.", 409)
	}
	return nil, E("Изменение Peer Relay не подтверждено. Проверьте текущий профиль и UDP-порт.", 503)
}

func (s *Service) peerRelayApply(m M) (M, error) {
	c, ok := relayDecode(m, s.lanServicePort())
	if !ok {
		return nil, E("Проверьте порт, список устройств и подтверждение Peer Relay.", 400)
	}
	write := c.Action == "apply"
	if write {
		if !s.profileGate.TryLock() {
			return nil, E(recoveryBusy, 409)
		}
		defer s.profileGate.Unlock()
		if !s.jobs.lock.TryLock() {
			return nil, E(recoveryBusy, 409)
		}
		defer s.jobs.lock.Unlock()
		if s.fleetControlBusy() {
			return nil, E(recoveryBusy, 409)
		}
	} else {
		if !s.profileGate.TryRLock() {
			return nil, E(recoveryBusy, 409)
		}
		defer s.profileGate.RUnlock()
	}
	var result M
	run := func() error {
		snap, e := s.ts.snapshot(true)
		if e != nil || monitorRealm(snap) == "" || monitorEpoch(snap) != c.Epoch {
			return E(relayStale, 409)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		td, e := relayClient(ctx, snap)
		if e != nil {
			return e
		}
		result, e = relayRun(ctx, td, snap, c, relayPortFree)
		if write {
			s.ts.invalidate()
			s.event("peer_relay_change", M{"enabled": *c.Port != relayOff, "confirmed": e == nil})
		}
		return e
	}
	var e error
	if write {
		e = withOpLock(s.state, run)
	} else {
		e = run()
	}
	return result, e
}
