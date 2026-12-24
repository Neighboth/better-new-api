//go:build linux

package service

import (
	"context"
	"os"
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// TestStartTorRuntimeLiveEgressLinux boots the real tor binary installed on
// the host/container, waits for the 100% bootstrap, verifies real public
// egress through the SOCKS5 endpoint via the shared ipify probe, registers
// the pool row, and then stops the transport and removes the row.
//
// Opt-in because it needs the tor binary, a working network and several
// minutes of directory fetch:
//
//	TOR_VERIFY=1 go test -run TestStartTorRuntimeLiveEgressLinux -count=1 -v
func TestStartTorRuntimeLiveEgressLinux(t *testing.T) {
	if os.Getenv("TOR_VERIFY") != "1" {
		t.Skip("set TOR_VERIFY=1 with the tor binary installed to verify live Tor egress")
	}
	if _, err := torBinaryPath(); err != nil {
		t.Skipf("tor binary unavailable: %v", err)
	}

	previousDB := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.ProxyPoolProxy{}, &model.ProxyPoolAssignment{}, &model.ProxyPoolEvent{}))
	model.DB = db
	t.Cleanup(func() {
		_, _ = StopTorRuntime()
		model.DB = previousDB
	})

	status, err := StartTorRuntime(context.Background())
	require.NoError(t, err, "tor must bootstrap and verify real egress")
	assert.True(t, status.Running)
	assert.NotZero(t, status.SocksPort)
	assert.NotEmpty(t, status.EgressIP, "the ipify probe must report the Tor exit address")
	assert.NotZero(t, status.ProxyID)

	registered, err := model.GetProxyPoolProxy(status.ProxyID)
	require.NoError(t, err)
	assert.Equal(t, "tor", registered.ProxyType)
	assert.Equal(t, status.EgressIP, registered.EgressIP)

	_, err = StopTorRuntime()
	require.NoError(t, err)
	after := GetTorRuntimeStatus()
	assert.False(t, after.Running)
	_, err = model.GetProxyPoolProxy(status.ProxyID)
	require.Error(t, err, "the pool row must be removed after stop")
}
