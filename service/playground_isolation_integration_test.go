//go:build linux

package service

import (
	"context"
	"runtime"
	"testing"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSandboxExecutesBasicCodeInsideIsolation(t *testing.T) {
	if runtime.GOOS != "linux" || detectBwrapBinary() == "" {
		t.Skip("requires Linux user namespaces and bubblewrap")
	}
	requireLinuxSandboxAcceptance(t)
	settings := operation_setting.GetPlaygroundSetting()
	previous := *settings
	t.Cleanup(func() { *settings = previous })
	settings.CodeExecutionEnabled = true
	for _, tc := range []struct{ language, code string }{
		{"javascript", "console.log(1 + 1)"},
		{"python", "print(1 + 1)"},
		{"shell", "echo $((1 + 1))"},
	} {
		t.Run(tc.language, func(t *testing.T) {
			result, err := ExecutePlaygroundCode(context.Background(), SandboxExecRequest{
				UserID: 1, ChatUUID: "isolation-regression", Language: tc.language,
				Code: tc.code, WorkspaceDir: t.TempDir(),
			})
			require.NoError(t, err)
			require.NotNil(t, result)
			assert.Equal(t, 0, result.ExitCode, result.Stderr)
			assert.Equal(t, "2\n", result.Stdout)
			assert.Equal(t, "bwrap", result.RuntimeTier)
		})
	}
}
