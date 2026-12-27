package service

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

const sandboxWorkerFlag = "--playground-isolated-worker"

// ErrSandboxUnavailable identifies an isolation/runtime failure, not bad user code.
var ErrSandboxUnavailable = errors.New("secure code execution is unavailable")

var errSandboxLandlockUnsupported = errors.New("landlock isolation is unsupported on this platform")

// sandboxBrokerDirPath is the in-namespace broker directory. The bwrap worker
// mounts /run/sandbox-broker; the Landlock fallback passes a private temp dir.
func sandboxBrokerDirPath() string {
	if dir := strings.TrimSpace(os.Getenv("PLAYGROUND_SANDBOX_BROKER_DIR")); dir != "" {
		return dir
	}
	return defaultSandboxHTTPBrokerDir
}

const (
	maxSandboxBrokerFrameBytes    = 4 * 1024 * 1024
	maxSandboxBrokerRequests      = 64
	defaultSandboxHTTPBrokerDir   = "/run/sandbox-broker"
	sandboxHTTPBrokerRequestName  = "request"
	sandboxHTTPBrokerResponseName = "response"
	sandboxHTTPBrokerSocketName   = "egress.sock"
	maxSandboxTunnelConnections   = 16
)

type sandboxHTTPBrokerRequest struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    []byte            `json:"body,omitempty"`
	// Read asks the parent to fetch the URL and convert it to model-friendly
	// markdown (with the isolated browser renderer when configured).
	Read bool `json:"read,omitempty"`
}

type sandboxHTTPBrokerResponse struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    []byte            `json:"body,omitempty"`
	Error   string            `json:"error,omitempty"`
}

type sandboxTunnelRequest struct {
	HostPort string `json:"host_port"`
}

var (
	playgroundBrokerRequestPipe  *os.File
	playgroundBrokerResponsePipe *os.File
	playgroundBrokerMu           sync.Mutex
)

func writeSandboxBrokerFrame(w io.Writer, data []byte) error {
	if len(data) == 0 || len(data) > maxSandboxBrokerFrameBytes {
		return errors.New("invalid sandbox network broker frame size")
	}
	var header [4]byte
	binary.BigEndian.PutUint32(header[:], uint32(len(data)))
	if _, err := w.Write(header[:]); err != nil {
		return err
	}
	_, err := w.Write(data)
	return err
}

func readSandboxBrokerFrame(r io.Reader) ([]byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, err
	}
	size := binary.BigEndian.Uint32(header[:])
	if size == 0 || size > maxSandboxBrokerFrameBytes {
		return nil, errors.New("invalid sandbox network broker frame size")
	}
	data := make([]byte, int(size))
	if _, err := io.ReadFull(r, data); err != nil {
		return nil, err
	}
	return data, nil
}

func sandboxReadPageResponse(ctx context.Context, rawURL string) (int, map[string]string, []byte, error) {
	result, err := ReadWebpageMarkdown(ctx, rawURL)
	if err != nil {
		return 0, nil, nil, err
	}
	payload, err := common.Marshal(result)
	if err != nil {
		return 0, nil, nil, err
	}
	return http.StatusOK, map[string]string{"Content-Type": "application/json"}, payload, nil
}

func sandboxBrokerReadPage(rawURL string) (string, error) {
	var response sandboxHTTPBrokerResponse
	request, err := common.Marshal(sandboxHTTPBrokerRequest{Method: http.MethodGet, URL: rawURL, Read: true})
	if err != nil {
		return "", err
	}
	playgroundBrokerMu.Lock()
	defer playgroundBrokerMu.Unlock()
	if playgroundBrokerRequestPipe == nil || playgroundBrokerResponsePipe == nil {
		return "", errors.New("sandbox network broker is unavailable")
	}
	if err := writeSandboxBrokerFrame(playgroundBrokerRequestPipe, request); err != nil {
		return "", errors.New("sandbox network broker request failed")
	}
	responseData, err := readSandboxBrokerFrame(playgroundBrokerResponsePipe)
	if err != nil {
		return "", errors.New("sandbox network broker response failed")
	}
	if err := common.Unmarshal(responseData, &response); err != nil {
		return "", errors.New("invalid sandbox network broker response")
	}
	if response.Error != "" {
		return "", errors.New(response.Error)
	}
	var page WebpageReadResult
	if err := common.Unmarshal(response.Body, &page); err != nil {
		return "", errors.New("invalid webpage reader response")
	}
	if strings.TrimSpace(page.Title) != "" && !strings.HasPrefix(strings.TrimSpace(page.Markdown), "# ") {
		return "# " + strings.TrimSpace(page.Title) + "\n\n" + page.Markdown, nil
	}
	return page.Markdown, nil
}

