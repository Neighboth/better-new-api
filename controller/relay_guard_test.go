package controller

import (
	"errors"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsUserFacingNoRetryError(t *testing.T) {
	assert.False(t, isUserFacingNoRetryError(nil))
	badRequest := types.NewError(errors.New("bad body"), types.ErrorCodeBadRequestBody)
	assert.True(t, isUserFacingNoRetryError(badRequest))
	quota := types.NewError(errors.New("quota"), types.ErrorCodeInsufficientUserQuota)
	assert.True(t, isUserFacingNoRetryError(quota))
	upstream400 := types.NewErrorWithStatusCode(errors.New("prompt too long"), types.ErrorCodeBadResponse, http.StatusBadRequest)
	assert.False(t, isUserFacingNoRetryError(upstream400), "upstream bad response should allow retry/fallback")
	upstream500 := types.NewErrorWithStatusCode(errors.New("boom"), types.ErrorCodeBadResponse, http.StatusBadGateway)
	assert.False(t, isUserFacingNoRetryError(upstream500))
}

func TestAnonymousRateLimitStopsChannelAndModelFallback(t *testing.T) {
	for _, channelType := range []int{constant.ChannelTypeOpenCode, constant.ChannelTypeKiloCodeAnon, constant.ChannelTypeOHVCloudAnon} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Set("channel_type", channelType)
		rateLimit := types.NewErrorWithStatusCode(errors.New("rate limited"), types.ErrorCodeBadResponse, http.StatusTooManyRequests)
		assert.False(t, shouldRetryOtherChannel(c, rateLimit))
		assert.True(t, shouldStopAnonymousRateLimit(c, rateLimit))
		c.Set(service.AnonymousRateLimitContextKey, true)
		rateLimit.StatusCode = http.StatusServiceUnavailable
		assert.True(t, shouldStopAnonymousRateLimit(c, rateLimit), "status mappings cannot bypass upstream cooldown")
	}
}

func TestProviderRateLimitedErrorIncludesSafeChannelIdentityAndSkipsRetry(t *testing.T) {
	err := providerRateLimitedError(&model.Channel{Id: 23, Name: "  Primary\nProvider  "})

	assert.Equal(t, http.StatusTooManyRequests, err.StatusCode)
	assert.Contains(t, err.Error(), `provider rate limited by channel "Primary Provider" (#23)`)
	assert.True(t, types.IsSkipRetryError(err))
}

func TestTerminalRelayRequestErrorsStopChannelAndModelFallback(t *testing.T) {
	bodyErr := types.NewError(errors.New("too large"), types.ErrorCodeReadRequestBodyFailed)
	require.True(t, isTerminalRelayRequestError(bodyErr))
	require.True(t, isTerminalRelayRequestError(types.NewError(errors.New("quota"), types.ErrorCodeInsufficientUserQuota)))
	require.True(t, isTerminalRelayRequestError(types.NewError(errors.New("moderated"), types.ErrorCodeSensitiveWordsDetected)))

	upstream400 := types.NewErrorWithStatusCode(errors.New("context canceled"), types.ErrorCodeBadResponse, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	require.False(t, isTerminalRelayRequestError(upstream400), "upstream 400 may succeed on another channel")
	channelCanceled := types.NewError(errors.New("context canceled"), types.ErrorCodeDoRequestFailed)
	require.False(t, isTerminalRelayRequestError(channelCanceled), "a cancelled upstream attempt may fall back")
	assert.True(t, shouldRetryOtherChannel(nilContextForRetry(), channelCanceled))
}

func nilContextForRetry() *gin.Context {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	return c
}

func TestAffinitySkipRetryStillTriesAnotherChannelForSameModel(t *testing.T) {
	c := nilContextForRetry()
	c.Set("channel_affinity_skip_retry_on_failure", true)
	channelCanceled := types.NewError(errors.New("context canceled"), types.ErrorCodeDoRequestFailed)
	require.True(t, shouldRetryOtherChannel(c, channelCanceled))
	assert.True(t, types.IsSkipRetryError(types.NewErrorWithStatusCode(errors.New("bad"), types.ErrorCodeBadResponse, http.StatusBadRequest, types.ErrOptionWithSkipRetry())))
}

func TestProviderRateLimitedErrorHasChannelIdWhenNameIsEmpty(t *testing.T) {
	err := providerRateLimitedError(&model.Channel{Id: 23})

	assert.Equal(t, `provider rate limited (channel #23)`, err.Error())
	assert.Equal(t, http.StatusTooManyRequests, err.StatusCode)
}
