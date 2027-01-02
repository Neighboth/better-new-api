package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/dop251/goja"
	"github.com/glebarez/sqlite"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"github.com/traefik/yaegi/interp"
	"github.com/traefik/yaegi/stdlib"
	lua "github.com/yuin/gopher-lua"
	"gorm.io/gorm"
)

const (
	maxSandboxOutputBytes   = 128 * 1024
	maxSandboxHTTPBodyBytes = 2 * 1024 * 1024
	sandboxHTTPTimeout      = 15 * time.Second
	defaultSandboxDockerImg = "python:3.12-slim"
)

type SandboxExecRequest struct {
	UserID       int
	ChatUUID     string
	Language     string
	Code         string
	WasmBase64   string
	Files        map[string]string
	WorkspaceDir string
	Env          map[string]string
}

type SandboxExecResult struct {
	Language     string   `json:"language"`
	RuntimeTier  string   `json:"runtime_tier,omitempty"` // docker | bwrap | embedded
	Stdout       string   `json:"stdout"`
	Stderr       string   `json:"stderr"`
	ExitCode     int      `json:"exit_code"`
	DurationMs   int64    `json:"duration_ms"`
	FilesCreated []string `json:"files_created,omitempty"`
	Truncated    bool     `json:"truncated,omitempty"`
}

// RenderArtifactResult holds rendered output from executing a server-side Artifact
// (PHP, Python, Go, Node/JS, Ruby, Lua, SQL) inside the isolated sandbox.
type RenderArtifactResult struct {
	HTML        string `json:"html"`
	Stdout      string `json:"stdout"`
	Stderr      string `json:"stderr"`
	ExitCode    int    `json:"exit_code"`
	ContentType string `json:"content_type"`
	DurationMs  int64  `json:"duration_ms"`
	RuntimeTier string `json:"runtime_tier,omitempty"`
}

// Global resource governor for Playground code execution sandboxes.
var sandboxGovernor = struct {
	mu               sync.Mutex
	activeRAMMB      int
	activeCPUPercent int
}{}

var (
	sandboxDockerCheckOnce sync.Once
	sandboxDockerBin       string

	sandboxBwrapBin           string
	sandboxBwrapNamespaceArgs []string
	sandboxBwrapMu            sync.Mutex
	sandboxBwrapRetryAt       time.Time
	sandboxBwrapProbeError    string
)

const sandboxBwrapReprobeInterval = 30 * time.Second

func bwrapProbeDetail() string {
	sandboxBwrapMu.Lock()
	defer sandboxBwrapMu.Unlock()
	return sandboxBwrapProbeError
}

func detectDockerRuntime() string {
	if os.Getenv("PLAYGROUND_ISOLATED_WORKER") == "1" {
		return ""
	}
	sandboxDockerCheckOnce.Do(func() {
		if strings.TrimSpace(os.Getenv("PLAYGROUND_SANDBOX_DISABLE_DOCKER")) == "1" {
			return
		}
		for _, candidate := range []string{"docker", "podman"} {
			bin, err := exec.LookPath(candidate)
			if err != nil {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			cmd := exec.CommandContext(ctx, bin, "info", "--format", "{{.ServerVersion}}")
			err = cmd.Run()
			cancel()
			if err == nil {
				sandboxDockerBin = bin
				return
			}
		}
	})
	return sandboxDockerBin
}

// detectBwrapBinary verifies once that the installed bwrap really can build
// the sandbox namespace set as the unprivileged runtime user. Two argument
// sets are probed in order and the validated set is cached for every later
// worker launch:
//
//  1. hardened set with --disable-userns/--assert-userns-disabled (bwrap >=
//     0.11 on hosts where /proc/sys/user is writable; bwrap 0.13 writes the
//     max_user_namespaces sysctl inside Docker's read-only /proc/sys and
//     exits, and bwrap 0.8 shipped by Debian bookworm rejects the flags as
//     unknown options),
//  2. baseline namespace set without the optional userns sysctl hardening.
//
// Both sets require overlay support (bubblewrap >= 0.11 and an overlay-capable
// kernel). The shipped image includes a pinned bubblewrap 0.12 build.
//
// The baseline still runs the worker with --unshare-all, a user namespace
// mapping uid/gid 0 only inside the sandbox, --new-session, --die-with-parent
// and --cap-drop ALL, so dropping the extra flags removes defense in depth
// (nested user namespaces inside the sandbox) but no isolation boundary.
func detectBwrapBinary() string {
	sandboxBwrapMu.Lock()
	defer sandboxBwrapMu.Unlock()
	if sandboxBwrapBin != "" {
		return sandboxBwrapBin
	}
	// A failed probe is retried after a short cooldown instead of being cached
	// for the process lifetime, so a transient failure at startup (or a fixed
	// seccomp profile loaded with a new container) recovers without a restart.
	if time.Now().Before(sandboxBwrapRetryAt) {
		return ""
	}
	sandboxBwrapRetryAt = time.Now().Add(sandboxBwrapReprobeInterval)
	sandboxBwrapProbeError = ""
	if runtime.GOOS != "linux" || os.Geteuid() == 0 || os.Getegid() == 0 {
		sandboxBwrapProbeError = "a non-root Linux runtime user is required"
		return ""
	}
	bin, err := exec.LookPath("bwrap")
	if err != nil {
		sandboxBwrapProbeError = "bwrap binary not found in PATH"
		return ""
	}
	// Overlay support is mandatory: plain binds reveal host disk metadata.
	probe := []string{
		"--overlay-src", "/usr", "--tmp-overlay", "/usr",
		"--symlink", "usr/bin", "/bin",
		"--symlink", "usr/lib", "/lib",
		"--ro-bind-try", "/lib64", "/lib64",
		"--", "/bin/true",
	}
	for _, candidate := range []struct {
		namespace []string
		hardened  bool
	}{
		{sandboxHardenedNamespaceArgs(), true},
		{sandboxBaselineNamespaceArgs(), false},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		cmd := sandboxBwrapCommand(ctx, bin, append(append([]string{}, candidate.namespace...), probe...)...)
		var probeStderr bytes.Buffer
		cmd.Stderr = &probeStderr
		runErr := cmd.Run()
		cancel()
		if runErr == nil {
			sandboxBwrapBin = bin
			sandboxBwrapNamespaceArgs = candidate.namespace
			if !candidate.hardened {
				common.SysLog("sandbox: bwrap runs without --disable-userns (old bwrap or read-only /proc/sys); namespace isolation is unchanged")
			}
			return bin
		}
		sandboxBwrapProbeError = strings.TrimSpace(probeStderr.String())
		if sandboxBwrapProbeError == "" {
			sandboxBwrapProbeError = runErr.Error()
		}
	}
	common.SysError(fmt.Sprintf("sandbox: bwrap at %s cannot build an unprivileged namespace sandbox on this host (%s); retrying after %s; no host fallback", bin, sandboxBwrapProbeError, sandboxBwrapReprobeInterval))
	return ""
}

var (
	ErrSandboxDisabled             = errors.New("code execution is disabled by the administrator")
	ErrSandboxBusy                 = errors.New("sandbox capacity reached")
	ErrSandboxWorkspaceFull        = errors.New("sandbox workspace storage quota exceeded")
	ErrSandboxWorkspaceUnavailable = errors.New("sandbox workspace unavailable")
	ErrSandboxArtifactInvalid      = errors.New("invalid sandbox artifact request")
	ErrSandboxResourceLimitInvalid = errors.New("sandbox resource limit configuration is invalid")
)

const (
	maxArtifactFiles      = 200
	maxArtifactFileBytes  = 2 * 1024 * 1024
	maxArtifactTotalBytes = 16 * 1024 * 1024
	maxArtifactEnvKeys    = 64
	maxArtifactEnvValue   = 8 * 1024
	maxArtifactFormFields = 100
	maxArtifactFormValue  = 16 * 1024
	maxArtifactPathLength = 512
)

var allowedArtifactMethods = map[string]struct{}{
	http.MethodGet:     {},
	http.MethodHead:    {},
	http.MethodPost:    {},
	http.MethodPut:     {},
	http.MethodPatch:   {},
	http.MethodDelete:  {},
	http.MethodOptions: {},
}

func acquireSandboxSlot(setting *operation_setting.PlaygroundSetting) (release func(), err error) {
	perRAM := setting.CodeExecPerContainerRAMMB
	if perRAM <= 0 {
		perRAM = 256
	}
	if sandboxVMConfigured() {
		perRAM += 128 // Reserve the same QEMU overhead enforced by the cgroup.
	}
	perCPU := setting.CodeExecPerContainerCPUPercent
	if perCPU <= 0 {
		perCPU = 50
	}
	maxRAM := setting.CodeExecGlobalMaxRAMMB
	if maxRAM <= 0 {
		maxRAM = 2048
	}
	maxCPU := setting.CodeExecGlobalMaxCPUPercent
	if maxCPU <= 0 {
		maxCPU = 80
	}
	// Do not silently clamp the governor reservation while the cgroup still
	// uses the larger per-container value. Such a setting cannot satisfy the
	// aggregate budget and must fail closed until corrected.
	if perRAM > maxRAM || perCPU > maxCPU {
		return nil, fmt.Errorf("%w: per-container RAM/CPU exceeds the global sandbox budget", ErrSandboxResourceLimitInvalid)
	}

	sandboxGovernor.mu.Lock()
	defer sandboxGovernor.mu.Unlock()

	if sandboxGovernor.activeRAMMB+perRAM > maxRAM && sandboxGovernor.activeRAMMB > 0 {
		return nil, ErrSandboxBusy
	}
	if sandboxGovernor.activeCPUPercent+perCPU > maxCPU && sandboxGovernor.activeCPUPercent > 0 {
		return nil, ErrSandboxBusy
	}
	sandboxGovernor.activeRAMMB += perRAM
	sandboxGovernor.activeCPUPercent += perCPU

	return func() {
		sandboxGovernor.mu.Lock()
		sandboxGovernor.activeRAMMB -= perRAM
		if sandboxGovernor.activeRAMMB < 0 {
			sandboxGovernor.activeRAMMB = 0
		}
		sandboxGovernor.activeCPUPercent -= perCPU
		if sandboxGovernor.activeCPUPercent < 0 {
			sandboxGovernor.activeCPUPercent = 0
		}
		sandboxGovernor.mu.Unlock()
	}, nil
}

// isPrivateOrLocalIP checks whether an IP must be blocked to prevent SSRF against
// host services, internal LANs, or cloud metadata endpoints.
func isPrivateOrLocalIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() || ip.IsInterfaceLocalMulticast() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		// 100.64.0.0/10 CGNAT / Tailscale / internal cloud ranges
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return true
		}
		// 169.254.0.0/16 metadata
		if ip4[0] == 169 && ip4[1] == 254 {
			return true
		}
		// 0.0.0.0/8
		if ip4[0] == 0 {
			return true
		}
	}
	return false
}

