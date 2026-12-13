package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/console_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupConsoleContent(t *testing.T) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	require.NoError(t, db.AutoMigrate(&model.Option{}, &model.Log{}, &model.SubscriptionPlan{}, &model.ByogSetting{}))
	require.NoError(t, db.Create(&model.ByogSetting{Id: 1}).Error)
	withOptionMap(t, map[string]string{})
	oldDB, oldLog, oldRedis := model.DB, model.LOG_DB, common.RedisEnabled
	model.DB, model.LOG_DB, common.RedisEnabled = db, db, false
	general := operation_setting.GetGeneralSetting()
	oldCurrencies := general.DisplayCurrencies
	general.DisplayCurrencies = nil
	console := console_setting.GetConsoleSetting()
	oldConsole := *console
	t.Cleanup(func() {
		model.DB, model.LOG_DB, common.RedisEnabled = oldDB, oldLog, oldRedis
		general.DisplayCurrencies = oldCurrencies
		*console = oldConsole
	})
}

func TestConsoleContentModelTagDescriptionsSurviveBulkSave(t *testing.T) {
	setupConsoleContent(t)
	config := `{"builtin_descriptions_i18n":{":nitro":{"tr":"Hızlı yanıt"}},"custom_tags":[{"tag":":fast","descriptions_i18n":{"fr":"Rapide"}}]}`
	body, err := common.Marshal(gin.H{"options": gin.H{
		"console_setting.model_tags_box_enabled": true,
		"console_setting.model_tags_config":      config,
	}})
	require.NoError(t, err)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPut, "/api/option/bulk", bytes.NewReader(body))
	UpdateOptionsBulk(c)
	require.JSONEq(t, `{"success":true,"message":""}`, w.Body.String())
	var row model.Option
	require.NoError(t, model.DB.First(&row, &model.Option{Key: "console_setting.model_tags_config"}).Error)
	assert.JSONEq(t, config, row.Value)
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/status?lang=ja", nil)
	GetStatus(c)
	var response struct {
		Data map[string]any `json:"data"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &response))
	assert.Equal(t, true, response.Data["model_tags_box_enabled"])
	assert.Equal(t, config, response.Data["model_tags_config"])
}
