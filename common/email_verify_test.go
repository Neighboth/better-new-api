package common

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func withGmailVerifier(t *testing.T, enabled bool, check func(string) (bool, string)) {
	t.Helper()
	previousEnabled, previousCheck := EmailGmailVerifierEnabled, gmailRecipientVerifier
	EmailGmailVerifierEnabled, gmailRecipientVerifier = enabled, check
	t.Cleanup(func() {
		EmailGmailVerifierEnabled, gmailRecipientVerifier = previousEnabled, previousCheck
	})
}

func TestVerifyGmailRecipientRunsOnlyForGmailRecipients(t *testing.T) {
	var checked []string
	withGmailVerifier(t, true, func(email string) (bool, string) {
		checked = append(checked, email)
		return true, ""
	})

	require.NoError(t, VerifyGmailRecipient("someone@gmail.com"))
	require.NoError(t, VerifyGmailRecipient("SOMEONE@GMAIL.COM"))
	require.NoError(t, VerifyGmailRecipient("someone@example.com"))
	require.NoError(t, VerifyGmailRecipient("not-an-address"))

	assert.Equal(t, []string{"someone@gmail.com", "SOMEONE@GMAIL.COM"}, checked)
}

func TestVerifyGmailRecipientSkipsCheckWhenToggleIsOff(t *testing.T) {
	called := false
	withGmailVerifier(t, false, func(string) (bool, string) {
		called = true
		return false, ""
	})

	require.NoError(t, VerifyGmailRecipient("someone@gmail.com"))
	assert.False(t, called)
}

func TestVerifyGmailRecipientReturnsUnverifiedError(t *testing.T) {
	withGmailVerifier(t, true, func(string) (bool, string) {
		return false, "domain has no MX records"
	})

	err := VerifyGmailRecipient("someone@gmail.com")
	require.ErrorIs(t, err, ErrRecipientUnverified)
}

func TestVerifyGmailRecipientKeepsMessageWhenVerifierCannotRun(t *testing.T) {
	withGmailVerifier(t, true, func(string) (bool, string) {
		return true, "verifier unavailable: dial tcp: i/o timeout"
	})

	require.NoError(t, VerifyGmailRecipient("someone@gmail.com"))
}

func TestMailErrorClassLabelsRecipientUnverified(t *testing.T) {
	assert.Equal(t, "recipient_unverified", mailErrorClass(ErrRecipientUnverified))
}