// sandboxSafeHTTPFetch performs a public HTTP/HTTPS request with strict SSRF
// protection on every DNS resolution and redirect hop.
func sandboxSafeHTTPFetch(ctx context.Context, method, rawURL string, headers map[string]string, body []byte) (status int, respHeaders map[string]string, respBody []byte, err error) {
	if os.Getenv("PLAYGROUND_ISOLATED_WORKER") == "1" {
		return sandboxBrokerHTTPFetch(method, rawURL, headers, body)
	}
	ctx, cancel := context.WithTimeout(ctx, sandboxHTTPTimeout)
	defer cancel()
	dialer := newSandboxEgressDialer()
	parsed, err := dialer.validateURL(rawURL)
	if err != nil {
		return 0, nil, nil, err
	}
	client := newSandboxHTTPClient(ctx, dialer)
	defer client.CloseIdleConnections()

	if strings.TrimSpace(method) == "" {
		method = http.MethodGet
	}
	var bodyReader io.Reader
	if len(body) > 0 {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, strings.ToUpper(method), parsed.String(), bodyReader)
	if err != nil {
		return 0, nil, nil, err
	}
	req.Header.Set("User-Agent", "PlaygroundSandbox/1.0")
	for k, v := range headers {
		if strings.TrimSpace(k) != "" {
			req.Header.Set(k, v)
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSandboxHTTPBodyBytes+1))
	if err != nil {
		return resp.StatusCode, nil, nil, err
	}
	if len(data) > maxSandboxHTTPBodyBytes {
		return resp.StatusCode, nil, nil, errors.New("sandbox network response limit exceeded")
	}
	hdrs := make(map[string]string, len(resp.Header))
	for k, vals := range resp.Header {
		if len(vals) > 0 {
			hdrs[strings.ToLower(k)] = strings.Join(vals, ", ")
		}
	}
	return resp.StatusCode, hdrs, data, nil
}

// ExecutePlaygroundCode requires a separate OS-isolated worker for every runtime.
// No interpreter, subprocess, filesystem or network fallback runs in the API.
func ExecutePlaygroundCode(ctx context.Context, req SandboxExecRequest) (*SandboxExecResult, error) {
	setting := operation_setting.GetPlaygroundSetting()
	if !setting.CodeExecutionEnabled {
		return nil, ErrSandboxDisabled
	}

	release, err := acquireSandboxSlot(setting)
	if err != nil {
		return nil, err
	}
	defer release()
	ctx, releaseIPs, err := withSandboxSourceIPs(ctx, req.UserID, setting)
	if err != nil {
		return nil, err
	}
	defer releaseIPs()

	workspaceDir := strings.TrimSpace(req.WorkspaceDir)
	if workspaceDir == "" {
		return nil, ErrSandboxWorkspaceUnavailable
	}
	unlock, err := LockSandboxWorkspace(ctx, workspaceDir)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSandboxWorkspaceUnavailable, err)
	}
	defer unlock()
	root, err := OpenSandboxWorkspace(workspaceDir, true)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSandboxWorkspaceUnavailable, err)
	}

	maxContainerBytes := int64(setting.CodeExecPerContainerStorageMB) * 1024 * 1024
	if maxContainerBytes <= 0 {
		maxContainerBytes = 128 * 1024 * 1024
	}
	curBytes, err := sandboxWorkspaceSize(root, ".")
	root.Close()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSandboxWorkspaceUnavailable, err)
	}
	if curBytes > maxContainerBytes {
		return nil, ErrSandboxWorkspaceFull
	}

	beforeFiles := snapshotWorkspaceFiles(workspaceDir)

	timeout := setting.CodeExecTimeoutDuration()
	execCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	lang := strings.ToLower(strings.TrimSpace(req.Language))
	if lang == "" {
		lang = "javascript"
	}

	start := time.Now()
	var (
		stdout, stderr string
		exitCode       int
		tier           = "bwrap"
	)

	var workerErr error
	if sandboxVMConfigured() {
		tier = "kvm"
	}
	stdout, stderr, exitCode, workerErr = runSandboxWorker(execCtx, req, workspaceDir, maxContainerBytes, setting)
	if workerErr != nil {
		return nil, workerErr
	}

	truncated := false
	if len(stdout) > maxSandboxOutputBytes {
		stdout = stdout[:maxSandboxOutputBytes] + "\n[...stdout truncated...]"
		truncated = true
	}
	if len(stderr) > maxSandboxOutputBytes {
		stderr = stderr[:maxSandboxOutputBytes] + "\n[...stderr truncated...]"
		truncated = true
	}

	afterFiles := snapshotWorkspaceFiles(workspaceDir)
	var created []string
	for rel, mod := range afterFiles {
		// Hide internal sandbox helper directories (.venv, .pylibs, .pip-cache, .tmp) from created list
		if strings.HasPrefix(rel, ".venv/") || strings.HasPrefix(rel, ".pylibs/") ||
			strings.HasPrefix(rel, ".pip-cache/") || strings.HasPrefix(rel, ".tmp/") ||
			strings.HasPrefix(rel, ".sandbox_") {
			continue
		}
		if prevMod, ok := beforeFiles[rel]; !ok || mod != prevMod {
			created = append(created, rel)
		}
	}
	sort.Strings(created)

	return &SandboxExecResult{
		Language:     lang,
		RuntimeTier:  tier,
		Stdout:       stdout,
		Stderr:       stderr,
		ExitCode:     exitCode,
		DurationMs:   time.Since(start).Milliseconds(),
		FilesCreated: created,
		Truncated:    truncated,
	}, nil
}

// RenderArtifactOptions carries the emulated HTTP request for interactive
// server-rendered artifacts (PHP forms, links). The preview iframe intercepts
// navigation and replays it through this endpoint so a generated button does
// not navigate the sandboxed frame to a blank app URL.
type RenderArtifactOptions struct {
	Method string
	Path   string
	Query  map[string]string
	Body   map[string]string
}

func validateArtifactRelativePath(name string) error {
	if name == "" || len(name) > maxArtifactPathLength || strings.ContainsAny(name, "\\:\x00") {
		return ErrSandboxArtifactInvalid
	}
	if !filepath.IsLocal(name) {
		return ErrSandboxArtifactInvalid
	}
	return nil
}

func validateArtifactRequestPath(requestPath string) error {
	if requestPath == "" || len(requestPath) > maxArtifactPathLength || strings.ContainsAny(requestPath, "\x00\r\n\\") {
		return ErrSandboxArtifactInvalid
	}
	cleaned := path.Clean(requestPath)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") {
		return ErrSandboxArtifactInvalid
	}
	return nil
}

func validateArtifactStringMap(values map[string]string, maxKeys, maxKeyBytes, maxValueBytes int) error {
	if len(values) > maxKeys {
		return ErrSandboxArtifactInvalid
	}
	for key, value := range values {
		if key == "" || len(key) > maxKeyBytes || len(value) > maxValueBytes || strings.ContainsAny(key, "=\x00\r\n") {
			return ErrSandboxArtifactInvalid
		}
	}
	return nil
}

func validateArtifactRequest(files map[string]string, env map[string]string, entry string, opt *RenderArtifactOptions) error {
	if len(files) == 0 || len(files) > maxArtifactFiles {
		return ErrSandboxArtifactInvalid
	}
	totalBytes := 0
	for name, content := range files {
		if err := validateArtifactRelativePath(name); err != nil {
			return err
		}
		size := len(content)
		if size > maxArtifactFileBytes || size > maxArtifactTotalBytes-totalBytes {
			return ErrSandboxArtifactInvalid
		}
		totalBytes += size
	}
	if len(env) > maxArtifactEnvKeys {
		return ErrSandboxArtifactInvalid
	}
	if err := validateArtifactStringMap(env, maxArtifactEnvKeys, 128, maxArtifactEnvValue); err != nil {
		return err
	}
	if strings.TrimSpace(entry) != "" {
		if err := validateArtifactRelativePath(entry); err != nil {
			return err
		}
	}
	if opt == nil {
		return nil
	}
	opt.Method = strings.ToUpper(strings.TrimSpace(opt.Method))
	if opt.Method == "" {
		opt.Method = http.MethodGet
	}
	if _, ok := allowedArtifactMethods[opt.Method]; !ok {
		return ErrSandboxArtifactInvalid
	}
	if strings.TrimSpace(opt.Path) != "" {
		if err := validateArtifactRequestPath(opt.Path); err != nil {
			return err
		}
	}
	if err := validateArtifactStringMap(opt.Query, maxArtifactFormFields, 128, maxArtifactFormValue); err != nil {
		return err
	}
	if err := validateArtifactStringMap(opt.Body, maxArtifactFormFields, 128, maxArtifactFormValue); err != nil {
		return err
	}
	return nil
}

// RenderPlaygroundArtifact materializes multi-file artifact code into an isolated
// temporary directory (preserving relative paths for PHP include/require or Python
// imports) and executes the entry file inside the sandbox, returning HTML output.
func RenderPlaygroundArtifact(ctx context.Context, workspaceDir string, files map[string]string, env map[string]string, entryPath string, options ...RenderArtifactOptions) (*RenderArtifactResult, error) {
	if len(files) == 0 {
		return nil, errors.New("no artifact files provided")
	}
	var sortedPaths []string
	for rel := range files {
		if !filepath.IsLocal(rel) || strings.ContainsAny(rel, "\\:\x00") {
			return nil, errors.New("invalid artifact filename")
		}
		sortedPaths = append(sortedPaths, rel)
	}
	sort.Strings(sortedPaths)
	if len(sortedPaths) == 0 {
		return nil, errors.New("no valid artifact files to render")
	}

	entry := strings.TrimLeft(strings.TrimSpace(entryPath), "/")
	if entry == "" || files[entry] == "" {
		// Auto-detect server-side entry point
		preferred := []string{"index.php", "app.php", "main.php", "main.py", "app.py", "main.go", "index.js", "main.js", "main.rb", "main.lua", "query.sql"}
		for _, p := range preferred {
			if _, ok := files[p]; ok {
				entry = p
				break
			}
		}
		if entry == "" {
			for _, p := range sortedPaths {
				ext := strings.ToLower(filepath.Ext(p))
				if ext == ".php" || ext == ".py" || ext == ".go" || ext == ".rb" || ext == ".lua" || ext == ".sql" {
					entry = p
					break
				}
			}
		}
		if entry == "" {
			entry = sortedPaths[0]
		}
	}

	ext := strings.ToLower(filepath.Ext(entry))
	lang := "php"
	switch ext {
	case ".php":
		lang = "php"
	case ".py":
		lang = "python"
	case ".go":
		lang = "go"
	case ".rb":
		lang = "ruby"
	case ".lua":
		lang = "lua"
	case ".sql":
		lang = "sql"
	case ".ts":
		lang = "typescript"
	case ".js", ".mjs":
		lang = "javascript"
	default:
		lang = "php"
	}

	opt := RenderArtifactOptions{}
	if len(options) > 0 {
		opt = options[0]
	}
	if strings.TrimSpace(opt.Method) == "" {
		opt.Method = http.MethodGet
	}
	if strings.TrimSpace(opt.Path) == "" {
		opt.Path = "/" + entry
	}
	if err := validateArtifactRequest(files, env, entry, &opt); err != nil {
		return nil, err
	}
	if opt.Method == http.MethodGet && len(opt.Body) > 0 {
		if opt.Query == nil {
			opt.Query = map[string]string{}
		}
		for k, v := range opt.Body {
			opt.Query[k] = v
		}
	}

	execEnv := map[string]string{}
	for k, v := range env {
		execEnv[k] = v
	}
	code := files[entry]
	if lang == "php" {
		// PHP CLI has no request context. Inject the emulated request into the
		// superglobals before requiring the real entry point so generated forms
		// and links behave like a normal PHP request.
		queryJSON, _ := common.Marshal(opt.Query)
		bodyJSON, _ := common.Marshal(opt.Body)
		execEnv["__ARTIFACT_METHOD"] = strings.ToUpper(opt.Method)
		execEnv["__ARTIFACT_PATH"] = opt.Path
		execEnv["__ARTIFACT_QUERY"] = string(queryJSON)
		execEnv["__ARTIFACT_BODY"] = string(bodyJSON)
		code = buildPHPArtifactBootstrap(entry)
	}
	execRes, err := ExecutePlaygroundCode(ctx, SandboxExecRequest{
		Language:     lang,
		Code:         code,
		WorkspaceDir: workspaceDir,
		Files:        files,
		Env:          execEnv,
	})
	if err != nil {
		return nil, err
	}

	contentType := "text/plain"
	htmlOut := execRes.Stdout
	trimmed := strings.TrimSpace(execRes.Stdout)
	if lang == "php" || strings.HasPrefix(strings.ToLower(trimmed), "<!doctype") ||
		strings.HasPrefix(strings.ToLower(trimmed), "<html") ||
		(strings.Contains(trimmed, "<") && strings.Contains(trimmed, ">") && (strings.Contains(trimmed, "</") || strings.Contains(trimmed, "/>"))) {
		contentType = "text/html"
	}

	return &RenderArtifactResult{
		HTML:        htmlOut,
		Stdout:      execRes.Stdout,
		Stderr:      execRes.Stderr,
		ExitCode:    execRes.ExitCode,
		ContentType: contentType,
		DurationMs:  execRes.DurationMs,
		RuntimeTier: execRes.RuntimeTier,
	}, nil
}

