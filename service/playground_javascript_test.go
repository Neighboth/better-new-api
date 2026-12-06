package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSandboxJavaScriptFetchPromiseContract(t *testing.T) {
	for _, tc := range []struct {
		name     string
		code     string
		response sandboxHTTPBrokerResponse
		stdout   string
	}{
		{
			name:     "top level await accepts a fetch then chain",
			code:     `await fetch("https://public.example/data").then((r) => console.log(r.status))`,
			response: sandboxHTTPBrokerResponse{Status: 200, Body: []byte(`{"answer":42}`)},
			stdout:   "200\n",
		},
		{
			name:     "response JSON supports promise chaining",
			code:     `fetch("https://public.example/data").then((r) => r.json().then((body) => console.log(body.answer)))`,
			response: sandboxHTTPBrokerResponse{Status: 200, Body: []byte(`{"answer":42}`)},
			stdout:   "42\n",
		},
		{
			name:     "HTTP error responses resolve instead of rejecting",
			code:     `fetch("https://public.example/data").then((r) => r.text().then((body) => console.log(r.ok, r.status, body)))`,
			response: sandboxHTTPBrokerResponse{Status: 404, Body: []byte("not found")},
			stdout:   "false 404 not found\n",
		},
		{
			name:     "broker failures reject and can be caught",
			code:     `fetch("https://public.example/data").catch(() => console.log("blocked"))`,
			response: sandboxHTTPBrokerResponse{Error: "blocked private host"},
			stdout:   "blocked\n",
		},
		{
			name:     "invalid response JSON rejects and can be caught",
			code:     `fetch("https://public.example/data").then((r) => r.json().catch(() => console.log("invalid JSON")))`,
			response: sandboxHTTPBrokerResponse{Status: 200, Body: []byte("not JSON")},
			stdout:   "invalid JSON\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requestReader, requestWriter, err := os.Pipe()
			require.NoError(t, err)
			responseReader, responseWriter, err := os.Pipe()
			require.NoError(t, err)
			previousRequest, previousResponse := playgroundBrokerRequestPipe, playgroundBrokerResponsePipe
			playgroundBrokerRequestPipe, playgroundBrokerResponsePipe = requestWriter, responseReader
			t.Cleanup(func() {
				playgroundBrokerRequestPipe, playgroundBrokerResponsePipe = previousRequest, previousResponse
				_ = requestReader.Close()
				_ = requestWriter.Close()
				_ = responseReader.Close()
				_ = responseWriter.Close()
			})
			t.Setenv("PLAYGROUND_ISOLATED_WORKER", "1")
			encoded, err := common.Marshal(tc.response)
			require.NoError(t, err)
			brokerDone := make(chan error, 1)
			var request sandboxHTTPBrokerRequest
			go func() {
				data, brokerErr := readSandboxBrokerFrame(requestReader)
				if brokerErr == nil {
					brokerErr = common.Unmarshal(data, &request)
				}
				if brokerErr == nil {
					brokerErr = writeSandboxBrokerFrame(responseWriter, encoded)
				}
				_ = responseWriter.Close()
				brokerDone <- brokerErr
			}()

			stdout, stderr, exit := runGojaJS(context.Background(), tc.code, t.TempDir(), 1024, nil)
			_ = requestWriter.Close()
			require.NoError(t, <-brokerDone)
			assert.Equal(t, "https://public.example/data", request.URL)
			assert.Equal(t, tc.stdout, stdout)
			assert.Empty(t, stderr)
			assert.Zero(t, exit)
		})
	}
}

func TestSandboxJavaScriptAsyncRejectionFailsExecution(t *testing.T) {
	for _, tc := range []struct{ name, code string }{
		{"top level await", `await Promise.reject(new Error("request failed"))`},
		{"unobserved rejection", `Promise.reject(new Error("request failed")); void 0`},
		{"async callback", `Promise.resolve().then(() => { throw new Error("request failed") }); void 0`},
		{"primitive rejection", `await Promise.reject("request failed")`},
		{"rejection formatter throws", `Promise.reject({ toString() { throw new Error("request failed") } }); void 0`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, exit := runGojaJS(context.Background(), tc.code, t.TempDir(), 1024, nil)
			assert.Equal(t, 1, exit)
			assert.Empty(t, stdout)
			assert.Contains(t, stderr, "request failed")
		})
	}
}

func TestSandboxJavaScriptCompletion(t *testing.T) {
	for _, tc := range []struct{ name, code, stdout string }{
		{"fulfilled result", `Promise.resolve(42)`, "42\n"},
		{"awaited continuation", `const answer = await Promise.resolve(42); console.log(answer)`, "42\n"},
		{"caught rejection", `const result = Promise.reject("failed"); Promise.resolve().then(() => result.catch(() => console.log("recovered"))); void 0`, "recovered\n"},
		{"missing fetch URL", `fetch().catch(() => console.log("missing URL"))`, "missing URL\n"},
		{"non promise result does not evaluate getters", `({ get answer() { throw new Error("must not export") } })`, "[object Object]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, exit := runGojaJS(context.Background(), tc.code, t.TempDir(), 1024, nil)
			assert.Zero(t, exit)
			assert.Empty(t, stderr)
			assert.Equal(t, tc.stdout, stdout)
		})
	}
}

func TestSandboxJavaScriptPendingPromiseDoesNotReportSuccess(t *testing.T) {
	stdout, stderr, exit := runGojaJS(context.Background(), `await new Promise(() => {})`, t.TempDir(), 1024, nil)
	assert.Equal(t, 1, exit)
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "pending")
}

func TestSandboxJavaScriptRuntimeFailureDoesNotRepeatSideEffects(t *testing.T) {
	workspace := t.TempDir()
	code := `fs.writeFileSync("runs.txt", String(fs.existsSync("runs.txt") ? Number(fs.readFileSync("runs.txt")) + 1 : 1)); throw new Error("await request failed");`
	_, stderr, exit := runGojaJS(context.Background(), code, workspace, 1024, nil)
	assert.Equal(t, 1, exit)
	assert.Contains(t, stderr, "await request failed")
	runs, err := os.ReadFile(filepath.Join(workspace, "runs.txt"))
	require.NoError(t, err)
	assert.Equal(t, "1", string(runs))
}
