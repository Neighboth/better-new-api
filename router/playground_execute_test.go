package router

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The worker re-execs this test binary. Match main's early dispatch before
// opening any test database or creating a dashboard session.
func TestMain(m *testing.M) {
	if service.RunPlaygroundSandboxWorker() {
		return
	}
	os.Exit(m.Run())
}

func TestPlaygroundExecuteRoute(t *testing.T) {
	body, err := os.ReadFile("testdata/playground_execute.json")
	require.NoError(t, err)
	t.Chdir(t.TempDir())
	engine, _, _ := publicAuthRouter(t)
	common.RedisEnabled = false
	require.NoError(t, model.DB.AutoMigrate(&model.UserSession{}, &model.AuthFlow{}))
	user := model.User{Id: 41, Username: "sandbox-demo", Role: common.RoleCommonUser, Group: "default", Status: common.UserStatusEnabled, AuthVersion: 1}
	require.NoError(t, model.DB.Create(&user).Error)
	session, err := service.CreateLoginSession(user.Id, "password", "192.0.2.1", "test")
	require.NoError(t, err)
	settings := operation_setting.GetPlaygroundSetting()
	previous := *settings
	t.Cleanup(func() { *settings = previous })
	settings.CodeExecPerContainerStorageMB = 1
	post := func(payload []byte) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/playground/execute", bytes.NewReader(payload))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+session.AccessToken)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		return w
	}
	settings.CodeExecutionEnabled = false
	w := post(body)
	assert.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "sandbox_disabled")
	settings.CodeExecutionEnabled = true
	w = post([]byte(`{"language":"javascript","code":42}`))
	assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "sandbox_invalid_request")
	// A read-only or obstructed mount is not a client payload error.
	require.NoError(t, os.WriteFile("uploads", nil, 0o600))
	w = post(body)
	assert.Equal(t, http.StatusServiceUnavailable, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "sandbox_workspace_unavailable")
	assert.NotContains(t, w.Body.String(), "playground_workspaces")
	require.NoError(t, os.Remove("uploads"))
	dir := filepath.Join("uploads", "playground_workspaces", "41", "sandbox-demo")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	file := filepath.Join(dir, "input.txt")
	require.NoError(t, os.WriteFile(file, make([]byte, (1<<20)+1), 0o600))
	w = post(body)
	assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "sandbox_workspace_full")
	require.NoError(t, os.Remove(file))
	w = post(body)
	// CI containers may have bwrap installed but disallow namespaces. Require
	// the successful worker round trip explicitly on the integration runner.
	if w.Code == http.StatusServiceUnavailable && os.Getenv("REQUIRE_SANDBOX_WORKER") != "1" {
		require.Equal(t, http.StatusServiceUnavailable, w.Code, w.Body.String())
		assert.Contains(t, w.Body.String(), "sandbox_unavailable")
		assert.NotContains(t, w.Body.String(), "stdout")
		t.Log("isolation unavailable: verified fail-closed response only")
		return
	}
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var result struct {
		Success bool                      `json:"success"`
		Data    service.SandboxExecResult `json:"data"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &result))
	require.True(t, result.Success)
	assert.Equal(t, "bwrap", result.Data.RuntimeTier)
	assert.Equal(t, 0, result.Data.ExitCode, result.Data.Stderr)
	assert.Equal(t, "42", string(bytes.TrimSpace([]byte(result.Data.Stdout))))
}
