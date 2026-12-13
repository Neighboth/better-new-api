package service

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
	"gorm.io/gorm"
)

func TestStallCaptureRejectsSharedDirectory(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o750))
	stop, err := StartStallCapture(dir)
	if stop != nil {
		defer stop()
	}
	require.Error(t, err)
	files, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, files)
}

func TestStallCaptureDuringPoolAndConfigurationContention(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o700))
	t.Setenv("STALL_FIXTURE_VALUE", "private-fixture-1234")
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	conn, err := pool.Conn(t.Context())
	require.NoError(t, err)
	defer conn.Close()
	oldDB, oldLog := model.DB, model.LOG_DB
	model.DB, model.LOG_DB = db, db
	defer func() { model.DB, model.LOG_DB = oldDB, oldLog }()

	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC)
	require.NoError(t, err)
	defer unix.Close(fd)
	_, err = unix.InotifyAddWatch(fd, dir, unix.IN_MOVED_TO)
	require.NoError(t, err)
	stop, err := StartStallCapture(dir)
	require.NoError(t, err)
	defer stop()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	waiter := make(chan error, 1)
	go func() { waiter <- pool.PingContext(ctx) }()
	require.Eventually(t, func() bool { return pool.Stats().WaitCount == 1 }, time.Second, time.Millisecond)
	common.OptionMapRWMutex.Lock()
	defer common.OptionMapRWMutex.Unlock()
	require.NoError(t, syscall.Kill(os.Getpid(), syscall.SIGUSR1))
	n, err := unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 5000)
	require.NoError(t, err)
	require.Equal(t, 1, n, "no complete snapshot while the pool and configuration lock were unavailable")
	files, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, files, 1)
	info, err := files[0].Info()
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	data, err := os.ReadFile(filepath.Join(dir, files[0].Name()))
	require.NoError(t, err)
	var snapshot struct {
		UTC        time.Time `json:"utc"`
		Goroutines int       `json:"goroutines"`
		HeapBytes  uint64    `json:"heap_bytes"`
		Pools      map[string]struct {
			InUse int `json:"in_use"`
			Waits int `json:"wait_count"`
		} `json:"pools"`
	}
	require.NoError(t, common.Unmarshal(data, &snapshot))
	assert.False(t, snapshot.UTC.IsZero())
	assert.Positive(t, snapshot.Goroutines)
	assert.Positive(t, snapshot.HeapBytes)
	assert.Len(t, snapshot.Pools, 1, "a shared DB/log pool must not be double counted")
	assert.Equal(t, 1, snapshot.Pools["main"].InUse)
	assert.Equal(t, 1, snapshot.Pools["main"].Waits)
	assert.Contains(t, string(data), "database/sql.(*DB).conn")
	assert.NotContains(t, string(data), "private-fixture-1234")
	assert.NotContains(t, string(data), ".go:")
	assert.NotContains(t, string(data), "0x")
	cancel()
	assert.ErrorIs(t, <-waiter, context.Canceled)
}
