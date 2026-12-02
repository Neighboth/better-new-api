package captcha

import (
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func solveAltchaChallenge(t *testing.T, ch AltchaChallenge) string {
	t.Helper()
	for n := 0; n <= ch.MaxNumber; n++ {
		if altchaDigest(ch.Salt, n) == ch.Challenge {
			raw, err := json.Marshal(map[string]any{
				"algorithm": ch.Algorithm,
				"challenge": ch.Challenge,
				"number":    n,
				"salt":      ch.Salt,
				"signature": ch.Signature,
			})
			require.NoError(t, err)
			return base64.StdEncoding.EncodeToString(raw)
		}
	}
	t.Fatal("failed to solve altcha challenge")
	return ""
}

func TestVerifyAltchaRejectsReplay(t *testing.T) {
	const key = "test-altcha-hmac-key"
	ch, err := GenerateAltcha(key, 5000, 5*time.Minute)
	require.NoError(t, err)

	payload := solveAltchaChallenge(t, ch)

	// First verification must succeed
	assert.True(t, VerifyAltcha(payload, key), "first verification should pass")
	// Second verification of the exact same solved token MUST fail (anti-replay)
	assert.False(t, VerifyAltcha(payload, key), "replayed ALTCHA payload must be rejected")
}
