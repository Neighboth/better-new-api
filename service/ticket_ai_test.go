package service

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestTicketAssistantPersistsModelForDirectAndToolReplies(t *testing.T) {
	for _, withTools := range []bool{false, true} {
		name := "direct"
		if withTools {
			name = "after_tool_call"
		}
		t.Run(name, func(t *testing.T) {
			db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
			require.NoError(t, err)
			originalDB := model.DB
			model.DB = db
			t.Cleanup(func() { model.DB = originalDB })
			require.NoError(t, db.AutoMigrate(&model.User{}, &model.Ticket{}, &model.TicketMessage{}, &model.Model{}))
			ticket := &model.Ticket{Title: "Assistant audit", UserId: 0, IsGuest: true}
			require.NoError(t, model.CreateTicket(ticket, "Help me", ""))
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				var request aiRequest
				if !assert.NoError(t, common.DecodeJson(r.Body, &request)) {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				assert.Equal(t, "/v1/chat/completions", r.URL.Path)
				assert.Equal(t, "ticket-audit-model", request.Model)
				w.Header().Set("Content-Type", "application/json")
				if withTools && calls == 1 {
					_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"","tool_calls":[{"id":"tool-1","type":"function","function":{"name":"get_platform_status","arguments":"{}"}}]}}]}`))
					return
				}
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"<think>Private</think>Helpful answer"}}]}`))
			}))
			t.Cleanup(server.Close)
			_, port, err := net.SplitHostPort(server.Listener.Addr().String())
			require.NoError(t, err)
			t.Setenv("PORT", port)

			invokeTicketAssistant(ticket.Id, operation_setting.TicketSetting{AiAssistantModel: "ticket-audit-model"})

			messages, err := model.GetTicketMessages(ticket.Id)
			require.NoError(t, err)
			require.Len(t, messages, 2)
			assert.Equal(t, "ticket-audit-model", messages[1].AIModel)
			assert.Equal(t, "Helpful answer", messages[1].Content)
			assert.True(t, messages[1].IsAdmin)
			assert.Zero(t, messages[1].UserId)
			expectedCalls := 1
			if withTools {
				expectedCalls = 2
			}
			assert.Equal(t, expectedCalls, calls)
		})
	}
}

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
