package setting

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestShouldCheckPromptSensitiveIgnoresLegacyPromptToggle(t *testing.T) {
	checkSensitiveEnabled := CheckSensitiveEnabled
	checkSensitiveOnPromptEnabled := CheckSensitiveOnPromptEnabled
	t.Cleanup(func() {
		CheckSensitiveEnabled = checkSensitiveEnabled
		CheckSensitiveOnPromptEnabled = checkSensitiveOnPromptEnabled
	})

	CheckSensitiveEnabled = true
	CheckSensitiveOnPromptEnabled = false
	assert.True(t, ShouldCheckPromptSensitive())

	CheckSensitiveEnabled = false
	CheckSensitiveOnPromptEnabled = true
	assert.False(t, ShouldCheckPromptSensitive())
}
