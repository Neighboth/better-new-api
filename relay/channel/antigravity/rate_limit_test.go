package antigravity

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type quotaTransport func(*http.Request) (*http.Response, error)

var quotaFixtureID atomic.Uint32

func (f quotaTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestQuotaResponseDoesNotChangeEnvironment(t *testing.T) {
	service.InitHttpClient()
	client := service.GetHttpClient()
	before := client.Transport
	t.Cleanup(func() { client.Transport = before })
	var hosts []string
	client.Transport = quotaTransport(func(r *http.Request) (*http.Response, error) {
		hosts = append(hosts, r.URL.Host)
		return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"80"}}, Body: http.NoBody}, nil
	})
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/relay", strings.NewReader("{}"))
	host := fmt.Sprintf("cloudcode-pa.googleapis.com.example-%d.invalid", quotaFixtureID.Add(1))
	base := "https://" + host
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: base, ApiKey: "fixture"}}
	r, err := (&Adaptor{}).DoRequest(ctx, info, strings.NewReader("{}"))
	require.NoError(t, err)
	resp := r.(*http.Response)
	defer resp.Body.Close()
	assert.Equal(t, 429, resp.StatusCode)
	assert.True(t, ctx.GetBool(channel.ProviderRateLimited))
	assert.Equal(t, base, info.ChannelBaseUrl)
	assert.Equal(t, []string{host}, hosts)
}
