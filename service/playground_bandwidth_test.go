package service

import (
	"bytes"
	"context"
	"net"
	"testing"
	"testing/synctest"
	"time"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"
)

func TestSandboxBandwidthExecutionSharesBothDirectionsAcrossConnections(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := withSandboxBandwidthLimits(t.Context(), &operation_setting.PlaygroundSetting{
			CodeExecUploadBandwidthValue: 9, CodeExecUploadBandwidthUnit: "kbps",
			CodeExecDownloadBandwidthValue: 2, CodeExecDownloadBandwidthUnit: "kB/s",
		})
		ctx, cancel := context.WithTimeout(ctx, 1600*time.Millisecond)
		defer cancel()
		first := limitSandboxConn(ctx, &sandboxBandwidthTestConn{in: bytes.NewReader(make([]byte, 2000))})
		other := &sandboxBandwidthTestConn{in: bytes.NewReader(make([]byte, 2000))}
		second := limitSandboxConn(ctx, other)
		n, err := first.Write(make([]byte, 1125))
		require.NoError(t, err)
		require.Equal(t, 1125, n)
		n, err = second.Write(make([]byte, 1125))
		require.Error(t, err)
		assert.Zero(t, n)
		assert.Empty(t, other.out.Bytes())
		// Download has its own queue and does not inherit the upload debt.
		n, err = first.Read(make([]byte, 1000))
		require.NoError(t, err)
		require.Equal(t, 1000, n)
		n, err = second.Read(make([]byte, 2000))
		require.Error(t, err)
		assert.Zero(t, n)
	})
}

func TestSandboxSmallDownloadIsPacedEvenAfterIdleTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := withSandboxBandwidthLimits(t.Context(), &operation_setting.PlaygroundSetting{
			CodeExecUploadBandwidthValue: 2, CodeExecUploadBandwidthUnit: "kB/s",
			CodeExecDownloadBandwidthValue: 2, CodeExecDownloadBandwidthUnit: "kB/s",
		})
		// Simulate VM boot before its first network operation.
		time.Sleep(10 * time.Second)
		ctx, cancel := context.WithTimeout(ctx, time.Millisecond)
		defer cancel()
		conn := limitSandboxConn(ctx, &sandboxBandwidthTestConn{in: bytes.NewReader(make([]byte, 100))})
		n, err := conn.Read(make([]byte, 100))
		require.Error(t, err)
		assert.Zero(t, n, "idle time must not allow an unpaced first packet")
	})
}

// Only Read/Write are exercised here; no real network or wall-clock waits.
type sandboxBandwidthTestConn struct {
	net.Conn
	in  *bytes.Reader
	out bytes.Buffer
}

func (c *sandboxBandwidthTestConn) Read(p []byte) (int, error)  { return c.in.Read(p) }
func (c *sandboxBandwidthTestConn) Write(p []byte) (int, error) { return c.out.Write(p) }

func TestSandboxUploadStopsBeforeSendingBeyondSharedBudget(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	// Refill cannot satisfy the next byte before the context deadline.
	budget := rate.NewLimiter(0.000001, 4)
	first, second := &sandboxBandwidthTestConn{}, &sandboxBandwidthTestConn{}
	a := &sandboxRateLimitedConn{Conn: first, ctx: ctx, upload: budget}
	b := &sandboxRateLimitedConn{Conn: second, ctx: ctx, upload: budget}
	n, err := a.Write([]byte("ab"))
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	n, err = b.Write([]byte("cdef"))
	assert.Error(t, err)
	assert.Equal(t, 0, n)
	assert.Equal(t, "ab", first.out.String())
	assert.Empty(t, second.out.String())
}

func TestSandboxUploadChunksLargeWritesAndReportsPartialProgress(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	conn := &sandboxBandwidthTestConn{}
	limited := &sandboxRateLimitedConn{Conn: conn, ctx: ctx, upload: rate.NewLimiter(0.000001, 4)}
	n, err := limited.Write([]byte("abcdef"))
	assert.Error(t, err)
	assert.Equal(t, 4, n)
	assert.Equal(t, "abcd", conn.out.String())
}

func TestSandboxDownloadUsesIndependentBudgetAndDoesNotDeliverOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	conn := &sandboxBandwidthTestConn{in: bytes.NewReader([]byte("abcdefgh"))}
	limited := &sandboxRateLimitedConn{Conn: conn, ctx: ctx,
		upload: rate.NewLimiter(0.000001, 1), download: rate.NewLimiter(0.000001, 4)}
	require.True(t, limited.upload.Allow())
	buffer := make([]byte, 8)
	n, err := limited.Read(buffer)
	require.NoError(t, err)
	assert.Equal(t, "abcd", string(buffer[:n]))
	cancel()
	n, err = limited.Read(buffer)
	assert.ErrorIs(t, err, context.Canceled)
	assert.Zero(t, n)
}
