package dto

type UserSetting struct {
	NotifyType                       string   `json:"notify_type,omitempty"`                          // QuotaWarningType 额度预警类型
	QuotaWarningThreshold            float64  `json:"quota_warning_threshold,omitempty"`              // QuotaWarningThreshold 额度预警阈值
	WebhookUrl                       string   `json:"webhook_url,omitempty"`                          // WebhookUrl webhook地址
	WebhookSecret                    string   `json:"webhook_secret,omitempty"`                       // WebhookSecret webhook密钥
	NotificationEmail                string   `json:"notification_email,omitempty"`                   // NotificationEmail 通知邮箱地址
	BarkUrl                          string   `json:"bark_url,omitempty"`                             // BarkUrl Bark推送URL
	GotifyUrl                        string   `json:"gotify_url,omitempty"`                           // GotifyUrl Gotify服务器地址
	GotifyToken                      string   `json:"gotify_token,omitempty"`                         // GotifyToken Gotify应用令牌
	GotifyPriority                   int      `json:"gotify_priority"`                                // GotifyPriority Gotify消息优先级
	UpstreamModelUpdateNotifyEnabled bool     `json:"upstream_model_update_notify_enabled,omitempty"` // 是否接收上游模型更新定时检测通知（仅管理员）
	AcceptUnsetRatioModel            bool     `json:"accept_unset_model_ratio_model,omitempty"`       // AcceptUnsetRatioModel 是否接受未设置价格的模型
	RecordIpLog                      bool     `json:"record_ip_log,omitempty"`                        // 是否记录请求和错误日志IP
	SidebarModules                   string   `json:"sidebar_modules,omitempty"`                      // SidebarModules 左侧边栏模块配置
	BillingPreference                string   `json:"billing_preference,omitempty"`                   // BillingPreference 扣费策略（订阅/钱包）
	BillingPriority                  []string `json:"billing_priority,omitempty"`                     // BillingPriority 扣费优先级序列（如 ["requests", "subscription", "tokens", "wallet"]）
	Language                         string   `json:"language,omitempty"`                             // Language 用户语言偏好 (zh, en)
	PreferredCurrency                string   `json:"preferred_currency,omitempty"`                   // PreferredCurrency 用户首选展示货币代码 (USD, TRY, EUR, TOKENS...)
	// MarketingEmailOptOut is the choice of the user about the promotional
	// messages of the installation. The mail of the installation is accepted
	// by the settings of the profile, therefore the flag is written only when
	// the user turns the messages off.
	MarketingEmailOptOut bool `json:"marketing_email_opt_out,omitempty"`
	// BlockedChannels and BlockedModels are the personal blocklists of the
	// user: the relay never routes a request of this user through one of these
	// channels, nor through one of these models — not even while it walks the
	// fallback chain. The administrator can switch the feature off with the
	// user_blocklist_setting option.
	BlockedChannels []int    `json:"blocked_channels,omitempty"`
	BlockedModels   []string `json:"blocked_models,omitempty"`
	// DisableRequestLogging stops saving the request/response payload (message
	// contents) of this user's relay calls. Usage totals, model names, timing
	// and billing remain in the logs.
	DisableRequestLogging bool `json:"disable_request_logging,omitempty"`
}

var (
	NotifyTypeEmail   = "email"   // Email 邮件
	NotifyTypeWebhook = "webhook" // Webhook
	NotifyTypeBark    = "bark"    // Bark 推送
	NotifyTypeGotify  = "gotify"  // Gotify 推送
)
