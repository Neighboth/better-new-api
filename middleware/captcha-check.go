package middleware

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/service/captcha"
	"github.com/gin-gonic/gin"
)

var captchaHTTPClient = &http.Client{Timeout: 10 * time.Second}

const (
	captchaTokenMaxLength = 2048
	captchaReplayTTL      = 5 * time.Minute
	captchaReplayMaxItems = 20000
)

var usedCaptchaTokens = struct {
	sync.Mutex
	items map[string]time.Time
}{items: make(map[string]time.Time)}

var turnstileSiteVerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

func consumeCaptchaToken(token string) (bool, error) {
	if token == "" || len(token) > captchaTokenMaxLength {
		return false, errors.New("captcha token length is invalid")
	}

	sum := sha256.Sum256([]byte(token))
	key := "captcha:used:" + hex.EncodeToString(sum[:])
	if common.RedisEnabled {
		if common.RDB == nil {
			return false, errors.New("Redis client is not initialized")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		return common.RDB.SetNX(ctx, key, "1", captchaReplayTTL).Result()
	}

	now := time.Now()
	usedCaptchaTokens.Lock()
	defer usedCaptchaTokens.Unlock()
	if expiresAt, exists := usedCaptchaTokens.items[key]; exists && now.Before(expiresAt) {
		return false, nil
	}
	if len(usedCaptchaTokens.items) >= captchaReplayMaxItems {
		for existingKey, expiresAt := range usedCaptchaTokens.items {
			if !now.Before(expiresAt) {
				delete(usedCaptchaTokens.items, existingKey)
			}
		}
		if len(usedCaptchaTokens.items) >= captchaReplayMaxItems {
			return false, errors.New("captcha replay store is full")
		}
	}
	usedCaptchaTokens.items[key] = now.Add(captchaReplayTTL)
	return true, nil
}

func acceptVerifiedCaptcha(c *gin.Context, token string) bool {
	consumed, err := consumeCaptchaToken(token)
	if err != nil {
		common.SysLog("captcha replay check unavailable: " + err.Error())
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"success": false,
			"message": i18n.T(c, i18n.MsgCaptchaVerifyFailed),
		})
		c.Abort()
		return false
	}
	if !consumed {
		abortWithCaptchaError(c, i18n.T(c, i18n.MsgCaptchaVerifyFailed))
		return false
	}
	return true
}

type captchaVerifyResponse struct {
	Success bool `json:"success"`
}

func verifyCaptchaToken(verifyURL string, secret string, response string, remoteIP string) (bool, error) {
	rawRes, err := captchaHTTPClient.PostForm(verifyURL, url.Values{
		"secret":   {secret},
		"response": {response},
		"remoteip": {remoteIP},
	})
	if err != nil {
		return false, err
	}
	defer rawRes.Body.Close()
	if rawRes.StatusCode < http.StatusOK || rawRes.StatusCode >= http.StatusMultipleChoices {
		return false, errors.New("captcha verification service returned an unsuccessful status")
	}
	var res captchaVerifyResponse
	if err := common.DecodeJson(io.LimitReader(rawRes.Body, 16<<10), &res); err != nil {
		return false, err
	}
	return res.Success, nil
}

