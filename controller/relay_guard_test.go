package controller

import (
	"errors"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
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

func TestRateLimitRetriesAnotherChannelAndModelFallback(t *testing.T) {
	for _, channelType := range []int{constant.ChannelTypeOpenCode, constant.ChannelTypeKiloCodeAnon, constant.ChannelTypeOHVCloudAnon} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Set("channel_type", channelType)
		rateLimit := types.NewErrorWithStatusCode(errors.New("rate limited"), types.ErrorCodeBadResponse, http.StatusTooManyRequests)
		assert.True(t, shouldRetryOtherChannel(c, rateLimit))
		assert.False(t, shouldStopAnonymousRateLimit(c, rateLimit))
		c.Set(service.AnonymousRateLimitContextKey, true)
		assert.False(t, shouldStopAnonymousRateLimit(c, rateLimit), "a channel cooldown must not terminate other channels/models")
	}
}

func TestProviderRateLimitedErrorHidesChannelIdentityAndSkipsSameChannelRetry(t *testing.T) {
	err := providerRateLimitedError()

	assert.Equal(t, http.StatusTooManyRequests, err.StatusCode)
	assert.Equal(t, "provider rate limited", err.Error())
	assert.NotContains(t, err.Error(), "#")
	assert.NotContains(t, err.Error(), "Primary")
	assert.NotContains(t, err.Error(), "channel")
	assert.True(t, types.IsSkipRetryError(err))
}

func TestTaskRelayRetriesAnotherKeyAfterRateLimitWhenRetriesRemain(t *testing.T) {
	c := nilContextForRetry()
	rateLimited := &taskdto.TaskError{StatusCode: http.StatusTooManyRequests, Message: "provider rate limited", Error: errors.New("provider rate limited")}
	assert.True(t, shouldRetryTaskRelay(c, 1, rateLimited, 1))
	assert.False(t, shouldRetryTaskRelay(c, 1, rateLimited, 0))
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
