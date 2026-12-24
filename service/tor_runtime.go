package service

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// TorRuntime runs one unprivileged tor process as a local SOCKS5 endpoint and
// registers it in the managed proxy pool. Tor needs no TUN device, no
// capabilities and no host networking: the relay reaches it through the same
// socks5 proxy URL path as every other pool entry, and the egress check
// reuses the shared ipify probe. A new process means a new circuit, so
// restarting the runtime rotates the exit identity.
type TorRuntimeStatus struct {
	Running   bool   `json:"running"`
	SocksPort int    `json:"socks_port,omitempty"`
	EgressIP  string `json:"egress_ip,omitempty"`
	ProxyID   int    `json:"proxy_id,omitempty"`
	Error     string `json:"error,omitempty"`
}

type torProcessHandle interface {
	Stdout() io.Reader
	Kill()
	Wait() error
}

var (
	// Seams so unit tests can exercise the lifecycle without a real tor
	// binary or a live network.
	torBinaryPath   = func() (string, error) { return defaultTorBinaryPath() }
	torSpawnProcess = func(ctx context.Context, bin string, args []string) (torProcessHandle, error) {
		return defaultTorSpawn(ctx, bin, args)
	}
	torEgressCheck = func(ctx context.Context, socksPort int) (string, error) {
		return defaultTorEgressCheck(ctx, socksPort)
	}
)

func defaultTorBinaryPath() (string, error) {
	if override := strings.TrimSpace(os.Getenv("TOR_BINARY_PATH")); override != "" {
		if _, err := os.Stat(override); err == nil {
			return override, nil
		}
		return "", fmt.Errorf("TOR_BINARY_PATH points to a missing file: %s", override)
	}
	for _, candidate := range []string{"tor"} {
		if bin, err := exec.LookPath(candidate); err == nil {
			return bin, nil
		}
	}
	return "", errors.New("tor binary is not installed; install tor or set TOR_BINARY_PATH")
}

func defaultTorSpawn(ctx context.Context, bin string, args []string) (torProcessHandle, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &execTorProcess{cmd: cmd, stdout: stdout}, nil
}

type execTorProcess struct {
	cmd    *exec.Cmd
	stdout io.Reader
}

func (p *execTorProcess) Stdout() io.Reader { return p.stdout }
func (p *execTorProcess) Kill()             { _ = p.cmd.Process.Kill() }
func (p *execTorProcess) Wait() error       { return p.cmd.Wait() }

func defaultTorEgressCheck(ctx context.Context, socksPort int) (string, error) {
	probe := model.ProxyPoolProxy{
		URL:       fmt.Sprintf("socks5://127.0.0.1:%d", socksPort),
		ProxyType: "tor",
	}
	ip, _, err := probeProxy(ctx, probe)
	if err != nil {
		return "", err
	}
	return ip, nil
}

type torRuntime struct {
	mu        sync.Mutex
	running   bool
	socksPort int
	egressIP  string
	proxyID   int
	lastError string
	cancel    context.CancelFunc
}

var torState = &torRuntime{}

const (
	torBootstrapTimeout = 120 * time.Second
	torEgressTimeout    = 30 * time.Second
)

