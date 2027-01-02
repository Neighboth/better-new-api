package service

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
)

// These are real OS runtimes, not emulation. This function is never an API-side
// fallback: its only production caller is the isolated worker entry point.
func runSandboxNative(ctx context.Context, req SandboxExecRequest) (string, string, int) {
	if os.Getenv("PLAYGROUND_ISOLATED_WORKER") != "1" {
		return "", "OS isolation is required", 126
	}
	var binary, script string
	var args []string
	code := req.Code
	switch strings.ToLower(strings.TrimSpace(req.Language)) {
	case "", "js", "javascript", "node", "nodejs":
		binary, script = "node", ".sandbox_run.cjs"
		args = []string{"--use-env-proxy"}
		code = "const fs = require('node:fs');\n(async () => {\n" + code + "\n})().catch(e => { console.error(e); process.exitCode = 1; });\n"
	case "ts", "typescript":
		binary, script = "node", ".sandbox_run.ts"
		args = []string{"--use-env-proxy", "--experimental-strip-types"}
	case "py", "python", "python3":
		binary, script = "python3", ".sandbox_run.py"
		args = []string{"-B"}
	case "php":
		binary, script = "php", ".sandbox_run.php"
		if !strings.Contains(code, "<?") {
			code = "<?php\n" + code
		}
		args = []string{"-d", "display_errors=1"}
	case "rb", "ruby":
		binary, script = "ruby", ".sandbox_run.rb"
	case "lua":
		binary, script = "lua", ".sandbox_run.lua"
		code = "local ENV = setmetatable({}, {__index = function(_, key) return os.getenv(key) end})\n" + code
	case "go", "golang":
		binary, script = "go", ".sandbox_run.go"
		if !strings.Contains(code, "package ") {
			code = "package main\nimport \"fmt\"\nfunc main() {\n" + code + "\n}\n"
		}
		// Go ignores dot-prefixed files even when explicitly passed to go run.
		script, args = "sandbox_main.go", []string{"run"}
	case "sh", "bash", "shell":
		binary, args = "/bin/sh", []string{"-c", code}
	default:
		return "", "unsupported sandbox language", 1
	}
	path, err := exec.LookPath(binary)
	if err != nil {
		return "", binary + " runtime is not installed in the isolated runtime image", 127
	}
	if script != "" {
		entry, err := createSandboxNativeEntry(req.WorkspaceDir, script, code)
		if err != nil {
			return "", "could not create sandbox entry point", 1
		}
		defer os.Remove(entry)
		args = append(args, entry)
	}
	env := buildScrubbedSandboxEnv(req.WorkspaceDir, req.Env, map[string]string{
		"PATH":               filepath.Join(req.WorkspaceDir, ".pylibs", "bin") + ":" + filepath.Join(req.WorkspaceDir, "node_modules", ".bin") + ":" + filepath.Join(req.WorkspaceDir, ".webtools") + ":/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin",
		"PYTHONPATH":         filepath.Join(req.WorkspaceDir, ".pylibs") + ":" + filepath.Join(req.WorkspaceDir, ".webtools"),
		"PIP_TARGET":         filepath.Join(req.WorkspaceDir, ".pylibs"),
		"PYTHONUSERBASE":     filepath.Join(req.WorkspaceDir, ".pythonuser"),
		"npm_config_cache":   filepath.Join(req.WorkspaceDir, ".npm-cache"),
		"GOCACHE":            filepath.Join(req.WorkspaceDir, ".go-cache"),
		"GOMODCACHE":         filepath.Join(req.WorkspaceDir, ".go-mod"),
		"GOPATH":             filepath.Join(req.WorkspaceDir, ".go"),
		"GOMAXPROCS":         strconv.Itoa(runtime.NumCPU()),
		"NODE_USE_ENV_PROXY": "1",
	})
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir, cmd.Env = req.WorkspaceDir, env
	cmd.WaitDelay = time.Second
	out, stderr := &boundedSandboxBuffer{limit: maxSandboxOutputBytes}, &boundedSandboxBuffer{limit: maxSandboxOutputBytes}
	cmd.Stdout, cmd.Stderr = out, stderr
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return out.String(), "execution timed out", 124
	}
	if runErr != nil {
		var exit *exec.ExitError
		if errors.As(runErr, &exit) {
			return out.String(), stderr.String(), exit.ExitCode()
		}
		return out.String(), "isolated runtime could not start", 1
	}
	return out.String(), stderr.String(), 0
}

func createSandboxNativeEntry(workspace, script, code string) (string, error) {
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return "", err
	}
	defer root.Close()
	// Go ignores dot-prefixed source files. A unique, exclusive entry also
	// preserves guest files with names used by older worker releases.
	name := "sandbox-entry-" + common.GetUUID() + filepath.Ext(script)
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err == nil {
		_, err = f.WriteString(code)
		err = errors.Join(err, f.Close())
	}
	if err != nil {
		_ = root.Remove(name)
	}
	return filepath.Join(workspace, name), err
}
