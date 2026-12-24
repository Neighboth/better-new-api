package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fixturePsiphonArtifact(path, content string) psiphonArtifact {
	hash := sha256.Sum256([]byte(content))
	return psiphonArtifact{path, int64(len(content)), hex.EncodeToString(hash[:])}
}

func TestPsiphonRuntimeInstallsVerifiedBytesAtomicallyAndReusesCache(t *testing.T) {
	binary := fixturePsiphonArtifact("linux/client", "fixture executable")
	license := fixturePsiphonArtifact("LICENSE", "fixture license")
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/LICENSE" {
			_, _ = io.WriteString(w, "fixture license")
		} else {
			_, _ = io.WriteString(w, "fixture executable")
		}
	}))
	defer server.Close()
	dir := filepath.Join(t.TempDir(), "runtime")
	installer := &psiphonRuntimeInstaller{}
	var wg sync.WaitGroup
	paths, errs := make([]string, 4), make([]error, 4)
	for i := range paths {
		wg.Add(1)
		go func() {
			defer wg.Done()
			paths[i], errs[i] = installer.ensure(t.Context(), dir, server.URL+"/", binary, license, server.Client())
		}()
	}
	wg.Wait()
	for i := range paths {
		require.NoError(t, errs[i])
		assert.Equal(t, filepath.Join(dir, "client"), paths[i])
	}
	assert.EqualValues(t, 2, calls.Load(), "one binary and its license, even with concurrent channels")
	files, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, files, 2, "no partially downloaded file is published or retained")
	data, err := os.ReadFile(paths[0])
	require.NoError(t, err)
	assert.Equal(t, "fixture executable", string(data))
	// Re-check cached bytes, not merely the executable's filename or size.
	require.NoError(t, os.WriteFile(paths[0], []byte("tampered executable"), 0o700))
	_, err = installer.ensure(t.Context(), dir, server.URL+"/", binary, license, server.Client())
	require.NoError(t, err)
	assert.EqualValues(t, 3, calls.Load())
}

func TestPsiphonRuntimeRejectsCorruptOversizedAndInterruptedDownloads(t *testing.T) {
	for _, content := range []string{"wrong", "correct plus surplus"} {
		t.Run(content, func(t *testing.T) {
			dir := t.TempDir()
			root, err := os.OpenRoot(dir)
			require.NoError(t, err)
			defer root.Close()
			artifact := fixturePsiphonArtifact("client", "correct")
			require.ErrorContains(t, publishPsiphonArtifact(root, "client", artifact, strings.NewReader(content)), "mismatch")
			files, err := os.ReadDir(dir)
			require.NoError(t, err)
			assert.Empty(t, files)
		})
	}
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	defer root.Close()
	require.ErrorIs(t, publishPsiphonArtifact(root, "client", fixturePsiphonArtifact("client", "correct"), proxySourceErrorReader{io.ErrUnexpectedEOF}), io.ErrUnexpectedEOF)
	files, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, files)
}

func TestPsiphonRuntimeHonours429AndDoesNotFollowRedirects(t *testing.T) {
	prior := providerLimits
	providerLimits = &webRequestLimits{hosts: make(map[string]*webHostState)}
	t.Cleanup(func() { providerLimits = prior })
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "90001")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	installer := &psiphonRuntimeInstaller{}
	dir := filepath.Join(t.TempDir(), "runtime")
	artifact := fixturePsiphonArtifact("client", "correct")
	for range 2 {
		_, err := installer.ensure(t.Context(), dir, server.URL+"/", artifact, artifact, server.Client())
		var limited *WebRateLimitError
		require.ErrorAs(t, err, &limited)
		assert.GreaterOrEqual(t, limited.Seconds, int64(90000))
	}
	assert.EqualValues(t, 1, calls.Load())
	assert.True(t, installer.retryAt.After(time.Now().Add(24*time.Hour)))

	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, server.URL, http.StatusFound)
	}))
	defer redirect.Close()
	installer = &psiphonRuntimeInstaller{}
	_, err := installer.ensure(t.Context(), filepath.Join(t.TempDir(), "runtime"), redirect.URL+"/", artifact, artifact, &http.Client{})
	require.Error(t, err)
	assert.EqualValues(t, 1, calls.Load(), "redirect must not reach another origin")
}

func TestPsiphonRuntimeWaitingCallerCanCancelWithoutLifecycleLock(t *testing.T) {
	installer := &psiphonRuntimeInstaller{flight: make(chan struct{})}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := installer.ensure(ctx, "unused", "unused", psiphonArtifact{}, psiphonArtifact{}, &http.Client{})
	require.ErrorIs(t, err, context.Canceled)
	assert.True(t, psiphonMu.TryLock(), "installer cannot hold the channel lifecycle lock")
	psiphonMu.Unlock()
}

