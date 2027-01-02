//go:build !linux

package service

import "syscall"

func sandboxSourceIPControl(network, address string, raw syscall.RawConn) error { return nil }
