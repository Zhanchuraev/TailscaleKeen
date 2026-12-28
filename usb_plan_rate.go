package main

import (
	"context"
	"io"
	"sync"
	"time"
)

// One outgoing WebDAV byte budget per run. Reopening a source or starting
// another PATCH must not reset the budget. Verification GETs are independent.
type usbPlanRateKey struct{}

type usbPlanRate struct {
	mu   sync.Mutex
	next time.Time
	bps  int64
}

func usbPlanRateContext(ctx context.Context, kib int) context.Context {
	if kib <= 0 {
		return ctx
	}
	return context.WithValue(ctx, usbPlanRateKey{}, &usbPlanRate{bps: int64(kib) * 1024})
}

type usbPacedReader struct {
	ctx    context.Context
	reader io.Reader
	rate   *usbPlanRate
}

func usbPlanReader(ctx context.Context, src io.Reader) io.Reader {
	rate, _ := ctx.Value(usbPlanRateKey{}).(*usbPlanRate)
	if rate == nil {
		return src
	}
	return &usbPacedReader{ctx, src, rate}
}

func usbPlanStream(ctx context.Context, src io.ReadCloser) io.ReadCloser {
	return usbSnapshotStream{usbPlanReader(ctx, src), src}
}

func (r *usbPacedReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	g := r.rate
	start := time.Now()
	n, err := r.reader.Read(b[:min(int64(len(b)), g.bps/8, 64<<10)])
	if n == 0 {
		return n, err
	}
	g.mu.Lock()
	if g.next.Before(start) {
		g.next = start
	}
	g.next = g.next.Add(time.Duration(int64(n) * int64(time.Second) / g.bps))
	wait := time.Until(g.next)
	g.mu.Unlock()
	if wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-r.ctx.Done():
			return 0, r.ctx.Err()
		}
	}
	return n, err
}
