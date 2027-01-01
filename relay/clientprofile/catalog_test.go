package clientprofile

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCatalogContainsUniqueValidatedProfiles(t *testing.T) {
	all := All()
	require.GreaterOrEqual(t, len(all), 250)

	seen := make(map[string]struct{}, len(all))
	categories := make(map[string]int)
	for _, profile := range all {
		_, duplicate := seen[profile.ID]
		require.False(t, duplicate, "duplicate profile id %s", profile.ID)
		seen[profile.ID] = struct{}{}
		categories[profile.Category]++
		assert.NotEmpty(t, profile.Name)
		assert.NotEmpty(t, profile.Headers["User-Agent"], profile.ID)
		require.NoError(t, Validate(profile.ID, profile.Headers), profile.ID)
	}
	for _, category := range []string{"Coding agents", "SDKs", "Desktop apps", "Browsers"} {
		assert.NotZero(t, categories[category], category)
	}

	summarySeen := make(map[string]struct{})
	for _, summary := range Summaries() {
		_, duplicate := summarySeen[summary.ID]
		require.False(t, duplicate, "duplicate summary id %s", summary.ID)
		summarySeen[summary.ID] = struct{}{}
	}
	assert.Contains(t, summarySeen, CustomProfileID)
	assert.GreaterOrEqual(t, len(summarySeen), 60)
	shortNames := map[string]string{}
	for _, summary := range Summaries() {
		shortNames[summary.ID] = summary.Name
	}
	assert.Equal(t, "Roo Code", shortNames["roo-code-v3.30.0"])
	assert.Equal(t, "Codex", shortNames["codex-windows-v0.55.0"])
	assert.NotContains(t, shortNames["roo-code-v3.30.0"], "3.30.0")
}

func TestApplyProfilesAppliesPresetsInOrderThenCustomHeaders(t *testing.T) {
	codex := profileByID["codex-windows-v0.55.0"]
	roo := profileByID["roo-code-v3.30.0"]
	header := http.Header{}
	require.NoError(t, ApplyProfiles(
		[]string{codex.ID, roo.ID, CustomProfileID},
		map[string]string{"User-Agent": "custom-agent", "X-Title": "My App"},
		header,
		nil,
	))
	assert.Equal(t, "custom-agent", header.Get("User-Agent"))
	assert.Equal(t, "My App", header.Get("X-Title"))
	require.NoError(t, ApplyProfiles([]string{codex.ID, roo.ID}, nil, header, nil))
	assert.Equal(t, roo.Headers["User-Agent"], header.Get("User-Agent"))
	require.Error(t, ValidateProfiles([]string{"unknown-profile"}, nil))
	require.NoError(t, ValidateProfiles([]string{codex.ID, CustomProfileID}, map[string]string{"User-Agent": "x"}))
}

func TestApplyWritesPresetThenCustomHeaders(t *testing.T) {
	header := http.Header{}
	header.Set("User-Agent", "default-agent")
	err := Apply("codex-windows-v0.55.0", map[string]string{
		"User-Agent": "custom-agent",
		"X-Trace":    "{client_header:X-Trace}",
		"X-Skip":     "{client_header:X-Skip}",
	}, header, func(value string) (string, bool, error) {
		switch value {
		case "{client_header:X-Trace}":
			return "trace-1", true, nil
		case "{client_header:X-Skip}":
			return "", false, nil
		default:
			return value, true, nil
		}
	})
	require.NoError(t, err)
	assert.Equal(t, "custom-agent", header.Get("User-Agent"))
	assert.Equal(t, "trace-1", header.Get("X-Trace"))
	assert.Empty(t, header.Get("X-Skip"))
}

func TestApplyWithCustomOnlyLeavesDefaultUserAgent(t *testing.T) {
	header := http.Header{}
	header.Set("User-Agent", "default-agent")
	require.NoError(t, Apply(CustomProfileID, map[string]string{"X-Title": "My App"}, header, nil))
	assert.Equal(t, "default-agent", header.Get("User-Agent"))
	assert.Equal(t, "My App", header.Get("X-Title"))
}

func TestApplyWithoutConfigurationDoesNothing(t *testing.T) {
	header := http.Header{}
	header.Set("User-Agent", "default-agent")
	require.NoError(t, Apply("", nil, header, nil))
	assert.Equal(t, "default-agent", header.Get("User-Agent"))
}

func TestApplyRejectsUnknownProfile(t *testing.T) {
	header := http.Header{}
	err := Apply("does-not-exist", nil, header, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown client profile")
}

func TestValidateRejectsUnsafeHeaders(t *testing.T) {
	longValue := strings.Repeat("a", 2049)
	cases := []struct {
		name    string
		id      string
		headers map[string]string
		wantErr string
	}{
		{name: "unknown profile", id: "does-not-exist", wantErr: "unknown client_profile"},
		{name: "invalid profile characters", id: "Bad/Profile", wantErr: "invalid client_profile"},
		{name: "credential header", id: "custom", headers: map[string]string{"Authorization": "Bearer x"}, wantErr: "may not set"},
		{name: "host header", id: "custom", headers: map[string]string{"Host": "evil.example"}, wantErr: "may not set"},
		{name: "invalid name", id: "custom", headers: map[string]string{"Bad Header": "x"}, wantErr: "invalid client_headers name"},
		{name: "line break value", id: "custom", headers: map[string]string{"X-Test": "a\r\nb"}, wantErr: "invalid characters"},
		{name: "oversized value", id: "custom", headers: map[string]string{"X-Test": longValue}, wantErr: "exceeds"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := Validate(tc.id, tc.headers)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}

	require.NoError(t, Validate("", nil))
	require.NoError(t, Validate(CustomProfileID, map[string]string{"X-Title": "ok"}))
	require.NoError(t, Validate("claude-code-v2.0.30", nil))
}

func TestDeepSeekHarnessProfileUsesOfficialUserAgent(t *testing.T) {
	header := http.Header{}
	require.NoError(t, Apply("deepseek-harness-v0.4.1-alpha.1", nil, header, nil))
	assert.Equal(t, "deepseek-harness/0.4.1-alpha.1 (+https://github.com/deepseek-ai/deepseek-harness)", header.Get("User-Agent"))
	var available bool
	for _, profile := range Summaries() {
		if profile.ID == "deepseek-harness-v0.4.1-alpha.1" {
			available = true
			assert.Equal(t, "DeepSeek Harness", profile.Name)
		}
	}
	assert.True(t, available, "channel client selector must expose the profile")
}
