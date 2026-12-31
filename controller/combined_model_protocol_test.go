package controller

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCombinedModelPublicAliasesReplayMappedVariantsAcrossProtocols(t *testing.T) {
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 10
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })
	for _, tc := range []struct {
		name, path, body, response string
		channelType                int
		format                     types.RelayFormat
	}{
		{"chat", "/v1/chat/completions", `{"model":"PUBLIC","messages":[{"role":"user","content":"hi"}],"provider_extension":{"explicit":false}}`, `{"model":"stable-upstream","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`, constant.ChannelTypeOpenAI, types.RelayFormatOpenAI},
		{"responses", "/v1/responses", `{"model":"PUBLIC","input":"hi","provider_extension":{"explicit":false}}`, `{"id":"resp_fixture","model":"stable-upstream","object":"response","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`, constant.ChannelTypeOpenAI, types.RelayFormatOpenAIResponses},
		{"responses-stream", "/v1/responses", `{"model":"PUBLIC","input":"hi","stream":true,"provider_extension":{"explicit":false}}`, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_fixture\",\"model\":\"stable-upstream\",\"status\":\"completed\",\"provider_extension\":false,\"usage\":{\"input_tokens\":1,\"output_tokens\":1,\"total_tokens\":2}}}\n\n", constant.ChannelTypeOpenAI, types.RelayFormatOpenAIResponses},
		{"claude", "/v1/messages", `{"model":"PUBLIC","messages":[{"role":"user","content":"hi"}],"max_tokens":8,"provider_extension":{"explicit":false}}`, `{"id":"msg_fixture","type":"message","role":"assistant","model":"stable-upstream","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`, constant.ChannelTypeAnthropic, types.RelayFormatClaude},
		{"gemini", "/v1beta/models/PUBLIC:generateContent", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"provider_extension":{"explicit":false}}`, `{"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":1,"candidatesTokenCount":1,"totalTokenCount":2}}`, constant.ChannelTypeGemini, types.RelayFormatGemini},
		{"embedding", "/v1/embeddings", `{"model":"PUBLIC","input":"hi","provider_extension":{"explicit":false}}`, `{"model":"stable-upstream","object":"list","data":[{"object":"embedding","index":0,"embedding":[0.1]}],"usage":{"prompt_tokens":1,"total_tokens":1}}`, constant.ChannelTypeOpenAI, types.RelayFormatEmbedding},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var seen []string
			r := modelWindowRouter(t, func(w http.ResponseWriter, req *http.Request) {
				var body map[string]any
				assert.NoError(t, common.DecodeJson(req.Body, &body))
				assert.Equal(t, map[string]any{"explicit": false}, body["provider_extension"])
				name, _ := body["model"].(string)
				if tc.format == types.RelayFormatGemini {
					assert.NotContains(t, body, "model", "native Gemini model belongs in the URL only")
					name = strings.TrimSuffix(strings.Split(req.URL.Path, "/models/")[1], ":generateContent")
				}
				seen = append(seen, name)
				w.Header().Set("Content-Type", "application/json")
				if name != "stable-upstream" {
					w.WriteHeader(http.StatusPaymentRequired)
					_, _ = io.WriteString(w, `{"error":{"message":"fixture unavailable"}}`)
					return
				}
				if tc.name == "responses-stream" {
					w.Header().Set("Content-Type", "text/event-stream")
				}
				_, _ = io.WriteString(w, tc.response)
			})
			require.NoError(t, model.DB.AutoMigrate(&model.Model{}))
			if tc.format == types.RelayFormatGemini {
				r.POST("/v1beta/models/*path", middleware.Distribute(), func(c *gin.Context) { Relay(c, tc.format) })
			} else if tc.path != "/v1/chat/completions" {
				r.POST(tc.path, middleware.Distribute(), func(c *gin.Context) { Relay(c, tc.format) })
			}
			aliases := []string{"deepseek-v4.1-flash", "deepseek-v4.1-flash:free", "deepseek-v4.1-flash-1214"}
			settings := dto.ChannelSettings{PassThroughBodyEnabled: true, CombinedModels: map[string]dto.CombinedModel{}}
			for _, alias := range aliases {
				settings.CombinedModels[alias] = dto.CombinedModel{Variants: []dto.CombinedModelVariant{{Model: "small", MaxContextTokens: 1}, {Model: "fast", MaxContextTokens: 64000}, {Model: "stable", MaxContextTokens: 128000}}}
			}
			settingsJSON, err := common.Marshal(settings)
			require.NoError(t, err)
			mapping := `{"deepseek-v4.1-flash":"wrong-legacy-target","deepseek-v4.1-flash:free":"wrong-legacy-target","deepseek-v4.1-flash-1214":"wrong-legacy-target","fast":"fast-upstream","stable":"stable-upstream"}`
			require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Updates(map[string]any{"type": tc.channelType, "setting": string(settingsJSON), "model_mapping": mapping}).Error)
			channel, err := model.GetChannelById(954, true)
			require.NoError(t, err)
			require.NoError(t, channel.ValidateSettings())
			require.NoError(t, channel.UpdateAbilities(nil))
			require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"deepseek-v4.1-flash":0,"deepseek-v4.1-flash:free":0,"deepseek-v4.1-flash-1214":0}`))
			for _, alias := range aliases {
				seen = nil
				req := httptest.NewRequest(http.MethodPost, strings.ReplaceAll(tc.path, "PUBLIC", alias), strings.NewReader(strings.ReplaceAll(tc.body, "PUBLIC", alias)))
				req.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)
				require.Equal(t, http.StatusOK, w.Code, "%s: %s", alias, w.Body.String())
				assert.Equal(t, []string{"fast-upstream", "stable-upstream"}, seen)
				var consume model.Log
				require.NoError(t, model.LOG_DB.Where("type = ?", model.LogTypeConsume).Last(&consume).Error)
				assert.Equal(t, alias, consume.ModelName, "public and billing identity must survive URL parsing and fallback")
				if tc.format != types.RelayFormatGemini {
					assert.Contains(t, w.Body.String(), `"model":"`+alias+`"`)
				}
			}
		})
	}
}
