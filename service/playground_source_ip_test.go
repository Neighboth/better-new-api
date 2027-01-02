package service

import (
	"context"
	"net/netip"
	"testing"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSandboxIPPoolAllocatesLargeIPv6PrefixesWithoutExpansion(t *testing.T) {
	setting := &operation_setting.PlaygroundSetting{CodeExecSourceIPPool: "2606:4700:1234::/48\n8.8.8.8"}
	first, releaseFirst, err := withSandboxSourceIPs(context.Background(), 1, setting)
	require.NoError(t, err)
	t.Cleanup(releaseFirst)
	second, releaseSecond, err := withSandboxSourceIPs(context.Background(), 2, setting)
	require.NoError(t, err)
	t.Cleanup(releaseSecond)
	a := first.Value(sandboxSourceIPKey{}).(sandboxSourceIPs).addresses
	b := second.Value(sandboxSourceIPKey{}).(sandboxSourceIPs).addresses
	require.Len(t, a, 2)
	require.Len(t, b, 2)
	assert.Equal(t, a[0], b[0], "a single IPv4 address is shared when exhausted")
	assert.NotEqual(t, a[1], b[1], "unused IPv6 addresses are allocated first")
	assert.True(t, netip.MustParsePrefix("2606:4700:1234::/48").Contains(a[1]))
	releaseFirst()
	releaseFirst() // A duplicate release cannot release another execution's lease.
	sandboxSourceLeases.Lock()
	assert.Equal(t, 1, sandboxSourceLeases.used[b[0]])
	sandboxSourceLeases.Unlock()
}

func TestSandboxIPv4PoolSkipsNetworkAndBroadcast(t *testing.T) {
	setting := &operation_setting.PlaygroundSetting{CodeExecSourceIPPool: "8.8.8.0/30"}
	first, releaseFirst, err := withSandboxSourceIPs(context.Background(), 10, setting)
	require.NoError(t, err)
	t.Cleanup(releaseFirst)
	second, releaseSecond, err := withSandboxSourceIPs(context.Background(), 11, setting)
	require.NoError(t, err)
	t.Cleanup(releaseSecond)
	a := first.Value(sandboxSourceIPKey{}).(sandboxSourceIPs).addresses[0]
	b := second.Value(sandboxSourceIPKey{}).(sandboxSourceIPs).addresses[0]
	assert.NotEqual(t, a, b)
	assert.Contains(t, []string{"8.8.8.1", "8.8.8.2"}, a.String())
	assert.Contains(t, []string{"8.8.8.1", "8.8.8.2"}, b.String())
}

func TestSandboxSourcePoolRequiresConfigurationWhenServerIPIsDisabled(t *testing.T) {
	_, _, err := withSandboxSourceIPs(context.Background(), 1, &operation_setting.PlaygroundSetting{})
	require.ErrorIs(t, err, ErrSandboxResourceLimitInvalid)
	ctx, release, err := withSandboxSourceIPs(context.Background(), 1, &operation_setting.PlaygroundSetting{CodeExecUseServerIP: true})
	require.NoError(t, err)
	defer release()
	assert.Nil(t, ctx.Value(sandboxSourceIPKey{}))
}
