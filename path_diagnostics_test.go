package main

import (
	"context"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func TestPathDiagnosticsScope(t *testing.T) {
	peer := M{"ID": "phone", "Online": true, "TailscaleIPs": []string{"100.64.0.2"}}
	self := M{"ID": "router", "Online": true, "TailscaleIPs": []string{"100.64.0.1"}}
	prefs := M{"ControlURL": "https://controller.test", "RouteAll": true}
	epoch := monitorEpoch(M{"self": self, "online": true, "prefs": prefs, "version": "test", "backend_state": "Running"})
	peers := M{"np": peer}
	run := func(_ context.Context, _ time.Duration, _ string, args ...string) []byte {
		if args[0] == "status" {
			return jsonBytes(M{"Version": "test", "BackendState": "Running", "Self": self, "Peer": peers})
		}
		return jsonBytes(prefs)
	}
	check := func(id string, expected bool) {
		t.Helper()
		_, match, err := diagnosticNetwork(context.Background(), "test", epoch, id, run)
		if (err == nil) != expected || expected && diagnosticIP(match).String() != "100.64.0.2" {
			t.Fatalf("invalid peer %q", id)
		}
	}
	check("phone", true)
	check("router", false)
	check("100.64.0.2", false)
	peers["other"] = peer
	check("phone", false)
	delete(peers, "other")
	peer["Expired"] = true
	check("phone", false)
	delete(peer, "Expired")
	peer["Online"] = false
	check("phone", false)
	peer["Online"] = true
	prefs["ControlURL"] = "https://second.test"
	check("phone", false)
	for _, ip := range []string{"127.0.0.1", "100.100.100.100", "100.128.0.1", "100.63.255.255", "192.168.1.1", "::ffff:100.64.0.2"} {
		if diagnosticIP(M{"TailscaleIPs": []string{ip}}).IsValid() {
			t.Errorf("accepted %q", ip)
		}
	}
	for _, bad := range []M{{"kind": "path", "epoch": epoch, "target": "1.1.1.1"}, {"kind": "path", "epoch": epoch, "id": "a", "size": 111}, {"kind": "dns", "epoch": epoch, "name": "abc.test"}, {"kind": "port", "epoch": epoch}} {
		if _, err := new(Service).pathDiagnostics(context.Background(), bad); err == nil {
			t.Fatal("extra parameters accepted")
		}
	}
}

func TestPathDiagnosticsSeries(t *testing.T) {
	for _, bound := range []int{64, 1279, 1280, 1451, 1499, 1500} {
		calls := 0
		result := diagnosticSeries(context.Background(), 1500, func(size int) diagnosticReply {
			calls++
			if size > bound {
				return diagnosticReply{state: "too_large"}
			}
			if calls == 2 {
				return diagnosticReply{state: "timeout"}
			}
			return diagnosticReply{state: "echo", rtt: time.Duration(calls) * time.Millisecond}
		}, 0)
		if calls > 36 || result["confirmed"] != bound || result["sent"] != 8 || result["received"] != 7 || result["state"] != "ok" || result["variation_ms"] != 1.2 {
			t.Fatal(result)
		}
	}
	silent := diagnosticSeries(context.Background(), 1500, func(int) diagnosticReply { return diagnosticReply{state: "timeout"} }, 0)
	if silent["state"] != "silent" || silent["confirmed"] != nil || silent["received"] != 0 || silent["sent"] != 8 {
		t.Fatal(silent)
	}
	failure := diagnosticSeries(context.Background(), 1500, func(int) diagnosticReply { return diagnosticReply{state: "error"} }, 0)
	if failure["sent"] != nil || failure["state"] != "error" {
		t.Fatal(failure)
	}
	retried := 0
	r := diagnosticSeries(context.Background(), 1280, func(size int) diagnosticReply {
		if size == 1280 {
			retried++
			if retried == 1 {
				return diagnosticReply{state: "timeout"}
			}
		}
		return diagnosticReply{state: "echo"}
	}, 0)
	if r["confirmed"] != 1280 || retried != 2 {
		t.Fatal(r)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r = diagnosticSeries(ctx, 1280, func(size int) diagnosticReply {
		if size > 64 {
			cancel()
		}
		return diagnosticReply{state: "echo"}
	}, 0)
	if r["state"] != "partial" || r["confirmed"] != 64 {
		t.Fatal(r)
	}
}

func TestPathDiagnosticsFilter(t *testing.T) {
	q := dnsmessage.Question{Name: dnsmessage.MustNewName(diagnosticMarker), Class: dnsmessage.ClassINET, Type: dnsmessage.TypeA}
	response := &dnsmessage.Message{Header: dnsmessage.Header{ID: 1, Response: true}, Questions: []dnsmessage.Question{q}}
	expect := func(want string) {
		t.Helper()
		if got := diagnosticAnswer(response, 1, q); got != want {
			t.Fatalf("want %s got %s", want, got)
		}
	}
	expect("empty")
	response.RCode = dnsmessage.RCodeNameError
	expect("nxdomain")
	response.RCode = dnsmessage.RCodeServerFailure
	expect("servfail")
	response.RCode = dnsmessage.RCodeSuccess
	a := &dnsmessage.AResource{A: [4]byte{192, 0, 2, 123}}
	response.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class, Type: q.Type}, Body: a}}
	expect("matched")
	response.ID = 2
	expect("invalid")
	response.ID = 1
	response.Truncated = true
	expect("invalid")
	response.Truncated = false
	a.A = [4]byte{}
	expect("sink")
	a.A = [4]byte{1, 1, 1, 1}
	expect("public")
	response.Answers[0].Header.Name = dnsmessage.MustNewName("another.test.")
	expect("empty")
}
