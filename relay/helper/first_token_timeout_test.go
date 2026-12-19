package helper

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
)

func TestFirstTokenTimeoutUsesRelayFallbackSetting(t *testing.T) {
	original := *operation_setting.GetRelayFallbackSetting()
	t.Cleanup(func() {
		*operation_setting.GetRelayFallbackSetting() = original
	})
	setting := operation_setting.GetRelayFallbackSetting()

	setting.FirstTokenTimeoutSeconds = 25
	assert.Equal(t, 25*time.Second, FirstTokenTimeout())

	setting.FirstTokenTimeoutSeconds = 0
	assert.Equal(t, time.Duration(0), FirstTokenTimeout())

	setting.FirstTokenTimeoutSeconds = -5
	assert.Equal(t, time.Duration(0), FirstTokenTimeout())

	setting.FirstTokenTimeoutSeconds = 7200
	assert.Equal(t, time.Hour, FirstTokenTimeout())
}
