package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSandboxRejectsEveryRuntimeWithoutOSIsolation(t *testing.T) {
	sandboxBwrapMu.Lock()
	oldBin := sandboxBwrapBin
	oldRetryAt := sandboxBwrapRetryAt
	sandboxBwrapBin = ""
	sandboxBwrapRetryAt = time.Now().Add(time.Hour)
	sandboxBwrapMu.Unlock()
	t.Cleanup(func() {
		sandboxBwrapMu.Lock()
		sandboxBwrapBin = oldBin
		sandboxBwrapRetryAt = oldRetryAt
		sandboxBwrapMu.Unlock()
	})
	for _, lang := range []string{"go", "python", "javascript", "php", "ruby", "lua", "sql", "shell", "wasm"} {
		t.Run(lang, func(t *testing.T) {
			_, _, _, err := runSandboxWorker(context.Background(), SandboxExecRequest{Language: lang}, t.TempDir(), 1024, operation_setting.GetPlaygroundSetting())
			require.ErrorContains(t, err, "OS isolation is required")
			assert.ErrorIs(t, err, ErrSandboxUnavailable)
		})
	}
}

func TestWorkspaceCopyRejectsEscapeLinksAndPreservesExternalFiles(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	external := filepath.Join(t.TempDir(), "secret")
	require.NoError(t, os.WriteFile(external, []byte("must-not-copy"), 0o600))
	if err := os.Symlink(external, filepath.Join(src, "escape")); err != nil {
		t.Skip("symlink privilege unavailable")
	}
	require.ErrorContains(t, copySandboxWorkspace(src, dst, 1024), "links are not permitted")
	_, err := os.Stat(filepath.Join(dst, "escape"))
	assert.True(t, os.IsNotExist(err))
	data, err := os.ReadFile(external)
	require.NoError(t, err)
	assert.Equal(t, "must-not-copy", string(data))
}

func TestWorkspaceCopyEnforcesQuotaAndCopiesRegularArtifacts(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(src, "result.txt"), []byte("hello"), 0o600))
	require.ErrorContains(t, copySandboxWorkspace(src, dst, 4), "quota")
	require.NoError(t, copySandboxWorkspace(src, dst, 5))
	data, err := os.ReadFile(filepath.Join(dst, "result.txt"))
	require.NoError(t, err)
	assert.Equal(t, "hello", string(data))
}

func TestSandboxOutputIsBoundedWhileConsumingAllBytes(t *testing.T) {
	b := &boundedSandboxBuffer{limit: 4}
	n, err := b.Write([]byte("12345678"))
	require.NoError(t, err)
	assert.Equal(t, 8, n)
	assert.Equal(t, "1234", b.String())
	assert.True(t, b.truncated)
	n, err = b.Write([]byte("more"))
	require.NoError(t, err)
	assert.Equal(t, 4, n)
	assert.Equal(t, 4, b.Len())
}

func TestWorkspaceCopyPreservesExecutablePackageEntryPoints(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	path := filepath.Join(src, "package-tool")
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\necho package-ok\n"), 0o700))
	require.NoError(t, copySandboxWorkspace(src, dst, 1024))
	info, err := os.Stat(filepath.Join(dst, "package-tool"))
	require.NoError(t, err)
	if info.Mode().Perm()&0o111 == 0 && os.PathSeparator != '\\' {
		t.Fatal("installed package entry point lost its executable permission")
	}
}
