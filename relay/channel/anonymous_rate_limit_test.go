package channel

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAnonymous429IsReturnedAndNextRequestHonorsCooldown(t *testing.T) {
	service.InitHttpClient()
	// An absent option is the default-off state for proxy-pool selection.
	assert.NotEqual(t, "true", common.OptionMap["ProxyPoolEnabled"])

	const channelID = 902119
	var requestCount atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestCount.Add(1)
		w.Header().Set("Retry-After", "90")
		w.Header().Set("X-Upstream-Limit", "preserved")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"message":"slow down"}}`)
	}))
	defer server.Close()

	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{
		ChannelId: channelID, ChannelType: constant.ChannelTypeKiloCodeAnon,
		ChannelBaseUrl: server.URL,
	}}
	makeContext := func() *gin.Context {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader("{}"))
		return ctx
	}

	firstContext := makeContext()
	firstRequest, err := http.NewRequest(http.MethodPost, server.URL, strings.NewReader("{}"))
	require.NoError(t, err)
	firstResponse, err := doRequest(firstContext, firstRequest, info)
	require.NoError(t, err)
	require.NotNil(t, firstResponse)
	assert.Equal(t, http.StatusTooManyRequests, firstResponse.StatusCode)
	assert.Equal(t, "90", firstResponse.Header.Get("Retry-After"))
	assert.Equal(t, "preserved", firstResponse.Header.Get("X-Upstream-Limit"))
	assert.Equal(t, "90", firstContext.Writer.Header().Get("Retry-After"))
	body, err := io.ReadAll(firstResponse.Body)
	require.NoError(t, err)
	assert.JSONEq(t, `{"error":{"message":"slow down"}}`, string(body))
	assert.NoError(t, firstResponse.Body.Close())

	secondContext := makeContext()
	secondRequest, err := http.NewRequest(http.MethodPost, server.URL, strings.NewReader("{}"))
	require.NoError(t, err)
	secondResponse, err := doRequest(secondContext, secondRequest, info)
	require.NoError(t, err)
	require.NotNil(t, secondResponse)
	defer secondResponse.Body.Close()
	assert.Equal(t, http.StatusTooManyRequests, secondResponse.StatusCode)
	assert.NotEmpty(t, secondResponse.Header.Get("Retry-After"))
	assert.EqualValues(t, 1, requestCount.Load(), "requests during cooldown must not be sent through another exit")
	assert.True(t, secondContext.GetBool(service.AnonymousRateLimitContextKey))
}
