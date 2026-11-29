package service

import (
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLiveSupportToolsIsolationAndBudget(t *testing.T) {
	assert.Equal(t, 30, liveSupportMaxToolCallsPerMessage)

	guestTools := GetLiveSupportTools(&model.Ticket{Id: 1, UserId: 0})
	guestNames := map[string]bool{}
	for _, td := range guestTools {
		guestNames[td.Function.Name] = true
	}
	assert.True(t, guestNames["get_current_time"])
	assert.True(t, guestNames["get_models_and_pricing"])
	assert.True(t, guestNames["get_platform_status"])
	assert.False(t, guestNames["get_user_profile"], "guest tickets must not receive user profile tool")
	assert.False(t, guestNames["get_user_usage_logs"], "guest tickets must not receive user usage logs tool")

	userTools := GetLiveSupportTools(&model.Ticket{Id: 2, UserId: 42})
	userNames := map[string]bool{}
	for _, td := range userTools {
		userNames[td.Function.Name] = true
	}
	for _, required := range []string{
		"get_current_time",
		"get_models_and_pricing",
		"get_platform_status",
		"get_user_profile",
		"get_user_usage_logs",
		"get_user_tokens",
		"get_user_fine_tuning_jobs",
		"get_user_tickets",
		"get_user_topups_and_redemptions",
	} {
		assert.True(t, userNames[required], "missing authenticated live support tool: %s", required)
	}

	// Executing a user-scoped tool on a guest ticket must never leak data
	res := ExecuteLiveSupportTool(&model.Ticket{Id: 1, UserId: 0}, "get_user_profile", "{}")
	assert.Contains(t, res, "Guest session")

	// Live activity labels
	assert.Equal(t, "Searching the web...", LiveSupportToolActivityLabel("web_search"))
	assert.Equal(t, "Querying usage logs...", LiveSupportToolActivityLabel("get_user_usage_logs"))
	assert.Equal(t, "Checking account details...", LiveSupportToolActivityLabel("get_user_profile"))
}

func TestLiveSupportHubActivityLifecycle(t *testing.T) {
	hub := NewTicketHub()
	require.False(t, hub.IsTicketTyping(999))
	require.Equal(t, "", hub.GetTicketActivity(999))

	hub.SetTicketActivity(999, "Searching the web...")
	assert.True(t, hub.IsTicketTyping(999))
	assert.Equal(t, "Searching the web...", hub.GetTicketActivity(999))

	hub.SetTicketTyping(999, false)
	assert.False(t, hub.IsTicketTyping(999))
	assert.Equal(t, "", hub.GetTicketActivity(999))
}

func TestLiveSupportStudioCopyrightPromptRulePresent(t *testing.T) {
	pg := operation_setting.GetPlaygroundSetting()
	require.NotNil(t, pg)
	assert.Contains(t, pg.PromptOptimizerSystemPrompt, "COPYRIGHT")
	assert.Contains(t, pg.PromptOptimizerSystemPrompt, "original")
}
