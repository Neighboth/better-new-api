package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudioImageRouteRejectsUnsupportedRatiosAndAppliesRatioPromptLimit(t *testing.T) {
	setupStudioGenerationDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.User{}))
	oldRedis := common.RedisEnabled
	common.RedisEnabled = false
	t.Cleanup(func() { common.RedisEnabled = oldRedis })
	setting := operation_setting.GetPlaygroundSetting()
	original := setting.ImageModels
	t.Cleanup(func() { setting.ImageModels = original })
	setting.ImageModels = []operation_setting.MediaModel{{
		Model: "image-rule", Ratios: []string{"1:1", "9:16"}, DefaultRatio: "1:1", MaxPromptLength: 10,
		Constraints: []operation_setting.MediaModelConstraint{{Ratios: []string{"9:16"}, MaxPromptLength: 3}},
	}}
	for _, tc := range []struct{ name, body, message string }{
		{"unsupported ratio", `{"model":"image-rule","prompt":"ok","aspect_ratio":"4:3"}`, "aspect ratio"},
		{"ratio prompt limit", `{"model":"image-rule","prompt":"A😀B","aspect_ratio":"9:16"}`, "Prompt exceeds"},
		{"non-string ratio", `{"model":"image-rule","prompt":"ok","aspect_ratio":123}`, "aspect ratio"},
		{"legacy ratio prompt limit", `{"model":"image-rule","prompt":"A😀B","ratio":"9:16"}`, "Prompt exceeds"},
		{"conflicting aliases", `{"model":"image-rule","prompt":"ok","aspect_ratio":"1:1","ratio":"9:16"}`, "Conflicting"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(response)
			c.Request = httptest.NewRequest(http.MethodPost, "/pg/images/generations", bytes.NewBufferString(tc.body))
			PlaygroundImages(c)
			var body struct {
				Success bool   `json:"success"`
				Message string `json:"message"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &body))
			assert.False(t, body.Success)
			assert.Contains(t, body.Message, tc.message)
		})
	}
}
