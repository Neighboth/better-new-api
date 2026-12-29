package controller

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	channelapi "github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"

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
	upstream402 := types.WithOpenAIError(types.OpenAIError{
		Message: "insufficient quota",
		Type:    "insufficient_user_quota",
		Code:    "insufficient_user_quota",
	}, http.StatusPaymentRequired)
	require.False(t, isTerminalRelayRequestError(upstream402), "a provider's own 402 quota code must fall back to other channels")
	upstream402Gateway := types.NewErrorWithStatusCode(errors.New("payment required"), types.ErrorCodeInsufficientUserQuota, http.StatusPaymentRequired)
	require.False(t, isTerminalRelayRequestError(upstream402Gateway), "an upstream 402 must never terminate the fallback chain")
	task402 := &taskdto.TaskError{StatusCode: http.StatusPaymentRequired, Message: "payment required", Error: errors.New("payment required")}
	assert.True(t, shouldRetryTaskRelay(nilContextForRetry(), 1, task402, 1), "task 402 must retry another channel/model")
	discord402 := nilContextForRetry()
	discord402.Set("token_name", "discord-bot:12345")
	assert.True(t, channelapi.DiscordRelayMayFallBack(discord402, http.StatusPaymentRequired), "Discord relay must fall back on upstream 402")
	channelCanceled := types.NewError(errors.New("context canceled"), types.ErrorCodeDoRequestFailed)
	require.False(t, isTerminalRelayRequestError(channelCanceled), "a cancelled upstream attempt may fall back")
	assert.True(t, shouldRetryOtherChannel(nilContextForRetry(), channelCanceled))
}

func TestClassifyRelayAttemptFailureKeepsFullUpstreamErrorInFallbackChain(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	raw := types.NewErrorWithStatusCode(
		errors.New(`upstream 429: {"error":{"message":"You exceeded your current quota for model nvidia/llama","type":"rate_limit_error"}}`),
		types.ErrorCodeBadResponseStatusCode,
		http.StatusTooManyRequests,
	)
	c.Set(channelapi.ProviderRateLimited, true)

	public, chain := classifyRelayAttemptFailure(c, raw, nil)

	require.NotNil(t, public)
	require.NotNil(t, chain)
	assert.Equal(t, "provider rate limited", public.Error())
	assert.NotContains(t, public.Error(), "quota")
	assert.Contains(t, chain.Error(), "You exceeded your current quota")
	assert.Equal(t, http.StatusTooManyRequests, chain.StatusCode)
}

func TestClassifyRelayAttemptFailureLetsProxyBusyFallBack(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	raw := types.NewError(errors.New("upstream request failed"), types.ErrorCodeDoRequestFailed)
	c.Set(channelapi.ProxyUnavailable, service.ErrProxyBusy.Error())

	public, chain := classifyRelayAttemptFailure(c, raw, nil)

	require.NotNil(t, public)
	assert.Equal(t, http.StatusServiceUnavailable, public.StatusCode)
	assert.Equal(t, service.ErrProxyBusy.Error(), public.Error())
	assert.Equal(t, public.Error(), chain.Error())
	assert.Empty(t, c.GetString(channelapi.ProxyUnavailable), "the proxy flag must not leak into the next attempt")
	assert.False(t, isTerminalRelayRequestError(public))
	assert.True(t, shouldRetryOtherChannel(c, public))
}

func TestClassifyRelayAttemptFailureReportsModerationInsteadOfContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	gate := newModerationGate(c.Writer, ctx, cancel, false)
	gate.resolve(moderationVerdict{Flagged: true, Reason: "unsafe prompt"})
	raw := types.NewError(context.Canceled, types.ErrorCodeDoRequestFailed)

	public, chain := classifyRelayAttemptFailure(c, raw, gate)

	require.NotNil(t, public)
	assert.Equal(t, types.ErrorCodeSensitiveWordsDetected, public.GetErrorCode())
	assert.Contains(t, public.Error(), "prompt rejected by content moderation: unsafe prompt")
	assert.NotContains(t, public.Error(), "context canceled")
	assert.Equal(t, public.Error(), chain.Error())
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

func TestDiscordRelayFallbackAllowsOnlyPreSubmissionCapacityRejections(t *testing.T) {
	c := nilContextForRetry()
	c.Set("token_name", "discord-bot:12345")
	assert.True(t, channelapi.DiscordRelayMayFallBack(c, http.StatusTooManyRequests))
	assert.True(t, channelapi.DiscordRelayMayFallBack(c, http.StatusServiceUnavailable))
	assert.False(t, channelapi.DiscordRelayMayFallBack(c, http.StatusInternalServerError))
	assert.False(t, channelapi.DiscordRelayMayFallBack(c, http.StatusBadGateway))
	assert.False(t, channelapi.DiscordRelayMayFallBack(c, http.StatusBadRequest))

	ordinary := nilContextForRetry()
	ordinary.Set("token_name", "normal-key")
	assert.False(t, channelapi.DiscordRelayMayFallBack(ordinary, http.StatusTooManyRequests))
}

func TestClassifyRelayAttemptFailureDoesNotReportModerationBlockOnTransportCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	gate := newModerationGate(c.Writer, ctx, cancel, false)
	raw := types.NewError(context.Canceled, types.ErrorCodeDoRequestFailed)

	public, chain := classifyRelayAttemptFailure(c, raw, gate)
	require.NotNil(t, public)
	assert.Equal(t, types.ErrorCodeDoRequestFailed, public.GetErrorCode())
	assert.False(t, isTerminalRelayRequestError(public))
	assert.True(t, shouldRetryOtherChannel(c, public))
	assert.Equal(t, public.Error(), chain.Error())
}

func TestNvidiaFunctionAccessErrorFallsBackWithActionableHint(t *testing.T) {
	rawMessage := "Function '8c5526a6-7ce6-4d65-b5d6-62c72144cf15': Not found for account 'pWB6d_PZHdvFHuzju9pje_XUNW0Iz90jUFNsgtv9w6g'"
	raw := types.NewErrorWithStatusCode(errors.New(rawMessage), types.ErrorCodeBadResponse, http.StatusNotFound)
	assert.False(t, isTerminalRelayRequestError(raw), "provider entitlement failure must not stop model/channel fallback")
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	public, chain := classifyRelayAttemptFailure(c, raw, nil)
	require.NotNil(t, public)
	require.NotNil(t, chain)
	assert.Contains(t, chain.Error(), rawMessage, "fallback chain keeps the real provider error")
	assert.Contains(t, public.Error(), "does not have access to this model")
	assert.NotContains(t, public.Error(), "pWB6d_")
	assert.Contains(t, withUpstreamModelEntitlementHint(rawMessage), "Public API Endpoints")
	assert.Equal(t, "unchanged", withUpstreamModelEntitlementHint("unchanged"))
}
