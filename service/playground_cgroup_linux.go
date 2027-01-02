package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"golang.org/x/sys/unix"
)

// The service manager, not the API, delegates an empty cgroup-v2 subtree with
// cpu/memory/pids enabled. There is no privileged setup or rlimit-only downgrade.
type sandboxProcessGroup struct {
	parent    *os.Root
	root      *os.Root
	fd        *os.File
	name      string
	closeOnce sync.Once
	closeErr  error
}

func newSandboxProcessGroup(setting *operation_setting.PlaygroundSetting) (*sandboxProcessGroup, error) {
	base := strings.TrimSpace(os.Getenv("PLAYGROUND_SANDBOX_CGROUP_ROOT"))
	if os.Geteuid() == 0 || os.Getegid() == 0 || !filepath.IsAbs(base) || !strings.HasPrefix(filepath.Clean(base), "/sys/fs/cgroup/") {
		return nil, fmt.Errorf("%w: delegated cgroup-v2 cpu/memory/pids subtree is required", ErrSandboxUnavailable)
	}
	parent, err := OpenSandboxWorkspace(base, false)
	if err != nil {
		return nil, fmt.Errorf("%w: cannot open delegated cgroup-v2 subtree", ErrSandboxUnavailable)
	}
	fd, err := parent.Open(".")
	if err != nil {
		parent.Close()
		return nil, err
	}
	var stat unix.Statfs_t
	err = unix.Fstatfs(int(fd.Fd()), &stat)
	fd.Close()
	if err != nil || stat.Type != unix.CGROUP2_SUPER_MAGIC {
		parent.Close()
		return nil, fmt.Errorf("%w: sandbox control path is not cgroup-v2", ErrSandboxUnavailable)
	}
	controllers, err := parent.ReadFile("cgroup.subtree_control")
	if err != nil {
		parent.Close()
		return nil, err
	}
	for _, controller := range []string{"cpu", "memory", "pids", "cpuset"} {
		if !strings.Contains(" "+strings.Join(strings.Fields(string(controllers)), " ")+" ", " "+controller+" ") {
			parent.Close()
			return nil, fmt.Errorf("%w: missing delegated %s controller", ErrSandboxUnavailable, controller)
		}
	}
	group := &sandboxProcessGroup{parent: parent, name: "playground-" + common.GetUUID()}
	if err := parent.Mkdir(group.name, 0o700); err != nil {
		parent.Close()
		return nil, err
	}
	group.root, err = parent.OpenRoot(group.name)
	if err != nil {
		_ = parent.Remove(group.name)
		parent.Close()
		return nil, err
	}
	ram := setting.CodeExecPerContainerRAMMB
	if ram <= 0 {
		ram = 256
	}
	cpu := setting.CodeExecPerContainerCPUPercent
	if cpu <= 0 {
		cpu = 50
	}
	for name, value := range map[string]string{
		"memory.max":       strconv.FormatInt(int64(ram)*1024*1024, 10),
		"memory.swap.max":  strconv.FormatInt(int64(max(0, min(setting.CodeExecPerContainerSwapMB, 65536)))*1024*1024, 10),
		"memory.oom.group": "1",
		"pids.max":         "128",
		"cpu.max":          fmt.Sprintf("%d 100000", int64(cpu)*1000),
	} {
		if err := group.root.WriteFile(name, []byte(value), 0o600); err != nil {
			_ = group.Close()
			return nil, fmt.Errorf("%w: cannot enforce %s", ErrSandboxUnavailable, name)
		}
	}

	// Restrict the scheduler as well as procfs: affinity-aware runtimes must
	// observe the allocated cores, never the entire host CPU set.
	available, err := parent.ReadFile("cpuset.cpus.effective")
	if err != nil {
		_ = group.Close()
		return nil, err
	}
	var selected []string
	wanted := max(1, (cpu+99)/100)
	for _, span := range strings.Split(strings.TrimSpace(string(available)), ",") {
		bounds := strings.SplitN(span, "-", 2)
		first, parseErr := strconv.Atoi(bounds[0])
		if parseErr != nil {
			_ = group.Close()
			return nil, parseErr
		}
		last := first
		if len(bounds) == 2 {
			last, parseErr = strconv.Atoi(bounds[1])
			if parseErr != nil {
				_ = group.Close()
				return nil, parseErr
			}
		}
		for core := first; core <= last && len(selected) < wanted; core++ {
			selected = append(selected, strconv.Itoa(core))
		}
		if len(selected) >= wanted {
			break
		}
	}
	if len(selected) == 0 {
		_ = group.Close()
		return nil, fmt.Errorf("%w: empty CPU allocation", ErrSandboxUnavailable)
	}
	if err := group.root.WriteFile("cpuset.cpus", []byte(strings.Join(selected, ",")), 0600); err != nil {
		_ = group.Close()
		return nil, err
	}
	// Kernels without cgroup.kill cannot provide the required descendant cleanup.
	kill, err := group.root.OpenFile("cgroup.kill", os.O_WRONLY, 0)
	if err != nil {
		_ = group.Close()
		return nil, fmt.Errorf("%w: cgroup.kill is required", ErrSandboxUnavailable)
	}
	kill.Close()
	group.fd, err = group.root.Open(".")
	if err != nil {
		_ = group.Close()
		return nil, err
	}
	return group, nil
}

