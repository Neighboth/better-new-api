package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
)

// These bytes were obtained from the official repository over HTTPS. The
// pinned digest detects changed downloads; it is not a publisher signature.
//
// Platform note: the official psiphon-tunnel-core release binaries are
// UPX-packed executables whose unpacker requires the glibc ELF interpreter
// (/lib64/ld-linux-x86-64.so.2). They run on glibc systems such as the Debian
// bookworm runtime image, but exit 127 on musl systems (Alpine).
const psiphonRuntimeRevision = "5ef8dc79dc7cb19b0db998bbe6c595e856f49439"
const psiphonRuntimeBaseURL = "https://raw.githubusercontent.com/Psiphon-Labs/psiphon-tunnel-core-binaries/" + psiphonRuntimeRevision + "/"

type psiphonArtifact struct {
	path   string
	size   int64
	sha256 string
}

func psiphonPlatformArtifact(goos, goarch string) (psiphonArtifact, error) {
	switch goos + "/" + goarch {
	case "linux/amd64":
		return psiphonArtifact{"linux/psiphon-tunnel-core-x86_64", 10618004, "1bc1bffba94284562e3387e45be184ccfc9edbd753da6f9d058d4c9c167e3cfb"}, nil
	case "windows/386", "windows/amd64": // official 32-bit executable also runs on x64 Windows
		return psiphonArtifact{"windows/psiphon-tunnel-core-i686.exe", 28419584, "1e211bdd7a584faa9f9bad345595ed57249e6b867d17bb5da4c70a6f0e041db4"}, nil
	default:
		return psiphonArtifact{}, fmt.Errorf("automatic Psiphon runtime is not available for %s/%s", goos, goarch)
	}
}

var psiphonLicenseArtifact = psiphonArtifact{"LICENSE", 35149, "3972dc9744f6499f0f9b2dbf76696f2ae7ad8af9b23dde66d6af86c9dfb36986"}

type psiphonRuntimeInstaller struct {
	mu      sync.Mutex // independent of psiphonMu: never lock channel lifecycle during HTTP/disk hashing
	flight  chan struct{}
	retryAt time.Time
	lastErr error
}

var defaultPsiphonRuntimeInstaller psiphonRuntimeInstaller
var provisionPsiphonRuntime = ensurePsiphonRuntime // network/filesystem boundary for lifecycle tests

// psiphonRuntimeStorageGuard verifies the shared uploads root before the
// runtime is installed there; tests replace it to model an unwritable volume.
var psiphonRuntimeStorageGuard = EnsureWritableStorageDir

// psiphonRuntimeInstallDir prefers the persistent uploads tree but falls back
// to a private per-process temp tree when the uploads volume is not writable
// (for example a host bind mount owned by another UID). The temp tree is
// still created 0700 and every artifact stays pinned and verified.
func psiphonRuntimeInstallDir(goos, goarch string) string {
	platform := goos + "-" + goarch
	uploadsRoot := filepath.Join("uploads", "psiphon")
	err := psiphonRuntimeStorageGuard(uploadsRoot)
	if err == nil {
		return filepath.Join(uploadsRoot, "runtime", psiphonRuntimeRevision, platform)
	}
	common.SysLog(fmt.Sprintf("psiphon runtime: %s is not writable (%v); falling back to private temp storage", uploadsRoot, err))
	return filepath.Join(os.TempDir(), "new-api-psiphon", "runtime", psiphonRuntimeRevision, platform)
}

func ensurePsiphonRuntime(ctx context.Context) (string, error) {
	// An explicit operator-provided binary remains supported. Normal installation
	// does not require one and does not trust an unpinned PATH/Dockerfile binary.
	if path := os.Getenv("PSIPHON_BINARY_PATH"); path != "" {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return "", errors.New("configured Psiphon runtime is not a regular file")
		}
		return filepath.Abs(path)
	}
	artifact, err := psiphonPlatformArtifact(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", err
	}
	dir := psiphonRuntimeInstallDir(runtime.GOOS, runtime.GOARCH)
	return defaultPsiphonRuntimeInstaller.ensure(ctx, dir, psiphonRuntimeBaseURL, artifact, psiphonLicenseArtifact, &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }})
}

