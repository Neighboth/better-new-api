package openai

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

// streamOnlyConfigured reports whether the selected channel only supports
// streaming upstream requests.
func streamOnlyConfigured(info *relaycommon.RelayInfo) bool {
	if info == nil || info.ChannelSetting.Capabilities == nil {
		return false
	}
	return info.ChannelSetting.Capabilities.StreamOnly
}

type aggregateToolCall struct {
	index int
	id    string
	typ   string
	name  string
	args  strings.Builder
}

type aggregateChoice struct {
	index        int
	content      strings.Builder
	reasoning    strings.Builder
	finishReason string
	toolCalls    map[int]*aggregateToolCall
	toolOrder    []int
}

func (c *aggregateChoice) applyDelta(delta *dto.ChatCompletionsStreamResponseChoice) {
	if delta == nil {
		return
	}
	c.content.WriteString(delta.Delta.GetContentString())
	c.reasoning.WriteString(delta.Delta.GetReasoningContent())
	if delta.FinishReason != nil && *delta.FinishReason != "" {
		c.finishReason = *delta.FinishReason
	}
	for _, tc := range delta.Delta.ToolCalls {
		idx := len(c.toolOrder)
		if tc.Index != nil {
			idx = *tc.Index
		}
		acc, ok := c.toolCalls[idx]
		if !ok {
			acc = &aggregateToolCall{index: idx, typ: "function"}
			c.toolCalls[idx] = acc
			c.toolOrder = append(c.toolOrder, idx)
		}
		if tc.ID != "" {
			acc.id = tc.ID
		}
		if typ, ok := tc.Type.(string); ok && typ != "" {
			acc.typ = typ
		}
		if tc.Function.Name != "" && acc.name == "" {
			acc.name = tc.Function.Name
		}
		if tc.Function.Arguments != "" {
			acc.args.WriteString(tc.Function.Arguments)
		}
	}
}

// OaiStreamToNonStreamHandler serves a non-stream chat completion client from
// an upstream channel that only supports streaming. It buffers the SSE chunks
// and emits one regular chat completion response in the client's relay format.
func OaiStreamToNonStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		return nil, types.NewOpenAIError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}
	defer service.CloseResponseBodyGracefully(resp)

	scanner := helper.NewStreamScanner(resp.Body)
	id := ""
	responseModel := ""
	var createdAt int64
	var streamUsage *dto.Usage
	choices := map[int]*aggregateChoice{}
	choiceOrder := []int{}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var chunk dto.ChatCompletionsStreamResponse
		if err := common.UnmarshalJsonStr(data, &chunk); err != nil {
			continue
		}
		if chunk.Id != "" {
			id = chunk.Id
		}
		if chunk.Created > 0 {
			createdAt = chunk.Created
		}
		if chunk.Model != "" {
			responseModel = chunk.Model
		}
		if chunk.Usage != nil && service.ValidUsage(chunk.Usage) {
			streamUsage = chunk.Usage
		}
		for i := range chunk.Choices {
			choice := &chunk.Choices[i]
			acc, ok := choices[choice.Index]
			if !ok {
				acc = &aggregateChoice{index: choice.Index, toolCalls: map[int]*aggregateToolCall{}}
				choices[choice.Index] = acc
				choiceOrder = append(choiceOrder, choice.Index)
			}
			acc.applyDelta(choice)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeReadResponseBodyFailed, http.StatusBadGateway)
	}
	if len(choiceOrder) == 0 {
		return nil, types.NewOpenAIError(fmt.Errorf("upstream returned no stream chunks"), types.ErrorCodeBadResponseBody, http.StatusBadGateway)
	}

	if id == "" {
		id = fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano())
	}
	if createdAt == 0 {
		createdAt = time.Now().Unix()
	}
	if responseModel == "" {
		responseModel = info.UpstreamModelName
	}

	responseChoices := make([]map[string]any, 0, len(choiceOrder))
	for _, idx := range choiceOrder {
		acc := choices[idx]
		message := map[string]any{
			"role":    "assistant",
			"content": acc.content.String(),
		}
		if acc.reasoning.Len() > 0 {
			message["reasoning_content"] = acc.reasoning.String()
		}
		if len(acc.toolOrder) > 0 {
			toolCalls := make([]map[string]any, 0, len(acc.toolOrder))
			for _, toolIdx := range acc.toolOrder {
				tc := acc.toolCalls[toolIdx]
				toolCalls = append(toolCalls, map[string]any{
					"id":   tc.id,
					"type": tc.typ,
					"function": map[string]any{
						"name":      tc.name,
						"arguments": tc.args.String(),
					},
				})
			}
			message["tool_calls"] = toolCalls
		}
		finishReason := acc.finishReason
		if finishReason == "" {
			if len(acc.toolOrder) > 0 {
				finishReason = "tool_calls"
			} else {
				finishReason = "stop"
			}
		}
		responseChoices = append(responseChoices, map[string]any{
			"index":         idx,
			"message":       message,
			"finish_reason": finishReason,
		})
	}

	body := map[string]any{
		"id":      id,
		"object":  "chat.completion",
		"created": createdAt,
		"model":   responseModel,
		"choices": responseChoices,
	}
	if streamUsage != nil {
		body["usage"] = streamUsage
	}
	bodyBytes, err := common.Marshal(body)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	// Reuse the regular non-stream handler for usage post-processing, model
	// rewriting and response conversion to the client's relay format.
	synthetic := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewReader(bodyBytes)),
	}
	return OpenaiHandler(c, info, synthetic)
}
