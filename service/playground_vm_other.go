//go:build !linux

package service

import (
	"context"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

func sandboxVMConfigured() bool  { return false }
func RunPlaygroundVMGuest() bool { return false }
func runSandboxVM(context.Context, SandboxExecRequest, string, int64, *operation_setting.PlaygroundSetting) (string, string, int, error) {
	return "", "", 1, ErrSandboxUnavailable
}
