package gemini

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
)

func isEventStreamResponse(resp *http.Response) bool {
	if resp == nil {
		return false
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type"))), "text/event-stream")
}

// geminiStreamCandidate is the merged state of one candidate across the SSE
// chunks of a streamed generateContent response.
type geminiStreamCandidate struct {
	role          string
	parts         []dto.GeminiPart
	finishReason  *string
	safetyRatings []dto.GeminiChatSafetyRating
	grounding     *dto.GeminiGroundingMetadata
}

// appendPart folds a streamed part into the candidate. Streaming emits one
// plain text part per chunk while a non-stream response carries a single part,
// so consecutive plain text parts are concatenated back together.
func (c *geminiStreamCandidate) appendPart(part dto.GeminiPart) {
	if len(c.parts) > 0 && c.parts[len(c.parts)-1].Thought == part.Thought &&
		isPlainGeminiTextPart(&c.parts[len(c.parts)-1]) && isPlainGeminiTextPart(&part) {
		c.parts[len(c.parts)-1].Text += part.Text
		return
	}
	c.parts = append(c.parts, part)
}

// isPlainGeminiTextPart reports whether a part carries nothing but text, which
// makes it safe to concatenate with the previous streamed part.
func isPlainGeminiTextPart(part *dto.GeminiPart) bool {
	return part.InlineData == nil && part.FunctionCall == nil && part.FunctionResponse == nil &&
		part.ExecutableCode == nil && part.CodeExecutionResult == nil && part.FileData == nil &&
		len(part.ThoughtSignature) == 0
}

// geminiStreamAggregator rebuilds one complete Gemini chat response from the
// SSE chunks of a streamed upstream response. Every chunk carries only the
// parts generated for that chunk, so parts are appended in arrival order and
// the last scalar value wins.
type geminiStreamAggregator struct {
	candidates     map[int64]*geminiStreamCandidate
	order          []int64
	promptFeedback *dto.GeminiChatPromptFeedback
	usage          *dto.GeminiUsageMetadata
	sawUsage       bool
	sawFinish      bool
	sawBlock       bool
}

func newGeminiStreamAggregator() *geminiStreamAggregator {
	return &geminiStreamAggregator{candidates: map[int64]*geminiStreamCandidate{}}
}

func (a *geminiStreamAggregator) apply(chunk *dto.GeminiChatResponse) {
	if chunk.PromptFeedback != nil {
		a.promptFeedback = chunk.PromptFeedback
		if chunk.PromptFeedback.BlockReason != nil {
			a.sawBlock = true
		}
	}
	if chunk.HasUsageMetadata {
		a.usage = &chunk.UsageMetadata
		a.sawUsage = true
	}
	for _, candidate := range chunk.Candidates {
		entry, ok := a.candidates[candidate.Index]
		if !ok {
			entry = &geminiStreamCandidate{}
			a.candidates[candidate.Index] = entry
			a.order = append(a.order, candidate.Index)
		}
		if candidate.Content.Role != "" {
			entry.role = candidate.Content.Role
		}
		for _, part := range candidate.Content.Parts {
			entry.appendPart(part)
		}
		if candidate.FinishReason != nil {
			entry.finishReason = candidate.FinishReason
			a.sawFinish = true
		}
		if len(candidate.SafetyRatings) > 0 {
			entry.safetyRatings = candidate.SafetyRatings
		}
		if candidate.GroundingMetadata != nil {
			entry.grounding = candidate.GroundingMetadata
		}
	}
}

// response returns the merged response. A stream that ended without a
// candidate finishReason, usage metadata or a prompt block is truncated, and a
// truncated answer must never be billed as a complete one.
func (a *geminiStreamAggregator) response() (*dto.GeminiChatResponse, error) {
	if !a.sawFinish && !a.sawUsage && !a.sawBlock {
		return nil, errors.New("upstream stream ended before a complete response")
	}
	candidates := make([]dto.GeminiChatCandidate, 0, len(a.order))
	for _, index := range a.order {
		entry := a.candidates[index]
		parts := entry.parts
		if parts == nil {
			parts = []dto.GeminiPart{}
		}
		safetyRatings := entry.safetyRatings
		if safetyRatings == nil {
			safetyRatings = []dto.GeminiChatSafetyRating{}
		}
		candidates = append(candidates, dto.GeminiChatCandidate{
			Content:           dto.GeminiChatContent{Role: entry.role, Parts: parts},
			FinishReason:      entry.finishReason,
			Index:             index,
			SafetyRatings:     safetyRatings,
			GroundingMetadata: entry.grounding,
		})
	}
	merged := &dto.GeminiChatResponse{
		Candidates:     candidates,
		PromptFeedback: a.promptFeedback,
	}
	if a.usage != nil {
		merged.UsageMetadata = *a.usage
		merged.HasUsageMetadata = true
	}
	return merged, nil
}

// GeminiStreamToNonStreamResponse buffers an upstream Gemini SSE stream into a
// single JSON response so the non-stream handlers can serve a non-stream
// client on a stream-only channel. The upstream response body is closed here;
// the returned response carries a fresh JSON body.
func GeminiStreamToNonStreamResponse(resp *http.Response) (*http.Response, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		return nil, types.NewOpenAIError(errors.New("invalid response"), types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}
	defer service.CloseResponseBodyGracefully(resp)

	aggregator := newGeminiStreamAggregator()
	scanner := helper.NewStreamScanner(resp.Body)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var chunk dto.GeminiChatResponse
		if err := common.UnmarshalJsonStr(data, &chunk); err != nil {
			continue
		}
		aggregator.apply(&chunk)
	}
	if err := scanner.Err(); err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeReadResponseBodyFailed, http.StatusInternalServerError)
	}
	merged, err := aggregator.response()
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	body, err := common.Marshal(merged)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewReader(body)),
	}, nil
}
