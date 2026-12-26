package main

import (
	"context"
	"encoding/binary"
	"net/netip"
	"testing"
)

func TestPathDiagnosticsPacket(t *testing.T) {
	req := []byte{8, 0, 0, 0, 1, 2, 3, 4, 5}
	reply := append([]byte(nil), req...)
	reply[0] = 0
	binary.BigEndian.PutUint16(reply[2:], diagnosticChecksum(reply))
	if !diagnosticMatch(req, reply) || diagnosticMatch(req, req) || diagnosticMatch(req, reply[:8]) {
		t.Fatal("echo validation")
	}
	reply[7]++
	binary.BigEndian.PutUint16(reply[2:], 0)
	binary.BigEndian.PutUint16(reply[2:], diagnosticChecksum(reply))
	if diagnosticMatch(req, reply) {
		t.Fatal("old sequence")
	}
	if got := diagnosticSingle(context.Background(), "lo", netip.MustParseAddr("100.64.0.1"), netip.MustParseAddr("100.64.0.2")); got["state"] != "unsupported" {
		t.Fatal(got)
	}
}
