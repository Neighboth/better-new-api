package service

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func resetSandboxGovernorForTest(t *testing.T) {
	t.Helper()
	sandboxGovernor.mu.Lock()
	oldRAM := sandboxGovernor.activeRAMMB
	oldCPU := sandboxGovernor.activeCPUPercent
	sandboxGovernor.activeRAMMB = 0
	sandboxGovernor.activeCPUPercent = 0
	sandboxGovernor.mu.Unlock()
	t.Cleanup(func() {
		sandboxGovernor.mu.Lock()
		sandboxGovernor.activeRAMMB = oldRAM
		sandboxGovernor.activeCPUPercent = oldCPU
		sandboxGovernor.mu.Unlock()
	})
}

func TestAcquireSandboxSlotRejectsContainerLargerThanGlobalBudget(t *testing.T) {
	resetSandboxGovernorForTest(t)
	setting := &operation_setting.PlaygroundSetting{
		CodeExecPerContainerRAMMB:      4096,
		CodeExecGlobalMaxRAMMB:         2048,
		CodeExecPerContainerCPUPercent: 100,
		CodeExecGlobalMaxCPUPercent:    80,
	}

	release, err := acquireSandboxSlot(setting)
	require.ErrorIs(t, err, ErrSandboxResourceLimitInvalid)
	assert.Nil(t, release)

	sandboxGovernor.mu.Lock()
	defer sandboxGovernor.mu.Unlock()
	assert.Zero(t, sandboxGovernor.activeRAMMB)
	assert.Zero(t, sandboxGovernor.activeCPUPercent)
}

func TestAcquireSandboxSlotAccountsAndReleasesAggregateBudget(t *testing.T) {
	resetSandboxGovernorForTest(t)
	setting := &operation_setting.PlaygroundSetting{
		CodeExecPerContainerRAMMB:      256,
		CodeExecGlobalMaxRAMMB:         512,
		CodeExecPerContainerCPUPercent: 25,
		CodeExecGlobalMaxCPUPercent:    50,
	}

	first, err := acquireSandboxSlot(setting)
	require.NoError(t, err)
	second, err := acquireSandboxSlot(setting)
	require.NoError(t, err)
	third, err := acquireSandboxSlot(setting)
	require.ErrorIs(t, err, ErrSandboxBusy)
	assert.Nil(t, third)

	second()
	third, err = acquireSandboxSlot(setting)
	require.NoError(t, err)
	third()
	first()

	sandboxGovernor.mu.Lock()
	defer sandboxGovernor.mu.Unlock()
	assert.Zero(t, sandboxGovernor.activeRAMMB)
	assert.Zero(t, sandboxGovernor.activeCPUPercent)
}

func TestRenderPlaygroundArtifactRejectsUnsafeOrOversizedRequestBeforeExecution(t *testing.T) {
	validFiles := map[string]string{"index.php": "<?php echo 'ok';"}
	tests := []struct {
		name    string
		files   map[string]string
		env     map[string]string
		entry   string
		options RenderArtifactOptions
	}{
		{
			name:    "path traversal in emulated path",
			files:   validFiles,
			options: RenderArtifactOptions{Path: "../escape"},
		},
		{
			name:    "invalid method",
			files:   validFiles,
			options: RenderArtifactOptions{Method: "GET\nEVIL"},
		},
		{
			name: "too many files",
			files: func() map[string]string {
				files := make(map[string]string, maxArtifactFiles+1)
				for i := 0; i < maxArtifactFiles+1; i++ {
					files[fmt.Sprintf("file%04d.txt", i)] = "x"
				}
				return files
			}(),
		},
		{
			name:  "oversized file",
			files: map[string]string{"big.txt": strings.Repeat("x", maxArtifactFileBytes+1)},
		},
		{
			name:  "too many environment variables",
			files: validFiles,
			env:   map[string]string{},
		},
		{
			name:    "too many query fields",
			files:   validFiles,
			options: RenderArtifactOptions{Query: map[string]string{}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "too many environment variables" {
				tc.env = make(map[string]string, maxArtifactEnvKeys+1)
				for i := 0; i < maxArtifactEnvKeys+1; i++ {
					tc.env[fmt.Sprintf("K%04d", i)] = "v"
				}
			}
			if tc.name == "too many query fields" {
				tc.options.Query = make(map[string]string, maxArtifactFormFields+1)
				for i := 0; i < maxArtifactFormFields+1; i++ {
					tc.options.Query[fmt.Sprintf("k%04d", i)] = "v"
				}
			}
			_, err := RenderPlaygroundArtifact(context.Background(), t.TempDir(), tc.files, tc.env, tc.entry, tc.options)
			require.ErrorIs(t, err, ErrSandboxArtifactInvalid)
		})
	}
}
