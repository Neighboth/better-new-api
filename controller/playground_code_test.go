package controller

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExecutePlaygroundCodeUnavailableReturnsServiceUnavailable(t *testing.T) {
	// Detect runtime availability in a fresh process so the cached probe cannot
	// depend on other tests or disable isolation for subsequent tests.
	if os.Getenv("PLAYGROUND_CODE_UNAVAILABLE_TEST") != "1" {
		executable, err := os.Executable()
		require.NoError(t, err)
		cmd := exec.Command(executable, "-test.run=^TestExecutePlaygroundCodeUnavailableReturnsServiceUnavailable$")
		cmd.Env = append(os.Environ(), "PATH=", "PLAYGROUND_CODE_UNAVAILABLE_TEST=1")
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", output)
		return
	}
	t.Chdir(t.TempDir())
	setting := operation_setting.GetPlaygroundSetting()
	previousEnabled := setting.CodeExecutionEnabled
	setting.CodeExecutionEnabled = true
	t.Cleanup(func() { setting.CodeExecutionEnabled = previousEnabled })
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Set("id", 1)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/playground/execute-code", strings.NewReader(`{"language":"javascript","code":"console.log(42)"}`))
	c.Request.Header.Set("Content-Type", "application/json")

	ExecutePlaygroundCode(c)

	assert.Equal(t, http.StatusServiceUnavailable, response.Code)
	var payload struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
	assert.False(t, payload.Success)
	assert.Contains(t, payload.Message, "OS isolation is required")
}

func TestExecutePlaygroundCodeInvalidRequestReturnsBadRequest(t *testing.T) {
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Set("id", 1)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/playground/execute-code", strings.NewReader(`{"language":"javascript","code":42}`))
	c.Request.Header.Set("Content-Type", "application/json")

	ExecutePlaygroundCode(c)

	assert.Equal(t, http.StatusBadRequest, response.Code)
	var payload struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
	assert.False(t, payload.Success)
	assert.Equal(t, "invalid code execution request", payload.Message)
}