// buildScrubbedSandboxEnv creates an isolated environment containing ONLY safe
// standard paths and explicit user/artifact env variables (ZERO host secrets).
func sandboxWorkerWorkspacePath(scriptName string) string {
	if ws := strings.TrimSpace(os.Getenv("PLAYGROUND_SANDBOX_WORKSPACE")); ws != "" {
		return filepath.Join(ws, scriptName)
	}
	return ""
}

func buildScrubbedSandboxEnv(workspaceDir string, userEnv map[string]string, extra map[string]string) []string {
	absWS, _ := filepath.Abs(workspaceDir)
	tmpDir := filepath.Join(absWS, ".tmp")
	_ = os.MkdirAll(tmpDir, 0o755)

	envMap := map[string]string{
		"HOME":                          absWS,
		"TMPDIR":                        tmpDir,
		"TEMP":                          tmpDir,
		"TMP":                           tmpDir,
		"LANG":                          "C.UTF-8",
		"LC_ALL":                        "C.UTF-8",
		"PYTHONIOENCODING":              "utf-8",
		"PIP_DISABLE_PIP_VERSION_CHECK": "1",
		"PIP_NO_INPUT":                  "1",
		"PIP_CACHE_DIR":                 filepath.Join(absWS, ".pip-cache"),
		"WORKSPACE":                     absWS,
	}
	if runtime.GOOS == "windows" {
		if sysRoot := os.Getenv("SystemRoot"); sysRoot != "" {
			envMap["SystemRoot"] = sysRoot
		}
		if pathEnv := os.Getenv("PATH"); pathEnv != "" {
			envMap["PATH"] = pathEnv
		}
	} else {
		envMap["PATH"] = filepath.Join(absWS, ".webtools") + ":/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
	}
	for k, v := range extra {
		envMap[k] = v
	}
	for k, v := range userEnv {
		cleanKey := strings.TrimSpace(k)
		if cleanKey == "" || strings.ContainsAny(cleanKey, "=\x00\n\r") {
			continue
		}
		// Never allow overriding security/loader variables
		upper := strings.ToUpper(cleanKey)
		if strings.HasPrefix(upper, "LD_") || strings.HasPrefix(upper, "DYLD_") || upper == "PATH" || upper == "HOME" {
			continue
		}
		envMap[cleanKey] = v
	}
	out := make([]string, 0, len(envMap))
	for k, v := range envMap {
		out = append(out, k+"="+v)
	}
	return out
}

func runContainerizedCommand(ctx context.Context, image string, cmdArgs []string, workspaceDir string, setting *operation_setting.PlaygroundSetting, userEnv map[string]string) (string, string, int, bool) {
	dockerBin := detectDockerRuntime()
	if dockerBin == "" {
		return "", "", 0, false
	}
	absWS, err := filepath.Abs(workspaceDir)
	if err != nil {
		return "", "", 0, false
	}
	ramMB := setting.CodeExecPerContainerRAMMB
	if ramMB <= 0 {
		ramMB = 256
	}
	cpuPct := setting.CodeExecPerContainerCPUPercent
	if cpuPct <= 0 {
		cpuPct = 50
	}
	cpus := fmt.Sprintf("%.2f", float64(cpuPct)/100.0)
	if float64(cpuPct)/100.0 < 0.1 {
		cpus = "0.10"
	}

	args := []string{
		"run", "--rm",
		"--memory", fmt.Sprintf("%dm", ramMB),
		"--memory-swap", fmt.Sprintf("%dm", ramMB+max(0, min(setting.CodeExecPerContainerSwapMB, 65536))),
		"--cpus", cpus,
		"--pids-limit", "128",
		"--cap-drop", "ALL",
		"--security-opt", "no-new-privileges",
		"-v", absWS + ":/workspace",
		"-w", "/workspace",
		"-e", "HOME=/workspace",
		"-e", "TMPDIR=/workspace/.tmp",
		"-e", "PIP_CACHE_DIR=/workspace/.pip-cache",
		"-e", "PYTHONIOENCODING=utf-8",
	}
	for k, v := range userEnv {
		ck := strings.TrimSpace(k)
		if ck != "" && !strings.ContainsAny(ck, "=\x00\n\r") {
			args = append(args, "-e", ck+"="+v)
		}
	}
	args = append(args, image)
	args = append(args, cmdArgs...)

	cmd := exec.CommandContext(ctx, dockerBin, args...)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &limitedWriter{w: &outBuf, limit: maxSandboxOutputBytes + 4096}
	cmd.Stderr = &limitedWriter{w: &errBuf, limit: maxSandboxOutputBytes + 4096}
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return outBuf.String(), "execution timed out", 124, true
	}
	if runErr != nil {
		if exitErr, ok := runErr.(*exec.ExitError); ok {
			return outBuf.String(), errBuf.String(), exitErr.ExitCode(), true
		}
		return "", "", 0, false
	}
	return outBuf.String(), errBuf.String(), 0, true
}

func wrapWithBwrapIfAvailable(ctx context.Context, workspaceDir string, innerCmd []string, envList []string) (*exec.Cmd, string) {
	// Ordinary subprocesses are allowed only inside the already isolated worker.
	if os.Getenv("PLAYGROUND_ISOLATED_WORKER") == "1" {
		cmd := exec.CommandContext(ctx, innerCmd[0], innerCmd[1:]...)
		cmd.Dir, cmd.Env = workspaceDir, envList
		return cmd, "bwrap"
	}
	absWS, _ := filepath.Abs(workspaceDir)
	bwrapBin := detectBwrapBinary()
	if bwrapBin != "" {
		bwrapArgs := []string{
			"--ro-bind", "/usr", "/usr",
			"--ro-bind", "/bin", "/bin",
			"--ro-bind-try", "/lib", "/lib",
			"--ro-bind-try", "/lib64", "/lib64",
			"--ro-bind-try", "/etc/ssl", "/etc/ssl",
			"--ro-bind-try", "/etc/ca-certificates", "/etc/ca-certificates",
			"--ro-bind-try", "/etc/resolv.conf", "/etc/resolv.conf",
			"--ro-bind-try", "/etc/hosts", "/etc/hosts",
			"--ro-bind-try", "/etc/alternatives", "/etc/alternatives",
			"--dev", "/dev",
			"--proc", "/proc",
			"--tmpfs", "/tmp",
			"--bind", absWS, "/workspace",
			"--chdir", "/workspace",
			"--unshare-pid",
			"--die-with-parent",
			"--",
		}
		bwrapArgs = append(bwrapArgs, innerCmd...)
		cmd := sandboxBwrapCommand(ctx, bwrapBin, bwrapArgs...)
		// Rewrite HOME/WORKSPACE/PYTHONPATH to /workspace inside the namespace
		nsEnv := make([]string, 0, len(envList))
		for _, kv := range envList {
			nsEnv = append(nsEnv, strings.ReplaceAll(kv, absWS, "/workspace"))
		}
		cmd.Env = nsEnv
		return cmd, "bwrap"
	}
	// Deliberately return an unstartable command instead of silently weakening
	// isolation. Public execution always goes through runSandboxWorker.
	return exec.CommandContext(ctx, "/secure-sandbox-unavailable"), "unavailable"
}

type limitedWriter struct {
	w     *bytes.Buffer
	limit int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	remaining := l.limit - l.w.Len()
	if remaining <= 0 {
		return len(p), nil
	}
	if len(p) > remaining {
		_, _ = l.w.Write(p[:remaining])
		return len(p), nil
	}
	return l.w.Write(p)
}

func findSystemPython() string {
	for _, name := range []string{"python3", "python"} {
		if bin, err := exec.LookPath(name); err == nil {
			return bin
		}
	}
	return ""
}

func runIsolatedPython(ctx context.Context, code, workspaceDir string, maxStorageBytes int64, setting *operation_setting.PlaygroundSetting, userEnv map[string]string) (string, string, int, string) {
	scriptName := ".sandbox_run.py"
	scriptPath := filepath.Join(workspaceDir, scriptName)
	if err := os.WriteFile(scriptPath, []byte(code), 0o600); err != nil {
		return "", "failed to write python script: " + err.Error(), 1, "embedded"
	}
	defer func() { _ = os.Remove(scriptPath) }()

	// Tier 1: Hardened Docker container
	img := strings.TrimSpace(os.Getenv("PLAYGROUND_SANDBOX_IMAGE"))
	if img == "" {
		img = defaultSandboxDockerImg
	}
	if out, errOut, rc, ok := runContainerizedCommand(ctx, img, []string{"python3", "/workspace/" + scriptName}, workspaceDir, setting, userEnv); ok {
		return out, errOut, rc, "docker"
	}

	// Tier 2: Real CPython 3 with per-session .pylibs + scrubbed env (+ Linux bwrap isolation when available)
	pyBin := findSystemPython()
	if pyBin != "" {
		absWS, _ := filepath.Abs(workspaceDir)
		pyLibs := filepath.Join(absWS, ".pylibs")
		_ = os.MkdirAll(pyLibs, 0o755)
		extraEnv := map[string]string{
			"PYTHONPATH": pyLibs,
		}
		envList := buildScrubbedSandboxEnv(workspaceDir, userEnv, extraEnv)
		// Run with -I (isolated mode off for PYTHONPATH so user-installed .pylibs work) -B (no __pycache__ clutter)
		scriptArg := scriptName
		if workerPath := sandboxWorkerWorkspacePath(scriptName); workerPath != "" {
			scriptArg = workerPath
		} else if detectBwrapBinary() != "" {
			scriptArg = "/workspace/" + scriptName
		}
		cmd, tier := wrapWithBwrapIfAvailable(ctx, workspaceDir, []string{pyBin, "-B", scriptArg}, envList)
		var outBuf, errBuf bytes.Buffer
		cmd.Stdout = &limitedWriter{w: &outBuf, limit: maxSandboxOutputBytes + 4096}
		cmd.Stderr = &limitedWriter{w: &errBuf, limit: maxSandboxOutputBytes + 4096}
		runErr := cmd.Run()
		if ctx.Err() != nil {
			return outBuf.String(), "execution timed out", 124, tier
		}
		if runErr != nil {
			if exitErr, ok := runErr.(*exec.ExitError); ok {
				return outBuf.String(), errBuf.String(), exitErr.ExitCode(), tier
			}
			return outBuf.String(), errBuf.String() + runErr.Error(), 1, tier
		}
		return outBuf.String(), errBuf.String(), 0, tier
	}

	// Tier 3: Pure-Go embedded fallback when host has no python3 binary
	stdout, stderr, rc := runEmbeddedPython(ctx, code, workspaceDir, maxStorageBytes, userEnv)
	return stdout, stderr, rc, "embedded"
}

