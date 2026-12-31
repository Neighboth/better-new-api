package controller

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPlaygroundVideoWithoutOptimizationDoesNotRequireOptimizer(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	settings := operation_setting.GetPlaygroundSetting()
	previousOptimizer := settings.PromptOptimizerModel
	settings.PromptOptimizerModel = ""
	t.Cleanup(func() { settings.PromptOptimizerModel = previousOptimizer })
	user := model.User{Username: "plain-video", Role: common.RoleCommonUser, Group: "default"}
	require.NoError(t, db.Create(&user).Error)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/playground/video", strings.NewReader(`{"model":"test-video","prompt":"A lake","quality":"720p"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("id", user.Id)
	setStudioSessionFixture(c, user.Id)
	c.Set("group", "default")
	PlaygroundVideo(c)
	assert.NotContains(t, w.Body.String(), "Prompt optimizer is not configured")
}
