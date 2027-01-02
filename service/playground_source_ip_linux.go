//go:build linux

package service

import (
	"golang.org/x/sys/unix"
	"strings"
	"syscall"
)

func sandboxSourceIPControl(network, address string, raw syscall.RawConn) error {
	var socketErr error
	err := raw.Control(func(fd uintptr) {
		if strings.HasSuffix(network, "6") {
			socketErr = unix.SetsockoptInt(int(fd), unix.IPPROTO_IPV6, unix.IPV6_FREEBIND, 1)
		} else {
			socketErr = unix.SetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_FREEBIND, 1)
		}
	})
	if err != nil {
		return err
	}
	return socketErr
}
