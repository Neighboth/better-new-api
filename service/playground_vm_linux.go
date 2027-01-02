//go:build linux

package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

const sandboxVMGuestFlag = "--playground-vm-guest"

func sandboxVMConfigured() bool {
	return os.Getenv("PLAYGROUND_SANDBOX_VM") == "1"
}

// QEMU runs as the API's unprivileged account in a mandatory resource cgroup.
// The guest receives a private COW disk and framed workspace data, never a host
// filesystem share, application credentials, host devices or host networking.
func runSandboxVM(ctx context.Context, req SandboxExecRequest, workspace string, maxBytes int64, setting *operation_setting.PlaygroundSetting) (string, string, int, error) {
	ctx = withSandboxBandwidthLimits(ctx, setting)
	assets := "/opt/playground-vm"
	if configured := os.Getenv("PLAYGROUND_SANDBOX_VM_ASSETS"); configured != "" {
		assets = configured
	}
	binary, machine, console := "qemu-system-x86_64", "q35,accel=kvm", "ttyS0"
	if runtime.GOARCH == "arm64" {
		binary, machine, console = "qemu-system-aarch64", "virt,accel=kvm", "ttyAMA0"
	}
	qemu, err := exec.LookPath(binary)
	if err != nil {
		return "", "", 1, fmt.Errorf("%w: QEMU/KVM is required for VM execution", ErrSandboxUnavailable)
	}
	base := filepath.Join(assets, "rootfs.raw")
	baseInfo, err := os.Stat(base)
	if err != nil {
		return "", "", 1, fmt.Errorf("%w: VM image is unavailable", ErrSandboxUnavailable)
	}
	temp, err := os.MkdirTemp("", "pvm-")
	if err != nil {
		return "", "", 1, err
	}
	defer os.RemoveAll(temp)
	disk := filepath.Join(temp, "root.qcow2")
	// Storage is the complete guest disk, including its OS, not extra space
	// appended to the template. Never silently exceed the configured budget.
	virtualSize := maxBytes
	if virtualSize < baseInfo.Size()+64*1024*1024 {
		return "", "", 1, fmt.Errorf("%w: configured disk must hold the guest OS (minimum %d MiB)", ErrSandboxUnavailable, (baseInfo.Size()+64*1024*1024+1024*1024-1)/(1024*1024))
	}
	create := exec.CommandContext(ctx, "qemu-img", "create", "-q", "-f", "qcow2", "-F", "raw", "-b", base, disk, strconv.FormatInt(virtualSize, 10))
	if err := create.Run(); err != nil {
		return "", "", 1, fmt.Errorf("%w: cannot create VM disk: %w", ErrSandboxUnavailable, err)
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(temp, "control"), Net: "unix"})
	if err != nil {
		return "", "", 1, err
	}
	defer listener.Close()
	// A guest can reach only this checked HTTP/CONNECT proxy. SLIRP restrict=on
	// disables arbitrary host, LAN and Internet connections even for guest root.
	proxyListener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", "", 1, err
	}
	proxy := &http.Server{Handler: sandboxVMProxy(ctx), ReadHeaderTimeout: 5 * time.Second, MaxHeaderBytes: 32 * 1024, IdleTimeout: 10 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	go func() { _ = proxy.Serve(proxyListener) }()
	defer proxy.Close()
	proxyPort := proxyListener.Addr().(*net.TCPAddr).Port
	limits := *setting
	// QEMU page tables/device emulation need memory in addition to guest RAM.
	limits.CodeExecPerContainerRAMMB += 128
	limits.CodeExecPerContainerSwapMB = 0
	group, err := newSandboxProcessGroup(&limits)
	if err != nil {
		return "", "", 1, err
	}
	defer group.Close()
	args := []string{"-nodefaults", "-no-user-config", "-no-reboot", "-display", "none", "-monitor", "none", "-serial", "stdio", "-machine", machine, "-cpu", "host", "-smp", fmt.Sprintf("%d,sockets=1,cores=%d,threads=1", max(1, (setting.CodeExecPerContainerCPUPercent+99)/100), max(1, (setting.CodeExecPerContainerCPUPercent+99)/100)), "-m", strconv.Itoa(setting.CodeExecPerContainerRAMMB), "-kernel", filepath.Join(assets, "vmlinuz"), "-initrd", filepath.Join(assets, "initrd"), "-append", "root=/dev/vda rw rootwait init=/sandbox-init console=" + console + " quiet panic=-1 new_api_sandbox_vm=1 sandbox_cpu_percent=" + strconv.Itoa(setting.CodeExecPerContainerCPUPercent), "-drive", "file=" + disk + ",format=qcow2,if=virtio,cache=unsafe", "-device", "virtio-serial-pci", "-chardev", "socket,id=control,path=" + listener.Addr().String(), "-device", "virtserialport,chardev=control,name=new-api.control", "-netdev", fmt.Sprintf("user,id=network,restrict=on,guestfwd=tcp:10.0.2.100:3128-cmd:/usr/bin/nc 127.0.0.1 %d", proxyPort), "-device", "virtio-net-pci,netdev=network"}
	if swapMB := setting.CodeExecPerContainerSwapMB; swapMB > 0 {
		swap := filepath.Join(temp, "swap.raw")
		f, err := os.OpenFile(swap, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if err != nil {
			return "", "", 1, err
		}
		err = f.Truncate(int64(swapMB) * 1024 * 1024)
		f.Close()
		if err != nil {
			return "", "", 1, err
		}
		args = append(args, "-drive", "file="+swap+",format=raw,if=virtio,cache=unsafe")
	}
	cmd := exec.CommandContext(ctx, qemu, args...)
	cmd.Env = []string{"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=" + temp}
	consoleOutput := &boundedSandboxBuffer{limit: 4096}
	cmd.Stdout, cmd.Stderr = consoleOutput, consoleOutput
	group.configure(cmd)
	if err := cmd.Start(); err != nil {
		return "", "", 1, fmt.Errorf("%w: cannot start VM: %w", ErrSandboxUnavailable, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait(); listener.Close() }()
	stop := context.AfterFunc(ctx, func() { listener.Close() })
	defer stop()
	conn, err := listener.Accept()
	if err != nil {
		_ = group.Kill()
		<-done
		return "", "", 1, fmt.Errorf("%w: VM did not boot: %s", ErrSandboxUnavailable, consoleOutput.String())
	}
	defer conn.Close()
	closeOnCancel := context.AfterFunc(ctx, func() { conn.Close() })
	defer closeOnCancel()
	// Strip account/chat identity and all unrelated configuration before crossing
	// the VM boundary. The VM can forge replies; the host validates every byte.
	req.UserID, req.ChatUUID, req.WorkspaceDir = 0, "", "/workspace"
	payload, err := common.Marshal(sandboxWorkerRequest{Request: req, Setting: operation_setting.PlaygroundSetting{CodeExecTimeoutValue: setting.CodeExecTimeoutValue, CodeExecTimeoutUnit: setting.CodeExecTimeoutUnit, CodeExecPerContainerRAMMB: setting.CodeExecPerContainerRAMMB, CodeExecPerContainerCPUPercent: setting.CodeExecPerContainerCPUPercent, CodeExecPerContainerSwapMB: setting.CodeExecPerContainerSwapMB, CodeExecPerContainerStorageMB: setting.CodeExecPerContainerStorageMB}})
	if err == nil && len(payload) > 16*1024*1024 {
		err = errors.New("VM request size limit exceeded")
	}
	if err == nil {
		err = writeSandboxBrokerFrame(conn, payload)
	}
	if err == nil {
		var seed *os.Root
		seed, err = OpenSandboxWorkspace(workspace, false)
		if err == nil {
			err = writeSandboxSnapshot(seed, conn, maxBytes)
			seed.Close()
		}
	}
	var result SandboxExecResult
	if err == nil {
		var data []byte
		data, err = readSandboxFrame(conn, 8*maxSandboxOutputBytes+32768)
		if err == nil {
			err = common.Unmarshal(data, &result)
		}
		if err == nil && (len(result.Stdout) > maxSandboxOutputBytes || len(result.Stderr) > maxSandboxOutputBytes) {
			err = errors.New("VM output limit exceeded")
		}
	}
	exportDir := filepath.Join(temp, "export")
	if err == nil {
		err = os.Mkdir(exportDir, 0700)
	}
	if err == nil {
		var export *os.Root
		export, err = os.OpenRoot(exportDir)
		if err == nil {
			err = readSandboxSnapshot(conn, export, maxBytes)
			export.Close()
		}
	}
	// Stop the entire VM before importing any data. A malicious guest cannot
	// retain a process, a shared mount or a network connection after execution.
	_ = group.Kill()
	<-done
	if ctx.Err() != nil {
		return "", "execution timed out", 124, nil
	}
	if err != nil {
		return "", "", 1, fmt.Errorf("%w: invalid VM response: %w: %s", ErrSandboxUnavailable, err, consoleOutput.String())
	}
	if err := copySandboxWorkspace(exportDir, workspace, maxBytes); err != nil {
		return "", "", 1, err
	}
	return result.Stdout, result.Stderr, result.ExitCode, nil
}

func sandboxVMProxy(ctx context.Context) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect {
			dialer := newSandboxEgressDialer()
			upstream, err := dialer.DialContext(ctx, "tcp", r.Host)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			defer upstream.Close()
			client, rw, err := http.NewResponseController(w).Hijack()
			if err != nil {
				return
			}
			defer client.Close()
			_, err = rw.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n")
			if err != nil || rw.Flush() != nil {
				return
			}
			upstream = limitSandboxConn(ctx, upstream)
			stop := context.AfterFunc(ctx, func() { client.Close(); upstream.Close() })
			defer stop()
			finished := make(chan struct{}, 1)
			go func() { _, _ = io.Copy(upstream, rw); finished <- struct{}{} }()
			_, _ = io.Copy(client, upstream)
			client.Close()
			upstream.Close()
			<-finished
			return
		}
		if r.URL.Path == "/__webread" && !r.URL.IsAbs() {
			status, headers, body, err := sandboxReadPageResponse(ctx, r.URL.Query().Get("url"))
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			for key, value := range headers {
				w.Header().Set(key, value)
			}
			w.WriteHeader(status)
			_, _ = w.Write(body)
			return
		}
		if _, err := newSandboxEgressDialer().validateURL(r.URL.String()); err != nil {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		client := newSandboxHTTPClient(ctx, newSandboxEgressDialer())
		defer client.CloseIdleConnections()
		request := r.Clone(ctx)
		request.RequestURI = ""
		request.Header.Del("Proxy-Authorization")
		request.Header.Del("Proxy-Connection")
		response, err := client.Do(request)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer response.Body.Close()
		for key, values := range response.Header {
			for _, value := range values {
				w.Header().Add(key, value)
			}
		}
		w.WriteHeader(response.StatusCode)
		_, _ = io.Copy(w, response.Body)
	})
}

