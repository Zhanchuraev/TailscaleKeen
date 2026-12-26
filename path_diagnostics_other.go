//go:build !linux

package main

import (
	"context"
	"net/netip"
)

func withDiagnosticSocket(context.Context, string, netip.Addr, netip.Addr, func(int, diagnosticPing) M) M {
	return M{"state": "unsupported"}
}
