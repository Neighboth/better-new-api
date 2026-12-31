//go:build linux

package service

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPrivateContainerSandboxBootstrap(t *testing.T) {
	if os.Getenv("PLAYGROUND_CONTAINER_BOOTSTRAP_TEST") != "1" {
		t.Skip("requires a disposable root-started Linux container with a private writable cgroup v2 namespace")
	}
	require.Equal(t, 0, os.Geteuid())
	require.NoError(t, PrepareRuntimeDataOwnership())
	require.Equal(t, 10001, os.Geteuid())
	require.Equal(t, 10001, os.Getegid())
	require.Equal(t, "/sys/fs/cgroup/playground", os.Getenv("PLAYGROUND_SANDBOX_CGROUP_ROOT"))
	setting := *operation_setting.GetPlaygroundSetting()
	setting.CodeExecPerContainerRAMMB = 128
	setting.CodeExecPerContainerCPUPercent = 50
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, stderr, exit, err := runSandboxWorker(ctx, SandboxExecRequest{Language: "python", Code: "import os\nassert os.getuid()==0\nassert not os.path.exists('/data')\nassert not os.path.exists('/run/docker.sock')\nprint('isolated guest ready')"}, t.TempDir(), 1024*1024, &setting)
	require.NoError(t, err, stderr)
	assert.Zero(t, exit, stderr)
	assert.Contains(t, out, "isolated guest ready")
}
