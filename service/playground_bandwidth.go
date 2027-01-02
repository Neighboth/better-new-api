package service

import (
	"context"
	"io"
	"net"
	"time"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"golang.org/x/time/rate"
)

type sandboxBandwidthContextKey struct{}

type sandboxBandwidthLimits struct {
	upload   *rate.Limiter
	download *rate.Limiter
}

// One pair per execution is shared by HTTP, HTTPS/CONNECT and every concurrent
// tunnel. Reconnecting cannot obtain a fresh allowance. Burst is at most 32 KiB
// (or one second for slower settings), independent of socket/write sizes.
func withSandboxBandwidthLimits(ctx context.Context, setting *operation_setting.PlaygroundSetting) context.Context {
	upload, download := setting.CodeExecBandwidthLimits()
	limits := &sandboxBandwidthLimits{
		upload:   rate.NewLimiter(rate.Limit(upload), int(min(upload, 32*1024))),
		download: rate.NewLimiter(rate.Limit(download), int(min(download, 32*1024))),
	}
	// No free initial burst: even a small first download pays for its bytes.
	now := time.Now()
	limits.upload.AllowN(now, limits.upload.Burst())
	limits.download.AllowN(now, limits.download.Burst())
	return context.WithValue(ctx, sandboxBandwidthContextKey{}, limits)
}

func limitSandboxConn(ctx context.Context, conn net.Conn) net.Conn {
	limits, ok := ctx.Value(sandboxBandwidthContextKey{}).(*sandboxBandwidthLimits)
	if !ok {
		ctx = withSandboxBandwidthLimits(ctx, operation_setting.GetPlaygroundSetting())
		limits = ctx.Value(sandboxBandwidthContextKey{}).(*sandboxBandwidthLimits)
	}
	return &sandboxRateLimitedConn{Conn: conn, ctx: ctx, upload: limits.upload, download: limits.download, paced: true}
}

type sandboxRateLimitedConn struct {
	net.Conn
	ctx      context.Context
	upload   *rate.Limiter
	download *rate.Limiter
	paced    bool
}

// Idle execution time must not become a free burst for a small speed-test
// download. Reservations still share one queue across concurrent connections.
func waitSandboxBandwidth(ctx context.Context, limiter *rate.Limiter, size int, paced bool) error {
	if paced {
		now := time.Now()
		if credit := int(limiter.TokensAt(now)); credit > 0 {
			limiter.AllowN(now, credit)
		}
	}
	return limiter.WaitN(ctx, size)
}

func (c *sandboxRateLimitedConn) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	p = p[:min(len(p), c.download.Burst())]
	n, err := c.Conn.Read(p)
	if n > 0 {
		if waitErr := waitSandboxBandwidth(c.ctx, c.download, n, c.paced); waitErr != nil {
			return 0, waitErr
		}
	}
	return n, err
}

func (c *sandboxRateLimitedConn) Write(p []byte) (int, error) {
	total := 0
	for len(p) > 0 {
		size := min(len(p), c.upload.Burst())
		if err := waitSandboxBandwidth(c.ctx, c.upload, size, c.paced); err != nil {
			return total, err
		}
		n, err := c.Conn.Write(p[:size])
		total += n
		if err != nil {
			return total, err
		}
		if n != size {
			return total, io.ErrShortWrite
		}
		p = p[size:]
	}
	return total, nil
}
