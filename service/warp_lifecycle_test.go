package service

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"

	"github.com/SlasshyOverhere/warp-sdk/warp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type lifecycleWarpClient struct {
	start func(context.Context) error
	stop  func() error
}

func (c *lifecycleWarpClient) Start(ctx context.Context) error { return c.start(ctx) }
func (c *lifecycleWarpClient) Stop() error                     { return c.stop() }
func (c *lifecycleWarpClient) SOCKSAddr() netip.AddrPort {
	return netip.MustParseAddrPort("127.0.0.1:19281")
}
func (c *lifecycleWarpClient) Rotate(context.Context) (netip.Addr, netip.Addr, error) {
	return netip.Addr{}, netip.Addr{}, errors.New("rotation not expected")
}

func TestWarpStartupTimeoutCancelsAndDrainsTheSDKBeforeReturning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parent, cancel := context.WithCancel(context.Background())
		defer cancel()
		var sdkContext context.Context
		exited := make(chan struct{})
		client := &lifecycleWarpClient{
			start: func(ctx context.Context) error {
				sdkContext = ctx
				defer close(exited)
				<-ctx.Done()
				return ctx.Err()
			},
			// SDK Stop closes sockets, but does not cancel an in-progress Start.
			stop: func() error { return nil },
		}
		previous := newWarpRuntimeClient
		newWarpRuntimeClient = func(warp.Config) (warpRuntimeClient, error) { return client, nil }
		defer func() { newWarpRuntimeClient = previous }()
		inst := &warpTunnelInstance{channelID: 98371, status: "starting"}
		warpMu.Lock()
		warpInstances[inst.channelID] = inst
		warpMu.Unlock()
		defer StopWarpForChannel(inst.channelID)

		err := runWarpSession(parent, inst, "unused-fixture-directory")

		require.ErrorContains(t, err, "bring-up timed out")
		require.NotNil(t, sdkContext)
		assert.ErrorIs(t, sdkContext.Err(), context.Canceled, "a timed-out SDK Start must not outlive its session")
		assert.NoError(t, parent.Err(), "only the failed session should be cancelled")
		select {
		case <-exited:
		default:
			t.Error("SDK Start was not drained before a replacement session could begin")
		}
	})
}

func TestWarpStartupAllowsRegistrationAndAllConfiguredEndpointHandshakes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		previous := newWarpRuntimeClient
		newWarpRuntimeClient = func(warp.Config) (warpRuntimeClient, error) {
			return &lifecycleWarpClient{
				start: func(ctx context.Context) error {
					// One registration request and six 8-second endpoint attempts
					// fit the SDK's documented per-operation budgets, not 45 seconds.
					select {
					case <-time.After(30*time.Second + 6*8*time.Second):
						return errors.New("fixture endpoint handshakes exhausted")
					case <-ctx.Done():
						return ctx.Err()
					}
				},
				stop: func() error { return nil },
			}, nil
		}
		defer func() { newWarpRuntimeClient = previous }()
		inst := &warpTunnelInstance{channelID: 98372, status: "starting"}
		warpMu.Lock()
		warpInstances[inst.channelID] = inst
		warpMu.Unlock()
		defer StopWarpForChannel(inst.channelID)

		err := runWarpSession(t.Context(), inst, "unused-fixture-directory")

		require.ErrorContains(t, err, "fixture endpoint handshakes exhausted")
		assert.NotContains(t, err.Error(), "bring-up timed out")
	})
}

func TestPauseUnifiedTunnelAlsoCancelsWarpWithoutRemovingAssignment(t *testing.T) {
	const channelID = 98373
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	warpMu.Lock()
	warpInstances[channelID] = &warpTunnelInstance{channelID: channelID, cancel: cancel, status: "starting"}
	warpMu.Unlock()
	t.Cleanup(func() { StopWarpForChannel(channelID) })

	PauseUnifiedTunnelForChannel(channelID)

	assert.ErrorIs(t, ctx.Err(), context.Canceled)
	assert.Equal(t, "stopped", GetWarpStatus(channelID).Status)
}