func runIsolatedPHP(ctx context.Context, code, workspaceDir string, setting *operation_setting.PlaygroundSetting, userEnv map[string]string) (string, string, int, string) {
	scriptName := ".sandbox_run.php"
	scriptPath := filepath.Join(workspaceDir, scriptName)
	phpSrc := code
	if !strings.Contains(phpSrc, "<?") {
		phpSrc = "<?php\n" + phpSrc + "\n"
	}
	if err := os.WriteFile(scriptPath, []byte(phpSrc), 0o600); err != nil {
		return "", "failed to write php script: " + err.Error(), 1, "embedded"
	}
	defer func() { _ = os.Remove(scriptPath) }()

	// Tier 1: Hardened Docker container
	phpImg := strings.TrimSpace(os.Getenv("PLAYGROUND_SANDBOX_PHP_IMAGE"))
	if phpImg == "" {
		phpImg = "php:8.3-cli"
	}
	if out, errOut, rc, ok := runContainerizedCommand(ctx, phpImg, []string{"php", "/workspace/" + scriptName}, workspaceDir, setting, userEnv); ok {
		return out, errOut, rc, "docker"
	}

	// Tier 2: Local php-cli inside bwrap or open_basedir + disable_functions jail
	if phpBin, err := exec.LookPath("php"); err == nil {
		absWS, _ := filepath.Abs(workspaceDir)
		envList := buildScrubbedSandboxEnv(workspaceDir, userEnv, nil)
		scriptArg := scriptName
		baseDir := absWS + ":" + filepath.Join(absWS, ".tmp")
		if workerPath := sandboxWorkerWorkspacePath(scriptName); workerPath != "" {
			scriptArg = workerPath
		} else if detectBwrapBinary() != "" {
			scriptArg = "/workspace/" + scriptName
			baseDir = "/workspace:/tmp"
		}
		phpHelper := filepath.Join(absWS, ".webtools", "webread.php")
		phpArgs := []string{
			phpBin,
			"-d", "display_errors=1",
			"-d", "disable_functions=exec,shell_exec,system,passthru,popen,proc_open,pcntl_exec,dl",
			"-d", "open_basedir=" + baseDir,
		}
		if info, statErr := os.Stat(phpHelper); statErr == nil && info.Mode().IsRegular() {
			prepend := phpHelper
			if strings.TrimSpace(os.Getenv("PLAYGROUND_SANDBOX_WORKSPACE")) == "" && detectBwrapBinary() != "" {
				prepend = "/workspace/.webtools/webread.php"
			}
			phpArgs = append(phpArgs, "-d", "auto_prepend_file="+prepend)
		}
		phpArgs = append(phpArgs,
			"-d", fmt.Sprintf("memory_limit=%dM", maxInt(setting.CodeExecPerContainerRAMMB, 64)),
			scriptArg,
		)
		cmd, tier := wrapWithBwrapIfAvailable(ctx, workspaceDir, phpArgs, envList)
		var outBuf, errBuf bytes.Buffer
		cmd.Stdout = &limitedWriter{w: &outBuf, limit: maxSandboxOutputBytes + 4096}
		cmd.Stderr = &limitedWriter{w: &errBuf, limit: maxSandboxOutputBytes + 4096}
		runErr := cmd.Run()
		if ctx.Err() != nil {
			return outBuf.String(), "execution timed out", 124, tier
		}
		if runErr != nil {
			if exitErr, ok := runErr.(*exec.ExitError); ok {
				return outBuf.String(), errBuf.String(), exitErr.ExitCode(), tier
			}
			return outBuf.String(), errBuf.String() + runErr.Error(), 1, tier
		}
		return outBuf.String(), errBuf.String(), 0, tier
	}

	// Tier 3: Lightweight built-in PHP template/expression renderer fallback
	out := renderSimplePHPFallback(phpSrc, userEnv)
	return out, "", 0, "embedded"
}

// buildPHPArtifactBootstrap wraps the artifact entry file with a tiny request
// shim: PHP CLI does not populate $_GET/$_POST, so generated interactive pages
// would always render as if they received an empty GET request.
func buildPHPArtifactBootstrap(entry string) string {
	rel := strings.TrimLeft(filepath.ToSlash(strings.TrimSpace(entry)), "/")
	rel = strings.ReplaceAll(rel, "'", "\\'")
	return `<?php
$__artifactQuery = json_decode(getenv('__ARTIFACT_QUERY') ?: '{}', true);
$_GET = is_array($__artifactQuery) ? $__artifactQuery : [];
$__artifactBody = json_decode(getenv('__ARTIFACT_BODY') ?: '{}', true);
$_POST = is_array($__artifactBody) ? $__artifactBody : [];
$_COOKIE = [];
$_SERVER['REQUEST_METHOD'] = getenv('__ARTIFACT_METHOD') ?: 'GET';
$_SERVER['REQUEST_URI'] = getenv('__ARTIFACT_PATH') ?: '/';
$_SERVER['QUERY_STRING'] = http_build_query($_GET);
$_SERVER['SCRIPT_NAME'] = $_SERVER['REQUEST_URI'];
$_SERVER['PHP_SELF'] = $_SERVER['REQUEST_URI'];
$_SERVER['SCRIPT_FILENAME'] = __DIR__ . '/` + rel + `';
$_SERVER['DOCUMENT_ROOT'] = __DIR__;
$_SERVER['SERVER_NAME'] = 'sandbox';
$_SERVER['HTTP_HOST'] = 'sandbox';
$_REQUEST = array_merge($_GET, $_POST);
chdir(__DIR__);
require __DIR__ . '/` + rel + `';
`
}

var (
	phpTagBlockRe = regexp.MustCompile(`(?s)<\?(?:php|=)?\s*(.*?)\?>`)
	phpEchoStmtRe = regexp.MustCompile(`(?is)\b(?:echo|print)\s+(.+?)\s*(?:;|$)`)
	phpVarAssgnRe = regexp.MustCompile(`\$([A-Za-z_]\w*)\s*=\s*(.+?)\s*;`)
)

func renderSimplePHPFallback(src string, env map[string]string) string {
	vars := map[string]string{}
	for k, v := range env {
		vars[k] = v
	}
	evalExpr := func(expr string) string {
		e := strings.TrimSpace(expr)
		if (strings.HasPrefix(e, "'") && strings.HasSuffix(e, "'")) || (strings.HasPrefix(e, "\"") && strings.HasSuffix(e, "\"")) {
			inner := e[1 : len(e)-1]
			if strings.HasPrefix(e, "\"") {
				for k, v := range vars {
					inner = strings.ReplaceAll(inner, "$"+k, v)
				}
			}
			return inner
		}
		if strings.HasPrefix(e, "$") {
			if v, ok := vars[strings.TrimPrefix(e, "$")]; ok {
				return v
			}
		}
		if strings.HasPrefix(strings.ToLower(e), "date(") {
			return time.Now().Format("2006-01-02 15:04:05")
		}
		return e
	}
	result := phpTagBlockRe.ReplaceAllStringFunc(src, func(match string) string {
		isShortEcho := strings.HasPrefix(match, "<?=")
		inner := match
		inner = strings.TrimPrefix(inner, "<?php")
		inner = strings.TrimPrefix(inner, "<?=")
		inner = strings.TrimPrefix(inner, "<?")
		inner = strings.TrimSuffix(inner, "?>")
		inner = strings.TrimSpace(inner)
		if isShortEcho {
			return evalExpr(inner)
		}
		for _, m := range phpVarAssgnRe.FindAllStringSubmatch(inner, -1) {
			if len(m) == 3 {
				vars[m[1]] = evalExpr(m[2])
			}
		}
		var sb strings.Builder
		for _, m := range phpEchoStmtRe.FindAllStringSubmatch(inner, -1) {
			if len(m) == 2 {
				parts := strings.Split(m[1], ".")
				for _, p := range parts {
					sb.WriteString(evalExpr(p))
				}
			}
		}
		return sb.String()
	})
	return result
}

func runIsolatedRuby(ctx context.Context, code, workspaceDir string, setting *operation_setting.PlaygroundSetting, userEnv map[string]string) (string, string, int, string) {
	scriptName := ".sandbox_run.rb"
	scriptPath := filepath.Join(workspaceDir, scriptName)
	if err := os.WriteFile(scriptPath, []byte(code), 0o600); err != nil {
		return "", "failed to write ruby script: " + err.Error(), 1, "embedded"
	}
	defer func() { _ = os.Remove(scriptPath) }()

	if out, errOut, rc, ok := runContainerizedCommand(ctx, "ruby:3.3-slim", []string{"ruby", "/workspace/" + scriptName}, workspaceDir, setting, userEnv); ok {
		return out, errOut, rc, "docker"
	}
	rubyBin, err := exec.LookPath("ruby")
	if err != nil {
		return "", "ruby runtime is not installed in this sandbox environment", 127, "embedded"
	}
	absWS, _ := filepath.Abs(workspaceDir)
	envList := buildScrubbedSandboxEnv(workspaceDir, userEnv, map[string]string{
		"RUBYLIB": filepath.Join(absWS, ".webtools"),
		"RUBYOPT": "-rwebread",
	})
	scriptArg := scriptName
	if workerPath := sandboxWorkerWorkspacePath(scriptName); workerPath != "" {
		scriptArg = workerPath
	} else if detectBwrapBinary() != "" {
		scriptArg = "/workspace/" + scriptName
	}
	cmd, tier := wrapWithBwrapIfAvailable(ctx, workspaceDir, []string{rubyBin, scriptArg}, envList)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &limitedWriter{w: &outBuf, limit: maxSandboxOutputBytes + 4096}
	cmd.Stderr = &limitedWriter{w: &errBuf, limit: maxSandboxOutputBytes + 4096}
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return outBuf.String(), "execution timed out", 124, tier
	}
	if runErr != nil {
		if exitErr, ok := runErr.(*exec.ExitError); ok {
			return outBuf.String(), errBuf.String(), exitErr.ExitCode(), tier
		}
		return outBuf.String(), errBuf.String() + runErr.Error(), 1, tier
	}
	return outBuf.String(), errBuf.String(), 0, tier
}

