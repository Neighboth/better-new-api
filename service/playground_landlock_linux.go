//go:build linux

package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/QuantumNous/new-api/common"
	"golang.org/x/sys/unix"
)

const sandboxLandlockProbeFlag = "--playground-landlock-probe"

const (
	landlockRulePathBeneath = 1
	landlockRuleNetPort     = 2
	// All filesystem access rights supported through Landlock ABI 4 (ABI 3
	// adds TRUNCATE). We require ABI >= 4 for TCP port rules.
	landlockHandledFS = unix.LANDLOCK_ACCESS_FS_EXECUTE |
		unix.LANDLOCK_ACCESS_FS_WRITE_FILE |
		unix.LANDLOCK_ACCESS_FS_READ_FILE |
		unix.LANDLOCK_ACCESS_FS_READ_DIR |
		unix.LANDLOCK_ACCESS_FS_REMOVE_DIR |
		unix.LANDLOCK_ACCESS_FS_REMOVE_FILE |
		unix.LANDLOCK_ACCESS_FS_MAKE_CHAR |
		unix.LANDLOCK_ACCESS_FS_MAKE_DIR |
		unix.LANDLOCK_ACCESS_FS_MAKE_REG |
		unix.LANDLOCK_ACCESS_FS_MAKE_SOCK |
		unix.LANDLOCK_ACCESS_FS_MAKE_FIFO |
		unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK |
		unix.LANDLOCK_ACCESS_FS_MAKE_SYM |
		unix.LANDLOCK_ACCESS_FS_REFER |
		unix.LANDLOCK_ACCESS_FS_TRUNCATE
	landlockHandledNet = unix.LANDLOCK_ACCESS_NET_BIND_TCP | unix.LANDLOCK_ACCESS_NET_CONNECT_TCP
	landlockReadOnly   = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_READ_DIR
	landlockReadWrite  = landlockHandledFS
	// Landlock rejects directory-only rights on regular files (and device nodes)
	// with EINVAL. Any path rule targeting a non-directory must use this mask.
	landlockFileAccess = unix.LANDLOCK_ACCESS_FS_EXECUTE |
		unix.LANDLOCK_ACCESS_FS_WRITE_FILE |
		unix.LANDLOCK_ACCESS_FS_READ_FILE |
		unix.LANDLOCK_ACCESS_FS_TRUNCATE
)

type landlockRulesetAttr struct {
	HandledAccessFS  uint64
	HandledAccessNet uint64
}

type landlockPathBeneathAttr struct {
	AllowedAccess uint64
	ParentFd      int32
	_             int32
}

type landlockNetPortAttr struct {
	AllowedAccess uint64
	Port          uint64
}

// detectLandlockABI returns the kernel's Landlock ABI version, or 0 when the
// kernel has no Landlock or it predates TCP network rules (ABI < 4).
func detectLandlockABI() int {
	version, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if errno != 0 {
		return 0
	}
	return int(version)
}

func landlockAddPathRule(rulesetFD int, path string, access uint64) error {
	pathFD, err := unix.Open(path, unix.O_PATH|unix.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ENOTDIR) {
			return nil
		}
		return err
	}
	defer unix.Close(pathFD)
	var stat unix.Stat_t
	if err := unix.Fstat(pathFD, &stat); err != nil {
		return fmt.Errorf("landlock stat path %s: %w", path, err)
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR {
		access &= landlockFileAccess
	}
	if access == 0 {
		return nil
	}
	attr := landlockPathBeneathAttr{AllowedAccess: access, ParentFd: int32(pathFD)}
	_, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, uintptr(rulesetFD), landlockRulePathBeneath, uintptr(unsafe.Pointer(&attr)), 0, 0, 0)
	if errno != 0 {
		return fmt.Errorf("landlock add path rule %s: %w", path, errno)
	}
	return nil
}

func landlockAddPortRule(rulesetFD int, port int, access uint64) error {
	attr := landlockNetPortAttr{AllowedAccess: access, Port: uint64(port)}
	_, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, uintptr(rulesetFD), landlockRuleNetPort, uintptr(unsafe.Pointer(&attr)), 0, 0, 0)
	if errno != 0 {
		return fmt.Errorf("landlock add port rule %d: %w", port, errno)
	}
	return nil
}

