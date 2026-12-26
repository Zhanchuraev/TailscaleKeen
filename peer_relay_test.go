package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

type relayFixture struct {
	t                                                                         *testing.T
	port                                                                      any
	blocked, foreign, missing, wrongPeer, dropGrant, broken, offline, unknown bool
	writes                                                                    []M
}

func (d *relayFixture) RoundTrip(req *http.Request) (*http.Response, error) {
	var data any
	code := 200
	switch req.Method + " " + req.URL.Path {
	case "GET /localapi/v0/prefs":
		p := M{"ControlURL": "https://control.test", "Persist": "private"}
		if d.port != nil {
			p["RelayServerPort"] = d.port
		}
		if d.foreign {
			p["RelayServerStaticEndpoints"] = []string{"192.0.2.1:1234"}
		}
		data = p
	case "GET /localapi/v0/status":
		caps := M{}
		if d.blocked {
			caps["disable-relay-server"] = nil
		}
		data = M{"Self": M{"ID": "self", "TailscaleIPs": []string{"100.64.0.1"}, "Online": !d.offline, "CapMap": caps}, "BackendState": "Running",
			"Peer": M{"private-nodekey": M{"ID": "n2", "TailscaleIPs": []string{"100.64.0.2"}, "HostName": "Phone"}, "k": M{"ID": "n3", "TailscaleIPs": []string{"100.64.0.3"}, "HostName": "PC"}}}
	case "GET /localapi/v0/debug-peer-relay-sessions":
		if d.unknown {
			code = 404
		}
		status := M{"UDPPort": nil, "Sessions": nil}
		if d.port != nil && !d.broken {
			status = M{"UDPPort": d.port, "Sessions": []M{{"Client1": M{"Endpoint": "private", "BytesTx": 123, "PacketsTx": 4}, "Client2": M{"ShortDisco": "private", "BytesTx": 201, "PacketsTx": 7}}}}
		}
		data = status
	case "GET /localapi/v0/whois":
		ip := req.URL.Query().Get("addr")
		id := "n" + ip[len(ip)-1:]
		if d.wrongPeer {
			id = "other"
		}
		caps := M{}
		if !d.missing && (!d.dropGrant || d.port == nil) {
			caps[relayGrant] = []any{}
		}
		data = M{"Node": M{"StableID": id, "Addresses": []string{ip + "/32"}}, "CapMap": caps}
	case "PATCH /localapi/v0/prefs":
		var p M
		if json.NewDecoder(req.Body).Decode(&p) != nil || len(p) != 2 || p["RelayServerPortSet"] != true {
			d.t.Fatal("unsafe masked preference")
		}
		if _, ok := p["RelayServerPort"]; !ok {
			d.t.Fatal("missing port")
		}
		d.writes = append(d.writes, p)
		d.port = p["RelayServerPort"]
		data = M{}
	default:
		d.t.Fatal("unexpected LocalAPI call", req.Method, req.URL)
	}
	return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(jsonBytes(data))))}, nil
}

func (d *relayFixture) setup() (context.Context, *taildropAPI, M, M) {
	ctx := d.t.Context()
	td := &taildropAPI{client: &http.Client{Transport: d}}
	snap := M{"prefs": M{"ControlURL": "https://control.test"}, "backend_state": "Running", "online": !d.offline, "self": M{"ID": "self", "TailscaleIPs": []string{"100.64.0.1"}}}
	v, e := relayRead(ctx, td, snap)
	if e != nil {
		d.t.Fatal(e)
	}
	return ctx, td, snap, v
}

func relayRequest(v M, port int, ids ...string) relayChange {
	return relayChange{Epoch: gs(v, "epoch"), Revision: gs(v, "revision"), Action: "apply", Confirm: true, Port: &port, IDs: ids}
}

func TestPeerRelayPinnedDaemon(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Entware Unix sockets")
	}
	dir := t.TempDir()
	serve := func(name, id string) string {
		path := filepath.Join(dir, name)
		ln, e := net.Listen("unix", path)
		if e != nil {
			t.Fatal(e)
		}
		server := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" {
				t.Error("wrong socket received write")
			}
			_ = json.NewEncoder(w).Encode(M{"Self": M{"ID": id}, "ControlURL": "https://control.test"})
		})}
		go func() { _ = server.Serve(ln) }()
		t.Cleanup(func() { _ = server.Close() })
		return path
	}
	first, second := serve("first", "wrong"), serve("second", "self")
	snap := M{"self": M{"ID": "self"}, "prefs": M{"ControlURL": "https://control.test"}}
	td, e := relayClient(t.Context(), snap, first, second)
	if e != nil {
		t.Fatal(e)
	}
	var st relayStatus
	if td.metadata(t.Context(), "status?peers=false", &st) != nil || st.Self.ID != "self" {
		t.Fatal("wrong daemon")
	}
	if os.Rename(second, second+".old") != nil {
		t.Fatal("move socket")
	}
	serve("second", "self")
	if relayWrite(t.Context(), td, 40000) {
		t.Fatal("socket replacement was accepted")
	}
}

