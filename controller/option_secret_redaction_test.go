package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetOptionsHidesCaptchaSecretsButReturnsPublicSiteKeys(t *testing.T) {
	gin.SetMode(gin.TestMode)
	common.OptionMapRWMutex.Lock()
	previousOptions := common.OptionMap
	common.OptionMap = map[string]string{
		"TurnstileSiteKey":   "public-turnstile-site-key",
		"TurnstileSecretKey": "turnstile-secret",
		"RecaptchaSiteKey":   "public-recaptcha-site-key",
		"RecaptchaSecretKey": "recaptcha-secret",
		"HCaptchaSiteKey":    "public-hcaptcha-site-key",
		"HCaptchaSecretKey":  "hcaptcha-secret",
		"MTCaptchaSiteKey":   "public-mtcaptcha-site-key",
		"MTCaptchaPrivateKey": "mtcaptcha-private-key",
	}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		common.OptionMap = previousOptions
		common.OptionMapRWMutex.Unlock()
	})

	response := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(response)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/option/", nil)
	ctx.Set("id", 1)
	ctx.Set("role", common.RoleRootUser)

	GetOptions(ctx)

	require.Equal(t, http.StatusOK, response.Code)
	var payload struct {
		Data []struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))

	returned := make(map[string]string, len(payload.Data))
	for _, option := range payload.Data {
		returned[option.Key] = option.Value
	}
	assert.Equal(t, "public-turnstile-site-key", returned["TurnstileSiteKey"])
	assert.Equal(t, "public-recaptcha-site-key", returned["RecaptchaSiteKey"])
	assert.Equal(t, "public-hcaptcha-site-key", returned["HCaptchaSiteKey"])
	assert.Equal(t, "public-mtcaptcha-site-key", returned["MTCaptchaSiteKey"])
	for _, key := range []string{
		"TurnstileSecretKey",
		"RecaptchaSecretKey",
		"HCaptchaSecretKey",
		"MTCaptchaPrivateKey",
	} {
		assert.NotContains(t, returned, key)
	}
}
