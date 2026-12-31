package controller

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLogPayloadAccessRequiresOwnershipOrExplicitLogRead(t *testing.T) {
	const isolated = "ROUND6_PAYLOAD_AUTHZ_TEST"
	if os.Getenv(isolated) != "1" {
		binary, err := os.Executable()
		require.NoError(t, err)
		command := exec.Command(binary, "-test.run=^TestLogPayloadAccessRequiresOwnershipOrExplicitLogRead$", "-test.timeout=30s")
		command.Env = append(os.Environ(), isolated+"=1")
		output, err := command.CombinedOutput()
		require.NoError(t, err, "%s", output)
		return
	}
	t.Chdir(t.TempDir())
	db := setupManageUserTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.LogPayloadRecord{}))
	common.IsMasterNode = false
	require.NoError(t, authz.Init(db))
	require.NoError(t, db.Create(&model.Log{Id: 42, UserId: 42, RequestId: "owned-payload"}).Error)
	service.SaveRelayLogPayload("owned-payload", "fixture", []byte(`{"messages":[{"role":"user","content":"private turn"}]}`), nil, 200)
	for _, handler := range []gin.HandlerFunc{GetLogPayload, DownloadLogPayload} {
		for _, tc := range []struct {
			name             string
			id, role, status int
			permission       bool
		}{
			{"owner", 42, common.RoleCommonUser, 200, false},
			{"other user", 43, common.RoleCommonUser, 403, false},
			{"admin without permission", 44, common.RoleAdminUser, 403, false},
			{"admin with permission", 45, common.RoleAdminUser, 200, true},
			{"public", 0, common.RoleRootUser, 401, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if tc.permission {
					require.NoError(t, authz.SetUserPermissions(tc.id, authz.PermissionsMap{"log": {"read": true}}))
				}
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequest(http.MethodGet, "/api/log/42/payload", nil)
				c.Params = gin.Params{{Key: "id", Value: "42"}}
				c.Set("id", tc.id)
				c.Set("role", tc.role)
				handler(c)
				assert.Equal(t, tc.status, w.Code, w.Body.String())
				if tc.status != 200 {
					assert.NotContains(t, w.Body.String(), "private turn")
				}
			})
		}
	}
}

func TestLogPayloadMediaCannotBeReadThroughOtherLogOrPublicUploads(t *testing.T) {
	t.Chdir(t.TempDir())
	db := setupManageUserTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.LogPayloadRecord{}))
	require.NoError(t, db.Create(&model.Log{Id: 42, UserId: 42, RequestId: "whisper-log"}).Error)
	require.NoError(t, db.Create(&model.Log{Id: 43, UserId: 43, RequestId: "other-log"}).Error)
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	file, err := form.CreateFormFile("file", "meeting.wav")
	require.NoError(t, err)
	wav := append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), bytes.Repeat([]byte{0}, 32)...)
	_, err = file.Write(wav)
	require.NoError(t, err)
	require.NoError(t, form.Close())
	capture := service.CaptureRelayLogRequest("whisper-log", 42, form.FormDataContentType(), &body)
	service.SaveCapturedRelayLogPayload("whisper-log", "whisper-1", capture, nil, "", false, 200)
	payload, err := service.LoadRelayLogPayload("whisper-log")
	require.NoError(t, err)
	require.Len(t, payload.Media, 1)
	asset := payload.Media[0]
	engine := gin.New()
	engine.Use(func(c *gin.Context) { c.Set("id", 42); c.Set("role", common.RoleCommonUser) })
	engine.GET("/api/log/:id/payload/media/:asset_id", GetLogPayloadMedia)
	engine.GET("/uploads/*filepath", ServePublicUploads)
	for _, tc := range []struct {
		url  string
		code int
	}{
		{"/api/log/42/payload/media/" + asset.ID, 200},
		{"/api/log/42/payload/media/" + asset.ID + "?download=1", 200},
		{"/api/log/43/payload/media/" + asset.ID, 403},
		{"/api/log/42/payload/media/00000000000000000000000000000000", 404},
		{"/uploads/log_payloads/_media/private.bin", 404},
	} {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.url, nil))
		assert.Equal(t, tc.code, w.Code, tc.url)
		if tc.code == 200 {
			assert.Equal(t, wav, w.Body.Bytes())
			assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
			assert.Contains(t, w.Header().Get("Cache-Control"), "no-store")
		}
	}
}

func TestLogPayloadInspectorReturnsEveryRetainedCharacterAndCaptureNotices(t *testing.T) {
	t.Chdir(t.TempDir())
	db := setupManageUserTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.LogPayloadRecord{}))
	require.NoError(t, db.Create(&model.Log{Id: 42, UserId: 42, RequestId: "long-agentic"}).Error)
	content := strings.Repeat("retained history\n", 300) + "last retained character"
	body, err := common.Marshal(gin.H{"messages": []gin.H{{"role": "user", "content": content}}})
	require.NoError(t, err)
	capture := service.CaptureRelayLogRequest("long-agentic", 42, "application/json", bytes.NewReader(body))
	service.SaveCapturedRelayLogPayload("long-agentic", "fixture", capture, []byte(`{"output_text":"answer"}`), "application/json", true, 200)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/log/42/payload", nil)
	c.Params = gin.Params{{Key: "id", Value: "42"}}
	c.Set("id", 42)
	GetLogPayload(c)
	var result struct {
		Data struct {
			Messages  []service.LogPayloadMessage `json:"messages"`
			Notices   []string                    `json:"notices"`
			Truncated bool                        `json:"truncated"`
		} `json:"data"`
	}
	require.Equal(t, http.StatusOK, w.Code)
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &result))
	require.Len(t, result.Data.Messages, 1)
	assert.Equal(t, content, result.Data.Messages[0].Content)
	assert.Contains(t, result.Data.Notices, "response_size_limit")
	assert.False(t, result.Data.Truncated, "the inspector must not shorten retained history")
}
