package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudioReferenceSettingsRejectInvalidLimitsBeforeSaving(t *testing.T) {
	for _, limits := range []string{
		`{"image_max_mib":-1}`, `{"audio_max_mib":257}`, `{"video_max_mib":1.5}`,
		`{"format_max_mib":{"png":999}}`, `{"format_max_mib":{"html":1}}`,
		`{"allowed_formats":["html"]}`, `{"allowed_formats":["png","exe"]}`,
	} {
		t.Run(limits, func(t *testing.T) {
			body, err := common.Marshal(map[string]interface{}{"options": map[string]string{
				"playground_setting.video_models": `[{"model":"fixture","reference_file_limits":` + limits + `}]`,
			}})
			require.NoError(t, err)
			response := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(response)
			c.Request = httptest.NewRequest(http.MethodPut, "/api/option/bulk", strings.NewReader(string(body)))
			UpdateOptionsBulk(c)
			var result struct {
				Success bool   `json:"success"`
				Message string `json:"message"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &result))
			assert.False(t, result.Success)
			assert.NotEmpty(t, result.Message)
			assert.Error(t, model.UpdateOption("playground_setting.image_models", `[{"model":"fixture","reference_file_limits":`+limits+`}]`))
		})
	}
}
