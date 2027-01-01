package service

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

func createSandboxHTTPBrokerPipes() (string, error) {
	// Broker FIFOs/sockets must keep their inode identity (overlay copy-up
	// would disconnect them). Keep them on tmpfs so their read-only bind mount
	// cannot reveal the API host's disk statistics or storage paths.
	var filesystem unix.Statfs_t
	if err := unix.Statfs("/dev/shm", &filesystem); err != nil || filesystem.Type != unix.TMPFS_MAGIC {
		return "", fmt.Errorf("%w: a tmpfs broker directory is required", ErrSandboxUnavailable)
	}
	dir, err := os.MkdirTemp("/dev/shm", "playground-broker-")
	if err != nil {
		return "", err
	}
	for _, name := range []string{sandboxHTTPBrokerRequestName, sandboxHTTPBrokerResponseName} {
		if err := unix.Mkfifo(filepath.Join(dir, name), 0o600); err != nil {
			_ = os.RemoveAll(dir)
			return "", err
		}
	}
	return dir, nil
}

func configureSandboxWorkerLimits(ramMB int, timeout time.Duration) error {
	// Linux charges virtual mappings to DATA even before they are resident.
	// Node 24 reserves a 512 MiB code range on startup, including for npm.
	// The mandatory cgroup still enforces the configured aggregate RAM limit
	// with zero swap before any worker or descendant can start.
	const v8CodeRangeMB = 512
	memory := uint64(max(64, ramMB)+64+v8CodeRangeMB) * 1024 * 1024
	for resource, limit := range map[int]uint64{
		unix.RLIMIT_DATA:   memory,
		unix.RLIMIT_CPU:    uint64(timeout/time.Second) + 2,
		unix.RLIMIT_NOFILE: 128,
		unix.RLIMIT_NPROC:  128,
		unix.RLIMIT_FSIZE:  128 * 1024 * 1024,
		unix.RLIMIT_CORE:   0,
	} {
		if err := unix.Setrlimit(resource, &unix.Rlimit{Cur: limit, Max: limit}); err != nil {
			return err
		}
	}
	return nil
}
