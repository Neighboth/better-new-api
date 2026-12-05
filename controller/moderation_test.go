package controller

import (
	"testing"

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
