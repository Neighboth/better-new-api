//go:build linux

package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestRuntimeRootFallsBackWhenCwdUnwritableLinux reproduces the R05 production
// layout on a real Linux host: the process runs as an unprivileged UID and
// its working directory is a root-owned 755 directory (what a bind-mounted
// /data pinned to user "10001:10001" looks like from inside the container).
// EnsureWritableRuntimeRoot must move the process to a writable fallback root
// before any relative uploads path is resolved, and the exact watermark
// directory upload path must then succeed inside that fallback root.
//
// The test is opt-in because it needs a deliberately hostile fixture:
//
//	/data-r05  owned by root:root, mode 0755, process uid != 0
//
// Run it with: LINUX_VERIFY_UNWRITABLE_CWD=1 go test -run TestRuntimeRootFallsBack
func TestRuntimeRootFallsBackWhenCwdUnwritableLinux(t *testing.T) {
	if os.Getenv("LINUX_VERIFY_UNWRITABLE_CWD") != "1" {
		t.Skip("set LINUX_VERIFY_UNWRITABLE_CWD=1 and run inside a container with a root-owned /data-r05 as an unprivileged user")
	}
	const hostile = "/data-r05"
	info, err := os.Stat(hostile)
	require.NoError(t, err, "fixture directory %s must exist", hostile)
	require.True(t, info.IsDir())

	// Fixture sanity: the hostile directory must really be unwritable for us.
	require.Error(t, probeWritableStorageDir(hostile),
		"%s is writable for uid=%d; the fixture does not reproduce R05", hostile, os.Getuid())

	previous, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(hostile))
	t.Cleanup(func() { _ = os.Chdir(previous) })

	root, changed := EnsureWritableRuntimeRoot()
	require.True(t, changed, "the runtime root fallback must trigger for an unwritable working directory")
	cwd, err := os.Getwd()
	require.NoError(t, err)
	require.Equal(t, root, cwd, "the process must actually live in the fallback root")

	// The exact watermark preflight the R05 handler runs on every upload.
	require.NoError(t, EnsureWritableStorageDir(VideoWatermarkDir))

	// And the exact O_EXCL logo write UploadVideoWatermarkLogo performs.
	logo := filepath.Join(VideoWatermarkDir, "logo_verify_test.png")
	file, err := os.OpenFile(logo, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	require.NoError(t, err)
	_, writeErr := file.Write([]byte("logo"))
	closeErr := file.Close()
	require.NoError(t, writeErr)
	require.NoError(t, closeErr)
	require.NoError(t, os.Remove(logo))
}
