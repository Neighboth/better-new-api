package controller

import (
	"errors"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/stretchr/testify/assert"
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
