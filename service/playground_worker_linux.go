package service

import (
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

func createSandboxHTTPBrokerPipes() (string, error) {
	dir, err := os.MkdirTemp("", "playground-broker-")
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
	// DATA also covers anonymous mappings on Linux >=4.7. The worker may die
	// on exhaustion; the API process and its credentials remain outside it.
	memory := uint64(max(64, ramMB)+64) * 1024 * 1024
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
