package service

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWorkspaceSnapshotRejectsMalformedMetadata(t *testing.T) {
	for _, meta := range []sandboxSnapshotEntry{
		{Kind: "directory", Path: "dir", Size: 1},
		{Kind: "directory", Path: "dir", Link: "outside"},
		{Kind: "file", Path: "file", Link: "outside"},
		{Kind: "link", Path: "link", Link: "file", Size: 4, Exec: true},
		{Kind: "end", Path: "unexpected"},
	} {
		t.Run(meta.Kind+meta.Path+meta.Link, func(t *testing.T) {
			root, err := os.OpenRoot(t.TempDir())
			require.NoError(t, err)
			defer root.Close()
			var stream bytes.Buffer
			data, err := common.Marshal(meta)
			require.NoError(t, err)
			require.NoError(t, writeSandboxBrokerFrame(&stream, data))
			require.NoError(t, writeSandboxBrokerFrame(&stream, []byte(`{"kind":"end"}`)))
			require.Error(t, readSandboxSnapshot(&stream, root, 1024))
		})
	}
}

func TestWorkspaceSnapshotRoundTripPreservesPackageFilesAndDeletesOldFiles(t *testing.T) {
	source, destination := t.TempDir(), t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(source, "package"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(source, "package", "cli"), []byte("#!/bin/sh\necho installed\n"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(destination, "old"), []byte("removed"), 0o600))
	src, err := os.OpenRoot(source)
	require.NoError(t, err)
	defer src.Close()
	var stream bytes.Buffer
	require.NoError(t, writeSandboxSnapshot(src, &stream, 1024))
	stage := t.TempDir()
	dst, err := os.OpenRoot(stage)
	require.NoError(t, err)
	t.Cleanup(func() { _ = dst.Close() })
	require.NoError(t, readSandboxSnapshot(&stream, dst, 1024))
	require.NoError(t, replaceSandboxWorkspace(dst, destination, 1024))
	require.NoError(t, dst.Close())
	data, err := os.ReadFile(filepath.Join(destination, "package", "cli"))
	require.NoError(t, err)
	assert.Equal(t, "#!/bin/sh\necho installed\n", string(data))
	_, err = os.Stat(filepath.Join(destination, "old"))
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func TestWorkspaceSnapshotRejectsTraversalDuplicatesTruncationAndQuota(t *testing.T) {
	for _, tc := range []struct {
		name, path, body string
		size, quota      int64
		duplicate        bool
	}{
		{name: "traversal", path: "../escape", quota: 10},
		{name: "absolute", path: "/escape", quota: 10},
		{name: "duplicate", path: "file", quota: 10, duplicate: true},
		{name: "truncated", path: "file", body: "a", size: 2, quota: 10},
		{name: "quota", path: "file", size: 11, quota: 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, err := os.OpenRoot(t.TempDir())
			require.NoError(t, err)
			defer root.Close()
			var stream bytes.Buffer
			meta, err := common.Marshal(sandboxSnapshotEntry{Kind: "file", Path: tc.path, Size: tc.size})
			require.NoError(t, err)
			require.NoError(t, writeSandboxBrokerFrame(&stream, meta))
			_, err = io.WriteString(&stream, tc.body)
			require.NoError(t, err)
			if tc.duplicate {
				require.NoError(t, writeSandboxBrokerFrame(&stream, meta))
			}
			require.Error(t, readSandboxSnapshot(&stream, root, tc.quota))
		})
	}
}
