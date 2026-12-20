package claude

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

func isEventStreamResponse(resp *http.Response) bool {
	if resp == nil {
		return false
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type"))), "text/event-stream")
}

// claudeStreamBlock accumulates one content block of a streamed Claude
// message: the start event carries the block type and identity, the deltas
// carry the actual content.
type claudeStreamBlock struct {
	start     dto.ClaudeMediaMessage
	text      strings.Builder
	toolInput strings.Builder
	thinking  strings.Builder
	signature strings.Builder
}

func (b *claudeStreamBlock) applyDelta(delta *dto.ClaudeMediaMessage) {
	if delta == nil {
		return
	}
	switch delta.Type {
	case "text_delta":
		b.text.WriteString(delta.GetText())
	case "input_json_delta":
		if delta.PartialJson != nil {
			b.toolInput.WriteString(*delta.PartialJson)
		}
	case "thinking_delta":
		if delta.Thinking != nil {
			b.thinking.WriteString(*delta.Thinking)
		}
	case "signature_delta":
		b.signature.WriteString(delta.Signature)
	}
}

// materialize folds every accumulated delta back into the block fields the
// Claude message API expects.
func (b *claudeStreamBlock) materialize() dto.ClaudeMediaMessage {
	block := b.start
	if b.text.Len() > 0 {
		block.SetText(b.start.GetText() + b.text.String())
	}
	if b.toolInput.Len() > 0 {
		var input any
		if err := common.UnmarshalJsonStr(b.toolInput.String(), &input); err == nil {
			block.Input = input
		}
	}
	if b.thinking.Len() > 0 {
		merged := ""
		if b.start.Thinking != nil {
			merged = *b.start.Thinking
		}
		merged += b.thinking.String()
		block.Thinking = &merged
	}
	if b.signature.Len() > 0 {
		block.Signature = b.start.Signature + b.signature.String()
	}
	return block
}

// claudeStreamAggregator rebuilds one complete Claude message from the SSE
// events of a streamed upstream response.
type claudeStreamAggregator struct {
	id         string
	model      string
	stopReason string
	usage      *dto.ClaudeUsage
	blocks     map[int]*claudeStreamBlock
	order      []int
	sawMessage bool
}

func (a *claudeStreamAggregator) apply(event *dto.ClaudeResponse) {
	switch event.Type {
	case "message_start":
		if event.Message == nil {
			return
		}
		a.sawMessage = true
		if event.Message.Id != "" {
			a.id = event.Message.Id
		}
		if event.Message.Model != "" {
			a.model = event.Message.Model
		}
		if event.Message.Usage != nil {
			if a.usage == nil {
				a.usage = &dto.ClaudeUsage{}
			}
			// message_start carries the input side; output tokens are
			// reported by the final message_delta.
			a.usage.InputTokens = event.Message.Usage.InputTokens
			a.usage.CacheCreationInputTokens = event.Message.Usage.CacheCreationInputTokens
			a.usage.CacheReadInputTokens = event.Message.Usage.CacheReadInputTokens
			a.usage.CacheCreation = event.Message.Usage.CacheCreation
			a.usage.ClaudeCacheCreation5mTokens = event.Message.Usage.ClaudeCacheCreation5mTokens
			a.usage.ClaudeCacheCreation1hTokens = event.Message.Usage.ClaudeCacheCreation1hTokens
		}
	case "content_block_start":
		if event.ContentBlock == nil {
			return
		}
		index := event.GetIndex()
		if _, ok := a.blocks[index]; !ok {
			a.order = append(a.order, index)
		}
		a.blocks[index] = &claudeStreamBlock{start: *event.ContentBlock}
	case "content_block_delta":
		if block, ok := a.blocks[event.GetIndex()]; ok {
			block.applyDelta(event.Delta)
		}
	case "message_delta":
		if event.Delta != nil && event.Delta.StopReason != nil {
			a.stopReason = *event.Delta.StopReason
		}
		if event.Usage != nil {
			if a.usage == nil {
				a.usage = &dto.ClaudeUsage{}
			}
			a.usage.OutputTokens = event.Usage.OutputTokens
			if event.Usage.ServerToolUse != nil {
				a.usage.ServerToolUse = event.Usage.ServerToolUse
			}
		}
	}
}

// response returns the finished message. A stream that ended before the final
// message_delta is incomplete and must not be billed as a full answer.
func (a *claudeStreamAggregator) response() (*dto.ClaudeResponse, error) {
	if !a.sawMessage || a.stopReason == "" {
		return nil, fmt.Errorf("upstream stream ended before a complete message")
	}
	content := make([]dto.ClaudeMediaMessage, 0, len(a.order))
	for _, index := range a.order {
		content = append(content, a.blocks[index].materialize())
	}
	if a.usage == nil {
		a.usage = &dto.ClaudeUsage{}
	}
	return &dto.ClaudeResponse{
		Id:         a.id,
		Type:       "message",
		Role:       "assistant",
		Model:      a.model,
		Content:    content,
		StopReason: a.stopReason,
		Usage:      a.usage,
	}, nil
}

// ClaudeStreamToNonStreamHandler serves a non-stream client request from a
// stream-only Claude channel. It buffers the upstream SSE events into one
// Claude message and reuses ClaudeHandler for usage accounting and the
// conversion into the client's relay format.
func ClaudeStreamToNonStreamHandler(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (*dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		return nil, types.NewError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse)
	}
	defer service.CloseResponseBodyGracefully(resp)

	scanner := helper.NewStreamScanner(resp.Body)
	aggregator := &claudeStreamAggregator{blocks: map[int]*claudeStreamBlock{}}
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var event dto.ClaudeResponse
		if err := common.UnmarshalJsonStr(data, &event); err != nil {
			continue
		}
		if claudeError := event.GetClaudeError(); claudeError != nil && claudeError.Type != "" {
			return nil, types.WithClaudeError(*claudeError, http.StatusInternalServerError)
		}
		aggregator.apply(&event)
	}
	if err := scanner.Err(); err != nil {
		return nil, types.NewError(err, types.ErrorCodeReadResponseBodyFailed)
	}
	response, err := aggregator.response()
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
	}
	if response.Model != "" {
		info.UpstreamModelName = response.Model
	}
	body, err := common.Marshal(response)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
	}
	synthetic := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewReader(body)),
	}
	return ClaudeHandler(c, synthetic, info)
}
