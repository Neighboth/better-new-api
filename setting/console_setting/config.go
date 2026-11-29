package console_setting

import "github.com/QuantumNous/new-api/setting/config"

type ConsoleSetting struct {
	ApiInfo                  string `json:"api_info"`                     // 控制台 API 信息 (JSON 数组字符串)
	UptimeKumaGroups         string `json:"uptime_kuma_groups"`           // Uptime Kuma 分组配置 (JSON 数组字符串)
	Announcements            string `json:"announcements"`                // 系统公告 (JSON 数组字符串)
	FAQ                      string `json:"faq"`                          // 常见问题 (JSON 数组字符串)
	ApiInfoEnabled           bool   `json:"api_info_enabled"`             // 是否启用 API 信息面板
	UptimeKumaEnabled        bool   `json:"uptime_kuma_enabled"`          // 是否启用 Uptime Kuma 面板
	AnnouncementsEnabled     bool   `json:"announcements_enabled"`        // 是否启用系统公告面板
	FAQEnabled               bool   `json:"faq_enabled"`                  // 是否启用常见问答面板
	GroupRateLimitBoxEnabled bool   `json:"group_rate_limit_box_enabled"` // Overview Group Request Rate Limit box toggle
	ModelTagsBoxEnabled      bool   `json:"model_tags_box_enabled"`       // Overview Model Tags box toggle
	ModelTagsConfig          string `json:"model_tags_config"`            // Model Tags box JSON configuration
	PricingPageConfig        string `json:"pricing_page_config"`          // Subscriptions Pricing page & feature bullets JSON config
}

// 默认配置
var defaultConsoleSetting = ConsoleSetting{
	ApiInfo:                  "",
	UptimeKumaGroups:         "",
	Announcements:            "",
	FAQ:                      "",
	ApiInfoEnabled:           true,
	UptimeKumaEnabled:        true,
	AnnouncementsEnabled:     true,
	FAQEnabled:               true,
	GroupRateLimitBoxEnabled: true,
	ModelTagsBoxEnabled:      true,
	ModelTagsConfig:          "",
	PricingPageConfig:        "",
}

// 全局实例
var consoleSetting = defaultConsoleSetting

func init() {
	// 注册到全局配置管理器，键名为 console_setting
	config.GlobalConfig.Register("console_setting", &consoleSetting)
}

// GetConsoleSetting 获取 ConsoleSetting 配置实例
func GetConsoleSetting() *ConsoleSetting {
	return &consoleSetting
}
