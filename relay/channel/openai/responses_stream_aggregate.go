package openai

import (
	"bufio"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

// OaiResponsesBufferedStreamHandler serves a non-stream Responses client from
// an upstream streaming response. It buffers all SSE events and emits one
// completed Responses API JSON object instead of streaming events to the client.
func OaiResponsesBufferedStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		return nil, types.NewOpenAIError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}
	defer service.CloseResponseBodyGracefully(resp)

	accumulator := relayconvert.NewResponsesBufferedAccumulator()
	var finalResponse *dto.OpenAIResponsesResponse
	var streamErr *types.NewAPIError

	scanner := helper.NewStreamScanner(resp.Body)
	scanner.Split(bufio.ScanLines)
	for scanner.Scan() {
		line := scanner.Text()
		if len(line) < 6 || line[:5] != "data:" {
			continue
		}
		data := strings.TrimSpace(line[5:])
		if data == "" {
			continue
		}
		if data == "[DONE]" {
			break
		}

		var streamResp dto.ResponsesStreamResponse
		if err := common.UnmarshalJsonStr(data, &streamResp); err != nil {
			logger.LogError(c, "failed to unmarshal buffered responses stream event: "+err.Error())
			streamErr = types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
			break
		}
		accumulator.ProcessEvent(&streamResp)
		switch streamResp.Type {
		case "response.completed", "response.done":
			finalResponse = streamResp.Response
		case "response.incomplete":
			finalResponse = streamResp.Response
			if finalResponse == nil {
				finalResponse = &dto.OpenAIResponsesResponse{}
			}
			if len(finalResponse.Status) == 0 {
				finalResponse.Status = []byte(`"incomplete"`)
			}
		case "response.failed", "response.error", "response.cancelled", "response.canceled":
			if streamResp.Response != nil {
				if oaiErr := streamResp.Response.GetOpenAIError(); oaiErr != nil && oaiErr.Type != "" {
					streamErr = types.WithOpenAIError(*oaiErr, http.StatusBadGateway)
					break
				}
			}
			streamErr = types.NewOpenAIError(fmt.Errorf("responses stream error: %s", streamResp.Type), types.ErrorCodeBadResponse, http.StatusBadGateway)
		}
		if streamErr != nil || finalResponse != nil {
			break
		}
	}
	if streamErr != nil {
		return nil, streamErr
	}
	if err := scanner.Err(); err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusBadGateway)
	}

	if finalResponse == nil {
		id := helper.GetResponseID(c)
		if id == "" {
			id = fmt.Sprintf("resp_%d", time.Now().UnixNano())
		}
		finalResponse = &dto.OpenAIResponsesResponse{
			ID:        id,
			Object:    "response",
			CreatedAt: int(time.Now().Unix()),
			Model:     info.UpstreamModelName,
			Status:    []byte(`"completed"`),
		}
	}
	accumulator.SupplementResponseOutput(finalResponse)
	if finalResponse.ID == "" {
		finalResponse.ID = helper.GetResponseID(c)
	}
	if finalResponse.Model == "" {
		finalResponse.Model = info.UpstreamModelName
	}

	usage := &dto.Usage{}
	if finalResponse.Usage != nil {
		usage.PromptTokens = finalResponse.Usage.InputTokens
		usage.CompletionTokens = finalResponse.Usage.OutputTokens
		usage.TotalTokens = finalResponse.Usage.TotalTokens
		if finalResponse.Usage.InputTokensDetails != nil {
			usage.PromptTokensDetails.CachedTokens = finalResponse.Usage.InputTokensDetails.CachedTokens
			usage.PromptTokensDetails.CacheWriteTokens = finalResponse.Usage.InputTokensDetails.CacheWriteTokens
		}
	}
	if usage.CompletionTokens == 0 && usage.TotalTokens > usage.PromptTokens {
		usage.CompletionTokens = usage.TotalTokens - usage.PromptTokens
	}
	if usage.CompletionTokens == 0 {
		text := service.ExtractOutputTextFromResponses(finalResponse)
		if text != "" {
			usage.CompletionTokens = service.CountTextToken(text, info.UpstreamModelName)
		}
	}
	if usage.PromptTokens == 0 && usage.CompletionTokens != 0 {
		usage.PromptTokens = info.GetEstimatePromptTokens()
	}
	usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens

	for _, output := range finalResponse.Output {
		switch output.Type {
		case dto.BuildInCallWebSearchCall:
			info.CountBillableToolCall(dto.BuildInCallWebSearchCall, "")
		case dto.BuildInCallFileSearchCall:
			info.CountBillableToolCall(dto.BuildInCallFileSearchCall, "")
		case dto.BuildInCallFunctionCall:
			info.CountBillableToolCall(dto.BuildInCallFunctionCall, output.Name)
		}
	}
	imageCounter := &relaycommon.ImageGenerationCallCounter{}
	if !relaycommon.IsNonBillableResponsesStatus(finalResponse.Status) {
		for i := range finalResponse.Output {
			idx := i
			imageCounter.Observe(&finalResponse.Output[i], &idx)
		}
	}
	imageCounter.Commit(info)

	responseBody, err := common.Marshal(finalResponse)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeJsonMarshalFailed, http.StatusInternalServerError)
	}
	resp.Header.Set("Content-Type", "application/json")
	service.IOCopyBytesGracefully(c, resp, responseBody)
	return usage, nil
}
