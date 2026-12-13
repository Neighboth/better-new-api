package controller

import (
	"bytes"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service/discordbot"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDiscordOptionPrerequisites(t *testing.T) {
	setupRound10TestDB(t)
	prevLog, prevRedis := model.LOG_DB, common.RedisEnabled
	model.LOG_DB, common.RedisEnabled = model.DB, false
	t.Cleanup(func() { model.LOG_DB, common.RedisEnabled = prevLog, prevRedis })
	require.NoError(t, model.DB.AutoMigrate(&model.Option{}, &model.Log{}))
	require.NoError(t, model.DB.Create(&model.User{Id: 1, Username: "fixture-admin"}).Error)
	prev := *system_setting.GetDiscordSettings()
	t.Cleanup(func() { *system_setting.GetDiscordSettings() = prev; discordbot.SyncSettingsFromOptions() })
	withOptionMap(t, map[string]string{"discord_bot.token": "fixture-bot", "discord_bot.bot_token": "fixture-legacy"})
	require.NoError(t, model.DB.Create(&model.Option{Key: "discord_bot.token", Value: "fixture-bot"}).Error)
	request := func(handler gin.HandlerFunc, body string, success bool) string {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("PUT", "/api/option/", bytes.NewBufferString(body))
		c.Set("role", common.RoleRootUser)
		c.Set("id", 1)
		handler(c)
		var response struct {
			Success bool `json:"success"`
		}
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &response))
		assert.Equal(t, success, response.Success, body)
		return w.Body.String()
	}
	options := request(GetOptions, "", true)
	assert.NotContains(t, options, "fixture-")
	assert.Contains(t, options, `"key":"discord_bot.token_configured","value":"true"`)
	request(UpdateOption, `{"key":"discord_bot.enabled","value":true}`, false)
	request(UpdateOptionsBulk, `{"options":{"discord.enabled":false,"discord_bot.enabled":true,"discord_bot.prefix":"?"}}`, false)
	request(UpdateOptionsBulk, `{"options":{"discord.enabled":true,"discord.client_id":"id"}}`, false)
	assert.NotContains(t, common.OptionMap, "discord_bot.prefix")
	request(UpdateOptionsBulk, `{"options":{"discord.enabled":true,"discord.client_id":"id","discord.client_secret":"fixture-secret","discord_bot.enabled":true,"discord_bot.token":"fixture-new"}}`, true)
	assert.True(t, discordbot.SyncSettingsFromOptions().Enabled)
	discordbot.GlobalBot = &discordbot.Bot{}
	t.Cleanup(discordbot.StopBot)
	request(UpdateOption, `{"key":"discord.enabled","value":false}`, true)
	assert.Nil(t, discordbot.GlobalBot)
	assert.False(t, discordbot.SyncSettingsFromOptions().Enabled)
	var saved model.Option
	require.NoError(t, model.DB.First(&saved, model.Option{Key: "discord_bot.enabled"}).Error)
	assert.Equal(t, "false", saved.Value)
	assert.Equal(t, "false", common.OptionMap["discord_bot.enabled"])
	request(UpdateOption, `{"key":"discord.enabled","value":true}`, true)
	assert.False(t, discordbot.SyncSettingsFromOptions().Enabled)
	request(UpdateOptionsBulk, `{"options":{"discord_bot.enabled":true,"discord_bot.token":"  "}}`, false)
	request(UpdateOptionsBulk, `{"options":{"discord.enabled":false}}`, true)
	assert.False(t, system_setting.GetDiscordSettings().Enabled)
}
