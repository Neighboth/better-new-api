package controller

import (
	"testing"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
)

func TestSandboxBandwidthSettingsRejectInvalidSingleAndBulkUpdates(t *testing.T) {
	setting := operation_setting.GetPlaygroundSetting()
	saved := *setting
	t.Cleanup(func() { *setting = saved })
	setting.CodeExecUploadBandwidthValue, setting.CodeExecUploadBandwidthUnit = 1024, "KiB/s"
	setting.CodeExecDownloadBandwidthValue, setting.CodeExecDownloadBandwidthUnit = 1024, "KiB/s"
	for _, updates := range []map[string]string{
		{"playground_setting.code_exec_upload_bandwidth_value": "0"},
		{"playground_setting.code_exec_download_bandwidth_value": "1.5"},
		{"playground_setting.code_exec_upload_bandwidth_unit": "Mbps"},
		{"playground_setting.code_exec_download_bandwidth_value": "1025", "playground_setting.code_exec_download_bandwidth_unit": "MiB/s"},
	} {
		assert.Error(t, validatePlaygroundSandboxLimits(updates))
	}
	assert.NoError(t, validatePlaygroundSandboxLimits(map[string]string{
		"playground_setting.code_exec_upload_bandwidth_value":   "2",
		"playground_setting.code_exec_upload_bandwidth_unit":    "MiB/s",
		"playground_setting.code_exec_download_bandwidth_value": "512",
		"playground_setting.code_exec_download_bandwidth_unit":  "KiB/s",
	}))
}
