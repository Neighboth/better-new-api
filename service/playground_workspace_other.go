//go:build !linux

package service

import "context"

// Native code execution is unavailable on these platforms. Dashboard file
// operations still use the process-local lock and directory-handle confinement.
func lockSandboxWorkspaceFile(_ context.Context, _ string) (func(), error) {
	return func() {}, nil
}
