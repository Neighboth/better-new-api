package service

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRefreshCredentialValidationRequiresAndAuthenticatesCompleteCookie(t *testing.T) {
	useTestSessionSecret(t)
	user := setupAuthSessionTestDB(t)
	bundle, err := CreateLoginSession(user.Id, "password", "127.0.0.1", "test-agent")
	require.NoError(t, err)

	identity, err := ValidateRefreshCredential(bundle.RefreshToken)
	require.NoError(t, err)
	assert.Equal(t, user.Id, identity.UserID)
	assert.Equal(t, bundle.Session.SID, identity.SessionID)

	for _, raw := range []string{"", bundle.Session.SID, bundle.Session.SID + ".wrong-secret", "missing-session.secret"} {
		_, err := ValidateRefreshCredential(raw)
		require.Error(t, err)
	}
}