func runIsolatedOrVirtualShell(ctx context.Context, script, workspaceDir string, maxStorageBytes int64, setting *operation_setting.PlaygroundSetting, userEnv map[string]string) (string, string, int, string) {
	// Tier 1: Real bash inside Docker container
	img := strings.TrimSpace(os.Getenv("PLAYGROUND_SANDBOX_IMAGE"))
	if img == "" {
		img = defaultSandboxDockerImg
	}
	if out, errOut, rc, ok := runContainerizedCommand(ctx, img, []string{"/bin/sh", "-c", script}, workspaceDir, setting, userEnv); ok {
		return out, errOut, rc, "docker"
	}

	// The worker already runs inside the namespace. Probing for another
	// bwrap here fails by design because nested namespaces are disabled.
	if len(os.Args) == 2 && os.Args[1] == sandboxWorkerFlag && os.Getenv("PLAYGROUND_ISOLATED_WORKER") == "1" {
		absWS, _ := filepath.Abs(workspaceDir)
		pyLibs := filepath.Join(absWS, ".pylibs")
		_ = os.MkdirAll(pyLibs, 0o755)
		envList := buildScrubbedSandboxEnv(workspaceDir, userEnv, map[string]string{
			"PYTHONPATH": pyLibs,
		})
		cmd, tier := wrapWithBwrapIfAvailable(ctx, workspaceDir, []string{"/bin/sh", "-c", script}, envList)
		var outBuf, errBuf bytes.Buffer
		cmd.Stdout = &limitedWriter{w: &outBuf, limit: maxSandboxOutputBytes + 4096}
		cmd.Stderr = &limitedWriter{w: &errBuf, limit: maxSandboxOutputBytes + 4096}
		runErr := cmd.Run()
		if ctx.Err() != nil {
			return outBuf.String(), "execution timed out", 124, tier
		}
		if runErr != nil {
			if exitErr, ok := runErr.(*exec.ExitError); ok {
				return outBuf.String(), errBuf.String(), exitErr.ExitCode(), tier
			}
			return outBuf.String(), errBuf.String() + runErr.Error(), 1, tier
		}
		return outBuf.String(), errBuf.String(), 0, tier
	}

	// Tier 3: Enhanced strictly jailed virtual shell with curl/wget, pip install, python3, php, head, tail, grep, etc.
	stdout, stderr, rc := runVirtualShell(ctx, script, workspaceDir, maxStorageBytes, setting, userEnv)
	return stdout, stderr, rc, "embedded"
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func isWithinDir(root, target string) bool {
	return target == root || strings.HasPrefix(target, root+string(filepath.Separator))
}

func resolveJailedWorkspacePath(workspaceDir, rel string) (string, error) {
	cleaned := filepath.Clean(strings.TrimPrefix(strings.TrimSpace(rel), "/"))
	if cleaned == "." || cleaned == "" {
		return workspaceDir, nil
	}
	if strings.HasPrefix(cleaned, "..") || filepath.IsAbs(cleaned) {
		return "", fmt.Errorf("path escapes sandbox workspace: %q", rel)
	}
	absWorkspace, err := filepath.Abs(workspaceDir)
	if err != nil {
		return "", err
	}
	joined := filepath.Join(absWorkspace, cleaned)
	absTarget, err := filepath.Abs(joined)
	if err != nil {
		return "", err
	}
	if !isWithinDir(absWorkspace, absTarget) {
		return "", fmt.Errorf("path escapes sandbox workspace: %q", rel)
	}
	// Resolve symlinks too: a script could create a link inside the workspace
	// that points at /etc/passwd and then read it through fs.readFileSync.
	realWorkspace := absWorkspace
	if resolved, err := filepath.EvalSymlinks(absWorkspace); err == nil {
		realWorkspace = resolved
	}
	if resolved, err := filepath.EvalSymlinks(absTarget); err == nil {
		if !isWithinDir(realWorkspace, resolved) {
			return "", fmt.Errorf("path escapes sandbox workspace through a symlink: %q", rel)
		}
	} else if resolvedParent, err := filepath.EvalSymlinks(filepath.Dir(absTarget)); err == nil {
		if !isWithinDir(realWorkspace, resolvedParent) {
			return "", fmt.Errorf("path escapes sandbox workspace through a symlink: %q", rel)
		}
	}
	return absTarget, nil
}

func computeDirSizeBytes(dir string) int64 {
	var total int64
	_ = filepath.Walk(dir, func(_ string, info os.FileInfo, err error) error {
		if err == nil && info != nil && !info.IsDir() {
			total += info.Size()
		}
		return nil
	})
	return total
}

func snapshotWorkspaceFiles(dir string) map[string]int64 {
	snap := map[string]int64{}
	_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return nil
		}
		if rel, rErr := filepath.Rel(dir, path); rErr == nil {
			snap[filepath.ToSlash(rel)] = info.ModTime().UnixNano() ^ info.Size()
		}
		return nil
	})
	return snap
}

func runWazeroWASI(ctx context.Context, req SandboxExecRequest, workspaceDir string, maxRAMMB int) (string, string, int) {
	var wasmBytes []byte
	var err error
	if strings.TrimSpace(req.WasmBase64) != "" {
		wasmBytes, err = base64.StdEncoding.DecodeString(strings.TrimSpace(req.WasmBase64))
		if err != nil {
			return "", "invalid wasm_base64: " + err.Error(), 1
		}
	} else if trimmed := strings.TrimSpace(req.Code); trimmed != "" {
		if target, pErr := resolveJailedWorkspacePath(workspaceDir, trimmed); pErr == nil {
			if b, rErr := os.ReadFile(target); rErr == nil {
				wasmBytes = b
			}
		}
		if len(wasmBytes) == 0 {
			wasmBytes, err = base64.StdEncoding.DecodeString(trimmed)
			if err != nil {
				return "", "wasm runtime requires either wasm_base64 or a workspace .wasm file path", 1
			}
		}
	}
	if len(wasmBytes) == 0 {
		return "", "no WebAssembly module bytes provided", 1
	}

	if maxRAMMB <= 0 {
		maxRAMMB = 256
	}
	maxPages := uint32(maxRAMMB * 16)
	if maxPages < 16 {
		maxPages = 16
	}

	cfg := wazero.NewRuntimeConfig().
		WithMemoryLimitPages(maxPages).
		WithCloseOnContextDone(true)

	rt := wazero.NewRuntimeWithConfig(ctx, cfg)
	defer func() { _ = rt.Close(context.Background()) }()

	if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		return "", "failed to initialize WASI: " + err.Error(), 1
	}

	var stdoutBuf, stderrBuf bytes.Buffer
	fsCfg := wazero.NewFSConfig().WithDirMount(workspaceDir, "/")
	modCfg := wazero.NewModuleConfig().
		WithStdout(&stdoutBuf).
		WithStderr(&stderrBuf).
		WithFSConfig(fsCfg).
		WithSysWalltime().
		WithSysNanotime()

	for k, v := range req.Env {
		modCfg = modCfg.WithEnv(k, v)
	}

	mod, err := rt.InstantiateWithConfig(ctx, wasmBytes, modCfg)
	if err != nil {
		if ctx.Err() != nil {
			return stdoutBuf.String(), "execution timed out", 124
		}
		return stdoutBuf.String(), stderrBuf.String() + err.Error(), 1
	}
	defer func() { _ = mod.Close(context.Background()) }()

	return stdoutBuf.String(), stderrBuf.String(), 0
}

func runGojaJS(ctx context.Context, code, workspaceDir string, maxStorageBytes int64, env map[string]string) (string, string, int) {
	vm := goja.New()
	var unhandledRejections []*goja.Promise
	vm.SetPromiseRejectionTracker(func(promise *goja.Promise, operation goja.PromiseRejectionOperation) {
		if operation == goja.PromiseRejectionReject {
			unhandledRejections = append(unhandledRejections, promise)
			return
		}
		for i, rejected := range unhandledRejections {
			if rejected == promise {
				unhandledRejections = append(unhandledRejections[:i], unhandledRejections[i+1:]...)
				break
			}
		}
	})
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			vm.Interrupt("execution timed out")
		case <-done:
		}
	}()

	var stdoutBuf, stderrBuf bytes.Buffer
	formatArgs := func(args []goja.Value) string {
		parts := make([]string, len(args))
		for i, a := range args {
			if a == nil || goja.IsUndefined(a) {
				parts[i] = "undefined"
			} else if goja.IsNull(a) {
				parts[i] = "null"
			} else {
				exported := a.Export()
				switch exported.(type) {
				case map[string]any, []any:
					if b, err := common.Marshal(exported); err == nil {
						parts[i] = string(b)
						continue
					}
				}
				parts[i] = a.String()
			}
		}
		return strings.Join(parts, " ")
	}

	consoleObj := vm.NewObject()
	_ = consoleObj.Set("log", func(call goja.FunctionCall) goja.Value {
		stdoutBuf.WriteString(formatArgs(call.Arguments) + "\n")
		return goja.Undefined()
	})
	_ = consoleObj.Set("info", func(call goja.FunctionCall) goja.Value {
		stdoutBuf.WriteString(formatArgs(call.Arguments) + "\n")
		return goja.Undefined()
	})
	_ = consoleObj.Set("warn", func(call goja.FunctionCall) goja.Value {
		stderrBuf.WriteString(formatArgs(call.Arguments) + "\n")
		return goja.Undefined()
	})
	_ = consoleObj.Set("error", func(call goja.FunctionCall) goja.Value {
		stderrBuf.WriteString(formatArgs(call.Arguments) + "\n")
		return goja.Undefined()
	})
	_ = vm.Set("console", consoleObj)

	// Broker I/O stays on the VM goroutine; fetch and body readers return native
	// promises whose reactions Goja drains before RunProgram returns.
	_ = vm.Set("fetch", func(call goja.FunctionCall) goja.Value {
		promise, resolve, reject := vm.NewPromise()
		if len(call.Arguments) == 0 {
			if err := reject(vm.NewTypeError("fetch requires a URL")); err != nil {
				panic(err)
			}
			return vm.ToValue(promise)
		}
		targetURL := call.Arguments[0].String()
		method := http.MethodGet
		headers := map[string]string{}
		var reqBody []byte
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			if opts, ok := call.Arguments[1].Export().(map[string]any); ok {
				if m, ok := opts["method"].(string); ok && m != "" {
					method = m
				}
				if h, ok := opts["headers"].(map[string]any); ok {
					for k, v := range h {
						headers[k] = fmt.Sprint(v)
					}
				}
				if b, ok := opts["body"].(string); ok {
					reqBody = []byte(b)
				}
			}
		}
		status, respHdrs, respData, err := sandboxSafeHTTPFetch(ctx, method, targetURL, headers, reqBody)
		if err != nil {
			if err := reject(vm.NewGoError(err)); err != nil {
				panic(err)
			}
			return vm.ToValue(promise)
		}
		respObj := vm.NewObject()
		_ = respObj.Set("ok", status >= 200 && status < 300)
		_ = respObj.Set("status", status)
		_ = respObj.Set("statusText", http.StatusText(status))
		_ = respObj.Set("headers", respHdrs)
		_ = respObj.Set("text", func() *goja.Promise {
			bodyPromise, resolveBody, _ := vm.NewPromise()
			if err := resolveBody(string(respData)); err != nil {
				panic(err)
			}
			return bodyPromise
		})
		_ = respObj.Set("json", func() *goja.Promise {
			bodyPromise, resolveBody, rejectBody := vm.NewPromise()
			var parsed any
			if err := common.Unmarshal(respData, &parsed); err != nil {
				if err := rejectBody(vm.NewGoError(err)); err != nil {
					panic(err)
				}
				return bodyPromise
			}
			if err := resolveBody(parsed); err != nil {
				panic(err)
			}
			return bodyPromise
		})
		if err := resolve(respObj); err != nil {
			panic(err)
		}
		return vm.ToValue(promise)
	})

	// Built-in webpage reader: fetch a public page and return Markdown with
	// client-side JavaScript pages rendered through the parent broker when the
	// isolated webpage renderer is configured.
	_ = vm.Set("webread", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("webread requires a URL"))
		}
		markdown, err := sandboxReadPage(ctx, call.Arguments[0].String())
		if err != nil {
			panic(vm.NewGoError(err))
		}
		return vm.ToValue(markdown)
	})

	envCopy := map[string]string{}
	for k, v := range env {
		envCopy[k] = v
	}
	processObj := vm.NewObject()
	_ = processObj.Set("env", envCopy)
	_ = processObj.Set("cwd", func() string { return workspaceDir })
	_ = vm.Set("process", processObj)

	fsObj := vm.NewObject()
	_ = fsObj.Set("readFileSync", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("path is required"))
		}
		target, err := resolveJailedWorkspacePath(workspaceDir, call.Arguments[0].String())
		if err != nil {
			panic(vm.NewGoError(err))
		}
		b, err := os.ReadFile(target)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		return vm.ToValue(string(b))
	})
	_ = fsObj.Set("writeFileSync", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 2 {
			panic(vm.NewTypeError("path and data are required"))
		}
		target, err := resolveJailedWorkspacePath(workspaceDir, call.Arguments[0].String())
		if err != nil {
			panic(vm.NewGoError(err))
		}
		payload := []byte(call.Arguments[1].String())
		if computeDirSizeBytes(workspaceDir)+int64(len(payload)) > maxStorageBytes {
			panic(vm.NewGoError(errors.New("workspace storage limit exceeded")))
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			panic(vm.NewGoError(err))
		}
		if err := os.WriteFile(target, payload, 0o644); err != nil {
			panic(vm.NewGoError(err))
		}
		return goja.Undefined()
	})
	_ = fsObj.Set("readdirSync", func(call goja.FunctionCall) goja.Value {
		rel := "."
		if len(call.Arguments) > 0 {
			rel = call.Arguments[0].String()
		}
		target, err := resolveJailedWorkspacePath(workspaceDir, rel)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		entries, err := os.ReadDir(target)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return vm.ToValue(names)
	})
	_ = fsObj.Set("existsSync", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			return vm.ToValue(false)
		}
		target, err := resolveJailedWorkspacePath(workspaceDir, call.Arguments[0].String())
		if err != nil {
			return vm.ToValue(false)
		}
		_, err = os.Stat(target)
		return vm.ToValue(err == nil)
	})
	_ = fsObj.Set("unlinkSync", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			return goja.Undefined()
		}
		target, err := resolveJailedWorkspacePath(workspaceDir, call.Arguments[0].String())
		if err != nil {
			panic(vm.NewGoError(err))
		}
		_ = os.Remove(target)
		return goja.Undefined()
	})
	_ = vm.Set("fs", fsObj)
	_ = vm.Set("require", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) > 0 {
			mod := strings.TrimPrefix(call.Arguments[0].String(), "node:")
			if mod == "fs" {
				return fsObj
			}
		}
		return vm.NewObject()
	})

	program, err := goja.Compile("", code, false)
	if err != nil && strings.Contains(code, "await") {
		// Compile the await wrapper before executing anything so runtime errors
		// never replay filesystem writes or network requests.
		program, err = goja.Compile("", "(async () => {\n"+code+"\n})()", false)
	}
	if err != nil {
		return "", err.Error(), 1
	}
	val, err := vm.RunProgram(program)
	if err == nil && len(unhandledRejections) > 0 {
		var reason string
		if exception := vm.Try(func() { reason = unhandledRejections[0].Result().String() }); exception != nil {
			err = exception
		} else {
			err = fmt.Errorf("unhandled promise rejection: %s", reason)
		}
	}
	if err == nil && val != nil && val.ExportType() == reflect.TypeOf((*goja.Promise)(nil)) {
		promise := val.Export().(*goja.Promise)
		if promise.State() == goja.PromiseStatePending {
			err = errors.New("asynchronous execution is still pending")
		} else {
			val = promise.Result()
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return stdoutBuf.String(), "execution timed out", 124
		}
		return stdoutBuf.String(), stderrBuf.String() + err.Error(), 1
	}
	if stdoutBuf.Len() == 0 && val != nil && !goja.IsUndefined(val) && !goja.IsNull(val) {
		stdoutBuf.WriteString(val.String() + "\n")
	}
	return stdoutBuf.String(), stderrBuf.String(), 0
}

