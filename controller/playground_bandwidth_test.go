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

func TestSandboxBandwidthBulkSaveUpdatesRuntimeAndDatabase(t *testing.T) {
	setupRound10TestDB(t)
	withOptionMap(t, map[string]string{})
	prevLog, prevRedis := model.LOG_DB, common.RedisEnabled
	model.LOG_DB, common.RedisEnabled = model.DB, false
	t.Cleanup(func() { model.LOG_DB, common.RedisEnabled = prevLog, prevRedis })
	require.NoError(t, model.DB.AutoMigrate(&model.Option{}, &model.Log{}))
	setting := operation_setting.GetPlaygroundSetting()
	saved := *setting
	t.Cleanup(func() { *setting = saved })
	options := map[string]string{
		"playground_setting.code_exec_upload_bandwidth_value":   "8",
		"playground_setting.code_exec_upload_bandwidth_unit":    "Mbps",
		"playground_setting.code_exec_download_bandwidth_value": "17",
		"playground_setting.code_exec_download_bandwidth_unit":  "MB/s",
	}
	body, err := common.Marshal(map[string]any{"options": options})
	require.NoError(t, err)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPut, "/api/option/bulk", bytes.NewReader(body))
	UpdateOptionsBulk(c)
	require.Equal(t, http.StatusOK, w.Code)
	require.JSONEq(t, `{"success":true,"message":""}`, w.Body.String())
	var rows []model.Option
	require.NoError(t, model.DB.Find(&rows).Error)
	persisted := make(map[string]string)
	for _, row := range rows {
		persisted[row.Key] = row.Value
	}
	assert.Subset(t, persisted, options)
	up, down := setting.CodeExecBandwidthLimits()
	assert.EqualValues(t, 1_000_000, up)
	assert.EqualValues(t, 17_000_000, down)
}

func TestSandboxBandwidthSettingsRejectInvalidSingleAndBulkUpdates(t *testing.T) {
	setting := operation_setting.GetPlaygroundSetting()
	saved := *setting
	t.Cleanup(func() { *setting = saved })
	setting.CodeExecUploadBandwidthValue, setting.CodeExecUploadBandwidthUnit = 1024, "KiB/s"
	setting.CodeExecDownloadBandwidthValue, setting.CodeExecDownloadBandwidthUnit = 1024, "KiB/s"
	for _, updates := range []map[string]string{
		{"playground_setting.code_exec_upload_bandwidth_value": "0"},
		{"playground_setting.code_exec_download_bandwidth_value": "1.5"},
		{"playground_setting.code_exec_upload_bandwidth_unit": "Gbps"},
		{"playground_setting.code_exec_download_bandwidth_value": "1025", "playground_setting.code_exec_download_bandwidth_unit": "MiB/s"},
	} {
		assert.Error(t, validatePlaygroundSandboxLimits(updates))
	}
	assert.NoError(t, validatePlaygroundSandboxLimits(map[string]string{
		"playground_setting.code_exec_upload_bandwidth_value":   "2",
		"playground_setting.code_exec_upload_bandwidth_unit":    "Gbps",
		"playground_setting.code_exec_download_bandwidth_unit":  "Mbps",
		"playground_setting.code_exec_download_bandwidth_value": "512",
	}))
}