func TestPeerRelayInspectEnableDisable(t *testing.T) {
	d := &relayFixture{t: t}
	ctx, td, snap, v := d.setup()
	if !gb(v, "supported") || gb(v, "active") || v["port"] != -1 || gb(v, "cloud") {
		t.Fatal(v)
	}
	free := func(int) bool { return true }
	inspect := relayChange{Action: "inspect", Epoch: gs(v, "epoch"), Revision: gs(v, "revision")}
	result, e := relayRun(ctx, td, snap, inspect, free)
	if e != nil || !slices.Equal(strList(result["allowed"]), []string{"n2", "n3"}) || len(d.writes) != 0 {
		t.Fatal(e, result)
	}
	on, e := relayRun(ctx, td, snap, relayRequest(v, 40000, "n2", "n3"), free)
	if e != nil || !gb(on, "active") || on["sessions"] != 1 || strings.Contains(string(jsonBytes(on)), "private") || gm(on, "traffic")["bytes"] != uint64(324) || gm(on, "traffic")["packets"] != uint64(11) {
		t.Fatal(e, on)
	}
	if _, e = relayRun(ctx, td, snap, relayRequest(v, 40001, "n2", "n3"), free); e == nil {
		t.Fatal("stale revision accepted")
	}
	d.missing = true
	off, e := relayRun(ctx, td, snap, relayRequest(on, -1), free)
	if e != nil || off["port"] != -1 || gb(off, "active") || len(d.writes) != 2 || d.writes[0]["RelayServerPort"] != float64(40000) || d.writes[1]["RelayServerPort"] != nil {
		t.Fatal(e, off, d.writes)
	}
}

func TestPeerRelayRejectBeforeWrite(t *testing.T) {
	for _, mode := range []string{"extra", "no grant", "wrong peer", "blocked", "busy", "unknown", "profile", "static", "offline"} {
		t.Run(mode, func(t *testing.T) {
			d := &relayFixture{t: t, blocked: mode == "blocked", unknown: mode == "unknown", missing: mode == "no grant", wrongPeer: mode == "wrong peer", foreign: mode == "static", offline: mode == "offline"}
			ctx, td, snap, v := d.setup()
			req := relayRequest(v, 40000, "n2", "n3")
			if mode == "profile" {
				gm(snap, "self")["ID"] = "other"
			}
			if mode == "extra" {
				req.IDs = []string{"n2"}
			}
			if _, e := relayRun(ctx, td, snap, req, func(int) bool { return mode != "busy" }); e == nil || len(d.writes) > 0 {
				t.Fatal(e, d.writes)
			}
		})
	}
}

func TestPeerRelayUndoLostGrantOrBindFailure(t *testing.T) {
	for _, broken := range []bool{false, true} {
		d := &relayFixture{t: t, broken: broken, dropGrant: !broken}
		ctx, td, snap, v := d.setup()
		if _, e := relayRun(ctx, td, snap, relayRequest(v, 40000, "n2", "n3"), func(int) bool { return true }); e == nil || d.port != nil || len(d.writes) != 2 {
			t.Fatal(e, d.writes)
		}
		d.port = 40001
		if relayUndo(td, snap, 40000) || len(d.writes) != 2 {
			t.Fatal("changed another listener")
		}
	}
}

func TestPeerRelayInputs(t *testing.T) {
	m := M{"epoch": "ok", "revision": "rev", "action": "apply", "port": 40000, "ids": []string{"n2", "n3"}, "confirm": true}
	if _, ok := relayDecode(m, 8092); !ok {
		t.Fatal(m)
	}
	for _, invalid := range []any{-1, 0, 222, 3478, 8092, 42589, 9993, 41641, 50000, 65536, nil, "40000", 40000.1} {
		m["port"] = invalid
		if _, ok := relayDecode(m, 50000); ok {
			t.Fatal(invalid)
		}
	}
	m["port"] = 40000
	for _, ids := range []any{nil, []string{}, []string{"*"}, []string{"a", "a"}, []any{"a", 1}} {
		m["ids"] = ids
		if _, ok := relayDecode(m, 8092); ok {
			t.Fatal(ids)
		}
	}
	m["port"] = -1
	m["ids"] = []string{}
	if _, ok := relayDecode(m, 8092); !ok {
		t.Fatal("stop")
	}
	m["confirm"] = false
	if _, ok := relayDecode(m, 8092); ok {
		t.Fatal("missing consent")
	}
	table := " sl local_address rem_address\n 0: 00000000:9C40 00000000:0000\n"
	if relayUDPFree(strings.NewReader(table), 40000) || !relayUDPFree(strings.NewReader(table), 40001) || relayUDPFree(strings.NewReader(""), 40001) {
		t.Fatal("port check")
	}
}

func TestPeerRelayMetrics(t *testing.T) {
	text := "tailscaled_inbound_bytes_total{path=\"peer_relay_ipv4\"} 900\n"
	if parseRelayMetrics(text) != nil {
		t.Fatal("counted client traffic")
	}
	for _, unit := range []string{"bytes", "packets"} {
		for _, in := range []int{4, 6} {
			for _, out := range []int{4, 6} {
				text += fmt.Sprintf("tailscaled_peer_relay_forwarded_%s_total{transport_in=\"udp%d\",transport_out=\"udp%d\"} 21\n", unit, in, out)
			}
		}
	}
	m := parseRelayMetrics(text)
	if m["bytes"] != uint64(84) || m["packets"] != uint64(84) || parseRelayMetrics(text+text) != nil || parseRelayMetrics(strings.Replace(text, "21", "18446744073709551615", 1)) != nil {
		t.Fatal(m)
	}
}
