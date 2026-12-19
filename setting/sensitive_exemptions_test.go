package setting

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestModerationExemptionsMatchOnlyConfiguredRequests(t *testing.T) {
	models, groups, users := ModerationExemptModels, ModerationExemptGroups, ModerationExemptUsers
	t.Cleanup(func() { ModerationExemptModels, ModerationExemptGroups, ModerationExemptUsers = models, groups, users })
	ModerationExemptModels = []string{"trusted-model"}
	ModerationExemptGroups = []string{"staff"}
	ModerationExemptUsers = []int{42}
	for _, tc := range []struct {
		name         string
		user         int
		group, model string
		want         bool
	}{
		{"explicit user", 42, "default", "ordinary", true},
		{"configured group", 1, " Staff ", "ordinary", true},
		{"configured model", 1, "default", "TRUSTED-MODEL", true},
		{"other request", 1, "default", "ordinary", false},
		{"anonymous request", 0, "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) { assert.Equal(t, tc.want, IsModerationExempt(tc.user, tc.group, tc.model)) })
	}
}

func TestSensitiveAndModerationExemptionsHaveIndependentScopes(t *testing.T) {
	oldModeration := [3]interface{}{ModerationExemptModels, ModerationExemptGroups, ModerationExemptUsers}
	oldSensitive := [3]interface{}{SensitiveExemptModels, SensitiveExemptGroups, SensitiveExemptUsers}
	t.Cleanup(func() {
		ModerationExemptModels = oldModeration[0].([]string)
		ModerationExemptGroups = oldModeration[1].([]string)
		ModerationExemptUsers = oldModeration[2].([]int)
		SensitiveExemptModels = oldSensitive[0].([]string)
		SensitiveExemptGroups = oldSensitive[1].([]string)
		SensitiveExemptUsers = oldSensitive[2].([]int)
	})
	ModerationExemptModels, ModerationExemptGroups, ModerationExemptUsers = []string{"classifier-model"}, nil, nil
	SensitiveExemptModels, SensitiveExemptGroups, SensitiveExemptUsers = []string{"keyword-model"}, nil, nil

	assert.True(t, IsModerationExempt(1, "default", "classifier-model"))
	assert.False(t, IsSensitiveExempt(1, "default", "classifier-model"))
	assert.True(t, IsSensitiveExempt(1, "default", "keyword-model"))
	assert.False(t, IsModerationExempt(1, "default", "keyword-model"))
}