var (
	tsInterfaceRe = regexp.MustCompile(`(?m)^\s*(?:export\s+)?(?:interface|type)\s+[A-Za-z_]\w*[^;{]*(?:\{[^}]*\}|=[^;\n]+;?)`)
	tsParamTypeRe = regexp.MustCompile(`(\b[A-Za-z_]\w*)\s*:\s*(?:string|number|boolean|any|unknown|void|never|object|Record<[^>]+>|Array<[^>]+>|[A-Za-z_]\w*(?:\[\])?)`)
)

func stripSimpleTypeScriptAnnotations(code string) string {
	out := tsInterfaceRe.ReplaceAllString(code, "")
	out = tsParamTypeRe.ReplaceAllString(out, "$1")
	return out
}

func runYaegiGo(ctx context.Context, code, workspaceDir string, env map[string]string) (string, string, int) {
	var stdoutBuf, stderrBuf bytes.Buffer
	envList := make([]string, 0, len(env)+1)
	for k, v := range env {
		envList = append(envList, k+"="+v)
	}
	envList = append(envList, "WORKSPACE="+workspaceDir)

	i := interp.New(interp.Options{
		Stdout: &stdoutBuf,
		Stderr: &stderrBuf,
		Env:    envList,
	})
	if err := i.Use(stdlib.Symbols); err != nil {
		return "", "failed to load Go stdlib: " + err.Error(), 1
	}

	wrapped := code
	if !strings.Contains(code, "package ") {
		wrapped = "package main\nimport \"fmt\"\nvar _ = fmt.Println\nfunc main() {\n" + code + "\n}\n"
	}

	if _, err := i.EvalWithContext(ctx, wrapped); err != nil {
		if ctx.Err() != nil {
			return stdoutBuf.String(), "execution timed out", 124
		}
		return stdoutBuf.String(), stderrBuf.String() + err.Error(), 1
	}

	if mainFn, err := i.EvalWithContext(ctx, "main.main"); err == nil && mainFn.IsValid() {
		if fn, ok := mainFn.Interface().(func()); ok {
			fn()
		}
	}

	return stdoutBuf.String(), stderrBuf.String(), 0
}

func runGopherLua(ctx context.Context, code, workspaceDir string, maxStorageBytes int64, env map[string]string) (string, string, int) {
	L := lua.NewState(lua.Options{SkipOpenLibs: true})
	defer L.Close()
	L.SetContext(ctx)

	for _, lib := range []struct {
		name string
		fn   lua.LGFunction
	}{
		{lua.LoadLibName, lua.OpenPackage},
		{lua.BaseLibName, lua.OpenBase},
		{lua.TabLibName, lua.OpenTable},
		{lua.StringLibName, lua.OpenString},
		{lua.MathLibName, lua.OpenMath},
	} {
		L.Push(L.NewFunction(lib.fn))
		L.Push(lua.LString(lib.name))
		L.Call(1, 0)
	}

	var stdoutBuf bytes.Buffer
	L.SetGlobal("print", L.NewFunction(func(L *lua.LState) int {
		top := L.GetTop()
		parts := make([]string, top)
		for i := 1; i <= top; i++ {
			parts[i-1] = L.ToStringMeta(L.Get(i)).String()
		}
		stdoutBuf.WriteString(strings.Join(parts, "\t") + "\n")
		return 0
	}))

	envTbl := L.NewTable()
	for k, v := range env {
		envTbl.RawSetString(k, lua.LString(v))
	}
	L.SetGlobal("ENV", envTbl)

	L.SetGlobal("http_get", L.NewFunction(func(L *lua.LState) int {
		rawURL := L.CheckString(1)
		status, _, body, err := sandboxSafeHTTPFetch(ctx, http.MethodGet, rawURL, nil, nil)
		if err != nil {
			L.RaiseError("%s", err.Error())
			return 0
		}
		L.Push(lua.LString(string(body)))
		L.Push(lua.LNumber(status))
		return 2
	}))

	L.SetGlobal("read_file", L.NewFunction(func(L *lua.LState) int {
		rel := L.CheckString(1)
		target, err := resolveJailedWorkspacePath(workspaceDir, rel)
		if err != nil {
			L.RaiseError("%s", err.Error())
			return 0
		}
		b, err := os.ReadFile(target)
		if err != nil {
			L.RaiseError("%s", err.Error())
			return 0
		}
		L.Push(lua.LString(string(b)))
		return 1
	}))

	L.SetGlobal("write_file", L.NewFunction(func(L *lua.LState) int {
		rel := L.CheckString(1)
		content := []byte(L.CheckString(2))
		target, err := resolveJailedWorkspacePath(workspaceDir, rel)
		if err != nil {
			L.RaiseError("%s", err.Error())
			return 0
		}
		if computeDirSizeBytes(workspaceDir)+int64(len(content)) > maxStorageBytes {
			L.RaiseError("workspace storage limit exceeded")
			return 0
		}
		_ = os.MkdirAll(filepath.Dir(target), 0o755)
		if err := os.WriteFile(target, content, 0o644); err != nil {
			L.RaiseError("%s", err.Error())
			return 0
		}
		return 0
	}))

	if err := L.DoString(code); err != nil {
		if ctx.Err() != nil {
			return stdoutBuf.String(), "execution timed out", 124
		}
		return stdoutBuf.String(), err.Error(), 1
	}
	return stdoutBuf.String(), "", 0
}

func runEmbeddedSQLite(ctx context.Context, code, workspaceDir string) (string, string, int) {
	dbPath := filepath.Join(workspaceDir, "sandbox.db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		return "", "failed to open sandbox sqlite db: " + err.Error(), 1
	}
	sqlDB, err := db.DB()
	if err != nil {
		return "", err.Error(), 1
	}
	defer func() { _ = sqlDB.Close() }()

	stmts := strings.Split(code, ";")
	var out strings.Builder
	for _, raw := range stmts {
		q := strings.TrimSpace(raw)
		if q == "" {
			continue
		}
		low := strings.ToLower(q)
		if strings.HasPrefix(low, "select") || strings.HasPrefix(low, "pragma") || strings.HasPrefix(low, "with") || strings.HasPrefix(low, "explain") {
			rows, qErr := sqlDB.QueryContext(ctx, q)
			if qErr != nil {
				return out.String(), qErr.Error(), 1
			}
			cols, _ := rows.Columns()
			out.WriteString(strings.Join(cols, "\t") + "\n")
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			rowCount := 0
			for rows.Next() {
				if scanErr := rows.Scan(ptrs...); scanErr != nil {
					break
				}
				cells := make([]string, len(cols))
				for i, v := range vals {
					switch x := v.(type) {
					case nil:
						cells[i] = "NULL"
					case []byte:
						cells[i] = string(x)
					default:
						cells[i] = fmt.Sprintf("%v", x)
					}
				}
				out.WriteString(strings.Join(cells, "\t") + "\n")
				rowCount++
				if rowCount >= 500 {
					out.WriteString("[...capped at 500 rows...]\n")
					break
				}
			}
			_ = rows.Close()
		} else {
			res, eErr := sqlDB.ExecContext(ctx, q)
			if eErr != nil {
				return out.String(), eErr.Error(), 1
			}
			affected, _ := res.RowsAffected()
			fmt.Fprintf(&out, "OK (%d rows affected)\n", affected)
		}
	}
	return out.String(), "", 0
}

