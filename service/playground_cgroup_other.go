//go:build !linux

package service

import (
	"os/exec"

	"github.com/QuantumNous/new-api/setting/operation_setting"
)

type sandboxProcessGroup struct{}

func newSandboxProcessGroup(*operation_setting.PlaygroundSetting) (*sandboxProcessGroup, error) {
	return nil, ErrSandboxUnavailable
}

func (*sandboxProcessGroup) configure(*exec.Cmd) {}
func (*sandboxProcessGroup) Kill() error         { return ErrSandboxUnavailable }
func (*sandboxProcessGroup) Close() error        { return nil }
func stopSandboxDescendants() error              { return ErrSandboxUnavailable }