func TestPsiphonRuntimeFallsBackToPrivateTempWhenUploadsUnwritable(t *testing.T) {
	prior := psiphonRuntimeStorageGuard
	t.Cleanup(func() { psiphonRuntimeStorageGuard = prior })

	psiphonRuntimeStorageGuard = func(string) error { return nil }
	assert.Equal(t,
		filepath.Join("uploads", "psiphon", "runtime", psiphonRuntimeRevision, "linux-amd64"),
		psiphonRuntimeInstallDir("linux", "amd64"))

	psiphonRuntimeStorageGuard = func(string) error { return fs.ErrPermission }
	dir := psiphonRuntimeInstallDir("linux", "amd64")
	wantPrefix := filepath.ToSlash(filepath.Join(os.TempDir(), "new-api-psiphon", "runtime", psiphonRuntimeRevision, "linux-amd64"))
	assert.Equal(t, wantPrefix, filepath.ToSlash(dir))
	require.NoError(t, privatePsiphonRuntimeDir(dir))
	info, err := os.Stat(dir)
	require.NoError(t, err)
	if runtime.GOOS != "windows" {
		assert.Equal(t, os.FileMode(0o700), info.Mode().Perm())
	}
	require.NoError(t, os.RemoveAll(filepath.Join(os.TempDir(), "new-api-psiphon", "runtime", psiphonRuntimeRevision)))
}

func TestPsiphonRuntimeRejectsSymlinkArtifactsAndUnsupportedPlatforms(t *testing.T) {
	_, err := psiphonPlatformArtifact("linux", "arm64")
	require.ErrorContains(t, err, "not available")
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	defer root.Close()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "target"), []byte("correct"), 0o600))
	if err := os.Symlink("target", filepath.Join(dir, "client")); err != nil {
		t.Skipf("symlink permission unavailable on this host: %v", err)
	}
	require.Error(t, verifyPsiphonArtifact(root, "client", fixturePsiphonArtifact("client", "correct")))
}

func TestPsiphonListMirrorsKeepTLSVerification(t *testing.T) {
	entries := psiphonURLEntries(defaultPsiphonServerListURLs)
	for _, entry := range entries {
		assert.Equal(t, false, entry["SkipVerify"])
	}
}

func TestPsiphonStopDuringRuntimeProvisionDoesNotReenableChannel(t *testing.T) {
	db := healthTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.ProxyPoolChannelPsiphon{}))
	priorCache := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = priorCache })
	const id = 98208
	require.NoError(t, model.SetChannelPsiphon(id, true, "", "starting", "", ""))
	entered, resume := make(chan struct{}), make(chan struct{})
	priorProvision := provisionPsiphonRuntime
	provisionPsiphonRuntime = func(context.Context) (string, error) {
		close(entered)
		<-resume
		return "", errors.New("fixture unavailable")
	}
	t.Cleanup(func() { provisionPsiphonRuntime = priorProvision })
	done := make(chan error, 1)
	go func() { _, err := StartPsiphonForChannel(id); done <- err }()
	<-entered
	assert.True(t, psiphonMu.TryLock(), "slow provisioning must not block status/stop on other channels")
	psiphonMu.Unlock()
	StopPsiphonForChannel(id)
	close(resume)
	require.ErrorContains(t, <-done, "lifecycle change")
	assert.False(t, model.IsChannelPsiphonEnabled(id), "completion after stop must not recreate the assignment")
}

// Opt-in real HTTPS artifact + process/CLI interoperability check, never a
// tunnel/exit test and never a paid channel/model request.
func TestPsiphonRuntimeOfficialArtifactInstallation(t *testing.T) {
	if os.Getenv("PSIPHON_RUNTIME_INTEGRATION") != "1" {
		t.Skip("set PSIPHON_RUNTIME_INTEGRATION=1 for official artifact download verification")
	}
	artifact, err := psiphonPlatformArtifact(runtime.GOOS, runtime.GOARCH)
	require.NoError(t, err)
	installer := &psiphonRuntimeInstaller{}
	dir := filepath.Join(t.TempDir(), "uploads", "psiphon", "runtime")
	path, err := installer.ensure(t.Context(), dir, psiphonRuntimeBaseURL, artifact, psiphonLicenseArtifact, &http.Client{})
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, path, "-h").CombinedOutput()
	require.NoError(t, err, "%s", output)
	assert.Contains(t, string(output), "-config")
	assert.Contains(t, string(output), "-dataRootDirectory")
}