func runEmbeddedPython(ctx context.Context, code, workspaceDir string, maxStorageBytes int64, env map[string]string) (string, string, int) {
	jsCode, err := transpileSimplePythonToJS(code)
	if err != nil {
		return "", "python syntax error: " + err.Error(), 1
	}
	prelude := `
function print() {
  var parts = [];
  for (var i = 0; i < arguments.length; i++) {
    var v = arguments[i];
    if (v === true) parts.push("True");
    else if (v === false) parts.push("False");
    else if (v === null || v === undefined) parts.push("None");
    else if (typeof v === "object") parts.push(JSON.stringify(v));
    else parts.push(String(v));
  }
  console.log(parts.join(" "));
}
function len(x) { return x == null ? 0 : (Array.isArray(x) || typeof x === "string" ? x.length : Object.keys(x).length); }
function range(a, b, step) {
  var start = b === undefined ? 0 : a;
  var stop = b === undefined ? a : b;
  var st = step === undefined ? 1 : step;
  var out = [];
  if (st > 0) { for (var i = start; i < stop; i += st) out.push(i); }
  else if (st < 0) { for (var i = start; i > stop; i += st) out.push(i); }
  return out;
}
function sum(arr) { return arr.reduce(function(a, b){ return a + b; }, 0); }
function min(a) { return Array.isArray(a) ? Math.min.apply(null, a) : Math.min.apply(null, arguments); }
function max(a) { return Array.isArray(a) ? Math.max.apply(null, a) : Math.max.apply(null, arguments); }
function abs(x) { return Math.abs(x); }
function round(x, n) { var p = Math.pow(10, n || 0); return Math.round(x * p) / p; }
function int(x) { return parseInt(x, 10); }
function float(x) { return parseFloat(x); }
function str(x) { return String(x); }
function sorted(arr) { return arr.slice().sort(function(a,b){ return a > b ? 1 : (a < b ? -1 : 0); }); }
function enumerate(arr) { return arr.map(function(v, i){ return [i, v]; }); }
var math = { sqrt: Math.sqrt, pow: Math.pow, floor: Math.floor, ceil: Math.ceil, pi: Math.PI, e: Math.E, sin: Math.sin, cos: Math.cos, tan: Math.tan, log: Math.log, log10: Math.log10, exp: Math.exp, fabs: Math.abs };
var json = { loads: JSON.parse, dumps: function(v){ return JSON.stringify(v); } };
var os = { environ: process.env, listdir: function(p){ return fs.readdirSync(p || "."); } };
function open(path, mode) {
  mode = mode || "r";
  return {
    read: function() { return fs.readFileSync(path); },
    write: function(data) { fs.writeFileSync(path, String(data)); return String(data).length; },
    close: function() {}
  };
}
var True = true, False = false, None = null;
`
	return runGojaJS(ctx, prelude+"\n"+jsCode, workspaceDir, maxStorageBytes, env)
}

func transpileSimplePythonToJS(src string) (string, error) {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	var out strings.Builder
	indentStack := []int{0}
	declared := map[string]bool{}

	pyAssignRe := regexp.MustCompile(`^([A-Za-z_]\w*)\s*=\s*(.+)$`)
	pyForRe := regexp.MustCompile(`^for\s+([A-Za-z_]\w*)\s+in\s+(.+):$`)
	pyDefRe := regexp.MustCompile(`^def\s+([A-Za-z_]\w*)\s*\(([^)]*)\):$`)
	pyIfRe := regexp.MustCompile(`^if\s+(.+):$`)
	pyElifRe := regexp.MustCompile(`^elif\s+(.+):$`)
	pyWhileRe := regexp.MustCompile(`^while\s+(.+):$`)

	convertExpr := func(expr string) string {
		e := expr
		e = strings.ReplaceAll(e, " and ", " && ")
		e = strings.ReplaceAll(e, " or ", " || ")
		e = strings.ReplaceAll(e, " not ", " !")
		e = strings.ReplaceAll(e, "//", "/")
		fstrRe := regexp.MustCompile(`f"([^"]*)"|f'([^']*)'`)
		e = fstrRe.ReplaceAllStringFunc(e, func(m string) string {
			inner := m[2 : len(m)-1]
			inner = strings.ReplaceAll(inner, "{", "${")
			return "`" + inner + "`"
		})
		return e
	}

	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "import ") || strings.HasPrefix(trimmed, "from ") {
			continue
		}

		indent := len(rawLine) - len(strings.TrimLeft(rawLine, " \t"))
		for len(indentStack) > 1 && indent < indentStack[len(indentStack)-1] {
			indentStack = indentStack[:len(indentStack)-1]
			out.WriteString("}\n")
		}

		switch {
		case pyDefRe.MatchString(trimmed):
			m := pyDefRe.FindStringSubmatch(trimmed)
			fmt.Fprintf(&out, "function %s(%s) {\n", m[1], m[2])
			indentStack = append(indentStack, indent+1)
		case pyForRe.MatchString(trimmed):
			m := pyForRe.FindStringSubmatch(trimmed)
			fmt.Fprintf(&out, "for (const %s of %s) {\n", m[1], convertExpr(m[2]))
			indentStack = append(indentStack, indent+1)
		case pyIfRe.MatchString(trimmed):
			m := pyIfRe.FindStringSubmatch(trimmed)
			fmt.Fprintf(&out, "if (%s) {\n", convertExpr(m[1]))
			indentStack = append(indentStack, indent+1)
		case pyElifRe.MatchString(trimmed):
			m := pyElifRe.FindStringSubmatch(trimmed)
			fmt.Fprintf(&out, "else if (%s) {\n", convertExpr(m[1]))
			indentStack = append(indentStack, indent+1)
		case trimmed == "else:":
			out.WriteString("else {\n")
			indentStack = append(indentStack, indent+1)
		case pyWhileRe.MatchString(trimmed):
			m := pyWhileRe.FindStringSubmatch(trimmed)
			fmt.Fprintf(&out, "while (%s) {\n", convertExpr(m[1]))
			indentStack = append(indentStack, indent+1)
		case pyAssignRe.MatchString(trimmed) && !strings.Contains(strings.SplitN(trimmed, "=", 2)[0], "!") && !strings.HasPrefix(strings.SplitN(trimmed, "=", 2)[1], "="):
			m := pyAssignRe.FindStringSubmatch(trimmed)
			name := m[1]
			val := convertExpr(m[2])
			if !declared[name] {
				declared[name] = true
				fmt.Fprintf(&out, "var %s = %s;\n", name, val)
			} else {
				fmt.Fprintf(&out, "%s = %s;\n", name, val)
			}
		default:
			out.WriteString(convertExpr(trimmed) + ";\n")
		}
	}

	for len(indentStack) > 1 {
		indentStack = indentStack[:len(indentStack)-1]
		out.WriteString("}\n")
	}
	return out.String(), nil
}

