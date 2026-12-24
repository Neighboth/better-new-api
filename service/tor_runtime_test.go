package service

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// fakeTorProcess emulates a tor process: it prints a bootstrap line and stays
// alive until killed, like a real daemon with a working SOCKS port.
type fakeTorProcess struct {
	stdout io.Reader
	done   chan struct{}
	once   sync.Once
}

func (f *fakeTorProcess) Stdout() io.Reader { return f.stdout }
func (f *fakeTorProcess) Kill()             { f.once.Do(func() { close(f.done) }) }
func (f *fakeTorProcess) Wait() error {
	<-f.done
	return nil
}

func newFakeTorProcess(bootstrapLine string) *fakeTorProcess {
	reader, writer := io.Pipe()
	proc := &fakeTorProcess{stdout: reader, done: make(chan struct{})}
	go func() {
		_, _ = writer.Write([]byte("Nov 01 00:00:00.000 [notice] " + bootstrapLine + "\n"))
	}()
	return proc
}

func setupTorRuntimeTestDB(t *testing.T) {
	t.Helper()
	previous := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.ProxyPoolProxy{}, &model.ProxyPoolAssignment{}, &model.ProxyPoolEvent{}))
	model.DB = db
	t.Cleanup(func() {
		model.DB = previous
		torState.mu.Lock()
		torState.running = false
		torState.socksPort = 0
		torState.egressIP = ""
		torState.proxyID = 0
		torState.lastError = ""
		if torState.cancel != nil {
			torState.cancel()
		}
		torState.cancel = nil
		torState.mu.Unlock()
	})
}

func TestStartTorRuntimeRegistersVerifiedProxy(t *testing.T) {
	setupTorRuntimeTestDB(t)
	torBinaryPath = func() (string, error) { return "/usr/bin/tor", nil }
	torSpawnProcess = func(ctx context.Context, bin string, args []string) (torProcessHandle, error) {
		require.Contains(t, args, "--SocksPort")
		require.Contains(t, args, "--DataDirectory")
		require.Contains(t, args, "notice stdout")
		found := false
		for _, arg := range args {
			if strings.HasPrefix(arg, "127.0.0.1:") {
				found = true
			}
		}
		require.True(t, found, "SocksPort must bind a loopback address, got %v", args)
		return newFakeTorProcess("Bootstrapped 100% (done): DONE"), nil
	}
	torEgressCheck = func(ctx context.Context, socksPort int) (string, error) {
		return "203.0.113.24", nil
	}
	t.Cleanup(func() {
		torBinaryPath = func() (string, error) { return defaultTorBinaryPath() }
		torSpawnProcess = func(ctx context.Context, bin string, args []string) (torProcessHandle, error) {
			return defaultTorSpawn(ctx, bin, args)
		}
		torEgressCheck = defaultTorEgressCheck
	})

	status, err := StartTorRuntime(context.Background())
	require.NoError(t, err)
	assert.True(t, status.Running)
	assert.NotZero(t, status.SocksPort)
	assert.Equal(t, "203.0.113.24", status.EgressIP)
	assert.NotZero(t, status.ProxyID)

	registered, err := model.GetProxyPoolProxy(status.ProxyID)
	require.NoError(t, err)
	assert.Equal(t, "tor", registered.ProxyType)
	assert.True(t, registered.Enabled)
	assert.Equal(t, "ok", registered.LastTestStatus)
	assert.Contains(t, registered.URL, "socks5://127.0.0.1:")

	// A second start is a no-op while the transport is already running.
	again, err := StartTorRuntime(context.Background())
	require.NoError(t, err)
	assert.Equal(t, status.ProxyID, again.ProxyID)
}

func TestStopTorRuntimeRemovesPoolRow(t *testing.T) {
	setupTorRuntimeTestDB(t)
	torBinaryPath = func() (string, error) { return "/usr/bin/tor", nil }
	proc := newFakeTorProcess("Bootstrapped 100% (done): DONE")
	torSpawnProcess = func(ctx context.Context, bin string, args []string) (torProcessHandle, error) {
		return proc, nil
	}
	torEgressCheck = func(ctx context.Context, socksPort int) (string, error) {
		return "198.51.100.7", nil
	}
	t.Cleanup(func() {
		torBinaryPath = func() (string, error) { return defaultTorBinaryPath() }
		torSpawnProcess = func(ctx context.Context, bin string, args []string) (torProcessHandle, error) {
			return defaultTorSpawn(ctx, bin, args)
		}
		torEgressCheck = defaultTorEgressCheck
	})

	status, err := StartTorRuntime(context.Background())
	require.NoError(t, err)
	require.True(t, status.Running)

	_, err = StopTorRuntime()
	require.NoError(t, err)
	after := GetTorRuntimeStatus()
	assert.False(t, after.Running)
	assert.Zero(t, after.EgressIP)

	_, err = model.GetProxyPoolProxy(status.ProxyID)
	require.Error(t, err)
}

func TestStartTorRuntimeFailsWithoutBinary(t *testing.T) {
	setupTorRuntimeTestDB(t)
	torBinaryPath = func() (string, error) { return "", errors.New("tor binary is not installed") }
	t.Cleanup(func() {
		torBinaryPath = func() (string, error) { return defaultTorBinaryPath() }
	})

	_, err := StartTorRuntime(context.Background())
	require.Error(t, err)
	assert.False(t, GetTorRuntimeStatus().Running)
}

func TestStartTorRuntimeFailsClosedWhenEgressCheckFails(t *testing.T) {
	setupTorRuntimeTestDB(t)
	torBinaryPath = func() (string, error) { return "/usr/bin/tor", nil }
	proc := newFakeTorProcess("Bootstrapped 100% (done): DONE")
	torSpawnProcess = func(ctx context.Context, bin string, args []string) (torProcessHandle, error) {
		return proc, nil
	}
	torEgressCheck = func(ctx context.Context, socksPort int) (string, error) {
		return "", errors.New("circuit has no usable exit")
	}
	t.Cleanup(func() {
		torBinaryPath = func() (string, error) { return defaultTorBinaryPath() }
		torSpawnProcess = func(ctx context.Context, bin string, args []string) (torProcessHandle, error) {
			return defaultTorSpawn(ctx, bin, args)
		}
		torEgressCheck = defaultTorEgressCheck
	})

	_, err := StartTorRuntime(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "egress check failed")
	assert.False(t, GetTorRuntimeStatus().Running)

	// Nothing was registered when egress could not be verified.
	var count int64
	require.NoError(t, model.DB.Model(&model.ProxyPoolProxy{}).Where("proxy_type = ?", "tor").Count(&count).Error)
	assert.Zero(t, count)
}
