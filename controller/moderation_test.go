package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseModerationVerdictAcceptsPlainAndFencedJSON(t *testing.T) {
	plain := []byte(`{"choices":[{"message":{"content":"{\"flagged\":true,\"reason\":\"credible threat\"}"}}]}`)
	verdict, err := parseModerationVerdict(plain)
	require.NoError(t, err)
	assert.True(t, verdict.Flagged)
	assert.Equal(t, "credible threat", verdict.Reason)

	fenced := []byte("{\"choices\":[{\"message\":{\"content\":\"```json\\n{\\\"flagged\\\":false,\\\"reason\\\":\\\"\\\"}\\n```\"}}]}")
	verdict, err = parseModerationVerdict(fenced)
	require.NoError(t, err)
	assert.False(t, verdict.Flagged)
	assert.Empty(t, verdict.Reason)
}

func TestParseModerationVerdictRejectsUnreadableAnswers(t *testing.T) {
	cases := map[string][]byte{
		"invalid envelope": []byte(`not-json`),
		"empty choices":    []byte(`{"choices":[]}`),
		"no json object":   []byte(`{"choices":[{"message":{"content":"I cannot answer that."}}]}`),
		"invalid verdict":  []byte(`{"choices":[{"message":{"content":"{\"flagged\":\"maybe\"}"}}]}`),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := parseModerationVerdict(body)
			assert.Error(t, err)
		})
	}
}

func moderationTestContext() *gin.Context {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	return c
}

func TestModerationProviderFailureHonorsPassThroughSetting(t *testing.T) {
	oldModels, oldPassThrough, oldCompletion := setting.ModerationModels, setting.ModerationPassThroughEnabled, moderationChatCompletion
	t.Cleanup(func() {
		setting.ModerationModels, setting.ModerationPassThroughEnabled, moderationChatCompletion = oldModels, oldPassThrough, oldCompletion
	})
	setting.ModerationModels = []string{"fixture-classifier"}
	moderationChatCompletion = func(*gin.Context, int, string, []byte, time.Duration) ([]byte, int, error) {
		return []byte(`{"error":{"message":"upstream unavailable"}}`), http.StatusServiceUnavailable, nil
	}

	setting.ModerationPassThroughEnabled = false
	flagged, reason, unavailable := moderatePromptContent(moderationTestContext(), 1, "default", "hello")
	assert.False(t, flagged)
	assert.Empty(t, reason)
	assert.True(t, unavailable)

	setting.ModerationPassThroughEnabled = true
	flagged, reason, unavailable = moderatePromptContent(moderationTestContext(), 1, "default", "hello")
	assert.False(t, flagged)
	assert.Empty(t, reason)
	assert.False(t, unavailable)
}

func TestModerationContentVerdictStillBlocksWithPassThroughEnabled(t *testing.T) {
	oldModels, oldPassThrough, oldCompletion := setting.ModerationModels, setting.ModerationPassThroughEnabled, moderationChatCompletion
	t.Cleanup(func() {
		setting.ModerationModels, setting.ModerationPassThroughEnabled, moderationChatCompletion = oldModels, oldPassThrough, oldCompletion
	})
	setting.ModerationModels = []string{"fixture-classifier"}
	setting.ModerationPassThroughEnabled = true
	moderationChatCompletion = func(*gin.Context, int, string, []byte, time.Duration) ([]byte, int, error) {
		return []byte(`{"choices":[{"message":{"content":"{\"flagged\":true,\"reason\":\"fixture\"}"}}]}`), http.StatusOK, nil
	}

	flagged, reason, unavailable := moderatePromptContent(moderationTestContext(), 1, "default", "hello")
	assert.True(t, flagged)
	assert.Equal(t, "fixture", reason)
	assert.False(t, unavailable)
}
