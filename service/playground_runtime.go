package service

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Runtime files come from a separately provisioned image root, never the API
// host's /usr, /bin, /etc or HOME. A missing root is not a host-runtime fallback.
func sandboxRuntimeRoot() (string, error) {
	path := strings.TrimSpace(os.Getenv("PLAYGROUND_SANDBOX_RUNTIME_ROOT"))
	if path == "" {
		path = "/opt/playground-runtime"
	}
	path = filepath.Clean(path)
	if !filepath.IsAbs(path) || path == string(filepath.Separator) || filepath.Dir(path) == path {
		return "", fmt.Errorf("%w: a dedicated sandbox runtime root is required", ErrSandboxUnavailable)
	}
	root, err := OpenSandboxWorkspace(path, false)
	if err != nil {
		return "", fmt.Errorf("%w: sandbox runtime root is unavailable", ErrSandboxUnavailable)
	}
	defer root.Close()
	info, err := root.Stat(".")
	if err != nil || info.Mode().Perm()&0o022 != 0 {
		return "", fmt.Errorf("%w: sandbox runtime root is not private", ErrSandboxUnavailable)
	}
	for _, name := range []string{"bin/sh", "usr/bin/env", "sandbox-worker"} {
		info, err := root.Stat(name)
		if err != nil || !info.Mode().IsRegular() {
			return "", fmt.Errorf("%w: sandbox runtime root is incomplete", ErrSandboxUnavailable)
		}
	}
	return path, nil
}
