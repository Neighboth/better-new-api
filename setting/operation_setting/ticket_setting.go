package operation_setting

import "github.com/QuantumNous/new-api/setting/config"

// TicketSetting 工单与在线客服配置
type TicketSetting struct {
	Enabled                       bool    `json:"enabled"`                    // 是否启用工单系统
	LiveSupportEnabled            bool    `json:"live_support_enabled"`       // 是否启用在线客服
	NotifyAdminOnNewTicket        bool    `json:"notify_admin_on_new_ticket"` // 新工单时邮件通知管理员
	NotifyUserOnReply             bool    `json:"notify_user_on_reply"`       // 工单回复时邮件通知用户
	AiAssistantEnabled            bool    `json:"ai_assistant_enabled"`
	AiAssistantModel              string  `json:"ai_assistant_model"`
	AiAssistantSystemPrompt       string  `json:"ai_assistant_system_prompt"`
	MediaMaxGlobalGB              float64 `json:"media_max_global_gb"`
	MediaMaxPerTicketMB           float64 `json:"media_max_per_ticket_mb"`
	GuestDailyCreateLimit         int     `json:"guest_daily_create_limit"`
	AuthenticatedDailyCreateLimit int     `json:"authenticated_daily_create_limit"`
	CreateCooldownSeconds         int     `json:"create_cooldown_seconds"`
}

var ticketSetting = TicketSetting{
	Enabled:                       true,
	LiveSupportEnabled:            true,
	NotifyAdminOnNewTicket:        true,
	NotifyUserOnReply:             true,
	AiAssistantEnabled:            true,
	AiAssistantModel:              "gemini-1.5-flash",
	AiAssistantSystemPrompt:       "You are a helpful support assistant for our API platform.",
	MediaMaxGlobalGB:              50,
	MediaMaxPerTicketMB:           500,
	GuestDailyCreateLimit:         10,
	AuthenticatedDailyCreateLimit: 20,
	CreateCooldownSeconds:         30,
}

func init() {
	config.GlobalConfig.Register("ticket_setting", &ticketSetting)
}

func GetTicketSetting() *TicketSetting {
	return &ticketSetting
}

func IsTicketEnabled() bool {
	return ticketSetting.Enabled
}

func IsLiveSupportEnabled() bool {
	return ticketSetting.LiveSupportEnabled
}

func GetGuestDailyCreateLimit() int {
	if ticketSetting.GuestDailyCreateLimit < 0 {
		return 10
	}
	return ticketSetting.GuestDailyCreateLimit
}

func GetAuthenticatedDailyCreateLimit() int {
	if ticketSetting.AuthenticatedDailyCreateLimit < 0 {
		return 20
	}
	return ticketSetting.AuthenticatedDailyCreateLimit
}

func GetCreateCooldownSeconds() int {
	if ticketSetting.CreateCooldownSeconds < 0 {
		return 30
	}
	return ticketSetting.CreateCooldownSeconds
}
