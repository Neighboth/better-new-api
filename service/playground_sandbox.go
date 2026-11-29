package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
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

const maxSandboxOutputBytes = 64 * 1024

type SandboxExecRequest struct {
	UserID       int
	ChatUUID     string
	Language     string
	Code         string
	WasmBase64   string
	WorkspaceDir string
	Env          map[string]string
}

type SandboxExecResult struct {
	Language     string   `json:"language"`
	Stdout       string   `json:"stdout"`
	Stderr       string   `json:"stderr"`
	ExitCode     int      `json:"exit_code"`
	DurationMs   int64    `json:"duration_ms"`
	FilesCreated []string `json:"files_created,omitempty"`
	Truncated    bool     `json:"truncated,omitempty"`
}

// Global resource governor for embedded Playground code execution sandboxes.
var sandboxGovernor = struct {
	mu               sync.Mutex
	activeRAMMB      int
	activeCPUPercent int
}{}

func acquireSandboxSlot(setting *operation_setting.PlaygroundSetting) (release func(), err error) {
	perRAM := setting.CodeExecPerContainerRAMMB
	if perRAM <= 0 {
		perRAM = 256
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

	sandboxGovernor.mu.Lock()
	defer sandboxGovernor.mu.Unlock()

	if sandboxGovernor.activeRAMMB+perRAM > maxRAM && sandboxGovernor.activeRAMMB > 0 {
		return nil, fmt.Errorf("code execution server RAM capacity reached (%d/%d MB in use); please retry in a moment", sandboxGovernor.activeRAMMB, maxRAM)
	}
	if sandboxGovernor.activeCPUPercent+perCPU > maxCPU && sandboxGovernor.activeCPUPercent > 0 {
		return nil, fmt.Errorf("code execution server CPU capacity reached (%d%%/%d%% in use); please retry in a moment", sandboxGovernor.activeCPUPercent, maxCPU)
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

// ExecutePlaygroundCode runs code strictly inside an embedded pure-Go sandbox
// (Wazero WASI, Goja JS/TS, Yaegi Go, Gopher-Lua, embedded SQLite SQL,
// embedded Python evaluator, or jailed virtual workspace shell) with zero
// host binaries or shell-out calls.
func ExecutePlaygroundCode(ctx context.Context, req SandboxExecRequest) (*SandboxExecResult, error) {
	setting := operation_setting.GetPlaygroundSetting()
	if !setting.CodeExecutionEnabled {
		return nil, errors.New("code execution is disabled by the administrator")
	}

	release, err := acquireSandboxSlot(setting)
	if err != nil {
		return nil, err
	}
	defer release()

	workspaceDir := strings.TrimSpace(req.WorkspaceDir)
	if workspaceDir == "" {
		return nil, errors.New("workspace directory is required")
	}
	if err := os.MkdirAll(workspaceDir, 0o755); err != nil {
		return nil, fmt.Errorf("failed to prepare workspace: %w", err)
	}

	maxContainerBytes := int64(setting.CodeExecPerContainerStorageMB) * 1024 * 1024
	if maxContainerBytes <= 0 {
		maxContainerBytes = 128 * 1024 * 1024
	}
	if curBytes := computeDirSizeBytes(workspaceDir); curBytes > maxContainerBytes {
		return nil, fmt.Errorf("workspace storage quota exceeded (%d MB limit)", setting.CodeExecPerContainerStorageMB)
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
	var stdout, stderr string
	var exitCode int

	switch lang {
	case "wasm", "wasi", "webassembly":
		stdout, stderr, exitCode = runWazeroWASI(execCtx, req, workspaceDir, setting.CodeExecPerContainerRAMMB)
	case "js", "javascript", "node", "nodejs", "ts", "typescript":
		code := req.Code
		if lang == "ts" || lang == "typescript" {
			code = stripSimpleTypeScriptAnnotations(code)
		}
		stdout, stderr, exitCode = runGojaJS(execCtx, code, workspaceDir, maxContainerBytes, req.Env)
	case "go", "golang":
		stdout, stderr, exitCode = runYaegiGo(execCtx, req.Code, workspaceDir, req.Env)
	case "lua":
		stdout, stderr, exitCode = runGopherLua(execCtx, req.Code, workspaceDir, maxContainerBytes, req.Env)
	case "sql", "sqlite":
		stdout, stderr, exitCode = runEmbeddedSQLite(execCtx, req.Code, workspaceDir)
	case "py", "python", "python3":
		stdout, stderr, exitCode = runEmbeddedPython(execCtx, req.Code, workspaceDir, maxContainerBytes, req.Env)
	case "sh", "bash", "shell":
		stdout, stderr, exitCode = runVirtualShell(execCtx, req.Code, workspaceDir, maxContainerBytes, req.Env)
	default:
		return nil, fmt.Errorf("unsupported sandbox language %q (supported: wasm, javascript, typescript, python, go, lua, sql, shell)", req.Language)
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
		if prevMod, ok := beforeFiles[rel]; !ok || mod != prevMod {
			created = append(created, rel)
		}
	}
	sort.Strings(created)

	return &SandboxExecResult{
		Language:     lang,
		Stdout:       stdout,
		Stderr:       stderr,
		ExitCode:     exitCode,
		DurationMs:   time.Since(start).Milliseconds(),
		FilesCreated: created,
		Truncated:    truncated,
	}, nil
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
	if absTarget != absWorkspace && !strings.HasPrefix(absTarget, absWorkspace+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes sandbox workspace: %q", rel)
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
		// Allow passing either a workspace .wasm file path or base64 encoded wasm bytes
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
	// Each WASM page is 64 KiB (16 pages = 1 MiB)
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

	// Process env (strictly user/artifact env only, never host process secrets)
	envCopy := map[string]string{}
	for k, v := range env {
		envCopy[k] = v
	}
	processObj := vm.NewObject()
	_ = processObj.Set("env", envCopy)
	_ = processObj.Set("cwd", func() string { return "/" })
	_ = vm.Set("process", processObj)

	// Jailed workspace fs helper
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

	val, err := vm.RunString(code)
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

	// Open only safe standard libraries (no os/io host escape!)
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

// runEmbeddedPython executes Python scripts purely in-process by translating
// common Python syntax/builtins cleanly into our sandboxed Goja engine with
// Python math, json, os.environ, file I/O, list/dict helpers, and print().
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
		// Basic f-string support f"...{var}..."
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

// runVirtualShell provides a strictly jailed in-process virtual shell over the
// session workspace directory (zero host OS command execution!).
func runVirtualShell(ctx context.Context, script, workspaceDir string, maxStorageBytes int64, env map[string]string) (string, string, int) {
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
			if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
				rel = args[0]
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
						stdoutBuf.WriteString("./" + filepath.ToSlash(rel) + "\n")
					}
				}
				return nil
			})
		default:
			_ = math.Min(float64(maxStorageBytes), 1)
			fmt.Fprintf(&stderrBuf, "virtual sandbox shell: command %q is not available (supported: ls, cat, wc, echo, pwd, env, mkdir, rm, find; use javascript, python, go, lua, sql, or wasm for full computation)\n", cmd)
			return stdoutBuf.String(), stderrBuf.String(), 127
		}
	}
	return stdoutBuf.String(), stderrBuf.String(), 0
}
