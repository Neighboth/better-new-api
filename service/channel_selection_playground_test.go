package service

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestPlaygroundAgentHeaderAllowsSub2APIResponsesConversion(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/pg/chat/completions", nil)
	c.Request.Header.Set("User-Agent", "codex_cli_rs/0.1")
	param := RetryParam{Ctx: c, RequestPath: "/pg/chat/completions", ModelName: "fixture-model"}
	opts := param.SelectionOptions()
	assert.True(t, opts.IsAgentClient)
	assert.True(t, opts.AllowChatToResponses, "conversion does not require Playground's tool toggle")
	channel := &model.Channel{Type: constant.ChannelTypeSub2API}
	channel.SetSetting(dto.ChannelSettings{Capabilities: &dto.ChannelCapabilities{EndpointMode: "responses_only", StreamOnly: true, AgentOnly: true}})
	assert.True(t, model.ChannelSupportsSelection(channel, opts))
	c.Request.Header.Del("User-Agent")
	assert.False(t, model.ChannelSupportsSelection(channel, param.SelectionOptions()), "ordinary chat must still respect agent-only access")
}
