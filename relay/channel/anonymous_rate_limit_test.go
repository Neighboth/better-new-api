package channel

import (
	"io"
	"net"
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
		ChannelId: server.Listener.Addr().(*net.TCPAddr).Port, ChannelType: constant.ChannelTypeKiloCodeAnon,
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

func TestRelay429StopsOtherChannelsForSameProvider(t *testing.T) {
	service.InitHttpClient()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "90001")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	for _, ch := range []int{constant.ChannelTypeOpenAI, constant.ChannelTypeKiloCodeAnon} {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequest(http.MethodPost, "/relay", strings.NewReader("{}"))
		info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelId: ch + 80500, ChannelType: ch, ChannelBaseUrl: server.URL}}
		req, err := http.NewRequest(http.MethodPost, server.URL+"/messages", strings.NewReader("{}"))
		require.NoError(t, err)
		resp, err := doRequest(ctx, req, info)
		require.NoError(t, err)
		require.NotNil(t, resp)
		assert.Equal(t, http.StatusTooManyRequests, resp.StatusCode)
		assert.NoError(t, resp.Body.Close())
		assert.True(t, ctx.GetBool(ProviderRateLimited))
		assert.Equal(t, "90001", ctx.Writer.Header().Get("Retry-After"))
	}
	assert.EqualValues(t, 1, calls.Load())
}

func TestRelay429WorkerUsesOriginalProviderForCooldown(t *testing.T) {
	var calls atomic.Int32
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "90001")
		w.WriteHeader(429)
	}))
	defer worker.Close()
	target := httptest.NewRequest(http.MethodGet, "https://provider.invalid:"+strings.Split(worker.URL, ":")[2], nil)
	req, err := http.NewRequest(http.MethodGet, worker.URL, nil)
	require.NoError(t, err)
	resp, err := service.DoRelayRequest(worker.Client(), req, target.URL)
	require.NoError(t, err)
	assert.Equal(t, 429, resp.StatusCode)
	require.NoError(t, resp.Body.Close())
	_, err = service.DoProviderRequest(worker.Client(), &http.Request{Method: http.MethodGet, URL: target.URL})
	var limited *service.WebRateLimitError
	require.ErrorAs(t, err, &limited)
	assert.EqualValues(t, 90001, limited.Seconds)
	assert.Nil(t, service.ProviderCooldown(req.URL))
	assert.EqualValues(t, 1, calls.Load())
}

func TestRelayProxyConnect429IsNotATransportFailure(t *testing.T) {
	service.InitHttpClient()
	var calls atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, http.MethodConnect, r.Method)
		w.Header().Set("Retry-After", "180")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer proxy.Close()
	for i := 0; i < 2; i++ {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequest(http.MethodPost, "/relay", strings.NewReader("{}"))
		info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 90042 + i, ChannelType: constant.ChannelTypeOpenAI}}
		info.ChannelSetting.Proxy = proxy.URL
		req, err := http.NewRequest(http.MethodPost, "https://provider.invalid:"+strings.Split(proxy.URL, ":")[2], strings.NewReader("{}"))
		require.NoError(t, err)
		resp, err := doRequest(ctx, req, info)
		require.NoError(t, err)
		require.NotNil(t, resp)
		assert.Equal(t, 429, resp.StatusCode)
		assert.NoError(t, resp.Body.Close())
		assert.Equal(t, "180", ctx.Writer.Header().Get("Retry-After"))
	}
	assert.EqualValues(t, 1, calls.Load())
}
