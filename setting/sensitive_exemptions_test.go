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
