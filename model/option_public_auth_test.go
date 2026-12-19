package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPublicAuthLimitOptionValidationRejectsUnsafeValues(t *testing.T) {
	for _, test := range []struct {
		key   string
		value string
	}{
		{"public_auth_setting.register_ip_daily_limit", "-1"},
		{"public_auth_setting.mail_global_hourly_limit", "1000001"},
		{"public_auth_setting.recipient_cooldown_seconds", "86401"},
		{"public_auth_setting.register_ip_daily_enabled", "yes"},
	} {
		t.Run(test.key+"="+test.value, func(t *testing.T) {
			assert.Error(t, validateOptionValue(test.key, test.value))
		})
	}
	require.NoError(t, validateOptionValue("public_auth_setting.register_ip_daily_limit", "0"))
	require.NoError(t, validateOptionValue("public_auth_setting.recipient_cooldown_seconds", "60"))
}
