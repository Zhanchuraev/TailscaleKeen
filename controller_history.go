package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"time"
)

// Pairing is deliberately outside transferable panel and Entware settings.
// There is no browser-supplied host, credential or arbitrary URL.
const controlHistoryPath = "/opt/var/lib/tsk-events/reader.json"
const controlHistoryUnavailable = "Не удалось получить события сервера. Проверьте подключение, время и настроенный источник журнала."

type controllerReader struct {
	Control string `json:"control"`
	Source  string `json:"source"`
	Peer    string `json:"peer"`
	Address string `json:"address"`
	Secret  string `json:"secret"`
}

func controlHistoryPair(path string) (controllerReader, bool) {
	var c controllerReader
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 2048 {
		return c, false
	}
	b, e := os.ReadFile(path)
	if e != nil || json.Unmarshal(b, &c) != nil || c.Control == "" || c.Address == "" || !lanPeerID.MatchString(c.Source) || !lanPeerID.MatchString(c.Peer) || c.Source == c.Peer {
		return controllerReader{}, false
	}
	_, e = hex.DecodeString(c.Secret)
	if e != nil || len(c.Secret) != 64 {
		return controllerReader{}, false
	}
	return c, true
}

func (c controllerReader) target(snap M, epoch string) string {
	addr := catalogPeer(snap, c.Peer)
	if epoch == "" || gs(snap, "monitor_epoch") != epoch || gs(gm(snap, "prefs"), "ControlURL") != c.Control || idOf(gm(snap, "self")) != c.Source || !addr.IsValid() || addr.String() != c.Address || !lanServiceTunnelIP(addr) {
		return ""
	}
	return net.JoinHostPort(addr.String(), "18139")
}

type controllerEvent struct {
	At    int64  `json:"at"`
	ID    string `json:"id"`
	State string `json:"state"`
}
type controllerLog struct {
	At      int64             `json:"at"`
	Events  []controllerEvent `json:"events"`
	Limited bool              `json:"limited"`
}

func decodeControllerLog(reader io.Reader, now int64, snap M) (controllerLog, error) {
	return decodeControllerWindow(reader, now, snap, "day")
}

func controllerLimits(period string) (string, int64, int) {
	switch period {
	case "day":
		return "/v1/sessions", 1, 1024
	case "week":
		return "/v1/sessions/7d", 7, 4096
	case "month":
		return "/v1/sessions/30d", 30, 4096
	}
	return "", 0, 0
}

func decodeControllerWindow(reader io.Reader, now int64, snap M, period string) (controllerLog, error) {
	_, days, limit := controllerLimits(period)
	var result controllerLog
	fail := E(controlHistoryUnavailable, 502)
	if days == 0 {
		return result, fail
	}
	b, e := io.ReadAll(io.LimitReader(reader, int64(128*limit+1)))
	if e != nil || len(b) > 128*limit {
		return controllerLog{}, fail
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if dec.Decode(&result) != nil || dec.Decode(new(any)) != io.EOF || result.At < now-300 || result.At > now+30 || result.Events == nil || len(result.Events) > limit {
		return controllerLog{}, fail
	}
	allowed := map[string]bool{idOf(gm(snap, "self")): true}
	for _, p := range nativeMaps(snap["peers"]) {
		allowed[idOf(p)] = true
	}
	keep := result.Events[:0]
	for _, r := range result.Events {
		if r.At < result.At-days*86400 || r.At > result.At || !lanPeerID.MatchString(r.ID) || (r.State != "connected" && r.State != "disconnected") {
			return controllerLog{}, fail
		}
		if allowed[r.ID] && r.At > now-days*86400 {
			keep = append(keep, r)
		}
	}
	result.Events = keep
	return result, nil
}

func (s *Service) controllerHistory(parent context.Context, epoch, period string) (any, error) {
	endpoint, days, _ := controllerLimits(period)
	if days == 0 {
		return nil, E(controlHistoryUnavailable, 400)
	}
	fail := E(controlHistoryUnavailable, 502)
	if !s.controllerLogMu.TryLock() {
		return nil, E(fleetBusy, 409)
	}
	defer s.controllerLogMu.Unlock()
	pair, ok := controlHistoryPair(controlHistoryPath)
	if !ok || !netTun.MatchString(s.tun) {
		return nil, fail
	}
	snap, e := s.ts.snapshot(false)
	if e != nil {
		return nil, fail
	}
	host := pair.target(snap, epoch)
	if host == "" {
		return nil, fail
	}
	ctx, cancel := context.WithTimeout(parent, 6*time.Second)
	defer cancel()
	dial := listDialer(s.tun, snap)
	transport := http.Transport{DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 4096,
		DialContext: func(c context.Context, network, addr string) (net.Conn, error) {
			if addr != host || listCaller(c, addr) != pair.Peer {
				return nil, fail
			}
			conn, e := dial(c, "tcp4", host)
			if e != nil {
				return nil, fail
			}
			remote, err := netip.ParseAddrPort(conn.RemoteAddr().String())
			if err != nil || remote.String() != host {
				conn.Close()
				return nil, fail
			}
			return conn, nil
		}}
	defer transport.CloseIdleConnections()
	req, e := http.NewRequestWithContext(ctx, "GET", "http://"+host+endpoint, nil)
	if e != nil {
		return nil, fail
	}
	req.Header.Set("Authorization", "Bearer "+pair.Secret)
	// RoundTrip does not follow a redirection to a different peer.
	resp, e := transport.RoundTrip(req)
	if e != nil {
		return nil, fail
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/json" {
		return nil, fail
	}
	after, e := s.ts.snapshot(false)
	if e != nil || pair.target(after, epoch) != host {
		return nil, fail
	}
	fresh, ok := controlHistoryPair(controlHistoryPath)
	if !ok || fresh != pair {
		return nil, fail
	}
	result, e := decodeControllerWindow(resp.Body, time.Now().Unix(), after, period)
	if e != nil {
		return nil, fail
	}
	return M{"epoch": epoch, "report": result}, nil
}
