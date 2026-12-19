package operation_setting

import (
	"os"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/setting/config"
)

// PublicAuthSetting controls abuse limits on public registration and mail routes.
// The in-flight work ceiling remains enforced independently as a safety guard.
type PublicAuthSetting struct {
	MailGlobalHourlyEnabled        bool `json:"mail_global_hourly_enabled"`
	MailGlobalHourlyLimit          int  `json:"mail_global_hourly_limit"`
	MailIPDailyEnabled             bool `json:"mail_ip_daily_enabled"`
	MailIPDailyLimit               int  `json:"mail_ip_daily_limit"`
	RegisterGlobalHourlyEnabled    bool `json:"register_global_hourly_enabled"`
	RegisterGlobalHourlyLimit      int  `json:"register_global_hourly_limit"`
	RegisterIPDailyEnabled         bool `json:"register_ip_daily_enabled"`
	RegisterIPDailyLimit           int  `json:"register_ip_daily_limit"`
	RecipientCooldownEnabled       bool `json:"recipient_cooldown_enabled"`
	RecipientCooldownSeconds       int  `json:"recipient_cooldown_seconds"`
	RecipientDailyEnabled          bool `json:"recipient_daily_enabled"`
	RecipientDailyLimit            int  `json:"recipient_daily_limit"`
	EmailVerificationRateEnabled   bool `json:"email_verification_rate_enabled"`
	EmailVerificationRateMax       int  `json:"email_verification_rate_max"`
	EmailVerificationRateWindowSec int  `json:"email_verification_rate_window_seconds"`
	EmailVerificationDailyEnabled  bool `json:"email_verification_daily_enabled"`
	EmailVerificationDailyMax      int  `json:"email_verification_daily_max"`
}

func publicAuthEnvInt(name string, fallback int) int {
	value, err := strconv.Atoi(strings.TrimSpace(os.Getenv(name)))
	if err != nil || value <= 0 || value > 1_000_000 {
		return fallback
	}
	return value
}

var publicAuthSetting = PublicAuthSetting{
	MailGlobalHourlyEnabled:        true,
	MailGlobalHourlyLimit:          publicAuthEnvInt("PUBLIC_MAIL_GLOBAL_HOURLY_LIMIT", 300),
	MailIPDailyEnabled:             true,
	MailIPDailyLimit:               20,
	RegisterGlobalHourlyEnabled:    true,
	RegisterGlobalHourlyLimit:      publicAuthEnvInt("PUBLIC_REGISTER_GLOBAL_HOURLY_LIMIT", 100),
	RegisterIPDailyEnabled:         true,
	RegisterIPDailyLimit:           publicAuthEnvInt("REGISTER_IP_DAILY_LIMIT", 8),
	RecipientCooldownEnabled:       true,
	RecipientCooldownSeconds:       60,
	RecipientDailyEnabled:          true,
	RecipientDailyLimit:            5,
	EmailVerificationRateEnabled:   true,
	EmailVerificationRateMax:       2,
	EmailVerificationRateWindowSec: 30,
	EmailVerificationDailyEnabled:  true,
	EmailVerificationDailyMax:      20,
}

func init() {
	config.GlobalConfig.Register("public_auth_setting", &publicAuthSetting)
}

func GetPublicAuthSetting() *PublicAuthSetting {
	return &publicAuthSetting
}