// applyWorkerLandlockSandbox confines the worker and every child interpreter
// it starts: filesystem reads are limited to the system runtime paths, writes
// to the isolated workspace and broker directory, and TCP is limited to the
// loopback egress broker port. Combined with the syscall filter and rlimits
// this is a kernel-enforced OS sandbox that works without user namespaces
// (Docker default seccomp, Ubuntu AppArmor restricted userns, etc.).
func applyWorkerLandlockSandbox(workspaceDir, brokerDir string, proxyPort int) error {
	abi := detectLandlockABI()
	if abi < 4 {
		return fmt.Errorf("landlock ABI %d is too old (need >= 4)", abi)
	}
	if workspaceDir == "" || brokerDir == "" || proxyPort <= 0 || proxyPort > 65535 {
		return errors.New("invalid landlock sandbox paths")
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return fmt.Errorf("no_new_privs: %w", err)
	}
	attr := landlockRulesetAttr{HandledAccessFS: landlockHandledFS, HandledAccessNet: landlockHandledNet}
	rulesetFD, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&attr)), unsafe.Sizeof(attr), 0)
	if errno != 0 {
		return fmt.Errorf("landlock create ruleset: %w", errno)
	}
	ruleset := int(rulesetFD)
	defer unix.Close(ruleset)

	readOnlyDirs := []string{
		"/usr", "/bin", "/sbin", "/lib", "/lib64", "/lib32",
		"/etc/ssl", "/etc/ca-certificates", "/etc/alternatives",
		"/etc/ld.so.conf", "/etc/ld.so.conf.d", "/etc/ld.so.cache",
		"/etc/resolv.conf", "/etc/hosts", "/etc/nsswitch.conf", "/etc/gai.conf",
		"/etc/protocols", "/etc/services", "/etc/localtime", "/etc/passwd", "/etc/group",
		"/etc/terminfo", "/usr/share/zoneinfo",
	}
	for _, dir := range readOnlyDirs {
		if err := landlockAddPathRule(ruleset, dir, landlockReadOnly); err != nil {
			return err
		}
	}
	deviceFiles := []string{"/dev/null", "/dev/zero", "/dev/full", "/dev/random", "/dev/urandom", "/dev/tty"}
	for _, dev := range deviceFiles {
		if err := landlockAddPathRule(ruleset, dev, unix.LANDLOCK_ACCESS_FS_READ_FILE|unix.LANDLOCK_ACCESS_FS_WRITE_FILE); err != nil {
			return err
		}
	}
	for _, dir := range []string{workspaceDir, brokerDir} {
		if err := landlockAddPathRule(ruleset, dir, landlockReadWrite); err != nil {
			return err
		}
	}
	// Allow only the local egress broker TCP port. Every other TCP connect or
	// bind attempt of the worker and its children is denied by the kernel.
	if err := landlockAddPortRule(ruleset, proxyPort, landlockHandledNet); err != nil {
		return err
	}
	if _, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, uintptr(ruleset), 0, 0); errno != 0 {
		return fmt.Errorf("landlock restrict self: %w", errno)
	}
	if err := applyWorkerSeccompFilter(); err != nil {
		return err
	}
	return nil
}

func applyWorkerSeccompFilter() error {
	const (
		bpfLDWABS    = 0x20
		bpfANDK      = 0x54
		bpfJEQK      = 0x15
		bpfRETK      = 0x06
		seccompAllow = 0x7fff0000
		seccompErrno = 0x00050000
	)
	retErrno := func(errno uint32) unix.SockFilter {
		return unix.SockFilter{Code: bpfRETK, K: seccompErrno | errno}
	}
	loadNR := unix.SockFilter{Code: bpfLDWABS, K: 0}
	allow := unix.SockFilter{Code: bpfRETK, K: seccompAllow}
	denySyscalls := []uintptr{
		unix.SYS_MOUNT, unix.SYS_UMOUNT2, unix.SYS_PIVOT_ROOT, unix.SYS_UNSHARE, unix.SYS_SETNS,
		unix.SYS_PTRACE, unix.SYS_PROCESS_VM_READV, unix.SYS_PROCESS_VM_WRITEV,
		unix.SYS_KEYCTL, unix.SYS_ADD_KEY, unix.SYS_REQUEST_KEY,
		unix.SYS_KEXEC_LOAD, unix.SYS_REBOOT, unix.SYS_SWAPON, unix.SYS_SWAPOFF,
		unix.SYS_INIT_MODULE, unix.SYS_FINIT_MODULE, unix.SYS_DELETE_MODULE,
		unix.SYS_ACCT, unix.SYS_QUOTACTL, unix.SYS_OPEN_BY_HANDLE_AT,
		unix.SYS_PERF_EVENT_OPEN, unix.SYS_BPF, unix.SYS_USERFAULTFD,
		unix.SYS_IO_URING_SETUP, unix.SYS_IO_URING_ENTER, unix.SYS_IO_URING_REGISTER,
		unix.SYS_MOUNT_SETATTR, unix.SYS_OPEN_TREE, unix.SYS_MOVE_MOUNT,
		unix.SYS_FSOPEN, unix.SYS_FSCONFIG, unix.SYS_FSMOUNT, unix.SYS_FSPICK,
	}
	filter := make([]unix.SockFilter, 0, 2+len(denySyscalls)*2+8)
	filter = append(filter, loadNR)
	for _, nr := range denySyscalls {
		filter = append(filter,
			unix.SockFilter{Code: bpfJEQK, Jt: 0, Jf: 1, K: uint32(nr)},
			retErrno(uint32(unix.EPERM)),
		)
	}
	// clone3 -> ENOSYS so glibc falls back to clone(), whose namespace flags
	// are inspected below.
	filter = append(filter,
		unix.SockFilter{Code: bpfJEQK, Jt: 0, Jf: 1, K: uint32(unix.SYS_CLONE3)},
		retErrno(uint32(unix.ENOSYS)),
	)
	// clone(flags, ...): deny any namespace flag (CLONE_NEW* = 0x7e020000).
	// This check must only run for clone; applying it to every syscall would
	// reject unrelated calls whose first argument happens to contain those bits
	// (for example pointer arguments to openat or futex).
	const cloneNamespaceMask = uint32(0x7e020000)
	filter = append(filter,
		unix.SockFilter{Code: bpfJEQK, Jt: 0, Jf: 4, K: uint32(unix.SYS_CLONE)},
		unix.SockFilter{Code: bpfLDWABS, K: 16}, // args[0] low 32 bits
		unix.SockFilter{Code: bpfANDK, K: cloneNamespaceMask},
		unix.SockFilter{Code: bpfJEQK, Jt: 1, Jf: 0, K: 0},
		retErrno(uint32(unix.EPERM)),
	)
	filter = append(filter, allow)
	prog := unix.SockFprog{Len: uint16(len(filter)), Filter: &filter[0]}
	if _, _, errno := unix.Syscall6(unix.SYS_PRCTL, unix.PR_SET_SECCOMP, unix.SECCOMP_MODE_FILTER, uintptr(unsafe.Pointer(&prog)), 0, 0, 0); errno != 0 {
		return fmt.Errorf("install seccomp filter: %w", errno)
	}
	return nil
}

