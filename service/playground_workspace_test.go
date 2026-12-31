package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSandboxWorkspaceLockCancellationAndAccountChatSeparation(t *testing.T) {
	base := t.TempDir()
	chat := filepath.Join(base, "1", "chat")
	release, err := LockSandboxWorkspace(context.Background(), chat)
	require.NoError(t, err)
	defer release()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = LockSandboxWorkspace(ctx, chat)
	require.ErrorIs(t, err, context.Canceled)
	other, err := LockSandboxWorkspace(context.Background(), filepath.Join(base, "2", "chat"))
	require.NoError(t, err)
	other()
	other, err = LockSandboxWorkspace(context.Background(), filepath.Join(base, "1", "other"))
	require.NoError(t, err)
	other()
}

func TestSandboxWorkspaceUploadReplacementDoesNotConsumeOldBytesTwice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "workspace")
	require.NoError(t, WriteSandboxWorkspaceFile(path, "result", []byte("12345"), 5))
	require.NoError(t, WriteSandboxWorkspaceFile(path, "result", []byte("67890"), 5))
	require.ErrorIs(t, WriteSandboxWorkspaceFile(path, "extra", []byte("1"), 5), ErrSandboxWorkspaceFull)
	data, err := ReadSandboxWorkspaceFile(path, "result", 5)
	require.NoError(t, err)
	assert.Equal(t, "67890", string(data))
}

func TestWorkspaceCopySupportsContainedPackageBinLinks(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(src, "node_modules", ".bin"), 0o700))
	require.NoError(t, os.MkdirAll(filepath.Join(src, "node_modules", "pkg"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(src, "node_modules", "pkg", "cli.js"), []byte("package"), 0o700))
	if err := os.Symlink("../pkg/cli.js", filepath.Join(src, "node_modules", ".bin", "tool")); err != nil {
		t.Skip("symlink privilege unavailable")
	}
	require.NoError(t, copySandboxWorkspace(src, dst, 1024))
	target, err := os.Readlink(filepath.Join(dst, "node_modules", ".bin", "tool"))
	require.NoError(t, err)
	assert.Equal(t, "../pkg/cli.js", target)
	data, err := ReadSandboxWorkspaceFile(dst, "node_modules/.bin/tool", 1024)
	assert.Error(t, err, "download API must not follow even a contained file link")
	assert.Empty(t, data)
}

func TestWorkspaceCopyDoesNotFollowDestinationLinks(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	secret := filepath.Join(t.TempDir(), "secret")
	require.NoError(t, os.WriteFile(secret, []byte("private"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(src, "output"), []byte("new"), 0o600))
	if err := os.Symlink(secret, filepath.Join(dst, "output")); err != nil {
		t.Skip("symlink privilege unavailable")
	}
	require.NoError(t, copySandboxWorkspace(src, dst, 1024))
	data, err := os.ReadFile(secret)
	require.NoError(t, err)
	assert.Equal(t, "private", string(data))
}

func TestWorkspaceSnapshotPersistsDeletionsAndPreservesPreviousStateOnQuotaFailure(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dst, "removed"), []byte("old"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(src, "new"), []byte("12345"), 0o600))
	require.ErrorIs(t, copySandboxWorkspace(src, dst, 4), ErrSandboxWorkspaceFull)
	data, err := os.ReadFile(filepath.Join(dst, "removed"))
	require.NoError(t, err)
	assert.Equal(t, "old", string(data))
	require.NoError(t, copySandboxWorkspace(src, dst, 5))
	_, err = os.Stat(filepath.Join(dst, "removed"))
	assert.ErrorIs(t, err, os.ErrNotExist)
	data, err = os.ReadFile(filepath.Join(dst, "new"))
	require.NoError(t, err)
	assert.Equal(t, "12345", string(data))
}