// StartTorRuntime starts the managed tor process, verifies real public egress
// through it and registers the SOCKS endpoint in the proxy pool. It fails
// closed: on any bootstrap, egress or registration error the process is
// killed and nothing is registered.
func StartTorRuntime(ctx context.Context) (TorRuntimeStatus, error) {
	torState.mu.Lock()
	defer torState.mu.Unlock()
	if torState.running {
		return torStatusLocked(), nil
	}

	bin, err := torBinaryPath()
	if err != nil {
		torState.lastError = err.Error()
		return TorRuntimeStatus{}, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		torState.lastError = err.Error()
		return TorRuntimeStatus{}, fmt.Errorf("could not reserve a local SOCKS port: %w", err)
	}
	socksPort := listener.Addr().(*net.TCPAddr).Port
	if closeErr := listener.Close(); closeErr != nil {
		torState.lastError = closeErr.Error()
		return TorRuntimeStatus{}, closeErr
	}
	dataDir := filepath.Join(os.TempDir(), "new-api-tor")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		torState.lastError = err.Error()
		return TorRuntimeStatus{}, fmt.Errorf("could not prepare the tor data directory: %w", err)
	}

	runCtx, cancel := context.WithCancel(ctx)
	args := []string{
		"--SocksPort", fmt.Sprintf("127.0.0.1:%d", socksPort),
		"--DataDirectory", dataDir,
		"--SafeLogging", "1",
		"--Log", "notice stdout",
	}
	proc, err := torSpawnProcess(runCtx, bin, args)
	if err != nil {
		cancel()
		torState.lastError = err.Error()
		return TorRuntimeStatus{}, fmt.Errorf("could not start tor: %w", err)
	}

	bootstrapped := make(chan error, 1)
	go func() {
		bootstrapped <- waitForTorBootstrap(proc.Stdout(), torBootstrapTimeout)
	}()
	if bootErr := <-bootstrapped; bootErr != nil {
		proc.Kill()
		_ = proc.Wait()
		cancel()
		torState.lastError = bootErr.Error()
		return TorRuntimeStatus{}, bootErr
	}

	egressCtx, egressCancel := context.WithTimeout(context.WithoutCancel(runCtx), torEgressTimeout)
	ip, err := torEgressCheck(egressCtx, socksPort)
	egressCancel()
	if err != nil {
		proc.Kill()
		_ = proc.Wait()
		cancel()
		torState.lastError = err.Error()
		return TorRuntimeStatus{}, fmt.Errorf("tor egress check failed: %w", err)
	}

	proxy, err := model.UpsertTorPoolProxy(socksPort, ip)
	if err != nil {
		proc.Kill()
		_ = proc.Wait()
		cancel()
		torState.lastError = err.Error()
		return TorRuntimeStatus{}, fmt.Errorf("could not register the tor proxy in the pool: %w", err)
	}

	torState.running = true
	torState.socksPort = socksPort
	torState.egressIP = ip
	torState.proxyID = proxy.Id
	torState.lastError = ""
	torState.cancel = cancel

	go func() {
		_ = proc.Wait()
		torState.mu.Lock()
		defer torState.mu.Unlock()
		if torState.running && torState.socksPort == socksPort {
			torState.running = false
			torState.lastError = "tor process exited unexpectedly"
			torState.egressIP = ""
			torState.socksPort = 0
			cancel()
			common.SysError("tor: process exited unexpectedly; the registered proxy row is now stale")
		}
	}()

	model.RecordProxyPoolEvent(0, -1, proxy.Id, "tor", "tor_started", "Managed tor SOCKS proxy started; egress "+ip)
	common.SysLog(fmt.Sprintf("tor: managed SOCKS proxy on 127.0.0.1:%d (egress %s)", socksPort, ip))
	return torStatusLocked(), nil
}

func waitForTorBootstrap(stdout io.Reader, timeout time.Duration) error {
	done := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 0, 64*1024), 64*1024)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.Contains(line, "Bootstrapped 100%") {
				done <- nil
				return
			}
			if strings.Contains(line, "[warn]") || strings.Contains(line, "[err]") {
				// Warnings can precede success; only hard failures abort here.
				if strings.Contains(line, "Can't listen on") || strings.Contains(line, "Failed to bind") {
					done <- fmt.Errorf("tor failed to bind: %s", strings.TrimSpace(line))
					return
				}
			}
		}
		done <- errors.New("tor exited before finishing bootstrap")
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(timeout):
		return errors.New("tor bootstrap timed out")
	}
}

// StopTorRuntime stops the managed tor process and removes its pool row so no
// channel keeps routing through a dead endpoint.
func StopTorRuntime() (TorRuntimeStatus, error) {
	torState.mu.Lock()
	defer torState.mu.Unlock()
	status := torStatusLocked()
	if !torState.running {
		return status, nil
	}
	proxyID := torState.proxyID
	if torState.cancel != nil {
		torState.cancel()
	}
	torState.running = false
	torState.egressIP = ""
	torState.socksPort = 0
	if err := model.DeleteProxyPoolProxy(proxyID); err != nil {
		torState.lastError = err.Error()
		return TorRuntimeStatus{}, err
	}
	model.RecordProxyPoolEvent(0, -1, proxyID, "tor", "tor_stopped", "Managed tor SOCKS proxy stopped and removed")
	return TorRuntimeStatus{}, nil
}

// GetTorRuntimeStatus reports the managed tor transport without changing it.
func GetTorRuntimeStatus() TorRuntimeStatus {
	torState.mu.Lock()
	defer torState.mu.Unlock()
	return torStatusLocked()
}

func torStatusLocked() TorRuntimeStatus {
	return TorRuntimeStatus{
		Running:   torState.running,
		SocksPort: torState.socksPort,
		EgressIP:  torState.egressIP,
		ProxyID:   torState.proxyID,
		Error:     torState.lastError,
	}
}