func sandboxBrokerHTTPFetch(method, rawURL string, headers map[string]string, body []byte) (int, map[string]string, []byte, error) {
	playgroundBrokerMu.Lock()
	defer playgroundBrokerMu.Unlock()
	if playgroundBrokerRequestPipe == nil || playgroundBrokerResponsePipe == nil {
		return 0, nil, nil, errors.New("sandbox network broker is unavailable")
	}
	request, err := common.Marshal(sandboxHTTPBrokerRequest{Method: method, URL: rawURL, Headers: headers, Body: body})
	if err != nil {
		return 0, nil, nil, err
	}
	if err := writeSandboxBrokerFrame(playgroundBrokerRequestPipe, request); err != nil {
		return 0, nil, nil, errors.New("sandbox network broker request failed")
	}
	responseData, err := readSandboxBrokerFrame(playgroundBrokerResponsePipe)
	if err != nil {
		return 0, nil, nil, errors.New("sandbox network broker response failed")
	}
	var response sandboxHTTPBrokerResponse
	if err := common.Unmarshal(responseData, &response); err != nil {
		return 0, nil, nil, errors.New("invalid sandbox network broker response")
	}
	if response.Error != "" {
		return 0, nil, nil, errors.New(response.Error)
	}
	return response.Status, response.Headers, response.Body, nil
}

func brokerSandboxHTTP(ctx context.Context, requests io.Reader, responses io.Writer) error {
	for requestCount := 0; requestCount < maxSandboxBrokerRequests; requestCount++ {
		data, err := readSandboxBrokerFrame(requests)
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, os.ErrClosed) {
			return nil
		}
		if err != nil {
			return err
		}
		var request sandboxHTTPBrokerRequest
		var response sandboxHTTPBrokerResponse
		if err := common.Unmarshal(data, &request); err != nil {
			response.Error = "invalid sandbox network request"
		} else if len(request.Body) > maxSandboxHTTPBodyBytes {
			response.Error = "sandbox network request body limit exceeded"
		} else if request.Read {
			response.Status, response.Headers, response.Body, err = sandboxReadPageResponse(ctx, request.URL)
			if err != nil {
				response.Error = err.Error()
			}
		} else {
			response.Status, response.Headers, response.Body, err = sandboxSafeHTTPFetch(ctx, request.Method, request.URL, request.Headers, request.Body)
			if err != nil {
				response.Error = err.Error()
			}
		}
		responseData, marshalErr := common.Marshal(response)
		if marshalErr != nil {
			return marshalErr
		}
		if err := writeSandboxBrokerFrame(responses, responseData); err != nil {
			return err
		}
	}
	return errors.New("sandbox network request limit exceeded")
}