func (g *sandboxProcessGroup) configure(cmd *exec.Cmd) {
	// CLONE_INTO_CGROUP places the process there before its first instruction;
	// writing cgroup.procs after Start has an exploitable fork/accounting race.
	cmd.SysProcAttr = &syscall.SysProcAttr{UseCgroupFD: true, CgroupFD: int(g.fd.Fd()), Pdeathsig: syscall.SIGKILL}
	cmd.Cancel = g.Kill
	cmd.WaitDelay = time.Second
}

func (g *sandboxProcessGroup) Kill() error {
	return g.root.WriteFile("cgroup.kill", []byte("1"), 0o600)
}

func (g *sandboxProcessGroup) Close() error {
	g.closeOnce.Do(func() { g.closeErr = g.close() })
	return g.closeErr
}

func (g *sandboxProcessGroup) close() error {
	if g.fd != nil {
		g.fd.Close()
	}
	if g.root == nil {
		return nil
	}
	err := g.Kill()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for err == nil {
		var events []byte
		events, err = g.root.ReadFile("cgroup.events")
		if err != nil || strings.Contains(string(events), "populated 0") {
			break
		}
		select {
		case <-ctx.Done():
			err = errors.New("sandbox descendants did not terminate")
		case <-ticker.C:
		}
	}
	g.root.Close()
	removeErr := g.parent.Remove(g.name)
	g.parent.Close()
	return errors.Join(err, removeErr)
}

func stopSandboxDescendants() error {
	// Called only by the worker in its mandatory fresh PID namespace. PID 1
	// (bubblewrap's reaper) and this caller are excluded by Linux kill(-1).
	if os.Getenv("PLAYGROUND_ISOLATED_WORKER") != "1" || os.Getpid() <= 1 {
		return errors.New("sandbox PID namespace is required for cleanup")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		err := unix.Kill(-1, unix.SIGKILL)
		if err != nil && !errors.Is(err, unix.ESRCH) {
			return err
		}
		entries, err := os.ReadDir("/proc")
		if err != nil {
			return err
		}
		active := false
		for _, entry := range entries {
			pid, err := strconv.Atoi(entry.Name())
			if err != nil || pid <= 1 || pid == os.Getpid() {
				continue
			}
			stat, err := os.ReadFile("/proc/" + entry.Name() + "/stat")
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			// A terminated zombie cannot mutate files; bubblewrap PID 1 reaps
			// it. Every other state, including uninterruptible I/O, must finish
			// before any persistent snapshot can be exported.
			end := strings.LastIndexByte(string(stat), ')')
			if end < 0 || len(stat) <= end+2 || stat[end+2] != 'Z' {
				active = true
			}
		}
		if !active {
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("sandbox descendants did not quiesce before export")
		case <-ticker.C:
		}
	}
}
