package service

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/QuantumNous/new-api/common"
)

// EnsureWritableRuntimeRoot guarantees that every relative storage path in the
// process (uploads/, worker binaries, a default SQLite file, logs under a
// relative directory) resolves inside a directory the runtime UID can write.
//
// The Docker image is designed to start as UID 10001. When the process was
// started as root, PrepareRuntimeDataOwnership repairs /data first. When
// Compose pins user: "10001:10001" and the host bind mount is owned by another
// UID (or by root from an older container), the process cannot chown that
// mount, so it must not keep trying to write there. This helper detects the
// unusable working directory once and moves to a private runtime root before
// database or upload initialization. NEW_API_RUNTIME_ROOT lets an operator
// point the image at a directory that is writable by 10001 (the Dockerfile
// ships /app/runtime with that ownership).
//
// The returned bool reports whether the process changed directory. A failure
// to fall back is logged but not fatal: the specific feature then reports the
// original storage error instead of the process silently writing elsewhere.
func EnsureWritableRuntimeRoot() (string, bool) {
	cwd, err := os.Getwd()
	if err != nil {
		cwd = ""
	}
	fallback := os.Getenv("NEW_API_RUNTIME_ROOT")
	if fallback == "" {
		fallback = filepath.Join(os.TempDir(), "new-api-runtime")
	}
	root, changed := resolveWritableRuntimeRoot(cwd, fallback, probeWritableStorageDir)
	if changed {
		if chdirErr := os.Chdir(root); chdirErr != nil {
			common.SysError(fmt.Sprintf(
				"runtime: %s is writable but chdir failed (%v); keeping %s",
				root, chdirErr, cwd,
			))
			return cwd, false
		}
		common.SysLog(fmt.Sprintf(
			"runtime: working directory %s is not writable for uid=%d; using %s",
			cwd, os.Getuid(), root,
		))
	}
	return root, changed
}

// resolveWritableRuntimeRoot keeps cwd when the probe passes and otherwise
// creates/uses fallback and verifies it. Keeping the probe, chdir and env
// lookup out of the decision logic makes the failure modes testable on every
// OS, including Windows where chmod-based permission fixtures are unreliable.
func resolveWritableRuntimeRoot(
	cwd string,
	fallback string,
	probe func(string) error,
) (string, bool) {
	if cwd != "" && probe(cwd) == nil {
		return cwd, false
	}
	if fallback == "" {
		fallback = filepath.Join(os.TempDir(), "new-api-runtime")
	}
	if err := os.MkdirAll(fallback, 0o700); err != nil {
		common.SysError(fmt.Sprintf(
			"runtime: %s is not writable and could not create %s: %v",
			cwd, fallback, err,
		))
		return cwd, false
	}
	if err := probe(fallback); err != nil {
		common.SysError(fmt.Sprintf(
			"runtime: %s is not writable and %s is not usable either: %v",
			cwd, fallback, err,
		))
		return cwd, false
	}
	return fallback, true
}
