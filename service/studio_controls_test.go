package service

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudioControlsOmitDisabledOptionsAndPreserveConfiguredJSON(t *testing.T) {
	settings := operation_setting.GetPlaygroundSetting()
	previous := settings.ImageModels
	t.Cleanup(func() { settings.ImageModels = previous })
	settings.ImageModels = []operation_setting.MediaModel{{Model: "fixture", CustomControls: []operation_setting.StudioCustomControl{
		{ID: "fps", Name: "fps", Target: "body", Options: []operation_setting.StudioCustomOption{{Label: "24", Value: 24}}},
		{ID: "feature", Name: "X-Feature", Target: "header", Options: []operation_setting.StudioCustomOption{{Label: "On", Value: map[string]interface{}{"enabled": true}}}},
	}}}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	require.NoError(t, PrepareStudioControls(c, "image", "fixture", map[string]interface{}{"studio_controls": map[string]interface{}{"fps": float64(0), "feature": float64(0)}}))
	req := httptest.NewRequest("POST", "https://provider.example/images", strings.NewReader(`{"model":"fixture","size":"1024x1024","quality":"auto","aspect_ratio":"1:1","metadata":{"studio_controls":{"fps":0}},"parameters":{"quality":"auto"}}`))
	req.Header.Set("Content-Type", "application/json")
	require.NoError(t, ApplyStudioControls(c, req))
	data, err := io.ReadAll(req.Body)
	require.NoError(t, err)
	var fields map[string]interface{}
	require.NoError(t, common.Unmarshal(data, &fields))
	assert.Equal(t, float64(24), fields["fps"])
	assert.Equal(t, `{"enabled":true}`, req.Header.Get("X-Feature"))
	for _, field := range []string{"size", "quality", "aspect_ratio", "metadata"} {
		assert.NotContains(t, fields, field)
	}
	assert.Empty(t, fields["parameters"])
	assert.Equal(t, int64(len(data)), req.ContentLength)
	for _, selection := range []map[string]interface{}{{"fps": 10}, {"invented": 0}} {
		assert.Error(t, PrepareStudioControls(c, "image", "fixture", map[string]interface{}{"studio_controls": selection}))
	}
}

func TestStudioCustomJSONCannotBypassBillingValidation(t *testing.T) {
	settings := operation_setting.GetPlaygroundSetting()
	previous := settings.ImageModels
	t.Cleanup(func() { settings.ImageModels = previous })
	settings.ImageModels = []operation_setting.MediaModel{{Model: "fixture", CustomControls: []operation_setting.StudioCustomControl{
		{ID: "option", Name: "options", Target: "body", Options: []operation_setting.StudioCustomOption{{Label: "Invalid", Value: map[string]interface{}{"nested": map[string]interface{}{"n": 10000000}}}}},
	}}}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	assert.ErrorContains(t, PrepareStudioControls(c, "image", "fixture", map[string]interface{}{"studio_controls": map[string]interface{}{"option": 0}}), "billing field")
}