// runVirtualShell provides a strictly jailed workspace shell supporting common Unix
// commands plus SSRF-protected curl/wget, session pip install, python3, and php.
func runVirtualShell(ctx context.Context, script, workspaceDir string, maxStorageBytes int64, setting *operation_setting.PlaygroundSetting, env map[string]string) (string, string, int) {
	var stdoutBuf, stderrBuf bytes.Buffer
	lines := strings.Split(strings.ReplaceAll(script, "\r\n", "\n"), "\n")
	for _, rawLine := range lines {
		if ctx.Err() != nil {
			return stdoutBuf.String(), "execution timed out", 124
		}
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Fields(line)
		cmd := parts[0]
		args := parts[1:]

		switch cmd {
		case "pwd":
			stdoutBuf.WriteString("/workspace\n")
		case "env":
			keys := make([]string, 0, len(env))
			for k := range env {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				fmt.Fprintf(&stdoutBuf, "%s=%s\n", k, env[k])
			}
		case "echo":
			stdoutBuf.WriteString(strings.Join(args, " ") + "\n")
		case "ls":
			rel := "."
			for _, a := range args {
				if !strings.HasPrefix(a, "-") {
					rel = a
					break
				}
			}
			target, err := resolveJailedWorkspacePath(workspaceDir, rel)
			if err != nil {
				stderrBuf.WriteString(err.Error() + "\n")
				return stdoutBuf.String(), stderrBuf.String(), 1
			}
			entries, err := os.ReadDir(target)
			if err != nil {
				stderrBuf.WriteString(err.Error() + "\n")
				return stdoutBuf.String(), stderrBuf.String(), 1
			}
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), ".sandbox_") || e.Name() == ".pylibs" || e.Name() == ".pip-cache" || e.Name() == ".tmp" {
					continue
				}
				suffix := ""
				if e.IsDir() {
					suffix = "/"
				}
				stdoutBuf.WriteString(e.Name() + suffix + "\n")
			}
		case "cat":
			for _, a := range args {
				target, err := resolveJailedWorkspacePath(workspaceDir, a)
				if err != nil {
					stderrBuf.WriteString(err.Error() + "\n")
					return stdoutBuf.String(), stderrBuf.String(), 1
				}
				b, err := os.ReadFile(target)
				if err != nil {
					stderrBuf.WriteString(err.Error() + "\n")
					return stdoutBuf.String(), stderrBuf.String(), 1
				}
				stdoutBuf.Write(b)
				if len(b) > 0 && b[len(b)-1] != '\n' {
					stdoutBuf.WriteByte('\n')
				}
			}
		case "head", "tail":
			nLines := 20
			var fileArg string
			for i := 0; i < len(args); i++ {
				if args[i] == "-n" && i+1 < len(args) {
					if v, err := strconv.Atoi(args[i+1]); err == nil && v > 0 {
						nLines = v
					}
					i++
					continue
				}
				if !strings.HasPrefix(args[i], "-") {
					fileArg = args[i]
				}
			}
			if fileArg == "" {
				continue
			}
			target, err := resolveJailedWorkspacePath(workspaceDir, fileArg)
			if err != nil {
				stderrBuf.WriteString(err.Error() + "\n")
				return stdoutBuf.String(), stderrBuf.String(), 1
			}
			b, err := os.ReadFile(target)
			if err != nil {
				stderrBuf.WriteString(err.Error() + "\n")
				return stdoutBuf.String(), stderrBuf.String(), 1
			}
			allLines := strings.Split(string(b), "\n")
			if cmd == "head" {
				if len(allLines) > nLines {
					allLines = allLines[:nLines]
				}
			} else if len(allLines) > nLines {
				allLines = allLines[len(allLines)-nLines:]
			}
			stdoutBuf.WriteString(strings.Join(allLines, "\n") + "\n")
		case "grep":
			if len(args) < 2 {
				continue
			}
			pattern := strings.Trim(args[0], `"'`)
			target, err := resolveJailedWorkspacePath(workspaceDir, args[1])
			if err != nil {
				stderrBuf.WriteString(err.Error() + "\n")
				return stdoutBuf.String(), stderrBuf.String(), 1
			}
			b, err := os.ReadFile(target)
			if err != nil {
				stderrBuf.WriteString(err.Error() + "\n")
				return stdoutBuf.String(), stderrBuf.String(), 1
			}
			for _, ln := range strings.Split(string(b), "\n") {
				if strings.Contains(ln, pattern) {
					stdoutBuf.WriteString(ln + "\n")
				}
			}
		case "wc":
			if len(args) == 0 {
				continue
			}
			target, err := resolveJailedWorkspacePath(workspaceDir, args[len(args)-1])
			if err != nil {
				stderrBuf.WriteString(err.Error() + "\n")
				return stdoutBuf.String(), stderrBuf.String(), 1
			}
			b, err := os.ReadFile(target)
			if err != nil {
				stderrBuf.WriteString(err.Error() + "\n")
				return stdoutBuf.String(), stderrBuf.String(), 1
			}
			lineCount := bytes.Count(b, []byte("\n"))
			wordCount := len(strings.Fields(string(b)))
			fmt.Fprintf(&stdoutBuf, "%d %d %d %s\n", lineCount, wordCount, len(b), args[len(args)-1])
		case "mkdir":
			for _, a := range args {
				if strings.HasPrefix(a, "-") {
					continue
				}
				target, err := resolveJailedWorkspacePath(workspaceDir, a)
				if err != nil {
					stderrBuf.WriteString(err.Error() + "\n")
					return stdoutBuf.String(), stderrBuf.String(), 1
				}
				_ = os.MkdirAll(target, 0o755)
			}
		case "touch":
			for _, a := range args {
				target, err := resolveJailedWorkspacePath(workspaceDir, a)
				if err != nil {
					stderrBuf.WriteString(err.Error() + "\n")
					return stdoutBuf.String(), stderrBuf.String(), 1
				}
				_ = os.MkdirAll(filepath.Dir(target), 0o755)
				if _, sErr := os.Stat(target); sErr != nil {
					_ = os.WriteFile(target, nil, 0o644)
				}
			}
		case "cp", "mv":
			if len(args) < 2 {
				continue
			}
			srcPath, err1 := resolveJailedWorkspacePath(workspaceDir, args[len(args)-2])
			dstPath, err2 := resolveJailedWorkspacePath(workspaceDir, args[len(args)-1])
			if err1 != nil || err2 != nil {
				stderrBuf.WriteString("invalid path for " + cmd + "\n")
				return stdoutBuf.String(), stderrBuf.String(), 1
			}
			data, rErr := os.ReadFile(srcPath)
			if rErr != nil {
				stderrBuf.WriteString(rErr.Error() + "\n")
				return stdoutBuf.String(), stderrBuf.String(), 1
			}
			if computeDirSizeBytes(workspaceDir)+int64(len(data)) > maxStorageBytes {
				stderrBuf.WriteString("workspace storage limit exceeded\n")
				return stdoutBuf.String(), stderrBuf.String(), 1
			}
			_ = os.MkdirAll(filepath.Dir(dstPath), 0o755)
			if wErr := os.WriteFile(dstPath, data, 0o644); wErr != nil {
				stderrBuf.WriteString(wErr.Error() + "\n")
				return stdoutBuf.String(), stderrBuf.String(), 1
			}
			if cmd == "mv" {
				_ = os.Remove(srcPath)
			}
		case "rm":
			for _, a := range args {
				if strings.HasPrefix(a, "-") {
					continue
				}
				target, err := resolveJailedWorkspacePath(workspaceDir, a)
				if err != nil || target == workspaceDir {
					stderrBuf.WriteString("cannot remove workspace root or invalid path\n")
					return stdoutBuf.String(), stderrBuf.String(), 1
				}
				_ = os.RemoveAll(target)
			}
		case "find":
			_ = filepath.Walk(workspaceDir, func(path string, info os.FileInfo, err error) error {
				if err == nil && info != nil {
					if rel, rErr := filepath.Rel(workspaceDir, path); rErr == nil {
						s := filepath.ToSlash(rel)
						if !strings.HasPrefix(s, ".pylibs") && !strings.HasPrefix(s, ".pip-cache") && !strings.HasPrefix(s, ".tmp") {
							stdoutBuf.WriteString("./" + s + "\n")
						}
					}
				}
				return nil
			})
		case "curl", "wget":
			var targetURL, outFile string
			method := http.MethodGet
			for i := 0; i < len(args); i++ {
				a := args[i]
				if (a == "-o" || a == "-O") && i+1 < len(args) {
					outFile = args[i+1]
					i++
					continue
				}
				if a == "-X" && i+1 < len(args) {
					method = args[i+1]
					i++
					continue
				}
				if strings.HasPrefix(a, "http://") || strings.HasPrefix(a, "https://") {
					targetURL = strings.Trim(a, `"'`)
				}
			}
			if targetURL == "" {
				stderrBuf.WriteString(cmd + ": missing http(s) URL\n")
				return stdoutBuf.String(), stderrBuf.String(), 1
			}
			status, _, data, fErr := sandboxSafeHTTPFetch(ctx, method, targetURL, nil, nil)
			if fErr != nil {
				stderrBuf.WriteString(cmd + ": " + fErr.Error() + "\n")
				return stdoutBuf.String(), stderrBuf.String(), 1
			}
			if outFile != "" {
				dst, pErr := resolveJailedWorkspacePath(workspaceDir, outFile)
				if pErr != nil {
					stderrBuf.WriteString(pErr.Error() + "\n")
					return stdoutBuf.String(), stderrBuf.String(), 1
				}
				if computeDirSizeBytes(workspaceDir)+int64(len(data)) > maxStorageBytes {
					stderrBuf.WriteString("workspace storage limit exceeded\n")
					return stdoutBuf.String(), stderrBuf.String(), 1
				}
				_ = os.WriteFile(dst, data, 0o644)
				fmt.Fprintf(&stdoutBuf, "Saved %d bytes (HTTP %d) to %s\n", len(data), status, outFile)
			} else {
				stdoutBuf.Write(data)
				if len(data) > 0 && data[len(data)-1] != '\n' {
					stdoutBuf.WriteByte('\n')
				}
			}
		case "pip", "pip3":
			if len(args) < 2 || args[0] != "install" {
				stderrBuf.WriteString("pip: only 'pip install <package...>' is supported in workspace sandbox\n")
				return stdoutBuf.String(), stderrBuf.String(), 1
			}
			pyBin := findSystemPython()
			if pyBin == "" {
				stderrBuf.WriteString("pip: python3 is not installed on this server\n")
				return stdoutBuf.String(), stderrBuf.String(), 127
			}
			pkgs := make([]string, 0, len(args)-1)
			for _, a := range args[1:] {
				if strings.HasPrefix(a, "-") {
					continue
				}
				// Allow safe PyPI package specs only (no local filesystem paths or VCS URLs)
				if strings.Contains(a, "/") || strings.Contains(a, "\\") || strings.HasPrefix(a, ".") {
					stderrBuf.WriteString("pip: only PyPI package names are allowed (blocked path/URL: " + a + ")\n")
					return stdoutBuf.String(), stderrBuf.String(), 1
				}
				pkgs = append(pkgs, a)
			}
			if len(pkgs) == 0 {
				continue
			}
			absWS, _ := filepath.Abs(workspaceDir)
			pyLibs := filepath.Join(absWS, ".pylibs")
			_ = os.MkdirAll(pyLibs, 0o755)
			pipArgs := append([]string{"-m", "pip", "install", "--no-input", "--disable-pip-version-check", "--target", pyLibs}, pkgs...)
			c := exec.CommandContext(ctx, pyBin, pipArgs...)
			c.Dir = absWS
			c.Env = buildScrubbedSandboxEnv(workspaceDir, env, map[string]string{"PYTHONPATH": pyLibs})
			var pOut, pErr bytes.Buffer
			c.Stdout = &limitedWriter{w: &pOut, limit: maxSandboxOutputBytes}
			c.Stderr = &limitedWriter{w: &pErr, limit: maxSandboxOutputBytes}
			if rErr := c.Run(); rErr != nil {
				stdoutBuf.Write(pOut.Bytes())
				stderrBuf.Write(pErr.Bytes())
				if pErr.Len() == 0 {
					stderrBuf.WriteString(rErr.Error() + "\n")
				}
				return stdoutBuf.String(), stderrBuf.String(), 1
			}
			stdoutBuf.Write(pOut.Bytes())
		case "python", "python3":
			if len(args) == 0 {
				continue
			}
			var pyCode string
			if args[0] == "-c" && len(args) > 1 {
				pyCode = strings.Trim(strings.Join(args[1:], " "), `"'`)
			} else {
				target, pErr := resolveJailedWorkspacePath(workspaceDir, args[0])
				if pErr != nil {
					stderrBuf.WriteString(pErr.Error() + "\n")
					return stdoutBuf.String(), stderrBuf.String(), 1
				}
				b, rErr := os.ReadFile(target)
				if rErr != nil {
					stderrBuf.WriteString(rErr.Error() + "\n")
					return stdoutBuf.String(), stderrBuf.String(), 1
				}
				pyCode = string(b)
			}
			o, e, rc, _ := runIsolatedPython(ctx, pyCode, workspaceDir, maxStorageBytes, setting, env)
			stdoutBuf.WriteString(o)
			stderrBuf.WriteString(e)
			if rc != 0 {
				return stdoutBuf.String(), stderrBuf.String(), rc
			}
		case "php":
			if len(args) == 0 {
				continue
			}
			target, pErr := resolveJailedWorkspacePath(workspaceDir, args[0])
			if pErr != nil {
				stderrBuf.WriteString(pErr.Error() + "\n")
				return stdoutBuf.String(), stderrBuf.String(), 1
			}
			b, rErr := os.ReadFile(target)
			if rErr != nil {
				stderrBuf.WriteString(rErr.Error() + "\n")
				return stdoutBuf.String(), stderrBuf.String(), 1
			}
			o, e, rc, _ := runIsolatedPHP(ctx, string(b), workspaceDir, setting, env)
			stdoutBuf.WriteString(o)
			stderrBuf.WriteString(e)
			if rc != 0 {
				return stdoutBuf.String(), stderrBuf.String(), rc
			}
		default:
			fmt.Fprintf(&stderrBuf, "sandbox shell: command %q is not available (supported: ls, cat, head, tail, grep, wc, echo, pwd, env, mkdir, touch, cp, mv, rm, find, curl, wget, pip install, python3, php)\n", cmd)
			return stdoutBuf.String(), stderrBuf.String(), 127
		}
	}
	return stdoutBuf.String(), stderrBuf.String(), 0
}

// sandboxBwrapCommand explicitly enters an operator-installed AppArmor userns
// profile on Ubuntu hosts whose implicit executable attachment does not cross
// the container mount namespace. Invalid/missing profiles fail closed.
func sandboxBwrapCommand(ctx context.Context, binary string, args ...string) *exec.Cmd {
	profile := strings.TrimSpace(os.Getenv("PLAYGROUND_SANDBOX_APPARMOR_PROFILE"))
	if profile == "" {
		return exec.CommandContext(ctx, binary, args...)
	}
	valid := len(profile) <= 128
	for _, ch := range profile {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_' || ch == '.') {
			valid = false
		}
	}
	if runtime.GOOS != "linux" || !valid {
		return exec.CommandContext(ctx, "/invalid-sandbox-apparmor-profile")
	}
	command := []string{"-c", `printf 'exec %s' "$1" > /proc/self/attr/exec || exit 125; shift; exec "$@"`, "sandbox-apparmor", profile, binary}
	return exec.CommandContext(ctx, "/bin/sh", append(command, args...)...)
}
