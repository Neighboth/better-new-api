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

// sandboxBrokerDirPath is the in-namespace broker directory. There is no
// non-namespace execution fallback.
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
	return readSandboxFrame(r, maxSandboxBrokerFrameBytes)
}

func readSandboxFrame(r io.Reader, limit int) ([]byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, err
	}
	size := binary.BigEndian.Uint32(header[:])
	if size == 0 || uint64(size) > uint64(limit) {
		return nil, errors.New("invalid sandbox network broker frame size")
	}
	data := make([]byte, int(size))
	if _, err := io.ReadFull(r, data); err != nil {
		return nil, err
	}
	return data, nil
}

func sandboxReadPageResponse(ctx context.Context, rawURL string) (int, map[string]string, []byte, error) {
	dialer := newSandboxEgressDialer()
	if _, err := dialer.validateURL(rawURL); err != nil {
		return 0, nil, nil, err
	}
	client := newSandboxHTTPClient(ctx, dialer)
	defer client.CloseIdleConnections()
	renderClient := *client
	// Chromium follows redirects through the same checked broker, including
	// scripts and API resources. Do not follow a resource redirect invisibly.
	renderClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	result, err := readWebpageMarkdown(ctx, rawURL, func(req *http.Request) (*http.Response, error) {
		return webpageLimits.get(client, req)
	}, WebpageRendererConfigured(), func(ctx context.Context, target string) (*RenderedWebpage, error) {
		return renderWebpageWorker(ctx, target, "sandbox-page-"+common.GetUUID(), &renderClient)
	})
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
	stopConn := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopConn()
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
		upstream, dialErr := newSandboxEgressDialer().DialContext(ctx, "tcp", strings.TrimSpace(request.HostPort))
		if dialErr != nil {
			response.Error = dialErr.Error()
		} else {
			upstream = limitSandboxConn(ctx, upstream)
			defer upstream.Close()
			responseData, marshalErr := common.Marshal(response)
			if marshalErr != nil || writeSandboxBrokerFrame(conn, responseData) != nil {
				return
			}
			stop := context.AfterFunc(ctx, func() {
				_ = conn.Close()
				_ = upstream.Close()
			})
			defer stop()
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
			return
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
	src, err := OpenSandboxWorkspace(source, false)
	if err != nil {
		return err
	}
	defer src.Close()
	return replaceSandboxWorkspace(src, destination, maxBytes)
}

// Validate the complete new snapshot before replacing the previous chat state.
// A failed export preserves the old state; successful export includes deletions.
func replaceSandboxWorkspace(src *os.Root, destination string, maxBytes int64) error {
	check, err := OpenSandboxWorkspace(destination, true)
	if err != nil {
		return err
	}
	check.Close()
	parent, err := OpenSandboxWorkspace(filepath.Dir(destination), false)
	if err != nil {
		return err
	}
	defer parent.Close()
	stage := ".snapshot-" + common.GetUUID()
	if err := parent.Mkdir(stage, 0o700); err != nil {
		return err
	}
	defer parent.RemoveAll(stage)
	dst, err := parent.OpenRoot(stage)
	if err != nil {
		return err
	}
	err = copySandboxWorkspaceRoots(src, dst, maxBytes)
	dst.Close()
	if err != nil {
		return err
	}
	name := filepath.Base(destination)
	previous := ".previous-" + common.GetUUID()
	if err := parent.Rename(name, previous); err != nil {
		return err
	}
	if err := parent.Rename(stage, name); err != nil {
		return errors.Join(err, parent.Rename(previous, name))
	}
	return parent.RemoveAll(previous)
}

func copySandboxWorkspaceRoots(src, dst *os.Root, maxBytes int64) error {
	var total int64
	var count int
	var walk func(string, int) error
	walk = func(dir string, depth int) error {
		if depth > 64 {
			return errors.New("sandbox workspace directory depth limit exceeded")
		}
		f, err := src.Open(dir)
		if err != nil {
			return err
		}
		entries, err := f.ReadDir(maxSandboxWorkspaceEntries + 1)
		_ = f.Close()
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		for _, entry := range entries {
			count++
			if count > maxSandboxWorkspaceEntries {
				return errors.New("sandbox workspace file count limit exceeded")
			}
			rel := filepath.Join(dir, entry.Name())
			info, err := src.Lstat(rel)
			if err != nil {
				return err
			}
			if info.IsDir() {
				if err := dst.MkdirAll(rel, 0o700); err != nil {
					return err
				}
				if err := walk(rel, depth+1); err != nil {
					return err
				}
				continue
			}
			if info.Size() < 0 || info.Size() > maxBytes-total {
				return ErrSandboxWorkspaceFull
			}
			total += info.Size()
			if info.Mode()&os.ModeSymlink != 0 {
				target, err := src.Readlink(rel)
				if err != nil {
					return err
				}
				// npm's .bin links are relative. Guest-absolute workspace links
				// become equivalent relative links before reaching host storage.
				if strings.HasPrefix(target, "/workspace/") {
					target, err = filepath.Rel(filepath.Dir(rel), filepath.FromSlash(strings.TrimPrefix(target, "/workspace/")))
					if err != nil {
						return err
					}
				}
				if strings.ContainsAny(target, "\\:\x00") || filepath.IsAbs(target) || !filepath.IsLocal(filepath.Join(filepath.Dir(rel), target)) {
					return errors.New("sandbox workspace links are not permitted outside the workspace")
				}
				if err := dst.Symlink(target, rel); err != nil {
					return err
				}
				continue
			}
			if !info.Mode().IsRegular() {
				return errors.New("sandbox workspace contains a special file")
			}
			in, err := src.Open(rel)
			if err != nil {
				return err
			}
			opened, err := in.Stat()
			if err != nil || !os.SameFile(info, opened) || !opened.Mode().IsRegular() {
				in.Close()
				return errors.New("sandbox workspace changed during copy")
			}
			out, err := dst.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600|info.Mode().Perm()&0o100)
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
			if n != info.Size() {
				return errors.New("sandbox workspace changed during copy")
			}
		}
		return nil
	}
	return walk(".", 0)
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

func runSandboxWorker(ctx context.Context, req SandboxExecRequest, workspace string, maxBytes int64, setting *operation_setting.PlaygroundSetting) (out string, errout string, exit int, resultErr error) {
	if sandboxVMConfigured() {
		return runSandboxVM(ctx, req, workspace, maxBytes, setting)
	}
	ctx = withSandboxBandwidthLimits(ctx, setting)
	bwrap := detectBwrapBinary()
	if bwrap == "" {
		return "", "", 1, fmt.Errorf("%w: OS isolation is required; unsafe fallback is disabled (bwrap: %s)", ErrSandboxUnavailable, bwrapProbeDetail())
	}
	runtimeRoot, err := sandboxRuntimeRoot()
	if err != nil {
		return "", "", 1, err
	}
	group, err := newSandboxProcessGroup(setting)
	if err != nil {
		return "", "", 1, err
	}
	defer func() {
		if err := group.Close(); err != nil {
			common.SysError("sandbox process-group cleanup failed: " + err.Error())
			resultErr = errors.Join(resultErr, fmt.Errorf("%w: process-group cleanup failed", ErrSandboxUnavailable))
		}
	}()
	executable, err := os.Executable()
	if err != nil {
		return "", "", 1, err
	}
	var guestFiles []*os.File
	defer func() {
		for _, file := range guestFiles {
			_ = file.Close()
		}
	}()
	// Only a validated, quota-bounded snapshot can return to persistent storage.
	// The guest never gets a writable bind mount into any host filesystem.
	isolated, err := os.MkdirTemp("", "playground-isolated-")
	if err != nil {
		return "", "", 1, fmt.Errorf("%w: %w", ErrSandboxWorkspaceUnavailable, err)
	}
	defer os.RemoveAll(isolated)
	seed, err := OpenSandboxWorkspace(workspace, false)
	if err != nil {
		return "", "", 1, fmt.Errorf("%w: %w", ErrSandboxWorkspaceUnavailable, err)
	}
	defer seed.Close()
	seedPath, err := filepath.Abs(workspace)
	if err != nil {
		return "", "", 1, err
	}
	req.WorkspaceDir = "/workspace"
	// The worker only needs code, explicit user inputs and execution limits.
	// Do not serialize the dashboard configuration or account/chat identity.
	req.UserID, req.ChatUUID = 0, ""
	payload, err := common.Marshal(sandboxWorkerRequest{Request: req, Setting: operation_setting.PlaygroundSetting{
		CodeExecPerContainerRAMMB:      setting.CodeExecPerContainerRAMMB,
		CodeExecPerContainerSwapMB:     setting.CodeExecPerContainerSwapMB,
		CodeExecPerContainerStorageMB:  setting.CodeExecPerContainerStorageMB,
		CodeExecPerContainerCPUPercent: setting.CodeExecPerContainerCPUPercent,
		CodeExecTimeoutValue:           setting.CodeExecTimeoutValue,
		CodeExecTimeoutUnit:            setting.CodeExecTimeoutUnit,
	}})
	if err != nil {
		return "", "", 1, err
	}
	if len(payload) > 16*1024*1024 {
		return "", "", 1, errors.New("sandbox request size limit exceeded")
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
	defer stopTunnelBroker()
	args := append(append([]string{}, sandboxNamespaceArgs()...),
		"--overlay-src", runtimeRoot, "--tmp-overlay", "/",
		"--hostname", "sandbox", "--proc", "/proc", "--dev", "/dev", "--remount-ro", "/dev")
	// A bind mount exposes its backing filesystem through statfs/mountinfo.
	// Overlay lower directories stay behind fd references, and the guest sees
	// only disposable filesystems. Broker endpoints use a dedicated tmpfs.
	// A PID namespace limits process visibility, but several procfs files
	// still report host-wide data. Keep /proc/self and the guest's PIDs for
	// runtimes; hide global counters, boot parameters and device topology.
	// A regular file reads as EOF even on a nodev mount.
	mask := filepath.Join(brokerDir, "empty")
	if err := os.WriteFile(mask, nil, 0400); err != nil {
		return "", "", 1, fmt.Errorf("%w: proc mask unavailable", ErrSandboxUnavailable)
	}
	// libuv (and npm via os.cpus) needs one stat row per advertised CPU.
	// Supply the guest's configured topology rather than host counters.
	cores := max(1, (setting.CodeExecPerContainerCPUPercent+99)/100)
	cpuModel := "CPU"
	if hostInfo, readErr := os.ReadFile("/proc/cpuinfo"); readErr == nil {
		for _, line := range strings.Split(string(hostInfo), "\n") {
			key, value, ok := strings.Cut(line, ":")
			if ok && (strings.TrimSpace(key) == "model name" || strings.TrimSpace(key) == "Hardware") {
				cpuModel = strings.TrimSpace(value)
				break
			}
		}
	}
	var stat, cpuInfo strings.Builder
	stat.WriteString("cpu  0 0 0 0 0 0 0 0 0 0\n")
	for i := 0; i < cores; i++ {
		fmt.Fprintf(&stat, "cpu%d 0 0 0 0 0 0 0 0 0 0\n", i)
		fmt.Fprintf(&cpuInfo, "processor\t: %d\nmodel name\t: %s\ncpu MHz\t\t: 0.000\n\n", i, cpuModel)
	}
	stat.WriteString("intr 0\n")
	ram := setting.CodeExecPerContainerRAMMB
	if ram <= 0 {
		ram = 256
	}
	for name, content := range map[string]string{"cpuinfo": cpuInfo.String(), "stat": stat.String(), "meminfo": fmt.Sprintf("MemTotal: %d kB\nSwapTotal: %d kB\n", ram*1024, max(0, setting.CodeExecPerContainerSwapMB)*1024)} {
		file := filepath.Join(brokerDir, name)
		if err := os.WriteFile(file, []byte(content), 0400); err != nil {
			return "", "", 1, fmt.Errorf("%w: guest topology unavailable", ErrSandboxUnavailable)
		}
		opened, err := os.Open(file)
		if err != nil {
			return "", "", 1, err
		}
		guestFiles = append(guestFiles, opened)
		args = append(args, "--ro-bind-data", strconv.Itoa(2+len(guestFiles)), "/proc/"+name)
	}
	for _, name := range []string{
		"diskstats", "cmdline", "version", "uptime",
		"loadavg", "swaps", "modules", "partitions", "devices", "interrupts", "iomem",
		"ioports", "kallsyms", "vmstat", "zoneinfo", "slabinfo", "buddyinfo", "softirqs",
	} {
		path := "/proc/" + name
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			continue // Some kernel configurations omit optional entries.
		}
		empty, err := os.Open(mask)
		if err != nil {
			return "", "", 1, err
		}
		guestFiles = append(guestFiles, empty)
		args = append(args, "--ro-bind-data", strconv.Itoa(2+len(guestFiles)), path)
	}
	args = append(args,
		"--dir", "/run", "--ro-bind", brokerDir, defaultSandboxHTTPBrokerDir,
		"--overlay-src", seedPath, "--tmp-overlay", "/run/workspace-seed",
		"--remount-ro", "/run/workspace-seed",
		"--size", strconv.FormatInt(maxBytes, 10), "--tmpfs", "/workspace")
	// The shipped image hard-links its worker into the immutable runtime root.
	// Development/test executables use a data copy, never a host bind mount.
	workerInfo, workerErr := os.Stat(filepath.Join(runtimeRoot, "sandbox-worker"))
	executableInfo, executableErr := os.Stat(executable)
	if workerErr != nil || executableErr != nil || !os.SameFile(workerInfo, executableInfo) {
		worker, err := os.Open(executable)
		if err != nil {
			return "", "", 1, err
		}
		guestFiles = append(guestFiles, worker)
		args = append(args, "--perms", "0500", "--ro-bind-data", strconv.Itoa(2+len(guestFiles)), "/sandbox-worker")
	}
	args = append(args,
		"--chdir", "/workspace", "--clearenv",
		"--setenv", "HOME", "/workspace", "--setenv", "PATH", "/usr/local/bin:/usr/bin:/bin",
		"--setenv", "PLAYGROUND_ISOLATED_WORKER", "1", "--remount-ro", "/", "--", "/sandbox-worker", sandboxWorkerFlag)
	cmd := sandboxBwrapCommand(ctx, bwrap, args...)
	cmd.ExtraFiles = guestFiles
	cmd.Env = []string{"PATH=/usr/local/bin:/usr/bin:/bin"}
	group.configure(cmd)
	cmd.Stdin = bytes.NewReader(payload)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", "", 1, err
	}
	defer stdout.Close()
	stderr := &boundedSandboxBuffer{limit: 4096}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return "", "", 1, fmt.Errorf("%w: failed to start isolated worker: %w", ErrSandboxUnavailable, err)
	}
	brokerRequestReader, err := os.OpenFile(filepath.Join(brokerDir, sandboxHTTPBrokerRequestName), os.O_RDWR, 0)
	if err != nil {
		_ = group.Kill()
		_ = cmd.Wait()
		return "", "", 1, err
	}
	brokerResponseWriter, err := os.OpenFile(filepath.Join(brokerDir, sandboxHTTPBrokerResponseName), os.O_RDWR, 0)
	if err != nil {
		_ = brokerRequestReader.Close()
		_ = group.Kill()
		_ = cmd.Wait()
		return "", "", 1, err
	}
	brokerDone := make(chan error, 1)
	go func() {
		brokerDone <- brokerSandboxHTTP(brokerCtx, brokerRequestReader, brokerResponseWriter)
	}()
	data, protocolErr := readSandboxFrame(stdout, 8*maxSandboxOutputBytes+32768)
	var result SandboxExecResult
	if protocolErr == nil {
		protocolErr = common.Unmarshal(data, &result)
	}
	if protocolErr == nil && (len(result.Stdout) > maxSandboxOutputBytes || len(result.Stderr) > maxSandboxOutputBytes) {
		protocolErr = errors.New("isolated worker output limit exceeded")
	}
	if protocolErr == nil {
		export, err := os.OpenRoot(isolated)
		if err == nil {
			protocolErr = readSandboxSnapshot(stdout, export, maxBytes)
			export.Close()
		} else {
			protocolErr = err
		}
	}
	if protocolErr != nil {
		_ = group.Kill()
	}
	runErr := cmd.Wait()
	// Cancel in-flight HTTP as well as tunnel traffic before waiting for brokers.
	stopBroker()
	_ = brokerRequestReader.Close()
	_ = brokerResponseWriter.Close()
	cleanupErr := group.Close()
	brokerErr := <-brokerDone
	if cleanupErr != nil {
		return "", "", 1, fmt.Errorf("%w: process-group cleanup failed", ErrSandboxUnavailable)
	}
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
	if protocolErr != nil {
		return "", "", 1, fmt.Errorf("%w: invalid isolated workspace response: %w", ErrSandboxUnavailable, protocolErr)
	}
	if brokerErr != nil {
		return "", "", 1, fmt.Errorf("isolated network broker failed: %w", brokerErr)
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
	root, err := os.OpenRoot(req.WorkspaceDir)
	if err != nil {
		os.Exit(1)
	}
	seed, err := os.OpenRoot("/run/workspace-seed")
	if err != nil {
		os.Exit(1)
	}
	err = copySandboxWorkspaceRoots(seed, root, maxBytes)
	seed.Close()
	if err == nil {
		err = materializeSandboxFiles(root, req.Files, maxBytes)
	}
	root.Close()
	if err != nil {
		os.Exit(1)
	}
	ensureSandboxWebreadHelpers(req.WorkspaceDir)
	ctx, cancel := context.WithTimeout(context.Background(), input.Setting.CodeExecTimeoutDuration())
	defer cancel()
	var out, errout string
	var exit int
	switch strings.ToLower(strings.TrimSpace(req.Language)) {
	case "wasm", "wasi", "webassembly":
		out, errout, exit = runWazeroWASI(ctx, req, req.WorkspaceDir, input.Setting.CodeExecPerContainerRAMMB)
	case "sql", "sqlite":
		out, errout, exit = runEmbeddedSQLite(ctx, req.Code, req.WorkspaceDir)
	default:
		out, errout, exit = runSandboxNative(ctx, req)
	}
	if err := stopSandboxDescendants(); err != nil {
		os.Exit(1)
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
	if err := writeSandboxBrokerFrame(os.Stdout, data); err != nil {
		os.Exit(1)
	}
	root, err = os.OpenRoot(req.WorkspaceDir)
	if err != nil {
		os.Exit(1)
	}
	defer root.Close()
	if err := writeSandboxSnapshot(root, os.Stdout, maxBytes); err != nil {
		os.Exit(1)
	}
	return true
}