func (installer *psiphonRuntimeInstaller) ensure(ctx context.Context, dir, baseURL string, artifact, license psiphonArtifact, client *http.Client) (string, error) {
	for {
		installer.mu.Lock()
		flight := installer.flight
		if flight == nil {
			break
		}
		installer.mu.Unlock()
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-flight:
		}
	}
	if err := ctx.Err(); err != nil {
		installer.mu.Unlock()
		return "", err
	}
	if time.Now().Before(installer.retryAt) {
		err := installer.lastErr
		installer.mu.Unlock()
		return "", err
	}
	installer.flight = make(chan struct{})
	installer.mu.Unlock()
	path, err := installer.install(ctx, dir, baseURL, artifact, license, client)
	installer.mu.Lock()
	defer installer.mu.Unlock()
	defer func() { close(installer.flight); installer.flight = nil }()
	if err != nil {
		installer.lastErr = err
		installer.retryAt = time.Now().Add(5 * time.Minute)
		// Provider cooldown is also enforced by DoProviderRequest, including
		// manual calls and other channels. Never shorten a long Retry-After.
		var limited *WebRateLimitError
		if errors.As(err, &limited) && !limited.observedDeadline.IsZero() && limited.observedDeadline.After(installer.retryAt) {
			installer.retryAt = limited.observedDeadline
		}
		return "", err
	}
	installer.lastErr, installer.retryAt = nil, time.Time{}
	return path, nil
}

// Private runtime subdirectories must never traverse symlinks. The uploads
// root may be shared with public media; everything below psiphon is private.
func privatePsiphonRuntimeDir(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	var paths []string
	for path := abs; ; path = filepath.Dir(path) {
		paths = append(paths, path)
		if filepath.Dir(path) == path {
			break
		}
	}
	for i := len(paths) - 1; i >= 0; i-- {
		path := paths[i]
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			if err = os.Mkdir(path, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
				return err
			}
			info, err = os.Lstat(path)
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("Psiphon runtime directory is not a real directory")
		}
	}
	info, err := os.Stat(abs)
	if err == nil && runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return errors.New("Psiphon runtime directory must be private (0700)")
	}
	return err
}

func (installer *psiphonRuntimeInstaller) install(ctx context.Context, dir, baseURL string, artifact, license psiphonArtifact, client *http.Client) (string, error) {
	// Callers prepare the writable storage root (uploads when available, or the
	// private temp fallback); this method only creates private 0700 subdirs.
	if err := privatePsiphonRuntimeDir(dir); err != nil {
		return "", fmt.Errorf("prepare private Psiphon runtime: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	for _, item := range []psiphonArtifact{license, artifact} {
		name := filepath.Base(item.path)
		if err := verifyPsiphonArtifact(root, name, item); err == nil {
			continue
		}
		if info, statErr := root.Lstat(name); statErr == nil && !info.Mode().IsRegular() {
			return "", errors.New("cached Psiphon artifact is not a regular file")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+item.path, nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("User-Agent", "new-api-psiphon-runtime/1.0")
		resp, err := DoProviderRequest(client, req)
		if err != nil {
			return "", err
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			return "", fmt.Errorf("Psiphon runtime download returned HTTP %d", resp.StatusCode)
		}
		err = publishPsiphonArtifact(root, name, item, resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			return "", err
		}
	}
	return filepath.Abs(filepath.Join(dir, filepath.Base(artifact.path)))
}

func verifyPsiphonArtifact(root *os.Root, name string, artifact psiphonArtifact) error {
	info, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != artifact.size {
		return errors.New("Psiphon artifact size or type mismatch")
	}
	file, err := root.Open(name)
	if err != nil {
		return err
	}
	defer file.Close()
	hash := sha256.New()
	_, err = io.Copy(hash, io.LimitReader(file, artifact.size+1))
	if err != nil {
		return err
	}
	if hex.EncodeToString(hash.Sum(nil)) != artifact.sha256 {
		return errors.New("Psiphon artifact SHA-256 mismatch")
	}
	return nil
}

func publishPsiphonArtifact(root *os.Root, name string, artifact psiphonArtifact, reader io.Reader) error {
	// os.Root confines every file operation; a unique O_EXCL name keeps partial
	// downloads private and prevents concurrent processes sharing a part file.
	part := fmt.Sprintf(".%s-%d.part", name, time.Now().UnixNano())
	file, err := root.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer root.Remove(part)
	hash := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(file, hash), io.LimitReader(reader, artifact.size+1))
	if copyErr == nil && (n != artifact.size || hex.EncodeToString(hash.Sum(nil)) != artifact.sha256) {
		copyErr = errors.New("Psiphon artifact size or SHA-256 mismatch")
	}
	if copyErr == nil {
		copyErr = file.Chmod(0o700)
	}
	if copyErr == nil {
		copyErr = file.Sync()
	}
	closeErr := file.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if err := root.Rename(part, name); err != nil {
		// Another process may have published exactly the same verified bytes.
		if verifyErr := verifyPsiphonArtifact(root, name, artifact); verifyErr == nil {
			return nil
		}
		return err
	}
	return verifyPsiphonArtifact(root, name, artifact)
}