type mtCaptchaVerifyResponse struct {
	Success bool   `json:"success"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

// verifyMTCaptcha posts the token of the widget to the MTCaptcha validation
// service together with the private key of the installation.
func verifyMTCaptcha(privateKey, token, remoteIP string) (bool, error) {
	if strings.TrimSpace(privateKey) == "" || strings.TrimSpace(token) == "" {
		return false, nil
	}
	body, err := common.Marshal(map[string]string{
		"privatekey": privateKey,
		"token":      token,
		"remoteip":   remoteIP,
	})
	if err != nil {
		return false, err
	}

	req, err := http.NewRequest(
		http.MethodPost,
		"https://service.mtcaptcha.com/mtcv1/api/validate",
		bytes.NewReader(body),
	)
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := captchaHTTPClient.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()

	var parsed mtCaptchaVerifyResponse
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return false, errors.New("captcha verification service returned an unsuccessful status")
	}
	if err := common.DecodeJson(io.LimitReader(resp.Body, 16<<10), &parsed); err != nil {
		return false, err
	}
	if parsed.Success || strings.EqualFold(parsed.Status, "OK") {
		return true, nil
	}
	return false, nil
}

func abortWithCaptchaError(c *gin.Context, message string) {
	c.JSON(http.StatusOK, gin.H{
		"success": false,
		"message": message,
	})
	c.Abort()
}

// TurnstileCheck keeps its historical name but now enforces whichever captcha
// provider the administrator configured: Cloudflare Turnstile, Google
// reCAPTCHA, hCaptcha or the self-hosted image captcha. When captcha is off
// the request passes through untouched.
//
// The frontend sends the token in the "turnstile" query parameter and,
// optionally, the provider that issued it in "captcha_provider". When the
// admin enabled the captcha fallback chain, any configured provider is
// accepted so a fallback challenge verifies against its own keys.
func TurnstileCheck() gin.HandlerFunc {
	return func(c *gin.Context) {
		captchaType := common.GetEffectiveCaptchaType()
		if captchaType == common.CaptchaTypeOff {
			c.Next()
			return
		}

		token := strings.TrimSpace(c.Query("turnstile"))
		if token == "" {
			token = strings.TrimSpace(c.GetHeader("X-Captcha-Token"))
		}
		if token == "" {
			abortWithCaptchaError(c, i18n.T(c, i18n.MsgCaptchaTokenRequired))
			return
		}

		provider := strings.TrimSpace(c.Query("captcha_provider"))
		if provider == "" {
			provider = strings.TrimSpace(c.GetHeader("X-Captcha-Provider"))
		}
		if provider == "" {
			provider = captchaType
		}
		if provider != captchaType {
			// Prevent bots from silently downgrading strong interactive captchas
			// (Turnstile / reCAPTCHA / hCaptcha / MTCaptcha) to trivially solvable
			// client-side PoW (ALTCHA) or image captchas via query parameters.
			isPrimaryStrong := captchaType == common.CaptchaTypeTurnstile ||
				captchaType == common.CaptchaTypeRecaptcha ||
				captchaType == common.CaptchaTypeHCaptcha ||
				captchaType == common.CaptchaTypeMTCaptcha
			isRequestedWeak := provider == common.CaptchaTypeAltcha || provider == common.CaptchaTypeImage
			if (isPrimaryStrong && isRequestedWeak) || !common.CaptchaFallbackEnabled() || !common.IsCaptchaProviderConfigured(provider) {
				abortWithCaptchaError(c, i18n.T(c, i18n.MsgCaptchaProviderMismatch))
				return
			}
		}

		if len(token) > captchaTokenMaxLength {
			abortWithCaptchaError(c, i18n.T(c, i18n.MsgCaptchaVerifyFailed))
			return
		}
		if !common.IsCaptchaProviderConfigured(provider) {
			abortWithCaptchaError(c, i18n.T(c, i18n.MsgCaptchaProviderMismatch))
			return
		}

		if provider == common.CaptchaTypeImage {
			// The image captcha packs "captchaID:answer" into the same field so
			// every existing caller keeps a single token parameter.
			parts := strings.SplitN(token, ":", 2)
			if len(parts) != 2 || !captcha.Verify(parts[0], parts[1]) {
				abortWithCaptchaError(c, i18n.T(c, i18n.MsgCaptchaImageInvalid))
				return
			}
			if acceptVerifiedCaptcha(c, token) {
				c.Next()
			}
			return
		}

		var verifyURL, secret string
		switch provider {
		case common.CaptchaTypeTurnstile:
			verifyURL = turnstileSiteVerifyURL
			secret = common.TurnstileSecretKey
		case common.CaptchaTypeRecaptcha:
			verifyURL = "https://www.google.com/recaptcha/api/siteverify"
			secret = common.RecaptchaSecretKey
		case common.CaptchaTypeHCaptcha:
			verifyURL = "https://hcaptcha.com/siteverify"
			secret = common.HCaptchaSecretKey
		case common.CaptchaTypeAltcha:
			// ALTCHA verifies locally: the payload carries the HMAC signature of
			// the challenge this installation issued.
			if !captcha.VerifyAltcha(token, common.AltchaSigningKey()) {
				abortWithCaptchaError(c, i18n.T(c, i18n.MsgCaptchaVerifyFailed))
				return
			}
			if acceptVerifiedCaptcha(c, token) {
				c.Next()
			}
			return
		case common.CaptchaTypeMTCaptcha:
			ok, err := verifyMTCaptcha(common.MTCaptchaPrivateKey, token, c.ClientIP())
			if err != nil {
				common.SysLog(err.Error())
				abortWithCaptchaError(c, i18n.T(c, i18n.MsgCaptchaVerifyFailed))
				return
			}
			if !ok {
				abortWithCaptchaError(c, i18n.T(c, i18n.MsgCaptchaVerifyFailed))
				return
			}
			if acceptVerifiedCaptcha(c, token) {
				c.Next()
			}
			return
		default:
			abortWithCaptchaError(c, i18n.T(c, i18n.MsgCaptchaProviderMismatch))
			return
		}
		if secret == "" {
			abortWithCaptchaError(c, i18n.T(c, i18n.MsgCaptchaProviderMismatch))
			return
		}

		ok, err := verifyCaptchaToken(verifyURL, secret, token, c.ClientIP())
		if err != nil {
			common.SysLog(err.Error())
			abortWithCaptchaError(c, i18n.T(c, i18n.MsgCaptchaVerifyFailed))
			return
		}
		if !ok {
			abortWithCaptchaError(c, i18n.T(c, i18n.MsgCaptchaVerifyFailed))
			return
		}
		if acceptVerifiedCaptcha(c, token) {
			c.Next()
		}
	}
}