func sandboxBrokerTunnel(hostPort string) (net.Conn, error) {
	conn, err := net.DialTimeout("unix", filepath.Join(sandboxBrokerDirPath(), sandboxHTTPBrokerSocketName), 5*time.Second)
	if err != nil {
		return nil, errors.New("sandbox network tunnel is unavailable")
	}
	request, err := common.Marshal(sandboxTunnelRequest{HostPort: hostPort})
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := writeSandboxBrokerFrame(conn, request); err != nil {
		_ = conn.Close()
		return nil, errors.New("sandbox network tunnel request failed")
	}
	data, err := readSandboxBrokerFrame(conn)
	if err != nil {
		_ = conn.Close()
		return nil, errors.New("sandbox network tunnel response failed")
	}
	var response sandboxHTTPBrokerResponse
	if err := common.Unmarshal(data, &response); err != nil {
		_ = conn.Close()
		return nil, errors.New("invalid sandbox network tunnel response")
	}
	if response.Error != "" {
		_ = conn.Close()
		return nil, errors.New(response.Error)
	}
	return conn, nil
}

func startSandboxHTTPProxy() (*http.Server, string, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", err
	}
	proxy := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL != nil && r.URL.Path == "/__webread" {
				sandboxWebreadHandler(w, r)
				return
			}
			if r.Method == http.MethodConnect {
				sandboxHTTPConnectProxy(w, r)
				return
			}
			if r.URL == nil || !r.URL.IsAbs() || (r.URL.Scheme != "http" && r.URL.Scheme != "https") {
				http.Error(w, "proxy requires an absolute HTTP URL", http.StatusBadRequest)
				return
			}
			body, err := io.ReadAll(io.LimitReader(r.Body, maxSandboxHTTPBodyBytes+1))
			if err != nil || len(body) > maxSandboxHTTPBodyBytes {
				http.Error(w, "request body limit exceeded", http.StatusRequestEntityTooLarge)
				return
			}
			headers := make(map[string]string, len(r.Header))
			for key, values := range r.Header {
				switch strings.ToLower(key) {
				case "proxy-authorization", "proxy-connection", "connection", "keep-alive", "transfer-encoding":
					continue
				}
				if len(values) > 0 {
					headers[key] = strings.Join(values, ", ")
				}
			}
			status, responseHeaders, responseBody, err := sandboxBrokerHTTPFetch(r.Method, r.URL.String(), headers, body)
			if err != nil {
				http.Error(w, "public network request failed", http.StatusBadGateway)
				return
			}
			for key, value := range responseHeaders {
				switch strings.ToLower(key) {
				case "connection", "keep-alive", "transfer-encoding", "content-length":
					continue
				}
				w.Header().Set(key, value)
			}
			w.WriteHeader(status)
			_, _ = w.Write(responseBody)
		}),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       30 * time.Second,
	}
	go func() { _ = proxy.Serve(listener) }()
	return proxy, "http://" + listener.Addr().String(), nil
}

func sandboxWebreadHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	target := strings.TrimSpace(r.URL.Query().Get("url"))
	if target == "" {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"ok":false,"error":"url is required"}`))
		return
	}
	markdown, err := sandboxBrokerReadPage(target)
	if err != nil {
		payload, _ := common.Marshal(map[string]any{"ok": false, "error": err.Error()})
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write(payload)
		return
	}
	payload, _ := common.Marshal(map[string]any{"ok": true, "url": target, "markdown": markdown})
	_, _ = w.Write(payload)
}

func sandboxHTTPConnectProxy(w http.ResponseWriter, r *http.Request) {
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "proxy does not support CONNECT", http.StatusInternalServerError)
		return
	}
	client, buffered, err := hijacker.Hijack()
	if err != nil {
		return
	}
	defer client.Close()
	upstream, err := sandboxBrokerTunnel(r.Host)
	if err != nil {
		_, _ = buffered.WriteString("HTTP/1.1 502 Bad Gateway\r\nConnection: close\r\n\r\n")
		_ = buffered.Flush()
		return
	}
	defer upstream.Close()
	if _, err := buffered.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	if err := buffered.Flush(); err != nil {
		return
	}
	if pending := buffered.Reader.Buffered(); pending > 0 {
		data, err := buffered.Reader.Peek(pending)
		if err != nil {
			return
		}
		if _, err := upstream.Write(data); err != nil {
			return
		}
		_, _ = buffered.Reader.Discard(pending)
	}
	done := make(chan struct{}, 1)
	go func() {
		_, _ = io.Copy(upstream, buffered.Reader)
		_ = upstream.Close()
		done <- struct{}{}
	}()
	_, _ = io.Copy(client, upstream)
	_ = client.Close()
	<-done
}

func brokerSandboxTunnel(ctx context.Context, conn net.Conn) {
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	data, err := readSandboxBrokerFrame(conn)
	if err != nil {
		return
	}
	_ = conn.SetReadDeadline(time.Time{})
	var request sandboxTunnelRequest
	var response sandboxHTTPBrokerResponse
	if err := common.Unmarshal(data, &request); err != nil {
		response.Error = "invalid sandbox tunnel request"
	} else {
		host, portText, splitErr := net.SplitHostPort(strings.TrimSpace(request.HostPort))
		port, portErr := strconv.Atoi(portText)
		if splitErr != nil || portErr != nil || port < 1 || port > 65535 {
			response.Error = "invalid sandbox tunnel destination"
		} else {
			ips, lookupErr := net.DefaultResolver.LookupIPAddr(ctx, host)
			if lookupErr != nil || len(ips) == 0 {
				response.Error = "sandbox tunnel destination could not be resolved"
			} else {
				for _, address := range ips {
					if isPrivateOrLocalIP(address.IP) {
						response.Error = "sandbox tunnel destination resolved to a private or local IP"
						break
					}
				}
				if response.Error == "" {
					upstream, dialErr := (&net.Dialer{Timeout: 8 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(ips[0].IP.String(), portText))
					if dialErr != nil {
						response.Error = "sandbox tunnel connection failed"
					} else {
						upstream = limitSandboxConn(ctx, upstream)
						responseData, marshalErr := common.Marshal(response)
						if marshalErr != nil || writeSandboxBrokerFrame(conn, responseData) != nil {
							_ = upstream.Close()
							return
						}
						stop := context.AfterFunc(ctx, func() {
							_ = conn.Close()
							_ = upstream.Close()
						})
						var wait sync.WaitGroup
						wait.Add(1)
						go func() {
							defer wait.Done()
							_, _ = io.Copy(upstream, conn)
							_ = upstream.Close()
						}()
						_, _ = io.Copy(conn, upstream)
						_ = conn.Close()
						wait.Wait()
						stop()
						return
					}
				}
			}
		}
	}
	responseData, marshalErr := common.Marshal(response)
	if marshalErr == nil {
		_ = writeSandboxBrokerFrame(conn, responseData)
	}
}

func serveSandboxTunnelRequests(ctx context.Context, listener *net.UnixListener) error {
	var wait sync.WaitGroup
	active := make(chan struct{}, maxSandboxTunnelConnections)
	for {
		conn, err := listener.AcceptUnix()
		if err != nil {
			wait.Wait()
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		select {
		case active <- struct{}{}:
			wait.Add(1)
			go func() {
				defer wait.Done()
				defer func() { <-active }()
				brokerSandboxTunnel(ctx, conn)
			}()
		default:
			_ = conn.Close()
		}
	}
}

type sandboxWorkerRequest struct {
	Request SandboxExecRequest                  `json:"request"`
	Setting operation_setting.PlaygroundSetting `json:"setting"`
}

// boundedSandboxBuffer consumes excess output without retaining it in the API
// process. Truncating after cmd.Run would leave the server vulnerable to OOM.
type boundedSandboxBuffer struct {
	bytes.Buffer
	limit     int
	truncated bool
}

func (b *boundedSandboxBuffer) Write(p []byte) (int, error) {
	n := len(p)
	remaining := b.limit - b.Len()
	if remaining < len(p) {
		b.truncated = true
		if remaining < 0 {
			remaining = 0
		}
		p = p[:remaining]
	}
	_, _ = b.Buffer.Write(p)
	return n, nil
}

// copySandboxWorkspace never follows links and opens files relative to directory
// handles. Both input and output are untrusted, including pre-existing workspaces.
func copySandboxWorkspace(source, destination string, maxBytes int64) error {
	src, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenRoot(destination)
	if err != nil {
		return err
	}
	defer dst.Close()
	var total int64
	var walk func(string) error
	walk = func(dir string) error {
		f, err := src.Open(dir)
		if err != nil {
			return err
		}
		entries, err := f.ReadDir(-1)
		_ = f.Close()
		if err != nil {
			return err
		}
		for _, entry := range entries {
			rel := filepath.Join(dir, entry.Name())
			info, err := src.Lstat(rel)
			if err != nil {
				return err
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return errors.New("sandbox workspace links are not permitted")
			}
			if info.IsDir() {
				if err := dst.MkdirAll(rel, 0o700); err != nil {
					return err
				}
				if err := walk(rel); err != nil {
					return err
				}
				continue
			}
			if !info.Mode().IsRegular() {
				return errors.New("sandbox workspace contains a special file")
			}
			total += info.Size()
			if total > maxBytes {
				return ErrSandboxWorkspaceFull
			}
			in, err := src.Open(rel)
			if err != nil {
				return err
			}
			out, err := dst.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
			if err != nil {
				in.Close()
				return err
			}
			n, copyErr := io.Copy(out, io.LimitReader(in, maxBytes-total+info.Size()+1))
			in.Close()
			closeErr := out.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
			if n > info.Size() {
				return errors.New("sandbox workspace changed during copy")
			}
		}
		return nil
	}
	return walk(".")
}

// Guest UID 0 is only a namespace mapping of the non-root API account. Require
// user namespaces explicitly: --unshare-all alone makes them best effort.
//
// sandboxNamespaceArgs returns the hardening set that detectBwrapBinary
// validated on this host: the cached baseline when the hardened probe failed
// (old bwrap without the flags, or Docker's read-only /proc/sys breaking the
// max_user_namespaces sysctl write), otherwise the hardened set. Callers
// always run detectBwrapBinary() first, which populates the cache safely.
func sandboxNamespaceArgs() []string {
	if sandboxBwrapNamespaceArgs != nil {
		return sandboxBwrapNamespaceArgs
	}
	return sandboxHardenedNamespaceArgs()
}

func sandboxBaselineNamespaceArgs() []string {
	return []string{"--unshare-all", "--unshare-user", "--uid", "0", "--gid", "0",
		"--new-session", "--die-with-parent", "--cap-drop", "ALL"}
}

func sandboxHardenedNamespaceArgs() []string {
	return []string{"--unshare-all", "--unshare-user", "--uid", "0", "--gid", "0",
		"--disable-userns", "--assert-userns-disabled", "--new-session", "--die-with-parent", "--cap-drop", "ALL"}
}

func runSandboxWorker(ctx context.Context, req SandboxExecRequest, workspace string, maxBytes int64, setting *operation_setting.PlaygroundSetting) (string, string, int, error) {
	ctx = withSandboxBandwidthLimits(ctx, setting)
	bwrap := detectBwrapBinary()
	landlockMode := false
	if bwrap == "" {
		if probeLandlockSandbox() {
			landlockMode = true
		} else {
			return "", "", 1, fmt.Errorf("%w: OS isolation is required; unsafe fallback is disabled (bwrap: %s; landlock ABI %d)", ErrSandboxUnavailable, bwrapProbeDetail(), detectLandlockABI())
		}
	}
	executable, err := os.Executable()
	if err != nil {
		return "", "", 1, err
	}
	// A fresh mount prevents user-created mount points, symlinks and helper files
	// from exposing the application's /data tree to the worker.
	isolated, err := os.MkdirTemp("", "playground-isolated-")
	if err != nil {
		return "", "", 1, fmt.Errorf("%w: %w", ErrSandboxWorkspaceUnavailable, err)
	}
	defer os.RemoveAll(isolated)
	if err := copySandboxWorkspace(workspace, isolated, maxBytes); err != nil {
		return "", "", 1, fmt.Errorf("%w: %w", ErrSandboxWorkspaceUnavailable, err)
	}
	req.WorkspaceDir = "/workspace"
	// The worker only needs code, explicit user inputs and execution limits.
	// Do not serialize the dashboard configuration or account/chat identity.
	req.UserID, req.ChatUUID = 0, ""
	payload, err := common.Marshal(sandboxWorkerRequest{Request: req, Setting: operation_setting.PlaygroundSetting{
		CodeExecPerContainerRAMMB:      setting.CodeExecPerContainerRAMMB,
		CodeExecPerContainerStorageMB:  setting.CodeExecPerContainerStorageMB,
		CodeExecPerContainerCPUPercent: setting.CodeExecPerContainerCPUPercent,
		CodeExecTimeoutValue:           setting.CodeExecTimeoutValue,
		CodeExecTimeoutUnit:            setting.CodeExecTimeoutUnit,
	}})
	if err != nil {
		return "", "", 1, err
	}
	brokerDir, err := createSandboxHTTPBrokerPipes()
	if err != nil {
		return "", "", 1, err
	}
	defer os.RemoveAll(brokerDir)
	egressListener, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(brokerDir, sandboxHTTPBrokerSocketName), Net: "unix"})
	if err != nil {
		return "", "", 1, err
	}
	if err := os.Chmod(filepath.Join(brokerDir, sandboxHTTPBrokerSocketName), 0o600); err != nil {
		_ = egressListener.Close()
		return "", "", 1, err
	}
	brokerCtx, stopBroker := context.WithCancel(ctx)
	tunnelDone := make(chan error, 1)
	go func() { tunnelDone <- serveSandboxTunnelRequests(brokerCtx, egressListener) }()
	stopTunnelBroker := func() {
		stopBroker()
		_ = egressListener.Close()
		<-tunnelDone
	}
	var cmd *exec.Cmd
	if landlockMode {
		if err := os.MkdirAll(filepath.Join(isolated, ".tmp"), 0o700); err != nil {
			stopTunnelBroker()
			return "", "", 1, fmt.Errorf("%w: %w", ErrSandboxWorkspaceUnavailable, err)
		}
		cmd = exec.CommandContext(ctx, executable, sandboxWorkerFlag)
		cmd.Dir = isolated
		cmd.Env = landlockWorkerEnvironment(isolated, brokerDir, executable)
	} else {
		args := append(sandboxNamespaceArgs(),
			"--ro-bind", "/usr", "/usr", "--ro-bind", "/bin", "/bin",
			"--ro-bind-try", "/lib", "/lib", "--ro-bind-try", "/lib64", "/lib64",
			"--ro-bind-try", "/etc/ssl", "/etc/ssl", "--ro-bind-try", "/etc/ca-certificates", "/etc/ca-certificates",
			"--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--dir", "/run", "--ro-bind", brokerDir, defaultSandboxHTTPBrokerDir,
			"--bind", isolated, "/workspace", "--ro-bind", executable, "/sandbox-worker",
			"--chdir", "/workspace", "--clearenv",
			"--setenv", "HOME", "/workspace", "--setenv", "PATH", "/usr/local/bin:/usr/bin:/bin",
			"--setenv", "PLAYGROUND_ISOLATED_WORKER", "1", "--", "/sandbox-worker", sandboxWorkerFlag)
		cmd = exec.CommandContext(ctx, bwrap, args...)
		cmd.Env = []string{"PATH=/usr/local/bin:/usr/bin:/bin"}
	}
	cmd.Stdin = bytes.NewReader(payload)
	stdout := &boundedSandboxBuffer{limit: 8*maxSandboxOutputBytes + 32768}
	stderr := &boundedSandboxBuffer{limit: 4096}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Start(); err != nil {
		stopTunnelBroker()
		return "", "", 1, fmt.Errorf("%w: failed to start isolated worker: %w", ErrSandboxUnavailable, err)
	}
	brokerRequestReader, err := os.OpenFile(filepath.Join(brokerDir, sandboxHTTPBrokerRequestName), os.O_RDWR, 0)
	if err != nil {
		stopTunnelBroker()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return "", "", 1, err
	}
	brokerResponseWriter, err := os.OpenFile(filepath.Join(brokerDir, sandboxHTTPBrokerResponseName), os.O_RDWR, 0)
	if err != nil {
		_ = brokerRequestReader.Close()
		stopTunnelBroker()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return "", "", 1, err
	}
	brokerDone := make(chan error, 1)
	go func() {
		brokerDone <- brokerSandboxHTTP(ctx, brokerRequestReader, brokerResponseWriter)
	}()
	runErr := cmd.Wait()
	stopTunnelBroker()
	_ = brokerRequestReader.Close()
	_ = brokerResponseWriter.Close()
	brokerErr := <-brokerDone
	if runErr != nil {
		if ctx.Err() != nil {
			return "", "execution timed out", 124, nil
		}
		if brokerErr != nil && !errors.Is(brokerErr, os.ErrClosed) && !errors.Is(brokerErr, io.ErrClosedPipe) {
			stderr.WriteString("; network broker: " + brokerErr.Error())
		}
		// Never retry without namespaces, even on kernels that prohibit userns.
		return "", "", 1, fmt.Errorf("%w: isolated execution failed (no unsafe fallback): %w: %s", ErrSandboxUnavailable, runErr, stderr.String())
	}
	if brokerErr != nil {
		return "", "", 1, fmt.Errorf("isolated network broker failed: %w", brokerErr)
	}
	if stdout.truncated {
		return "", "", 1, errors.New("isolated worker output limit exceeded")
	}
	var result SandboxExecResult
	if err := common.Unmarshal(stdout.Bytes(), &result); err != nil {
		return "", "", 1, errors.New("invalid isolated worker response")
	}
	if err := copySandboxWorkspace(isolated, workspace, maxBytes); err != nil {
		return "", "", 1, fmt.Errorf("%w: %w", ErrSandboxWorkspaceUnavailable, err)
	}
	return result.Stdout, result.Stderr, result.ExitCode, nil
}

// RunPlaygroundSandboxWorker must run before database/cache initialization. The
// process receives neither application credentials nor host networking/mounts.
func RunPlaygroundSandboxWorker() bool {
	if len(os.Args) != 2 || os.Args[1] != sandboxWorkerFlag {
		return false
	}
	if os.Getenv("PLAYGROUND_ISOLATED_WORKER") != "1" {
		os.Exit(1)
	}
	var err error
	playgroundBrokerRequestPipe, err = os.OpenFile(filepath.Join(sandboxBrokerDirPath(), sandboxHTTPBrokerRequestName), os.O_WRONLY, 0)
	if err != nil {
		os.Exit(1)
	}
	playgroundBrokerResponsePipe, err = os.OpenFile(filepath.Join(sandboxBrokerDirPath(), sandboxHTTPBrokerResponseName), os.O_RDONLY, 0)
	if err != nil {
		os.Exit(1)
	}
	var input sandboxWorkerRequest
	if err := common.DecodeJson(io.LimitReader(os.Stdin, 16*1024*1024), &input); err != nil {
		os.Exit(1)
	}
	if err := configureSandboxWorkerLimits(input.Setting.CodeExecPerContainerRAMMB, input.Setting.CodeExecTimeoutDuration()); err != nil {
		os.Exit(1)
	}
	proxy, proxyURL, err := startSandboxHTTPProxy()
	if err != nil {
		os.Exit(1)
	}
	defer func() { _ = proxy.Close() }()
	debug.SetMemoryLimit(int64(max(64, input.Setting.CodeExecPerContainerRAMMB)) * 1024 * 1024 * 3 / 4)
	req := input.Request
	workspaceDir := strings.TrimSpace(os.Getenv("PLAYGROUND_SANDBOX_WORKSPACE"))
	if workspaceDir == "" {
		workspaceDir = "/workspace"
	}
	req.WorkspaceDir = workspaceDir
	if req.Env == nil {
		req.Env = make(map[string]string)
	}
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
		req.Env[key] = proxyURL
	}
	webreadEndpoint := strings.TrimRight(proxyURL, "/") + "/__webread"
	req.Env["WEBREAD_ENDPOINT"] = webreadEndpoint
	_ = os.Setenv("WEBREAD_ENDPOINT", webreadEndpoint)
	_ = os.Setenv("HTTP_PROXY", proxyURL)
	_ = os.Setenv("HTTPS_PROXY", proxyURL)
	_ = os.Setenv("ALL_PROXY", proxyURL)
	_ = os.Setenv("http_proxy", proxyURL)
	_ = os.Setenv("https_proxy", proxyURL)
	_ = os.Setenv("all_proxy", proxyURL)
	maxBytes := int64(max(1, input.Setting.CodeExecPerContainerStorageMB)) * 1024 * 1024
	ensureSandboxWebreadHelpers(req.WorkspaceDir)
	if os.Getenv("PLAYGROUND_LANDLOCK") == "1" {
		if err := os.MkdirAll(filepath.Join(req.WorkspaceDir, ".tmp"), 0o700); err != nil {
			os.Exit(1)
		}
		port := sandboxProxyPort(proxyURL)
		if err := applyWorkerLandlockSandbox(req.WorkspaceDir, sandboxBrokerDirPath(), port); err != nil {
			_, _ = os.Stderr.WriteString("sandbox: " + err.Error() + "\n")
			os.Exit(1)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), input.Setting.CodeExecTimeoutDuration())
	defer cancel()
	var out, errout string
	var exit int
	switch strings.ToLower(strings.TrimSpace(req.Language)) {
	case "wasm", "wasi", "webassembly":
		out, errout, exit = runWazeroWASI(ctx, req, req.WorkspaceDir, input.Setting.CodeExecPerContainerRAMMB)
	case "js", "javascript", "node", "nodejs", "ts", "typescript", "":
		code := req.Code
		if req.Language == "ts" || req.Language == "typescript" {
			code = stripSimpleTypeScriptAnnotations(code)
		}
		out, errout, exit = runGojaJS(ctx, code, req.WorkspaceDir, maxBytes, req.Env)
	case "go", "golang":
		out, errout, exit = runYaegiGo(ctx, req.Code, req.WorkspaceDir, req.Env)
	case "lua":
		out, errout, exit = runGopherLua(ctx, req.Code, req.WorkspaceDir, maxBytes, req.Env)
	case "sql", "sqlite":
		out, errout, exit = runEmbeddedSQLite(ctx, req.Code, req.WorkspaceDir)
	case "py", "python", "python3":
		out, errout, exit, _ = runIsolatedPython(ctx, req.Code, req.WorkspaceDir, maxBytes, &input.Setting, req.Env)
	case "php":
		out, errout, exit, _ = runIsolatedPHP(ctx, req.Code, req.WorkspaceDir, &input.Setting, req.Env)
	case "rb", "ruby":
		out, errout, exit, _ = runIsolatedRuby(ctx, req.Code, req.WorkspaceDir, &input.Setting, req.Env)
	case "sh", "bash", "shell":
		out, errout, exit, _ = runIsolatedOrVirtualShell(ctx, req.Code, req.WorkspaceDir, maxBytes, &input.Setting, req.Env)
	default:
		errout, exit = "unsupported sandbox language", 1
	}
	truncated := len(out) > maxSandboxOutputBytes || len(errout) > maxSandboxOutputBytes
	if len(out) > maxSandboxOutputBytes {
		out = out[:maxSandboxOutputBytes]
	}
	if len(errout) > maxSandboxOutputBytes {
		errout = errout[:maxSandboxOutputBytes]
	}
	data, err := common.Marshal(SandboxExecResult{Stdout: out, Stderr: errout, ExitCode: exit, Truncated: truncated})
	if err != nil {
		os.Exit(1)
	}
	_, _ = os.Stdout.Write(data)
	return true
}