// This entry point runs only inside the separately booted guest, before normal
// application initialization. Guest root is real root in the guest kernel.
func RunPlaygroundVMGuest() bool {
	if len(os.Args) != 2 || os.Args[1] != sandboxVMGuestFlag {
		return false
	}
	cmdline, _ := os.ReadFile("/proc/cmdline")
	if os.Geteuid() != 0 || os.Getpid() <= 1 || !strings.Contains(string(cmdline), "new_api_sandbox_vm=1") {
		os.Exit(1)
	}
	stream, err := os.OpenFile("/dev/virtio-ports/new-api.control", os.O_RDWR, 0)
	if err != nil {
		os.Exit(1)
	}
	defer stream.Close()
	data, err := readSandboxFrame(stream, 16*1024*1024)
	var input sandboxWorkerRequest
	if err != nil || common.Unmarshal(data, &input) != nil {
		os.Exit(1)
	}
	resources, _ := common.Marshal(map[string]any{
		"cpu_percent": input.Setting.CodeExecPerContainerCPUPercent,
		"cpu_cores":   float64(input.Setting.CodeExecPerContainerCPUPercent) / 100,
		"memory_mb":   input.Setting.CodeExecPerContainerRAMMB,
		"swap_mb":     input.Setting.CodeExecPerContainerSwapMB,
		"disk_mb":     input.Setting.CodeExecPerContainerStorageMB,
	})
	_ = os.WriteFile("/etc/sandbox-resources.json", resources, 0644)
	maxBytes := int64(max(1, input.Setting.CodeExecPerContainerStorageMB)) * 1024 * 1024
	// The template contains /workspace/.tmp for package installation. Import
	// into an empty directory so persistent workspace entries never collide.
	if err := os.RemoveAll("/workspace"); err != nil {
		os.Exit(1)
	}
	if err := os.Mkdir("/workspace", 0700); err != nil {
		os.Exit(1)
	}
	root, err := os.OpenRoot("/workspace")
	if err != nil {
		os.Exit(1)
	}
	err = readSandboxSnapshot(stream, root, maxBytes)
	if err == nil {
		err = materializeSandboxFiles(root, input.Request.Files, maxBytes)
	}
	root.Close()
	if err != nil {
		fmt.Fprintln(os.Stderr, "VM workspace import:", err)
		os.Exit(1)
	}
	_ = os.MkdirAll("/workspace/.tmp", 0700)
	req := input.Request
	req.WorkspaceDir = "/workspace"
	if req.Env == nil {
		req.Env = map[string]string{}
	}
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
		req.Env[key] = "http://10.0.2.100:3128"
		_ = os.Setenv(key, req.Env[key])
	}
	req.Env["WEBREAD_ENDPOINT"] = "http://10.0.2.100:3128/__webread"
	_ = os.Setenv("PLAYGROUND_ISOLATED_WORKER", "1")
	ensureSandboxWebreadHelpers("/workspace")
	ctx, cancel := context.WithTimeout(context.Background(), input.Setting.CodeExecTimeoutDuration())
	defer cancel()
	var out, stderr string
	var exit int
	switch strings.ToLower(strings.TrimSpace(req.Language)) {
	case "wasm", "wasi", "webassembly":
		out, stderr, exit = runWazeroWASI(ctx, req, req.WorkspaceDir, input.Setting.CodeExecPerContainerRAMMB)
	case "sql", "sqlite":
		out, stderr, exit = runEmbeddedSQLite(ctx, req.Code, req.WorkspaceDir)
	default:
		out, stderr, exit = runSandboxNative(ctx, req)
	}
	// The host destroys the entire VM before importing the validated snapshot.
	// PID-namespace cleanup cannot be used here: a VM also has kernel threads.
	if len(out) > maxSandboxOutputBytes {
		out = out[:maxSandboxOutputBytes]
	}
	if len(stderr) > maxSandboxOutputBytes {
		stderr = stderr[:maxSandboxOutputBytes]
	}
	result, _ := common.Marshal(SandboxExecResult{Stdout: out, Stderr: stderr, ExitCode: exit, RuntimeTier: "kvm"})
	if writeSandboxBrokerFrame(stream, result) != nil {
		os.Exit(1)
	}
	root, err = os.OpenRoot("/workspace")
	if err != nil {
		os.Exit(1)
	}
	err = writeSandboxSnapshot(root, stream, maxBytes)
	root.Close()
	if err != nil {
		fmt.Fprintln(os.Stderr, "VM workspace export:", err)
		os.Exit(1)
	}
	return true
}
