package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOnlineSearchEngineSavedAndInvalidBulkRejected(t *testing.T) {
	db := useFrontendOptionMigrationDB(t)
	settings := operation_setting.GetOnlineSearchSetting()
	old, options := *settings, common.OptionMap
	common.OptionMap = make(map[string]string)
	t.Cleanup(func() { *settings = old; common.OptionMap = options })
	const key = "online_search_setting.engine"
	require.NoError(t, UpdateOptionsBulk(map[string]string{key: "wikipedia", "online_search_setting.searxng_url": ""}))
	assert.Equal(t, "wikipedia", requireOptionValue(t, db, key))
	assert.True(t, settings.Configured())
	require.Error(t, UpdateOptionsBulk(map[string]string{key: "unknown", "online_search_setting.searxng_url": "https://unwanted.example"}))
	assert.Empty(t, requireOptionValue(t, db, "online_search_setting.searxng_url"))
	assert.Equal(t, "wikipedia", settings.Engine)
	require.NoError(t, UpdateOption(key, "disabled"))
	assert.False(t, settings.Configured())
}