// RunPlaygroundLandlockProbe runs before application initialization to verify
// that a child process can actually install Landlock + seccomp on this host.
// Only the isolated probe flag reaches this path; normal startup is a no-op.
func RunPlaygroundLandlockProbe() bool {
	if len(os.Args) != 2 || os.Args[1] != sandboxLandlockProbeFlag {
		return false
	}
	if os.Getenv("PLAYGROUND_LANDLOCK_PROBE") != "1" {
		os.Exit(1)
	}
	base, err := os.MkdirTemp("", "playground-landlock-probe-")
	if err != nil {
		_, _ = os.Stderr.WriteString("sandbox probe: " + err.Error() + "\n")
		os.Exit(1)
	}
	defer os.RemoveAll(base)
	workspace, broker := filepath.Join(base, "workspace"), filepath.Join(base, "broker")
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		_, _ = os.Stderr.WriteString("sandbox probe: " + err.Error() + "\n")
		os.Exit(1)
	}
	if err := os.MkdirAll(broker, 0o700); err != nil {
		_, _ = os.Stderr.WriteString("sandbox probe: " + err.Error() + "\n")
		os.Exit(1)
	}
	if err := applyWorkerLandlockSandbox(workspace, broker, 1); err != nil {
		_, _ = os.Stderr.WriteString("sandbox probe: " + err.Error() + "\n")
		os.Exit(1)
	}
	return true
}

var (
	landlockProbeOnce sync.Once
	landlockProbeOK   bool
)

// probeLandlockSandbox verifies in a child process that Landlock ABI >= 4 and
// the seccomp filter can actually be applied on this host before the pool
// relies on the fallback. The result is cached per process.
func probeLandlockSandbox() bool {
	landlockProbeOnce.Do(func() {
		if detectLandlockABI() < 4 {
			return
		}
		executable, err := os.Executable()
		if err != nil {
			common.SysError("landlock sandbox probe: " + err.Error())
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, executable, sandboxLandlockProbeFlag)
		cmd.Env = []string{"PLAYGROUND_LANDLOCK_PROBE=1"}
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			common.SysError("landlock sandbox probe failed: " + strings.TrimSpace(stderr.String()) + " " + err.Error())
			return
		}
		landlockProbeOK = true
	})
	return landlockProbeOK
}

func sandboxProxyPort(proxyURL string) int {
	idx := strings.LastIndex(proxyURL, ":")
	if idx < 0 {
		return 0
	}
	port := strings.TrimRight(proxyURL[idx+1:], "/")
	n, err := strconv.Atoi(port)
	if err != nil || n <= 0 || n > 65535 {
		return 0
	}
	return n
}

func landlockWorkerEnvironment(workspaceDir, brokerDir, executable string) []string {
	return []string{
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		"HOME=" + workspaceDir,
		"TMPDIR=" + filepath.Join(workspaceDir, ".tmp"),
		"LANG=C.UTF-8",
		"PLAYGROUND_ISOLATED_WORKER=1",
		"PLAYGROUND_SANDBOX_WORKSPACE=" + workspaceDir,
		"PLAYGROUND_SANDBOX_BROKER_DIR=" + brokerDir,
		"PLAYGROUND_LANDLOCK=1",
	}
}
