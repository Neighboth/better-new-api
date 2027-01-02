//go:build linux

package service

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/QuantumNous/new-api/common"
)

const (
	defaultRuntimeUID = 10001
	defaultRuntimeGID = 10001
	containerDataDir  = "/data"
)

// PrepareRuntimeDataOwnership lets the container start as root only long
// enough to make the mounted data directory writable by the runtime account
// (10001:10001) and then permanently drops root privileges.
//
// The Docker bind mount keeps the host directory's ownership. When that
// directory was created by an earlier container running as another user (or by
// the host as root), the non-root runtime user cannot create uploads at all.
// The process never keeps root: after adjusting ownership it switches to the
// unprivileged UID/GID before any server initialization. Outside the container
// layout (working directory is not /data and NEW_API_RUNTIME_DATA_DIR is unset)
// this is a no-op, so running the binary as root elsewhere does not change
// ownership of unrelated files and does not drop privileges unexpectedly.
func PrepareRuntimeDataOwnership() error {
	if os.Geteuid() != 0 {
		return nil
	}
	uid, gid := defaultRuntimeUID, defaultRuntimeGID
	if v, err := strconv.Atoi(os.Getenv("NEW_API_RUNTIME_UID")); err == nil && v > 0 {
		uid = v
	}
	if v, err := strconv.Atoi(os.Getenv("NEW_API_RUNTIME_GID")); err == nil && v > 0 {
		gid = v
	}

	root := os.Getenv("NEW_API_RUNTIME_DATA_DIR")
	explicitRoot := root != ""
	if root == "" {
		wd, err := os.Getwd()
		if err != nil || filepath.Clean(wd) != containerDataDir {
			return nil
		}
		root = containerDataDir
	}
	if !explicitRoot && !runningInContainer() {
		// Running as root on a host whose working directory happens to be
		// /data must not rewrite ownership of host files.
		return nil
	}
	root = filepath.Clean(root)

	if info, err := os.Stat(root); err == nil && info.IsDir() {
		fixed, walkErr := chownTreeToRuntimeUser(root, uid, gid)
		if walkErr != nil {
			common.SysError(fmt.Sprintf("runtime: could not adjust every entry under %s for %d:%d: %v", root, uid, gid, walkErr))
		} else if fixed > 0 {
			common.SysLog(fmt.Sprintf("runtime: adjusted ownership of %d entries under %s for %d:%d", fixed, root, uid, gid))
		}
	}

	if err := prepareContainerSandboxCgroup(uid, gid); err != nil {
		common.SysError("sandbox: private container cgroup delegation unavailable: " + err.Error())
	}
	var supplementaryGroups []int
	if sandboxVMConfigured() {
		var device syscall.Stat_t
		if err := syscall.Stat("/dev/kvm", &device); err == nil && device.Mode&syscall.S_IFMT == syscall.S_IFCHR {
			supplementaryGroups = append(supplementaryGroups, int(device.Gid))
		}
	}
	if err := syscall.Setgroups(supplementaryGroups); err != nil {
		return fmt.Errorf("drop supplementary groups: %w", err)
	}
	if err := syscall.Setgid(gid); err != nil {
		return fmt.Errorf("switch runtime gid %d: %w", gid, err)
	}
	if err := syscall.Setuid(uid); err != nil {
		return fmt.Errorf("switch runtime uid %d: %w", uid, err)
	}
	if os.Geteuid() != uid || os.Getegid() != gid {
		return fmt.Errorf("runtime privilege drop did not converge to %d:%d", uid, gid)
	}
	common.SysLog(fmt.Sprintf("runtime: dropped privileges to %d:%d", uid, gid))
	return nil
}

func runningInContainer() bool {
	for _, marker := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(marker); err == nil {
			return true
		}
	}
	return false
}

// chownTreeToRuntimeUser changes ownership of entries that do not belong to
// the runtime account yet. Entries already owned correctly are left untouched
// so repeated container starts over a large uploads tree are cheap.
func chownTreeToRuntimeUser(root string, uid, gid int) (int, error) {
	fixed := 0
	fix := func(path string) error {
		info, err := os.Lstat(path)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if stat, ok := info.Sys().(*syscall.Stat_t); ok && int(stat.Uid) == uid && int(stat.Gid) == gid {
			return nil
		}
		if err := os.Lchown(path, uid, gid); err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		fixed++
		return nil
	}
	if err := fix(root); err != nil {
		return fixed, err
	}
	var firstErr error
	walkErr := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if firstErr == nil {
				firstErr = walkErr
			}
			return nil
		}
		if path == root {
			return nil
		}
		if err := fix(path); err != nil {
			if firstErr == nil {
				firstErr = err
			}
		}
		return nil
	})
	if walkErr != nil && firstErr == nil {
		firstErr = walkErr
	}
	return fixed, firstErr
}
