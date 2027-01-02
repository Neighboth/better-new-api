//go:build linux

package service

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// prepareContainerSandboxCgroup delegates only this container's private cgroup
// namespace. It never mounts cgroups or changes a host/systemd parent. The API
// drops root immediately afterwards; worker processes remain mandatory-cgroup.
func prepareContainerSandboxCgroup(uid, gid int) error {
	if os.Getenv("PLAYGROUND_SANDBOX_BOOTSTRAP") == "0" || os.Getenv("PLAYGROUND_SANDBOX_CGROUP_ROOT") != "" || !runningInContainer() {
		return nil
	}
	membership, err := os.ReadFile("/proc/self/cgroup")
	if err != nil || strings.TrimSpace(string(membership)) != "0::/" {
		return nil
	}
	const base = "/sys/fs/cgroup"
	var stat unix.Statfs_t
	if err := unix.Statfs(base, &stat); err != nil || stat.Type != unix.CGROUP2_SUPER_MAGIC {
		return fmt.Errorf("private cgroup v2 is required")
	}
	for _, name := range []string{"api", "playground"} {
		if err := os.Mkdir(filepath.Join(base, name), 0700); err != nil && !os.IsExist(err) {
			return err
		}
	}
	if err := os.WriteFile(base+"/api/cgroup.procs", []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
		return err
	}
	if err := os.WriteFile(base+"/cgroup.subtree_control", []byte("+cpu +memory +pids +cpuset"), 0600); err != nil {
		return err
	}
	if err := os.WriteFile(base+"/playground/cgroup.subtree_control", []byte("+cpu +memory +pids +cpuset"), 0600); err != nil {
		return err
	}
	// CLONE_INTO_CGROUP also checks the common ancestor's cgroup.procs.
	for _, path := range []string{base + "/cgroup.procs", base + "/playground", base + "/playground/cgroup.procs", base + "/playground/cgroup.subtree_control", base + "/playground/cgroup.threads"} {
		if err := os.Chown(path, uid, gid); err != nil {
			return err
		}
	}
	return os.Setenv("PLAYGROUND_SANDBOX_CGROUP_ROOT", base+"/playground")
}
