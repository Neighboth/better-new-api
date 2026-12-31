package controller

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/relay"
	taskaepi "github.com/QuantumNous/new-api/relay/channel/task/aepi"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	hosttypes "github.com/QuantumNous/new-api/types"

	"github.com/samber/lo"
	"github.com/tidwall/gjson"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

type testResult struct {
	context     *gin.Context
	localErr    error
	newAPIError *types.NewAPIError
	message     string
	respBody    []byte
}

func normalizeChannelTestEndpoint(channel *model.Channel, endpointType string) string {
	normalized := strings.TrimSpace(endpointType)
	if normalized != "" {
		return normalized
	}
	if channel != nil && channel.Type == constant.ChannelTypeCodex {
		return string(constant.EndpointTypeOpenAIResponse)
	}
	if channel != nil {
		capabilities := channel.GetSetting().Capabilities
		if capabilities != nil && capabilities.NormalizedEndpointMode() == dto.ChannelEndpointModeResponsesOnly {
			return string(constant.EndpointTypeOpenAIResponse)
		}
	}
	return normalized
}

func resolveChannelTestUserID(c *gin.Context) (int, error) {
	if c != nil {
		if userID := c.GetInt("id"); userID > 0 {
			return userID, nil
		}
	}

	var rootUser model.User
	if err := model.DB.Select("id").Where("role = ?", common.RoleRootUser).First(&rootUser).Error; err != nil {
		return 0, fmt.Errorf("failed to resolve channel test user: %w", err)
	}
	if rootUser.Id == 0 {
		return 0, errors.New("failed to resolve channel test user")
	}
	return rootUser.Id, nil
}

func testChannel(ctx context.Context, channel *model.Channel, testUserID int, testModel string, endpointType string, isStream bool) testResult {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, channelTestBudget(channel, testModel, endpointType))
	defer cancel()
	res := testChannelInternal(ctx, channel, testUserID, testModel, endpointType, isStream, "")
	if res.localErr != nil && ctx.Err() == nil {
		errStr := withUpstreamModelEntitlementHint(res.localErr.Error())
		fallbackVoice := ""
		if strings.Contains(errStr, "Supported:") {
			idx := strings.Index(errStr, "Supported:")
			after := errStr[idx+len("Supported:"):]
			parts := strings.FieldsFunc(after, func(r rune) bool {
				return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '.' || r == '"' || r == '\''
			})
			if len(parts) > 0 && len(parts[0]) > 0 {
				fallbackVoice = parts[0]
			}
		} else if strings.Contains(strings.ToLower(errStr), "invalid_voice") ||
			strings.Contains(strings.ToLower(errStr), "voice 'alloy' not found") ||
			strings.Contains(strings.ToLower(errStr), "either ref_audio or voice must be provided") {
			if strings.Contains(strings.ToLower(testModel), "mistral") || strings.Contains(strings.ToLower(testModel), "voxtral") {
				fallbackVoice = "en_paul_neutral"
			} else {
				fallbackVoice = "male"
			}
		}

		if strings.Contains(strings.ToLower(errStr), "kurdish") ||
			strings.Contains(strings.ToLower(errStr), "central kurdish") ||
			strings.Contains(strings.ToLower(errStr), "ckb") ||
			strings.Contains(strings.ToLower(errStr), "unsupported_language") ||
			strings.Contains(strings.ToLower(errStr), "latin script") {
			retryRes := testChannelInternal(ctx, channel, testUserID, testModel, endpointType, isStream, "male")
			if retryRes.localErr == nil {
				return retryRes
			}
		}

		if fallbackVoice != "" {
			retryRes := testChannelInternal(ctx, channel, testUserID, testModel, endpointType, isStream, fallbackVoice)
			if retryRes.localErr == nil {
				return retryRes
			}
		}
	}
	return res
}

// Each dashboard test is bounded independently of ordinary relay timeouts.
// Provider submission and polling requests use shorter child deadlines.
func channelTestBudget(channel *model.Channel, modelName, endpoint string) time.Duration {
	if strings.TrimSpace(modelName) == "" && channel != nil {
		if channel.TestModel != nil {
			modelName = *channel.TestModel
		}
		if modelName == "" && len(channel.GetModels()) > 0 {
			modelName = channel.GetModels()[0]
		}
	}
	lower := strings.ToLower(modelName)
	switch {
	case endpoint == string(constant.EndpointTypeOpenAIVideo):
		return 15 * time.Minute
	case endpoint == string(constant.EndpointTypeImageGeneration):
		return 8 * time.Minute
	case strings.HasPrefix(endpoint, "audio-"):
		return 5 * time.Minute
	case channel != nil && channel.Type == constant.ChannelTypeAepi:
		if isAepiImageTestModel(lower) {
			return 8 * time.Minute
		}
		return 15 * time.Minute
	case strings.Contains(lower, "video"), strings.Contains(lower, "sora"), strings.Contains(lower, "veo"), strings.Contains(lower, "seedance"):
		return 15 * time.Minute
	case strings.Contains(lower, "image"), strings.Contains(lower, "dall-e"), strings.Contains(lower, "flux"), strings.Contains(lower, "seedream"):
		return 8 * time.Minute
	default:
		return 3 * time.Minute
	}
}

func testChannelInternal(ctx context.Context, channel *model.Channel, testUserID int, testModel string, endpointType string, isStream bool, overrideVoice string, customPrompt ...string) testResult {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancelTest := context.WithTimeout(ctx, channelTestBudget(channel, testModel, endpointType))
	defer cancelTest()
	if err := ctx.Err(); err != nil {
		return testResult{localErr: err}
	}
	tik := time.Now()
	var unsupportedTestChannelTypes = []int{
		constant.ChannelTypeMidjourney,
		constant.ChannelTypeMidjourneyPlus,
		constant.ChannelTypeSunoAPI,
		constant.ChannelTypeKling,
		constant.ChannelTypeJimeng,
		constant.ChannelTypeDoubaoVideo,
		constant.ChannelTypeVidu,
	}
	if lo.Contains(unsupportedTestChannelTypes, channel.Type) {
		channelTypeName := constant.GetChannelTypeName(channel.Type)
		return testResult{
			localErr: fmt.Errorf("%s channel test is not supported", channelTypeName),
		}
	}

	if channel.Type == constant.ChannelTypeAepi {
		return testAepiChannel(ctx, channel, testUserID, testModel, endpointType, tik)
	}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	testModel = strings.TrimSpace(testModel)
	if testModel == "" {
		if channel.TestModel != nil && *channel.TestModel != "" {
			testModel = strings.TrimSpace(*channel.TestModel)
		} else {
			models := channel.GetModels()
			if len(models) > 0 {
				testModel = strings.TrimSpace(models[0])
			}
			if testModel == "" {
				testModel = "gpt-4o-mini"
			}
		}
	}

	endpointType = normalizeChannelTestEndpoint(channel, endpointType)

	requestPath := "/v1/chat/completions"
	requestMethod := http.MethodPost

	// 如果指定了端点类型，使用指定的端点类型
	if endpointType != "" {
		if endpointInfo, ok := common.GetDefaultEndpointInfo(constant.EndpointType(endpointType)); ok {
			requestPath = endpointInfo.Path
			if endpointInfo.Method != "" {
				requestMethod = endpointInfo.Method
			}
		}
	} else {
		// 如果没有指定端点类型，使用原有的自动检测逻辑

		if strings.Contains(strings.ToLower(testModel), "rerank") {
			requestPath = "/v1/rerank"
		}

		// 先判断是否为 Embedding 模型
		if strings.Contains(strings.ToLower(testModel), "embedding") ||
			strings.HasPrefix(testModel, "m3e") || // m3e 系列模型
			strings.Contains(testModel, "bge-") || // bge 系列模型
			strings.Contains(testModel, "embed") ||
			channel.Type == constant.ChannelTypeMokaAI { // 其他 embedding 模型
			requestPath = "/v1/embeddings" // 修改请求路径
		}

		// VolcEngine 图像生成模型
		if channel.Type == constant.ChannelTypeVolcEngine && strings.Contains(testModel, "seedream") {
			requestPath = "/v1/images/generations"
		}

		// responses-only models
		if strings.Contains(strings.ToLower(testModel), "codex") {
			requestPath = "/v1/responses"
		}

		// Audio Speech (TTS) models
		lowerM := strings.ToLower(testModel)
		if strings.Contains(lowerM, "tts") || strings.Contains(lowerM, "speech") || strings.Contains(lowerM, "cosyvoice") || strings.Contains(lowerM, "fish-audio") {
			endpointType = string(constant.EndpointTypeAudioSpeech)
			requestPath = "/v1/audio/speech"
		}

		// Audio Transcription (STT) models
		if strings.Contains(lowerM, "whisper") || strings.Contains(lowerM, "transcription") || strings.Contains(lowerM, "transcribe") || strings.HasPrefix(lowerM, "stt") || strings.Contains(lowerM, "voxtral") || strings.Contains(lowerM, "deepgram") || strings.Contains(lowerM, "nova-2") || strings.Contains(lowerM, "nova-3") {
			endpointType = string(constant.EndpointTypeAudioTranscription)
			requestPath = "/v1/audio/transcriptions"
		}

		// Live / Realtime models
		if strings.Contains(lowerM, "live") || strings.Contains(lowerM, "realtime") {
			endpointType = string(constant.EndpointTypeOpenAIRealtime)
			requestPath = "/v1/realtime"
		}
	}

	// Honor channel capabilities before forcing stream or dispatching a test.
	channelCapabilities := channel.GetSetting().Capabilities
	if endpointType == "" && channelCapabilities != nil {
		switch channelCapabilities.NormalizedEndpointMode() {
		case dto.ChannelEndpointModeResponsesOnly:
			requestPath = "/v1/responses"
		case dto.ChannelEndpointModeChatOnly:
			if !model.IsChatCompletionsRequestPath(requestPath) {
				requestPath = "/v1/chat/completions"
			}
		}
	}
	if channelCapabilities != nil && channelCapabilities.StreamOnly {
		isStream = true
	}
	if channelCapabilities != nil && !model.ChannelSupportsSelection(channel, model.ChannelSelectionOptions{
		RequestPath:   requestPath,
		Model:         testModel,
		IsAgentClient: true,
		StreamRequest: isStream,
	}) {
		return testResult{
			localErr: fmt.Errorf("channel capabilities do not allow testing endpoint %s", requestPath),
		}
	}

	// Codex backend requires streaming responses (Stream must be set to true)
	if channel.Type == constant.ChannelTypeCodex || strings.Contains(strings.ToLower(testModel), "codex") {
		isStream = true
	}
	// Gemini 原生流式通过 URL action（:streamGenerateContent）表达而非请求体字段，
	// GeminiChatRequest.IsStream 依据请求 URL 判定，合成请求路径需与生产入口保持一致
	if isStream && constant.EndpointType(endpointType) == constant.EndpointTypeGemini {
		requestPath = strings.Replace(requestPath, ":generateContent", ":streamGenerateContent", 1)
	}
	c.Request = httptest.NewRequestWithContext(ctx, requestMethod, requestPath, nil)

	cache, err := model.GetUserCache(testUserID)
	if err != nil {
		return testResult{
			localErr:    err,
			newAPIError: nil,
		}
	}
	cache.WriteContext(c)
	c.Set("id", testUserID)

	//c.Request.Header.Set("Authorization", "Bearer "+channel.Key)
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("channel", channel.Type)
	c.Set("channel_test_request", true)
	c.Set("base_url", channel.GetBaseURL())
	group, _ := model.GetUserGroup(testUserID, false)
	c.Set("group", group)

	newAPIError := middleware.SetupContextForSelectedChannel(c, channel, testModel)
	if newAPIError != nil {
		return testResult{
			context:     c,
			localErr:    newAPIError,
			newAPIError: newAPIError,
		}
	}

	// Determine relay format based on endpoint type or request path
	var relayFormat types.RelayFormat
	if endpointType != "" {
		// 根据指定的端点类型设置 relayFormat
		switch constant.EndpointType(endpointType) {
		case constant.EndpointTypeOpenAI:
			relayFormat = types.RelayFormatOpenAI
		case constant.EndpointTypeOpenAIResponse:
			relayFormat = types.RelayFormatOpenAIResponses
		case constant.EndpointTypeOpenAIResponseCompact:
			relayFormat = types.RelayFormatOpenAIResponsesCompaction
		case constant.EndpointTypeAnthropic:
			relayFormat = types.RelayFormatClaude
		case constant.EndpointTypeGemini:
			relayFormat = types.RelayFormatGemini
		case constant.EndpointTypeJinaRerank:
			relayFormat = types.RelayFormatRerank
		case constant.EndpointTypeImageGeneration:
			relayFormat = types.RelayFormatOpenAIImage
		case constant.EndpointTypeEmbeddings:
			relayFormat = types.RelayFormatEmbedding
		case constant.EndpointTypeOpenAIVideo:
			relayFormat = types.RelayFormatOpenAIImage
		case constant.EndpointTypeOpenAIRealtime:
			relayFormat = types.RelayFormatOpenAIRealtime
		case constant.EndpointTypeAudioSpeech:
			relayFormat = types.RelayFormatOpenAIAudio
		case constant.EndpointTypeAudioTranscription:
			relayFormat = types.RelayFormatOpenAIAudio
		default:
			relayFormat = types.RelayFormatOpenAI
		}
	} else {
		lowerModel := strings.ToLower(testModel)
		if strings.Contains(lowerModel, "rerank") {
			relayFormat = types.RelayFormatRerank
		} else if strings.Contains(lowerModel, "embedding") || strings.HasPrefix(lowerModel, "m3e") || strings.Contains(lowerModel, "bge-") {
			relayFormat = types.RelayFormatEmbedding
		} else if strings.Contains(lowerModel, "whisper") || strings.Contains(lowerModel, "transcription") || strings.Contains(lowerModel, "transcribe") || strings.HasPrefix(lowerModel, "stt") || strings.Contains(lowerModel, "voxtral") {
			relayFormat = types.RelayFormatOpenAIAudio
		} else if strings.Contains(lowerModel, "tts") || strings.Contains(lowerModel, "speech") || strings.Contains(lowerModel, "cosyvoice") || strings.Contains(lowerModel, "fish-audio") {
			relayFormat = types.RelayFormatOpenAIAudio
		} else if strings.Contains(lowerModel, "realtime") || strings.Contains(lowerModel, "live-preview") || strings.Contains(lowerModel, "live-exp") {
			relayFormat = types.RelayFormatOpenAIRealtime
		} else if strings.Contains(lowerModel, "video") || strings.Contains(lowerModel, "sora") || strings.Contains(lowerModel, "kling") || strings.Contains(lowerModel, "runway") || strings.Contains(lowerModel, "cogvideo") {
			relayFormat = types.RelayFormatOpenAIImage
		} else if strings.Contains(lowerModel, "dall-e") || strings.Contains(lowerModel, "midjourney") || strings.Contains(lowerModel, "flux") || strings.HasPrefix(lowerModel, "imagen") {
			relayFormat = types.RelayFormatOpenAIImage
		} else if strings.Contains(lowerModel, "codex") {
			relayFormat = types.RelayFormatOpenAIResponses
		} else if c.Request != nil && c.Request.URL != nil && c.Request.URL.Path == "/v1/embeddings" {
			relayFormat = types.RelayFormatEmbedding
		} else if c.Request != nil && c.Request.URL != nil && c.Request.URL.Path == "/v1/images/generations" {
			relayFormat = types.RelayFormatOpenAIImage
		} else if c.Request != nil && c.Request.URL != nil && c.Request.URL.Path == "/v1/messages" {
			relayFormat = types.RelayFormatClaude
		} else if c.Request != nil && c.Request.URL != nil && strings.Contains(c.Request.URL.Path, "/v1beta/models") {
			relayFormat = types.RelayFormatGemini
		} else if c.Request != nil && c.Request.URL != nil && (c.Request.URL.Path == "/v1/rerank" || c.Request.URL.Path == "/rerank") {
			relayFormat = types.RelayFormatRerank
		} else if c.Request != nil && c.Request.URL != nil && c.Request.URL.Path == "/v1/responses" {
			relayFormat = types.RelayFormatOpenAIResponses
		} else if c.Request != nil && c.Request.URL != nil && strings.HasPrefix(c.Request.URL.Path, "/v1/responses/compact") {
			relayFormat = types.RelayFormatOpenAIResponsesCompaction
		} else {
			relayFormat = types.RelayFormatOpenAI
		}
	}

	buildEndpointType := endpointType
	if buildEndpointType == "" {
		switch relayFormat {
		case types.RelayFormatOpenAIResponses:
			buildEndpointType = string(constant.EndpointTypeOpenAIResponse)
		case types.RelayFormatOpenAIResponsesCompaction:
			buildEndpointType = string(constant.EndpointTypeOpenAIResponseCompact)
		}
	}
	request := buildTestRequest(testModel, buildEndpointType, channel, isStream, overrideVoice, customPrompt...)

	info, err := relaycommon.GenRelayInfo(c, relayFormat, request, nil)

	if err != nil {
		return testResult{
			context:     c,
			localErr:    err,
			newAPIError: types.NewError(err, types.ErrorCodeGenRelayInfoFailed),
		}
	}

	// Ensure RelayMode is precisely set for the channel test
	if endpointType != "" {
		switch constant.EndpointType(endpointType) {
		case constant.EndpointTypeAudioSpeech:
			info.RelayMode = relayconstant.RelayModeAudioSpeech
		case constant.EndpointTypeAudioTranscription:
			info.RelayMode = relayconstant.RelayModeAudioTranscription
		case constant.EndpointTypeOpenAIRealtime:
			info.RelayMode = relayconstant.RelayModeRealtime
		case constant.EndpointTypeOpenAIVideo, constant.EndpointTypeImageGeneration:
			info.RelayMode = relayconstant.RelayModeImagesGenerations
		case constant.EndpointTypeEmbeddings:
			info.RelayMode = relayconstant.RelayModeEmbeddings
		case constant.EndpointTypeJinaRerank:
			info.RelayMode = relayconstant.RelayModeRerank
		case constant.EndpointTypeOpenAIResponse:
			info.RelayMode = relayconstant.RelayModeResponses
		case constant.EndpointTypeOpenAIResponseCompact:
			info.RelayMode = relayconstant.RelayModeResponsesCompact
		}
	} else {
		switch req := request.(type) {
		case *dto.AudioRequest:
			if strings.TrimSpace(req.Input) != "" {
				info.RelayMode = relayconstant.RelayModeAudioSpeech
			} else {
				info.RelayMode = relayconstant.RelayModeAudioTranscription
			}
		case *dto.EmbeddingRequest:
			info.RelayMode = relayconstant.RelayModeEmbeddings
		case *dto.ImageRequest:
			info.RelayMode = relayconstant.RelayModeImagesGenerations
		case *dto.RerankRequest:
			info.RelayMode = relayconstant.RelayModeRerank
		case *dto.OpenAIResponsesRequest:
			info.RelayMode = relayconstant.RelayModeResponses
		case *dto.OpenAIResponsesCompactionRequest:
			info.RelayMode = relayconstant.RelayModeResponsesCompact
		case *dto.GeneralOpenAIRequest:
			lower := strings.ToLower(testModel)
			if strings.Contains(lower, "realtime") || strings.Contains(lower, "live-preview") || strings.Contains(lower, "live-exp") {
				info.RelayMode = relayconstant.RelayModeRealtime
			}
		}
	}

	info.IsChannelTest = true
	info.InitChannelMeta(c)

	err = attachTestBillingRequestInput(info, request)
	if err != nil {
		return testResult{
			context:     c,
			localErr:    err,
			newAPIError: types.NewError(err, types.ErrorCodeJsonMarshalFailed),
		}
	}

	err = helper.ModelMappedHelper(c, info, request)
	if err != nil {
		return testResult{
			context:     c,
			localErr:    err,
			newAPIError: types.NewError(err, types.ErrorCodeChannelModelMappedError),
		}
	}

	testModel = info.UpstreamModelName
	// 更新请求中的模型名称
	request.SetModelName(testModel)

	apiType, _ := common.ChannelType2APIType(channel.Type)
	if info.RelayMode == relayconstant.RelayModeResponsesCompact &&
		!common.SupportsResponsesCompact(channel.Type, apiType) {
		return testResult{
			context:     c,
			localErr:    fmt.Errorf("responses compaction test is not supported for api type %d", apiType),
			newAPIError: types.NewError(fmt.Errorf("unsupported api type: %d", apiType), types.ErrorCodeInvalidApiType),
		}
	}
	adaptor := relay.GetAdaptor(apiType)
	if adaptor == nil {
		return testResult{
			context:     c,
			localErr:    fmt.Errorf("invalid api type: %d, adaptor is nil", apiType),
			newAPIError: types.NewError(fmt.Errorf("invalid api type: %d, adaptor is nil", apiType), types.ErrorCodeInvalidApiType),
		}
	}

	//// 创建一个用于日志的 info 副本，移除 ApiKey
	//logInfo := info
	//logInfo.ApiKey = ""
	common.SysLog(fmt.Sprintf("testing channel %d with model %s , info %+v ", channel.Id, testModel, info.ToString()))

	priceData, err := helper.ModelPriceHelper(c, info, 0, request.GetTokenCountMeta())
	if err != nil {
		return testResult{
			context:     c,
			localErr:    err,
			newAPIError: types.NewError(err, types.ErrorCodeModelPriceError, types.ErrOptionWithStatusCode(http.StatusBadRequest)),
		}
	}

	adaptor.Init(info)

	var convertedRequest any
	// 根据 RelayMode 选择正确的转换函数
	switch info.RelayMode {
	case relayconstant.RelayModeEmbeddings:
		// Embedding 请求 - request 已经是正确的类型
		if embeddingReq, ok := request.(*dto.EmbeddingRequest); ok {
			convertedRequest, err = adaptor.ConvertEmbeddingRequest(c, info, *embeddingReq)
		} else {
			return testResult{
				context:     c,
				localErr:    errors.New("invalid embedding request type"),
				newAPIError: types.NewError(errors.New("invalid embedding request type"), types.ErrorCodeConvertRequestFailed),
			}
		}
	case relayconstant.RelayModeImagesGenerations:
		// 图像生成请求 - request 已经是正确的类型
		if imageReq, ok := request.(*dto.ImageRequest); ok {
			convertedRequest, err = adaptor.ConvertImageRequest(c, info, *imageReq)
		} else {
			return testResult{
				context:     c,
				localErr:    errors.New("invalid image request type"),
				newAPIError: types.NewError(errors.New("invalid image request type"), types.ErrorCodeConvertRequestFailed),
			}
		}
	case relayconstant.RelayModeRerank:
		// Rerank 请求 - request 已经是正确的类型
		if rerankReq, ok := request.(*dto.RerankRequest); ok {
			convertedRequest, err = adaptor.ConvertRerankRequest(c, info.RelayMode, *rerankReq)
		} else {
			return testResult{
				context:     c,
				localErr:    errors.New("invalid rerank request type"),
				newAPIError: types.NewError(errors.New("invalid rerank request type"), types.ErrorCodeConvertRequestFailed),
			}
		}
	case relayconstant.RelayModeResponses:
		// Response 请求 - request 已经是正确的类型
		if responseReq, ok := request.(*dto.OpenAIResponsesRequest); ok {
			convertedRequest, err = adaptor.ConvertOpenAIResponsesRequest(c, info, *responseReq)
		} else {
			return testResult{
				context:     c,
				localErr:    errors.New("invalid response request type"),
				newAPIError: types.NewError(errors.New("invalid response request type"), types.ErrorCodeConvertRequestFailed),
			}
		}
	case relayconstant.RelayModeResponsesCompact:
		// Response compaction request - convert to OpenAIResponsesRequest before adapting
		switch req := request.(type) {
		case *dto.OpenAIResponsesCompactionRequest:
			convertedRequest, err = adaptor.ConvertOpenAIResponsesRequest(c, info, dto.OpenAIResponsesRequest{
				Model:              req.Model,
				Input:              req.Input,
				Instructions:       req.Instructions,
				PreviousResponseID: req.PreviousResponseID,
			})
		case *dto.OpenAIResponsesRequest:
			convertedRequest, err = adaptor.ConvertOpenAIResponsesRequest(c, info, *req)
		default:
			return testResult{
				context:     c,
				localErr:    errors.New("invalid response compaction request type"),
				newAPIError: types.NewError(errors.New("invalid response compaction request type"), types.ErrorCodeConvertRequestFailed),
			}
		}
	case relayconstant.RelayModeAudioSpeech:
		if audioReq, ok := request.(*dto.AudioRequest); ok {
			audioReader, convErr := adaptor.ConvertAudioRequest(c, info, *audioReq)
			if convErr == nil && audioReader != nil {
				audioBytes, _ := io.ReadAll(audioReader)
				var rawMap any
				if errU := json.Unmarshal(audioBytes, &rawMap); errU == nil {
					convertedRequest = rawMap
				} else {
					convertedRequest = audioReq
				}
			} else {
				convertedRequest = audioReq
			}
		} else {
			convertedRequest = request
		}
	case relayconstant.RelayModeAudioTranscription:
		convertedRequest = request
	case relayconstant.RelayModeRealtime:
		convertedRequest = map[string]any{"model": testModel}
	default:
		switch req := request.(type) {
		case *dto.GeneralOpenAIRequest:
			convertedRequest, err = adaptor.ConvertOpenAIRequest(c, info, req)
		case *dto.ClaudeRequest:
			convertedRequest, err = adaptor.ConvertClaudeRequest(c, info, req)
		case *dto.GeminiChatRequest:
			convertedRequest, err = adaptor.ConvertGeminiRequest(c, info, req)
		default:
			return testResult{
				context:     c,
				localErr:    errors.New("invalid chat request type"),
				newAPIError: types.NewError(errors.New("invalid chat request type"), types.ErrorCodeConvertRequestFailed),
			}
		}
	}

	if err != nil {
		return testResult{
			context:     c,
			localErr:    err,
			newAPIError: types.NewError(err, types.ErrorCodeConvertRequestFailed),
		}
	}
	jsonData, err := common.Marshal(convertedRequest)
	if err != nil {
		return testResult{
			context:     c,
			localErr:    err,
			newAPIError: types.NewError(err, types.ErrorCodeJsonMarshalFailed),
		}
	}

	//jsonData, err = relaycommon.RemoveDisabledFields(jsonData, info.ChannelOtherSettings)
	//if err != nil {
	//	return testResult{
	//		context:     c,
	//		localErr:    err,
	//		newAPIError: types.NewError(err, types.ErrorCodeConvertRequestFailed),
	//	}
	//}

	if len(info.ParamOverride) > 0 {
		jsonData, err = relaycommon.ApplyParamOverrideWithRelayInfo(jsonData, info)
		if err != nil {
			if fixedErr, ok := relaycommon.AsParamOverrideReturnError(err); ok {
				return testResult{
					context:     c,
					localErr:    fixedErr,
					newAPIError: relaycommon.NewAPIErrorFromParamOverride(fixedErr),
				}
			}
			return testResult{
				context:     c,
				localErr:    err,
				newAPIError: types.NewError(err, types.ErrorCodeChannelParamOverrideInvalid),
			}
		}
	}

	if info.RelayMode == relayconstant.RelayModeRealtime {
		resp, err := adaptor.DoRequest(c, info, nil)
		if err != nil {
			return testResult{
				context:     c,
				localErr:    err,
				newAPIError: types.NewOpenAIError(err, types.ErrorCodeDoRequestFailed, http.StatusInternalServerError),
			}
		}
		if ws, ok := resp.(*websocket.Conn); ok && ws != nil {
			_ = ws.Close()
		}
		c.Writer.WriteHeader(http.StatusOK)
		return testResult{
			context:     c,
			localErr:    nil,
			newAPIError: nil,
		}
	}

	// Direct OpenAI-compatible Moderations & Batch API endpoint tests
	if constant.EndpointType(endpointType) == constant.EndpointTypeModerations ||
		constant.EndpointType(endpointType) == constant.EndpointTypeBatch {
		baseURL := strings.TrimRight(info.ChannelBaseUrl, "/")
		if baseURL == "" {
			baseURL = "https://api.openai.com"
		}
		v1Base := baseURL
		if !strings.HasSuffix(v1Base, "/v1") {
			v1Base += "/v1"
		}
		targetURL := v1Base + "/moderations"
		reqMethod := http.MethodPost
		var bodyReader io.Reader
		if constant.EndpointType(endpointType) == constant.EndpointTypeModerations {
			modPayload := map[string]any{"input": "hello world"}
			if strings.TrimSpace(testModel) != "" {
				modPayload["model"] = testModel
			}
			rawMod, _ := common.Marshal(modPayload)
			bodyReader = bytes.NewReader(rawMod)
		} else {
			targetURL = v1Base + "/batches?limit=1"
			reqMethod = http.MethodGet
		}
		httpReq, reqErr := http.NewRequestWithContext(ctx, reqMethod, targetURL, bodyReader)
		if reqErr != nil {
			return testResult{
				context:     c,
				localErr:    reqErr,
				newAPIError: types.NewOpenAIError(reqErr, types.ErrorCodeDoRequestFailed, http.StatusInternalServerError),
			}
		}
		if info.ApiKey != "" {
			httpReq.Header.Set("Authorization", "Bearer "+info.ApiKey)
		}
		if reqMethod == http.MethodPost {
			httpReq.Header.Set("Content-Type", "application/json")
		}
		httpClient, clientErr := service.GetHttpClientWithProxy(info.ChannelSetting.Proxy)
		if clientErr != nil || httpClient == nil {
			httpClient = service.GetHttpClient()
		}
		testClient := *httpClient
		testClient.Timeout = 0 // The bounded test context, not a shared relay timeout, owns this request.
		directResp, doErr := testClient.Do(httpReq)
		if doErr != nil {
			return testResult{
				context:     c,
				localErr:    doErr,
				newAPIError: types.NewOpenAIError(doErr, types.ErrorCodeDoRequestFailed, http.StatusInternalServerError),
			}
		}
		defer directResp.Body.Close()
		respBytes, _ := io.ReadAll(io.LimitReader(directResp.Body, 256*1024))
		if directResp.StatusCode < 200 || directResp.StatusCode >= 300 {
			errMsg := strings.TrimSpace(string(respBytes))
			if len(errMsg) > 400 {
				errMsg = errMsg[:400]
			}
			errObj := fmt.Errorf("HTTP %d: %s", directResp.StatusCode, errMsg)
			return testResult{
				context:     c,
				localErr:    errObj,
				newAPIError: types.NewOpenAIError(errObj, types.ErrorCodeDoRequestFailed, directResp.StatusCode),
			}
		}
		c.Writer.WriteHeader(http.StatusOK)
		_, _ = c.Writer.Write(respBytes)
		return testResult{
			context:     c,
			localErr:    nil,
			newAPIError: nil,
		}
	}

	var requestBody io.Reader = bytes.NewBuffer(jsonData)
	if info.RelayMode == relayconstant.RelayModeAudioTranscription {
		if c.Request != nil {
			c.Request.Method = http.MethodPost
		}
		if channel.Type == constant.ChannelCloudflare || info.ApiType == constant.APITypeCloudflare {
			cfModel := info.UpstreamModelName
			if strings.TrimSpace(cfModel) == "" {
				cfModel = testModel
			}
			lowerCFModel := strings.ToLower(cfModel)
			if strings.Contains(lowerCFModel, "whisper-large-v3") {
				audioBytes := getCleanSTTSampleAudio()
				cfPayload := map[string]any{
					"audio": base64.StdEncoding.EncodeToString(audioBytes),
					"task":  "transcribe",
				}
				jsonBytes, _ := json.Marshal(cfPayload)
				c.Request.Header.Set("Content-Type", "application/json")
				requestBody = bytes.NewBuffer(jsonBytes)
				c.Request.Body = io.NopCloser(bytes.NewBuffer(jsonBytes))
			} else if strings.Contains(lowerCFModel, "deepgram") || strings.Contains(lowerCFModel, "nova-2") || strings.Contains(lowerCFModel, "nova-3") {
				audioBytes := getSTTSampleAudio()
				c.Request.Header.Set("Content-Type", "audio/mpeg")
				requestBody = bytes.NewBuffer(audioBytes)
				c.Request.Body = io.NopCloser(bytes.NewBuffer(audioBytes))
			} else {
				audioBytes := getCleanSTTSampleAudio()
				c.Request.Header.Set("Content-Type", "application/octet-stream")
				requestBody = bytes.NewBuffer(audioBytes)
				c.Request.Body = io.NopCloser(bytes.NewBuffer(audioBytes))
			}
		} else {
			mpBuf := &bytes.Buffer{}
			mpWriter := multipart.NewWriter(mpBuf)
			_ = mpWriter.WriteField("model", testModel)
			part, fErr := mpWriter.CreateFormFile("file", "sample.mp3")
			if fErr == nil {
				audioBytes := getSTTSampleAudio()
				_, _ = part.Write(audioBytes)
			}
			_ = mpWriter.Close()
			c.Request.Header.Set("Content-Type", mpWriter.FormDataContentType())
			requestBody = bytes.NewBuffer(mpBuf.Bytes())
			c.Request.Body = io.NopCloser(bytes.NewBuffer(mpBuf.Bytes()))
		}
	} else {
		c.Request.Body = io.NopCloser(bytes.NewBuffer(jsonData))
	}
	resp, err := adaptor.DoRequest(c, info, requestBody)
	if err != nil {
		return testResult{
			context:     c,
			localErr:    err,
			newAPIError: types.NewOpenAIError(err, types.ErrorCodeDoRequestFailed, http.StatusInternalServerError),
		}
	}
	var httpResp *http.Response
	if resp != nil {
		httpResp = resp.(*http.Response)
		if httpResp.StatusCode != http.StatusOK {
			err := service.RelayErrorHandler(c.Request.Context(), httpResp, true)
			common.SysError(fmt.Sprintf(
				"channel test bad response: channel_id=%d name=%s type=%d model=%s endpoint_type=%s status=%d err=%v",
				channel.Id,
				channel.Name,
				channel.Type,
				testModel,
				endpointType,
				httpResp.StatusCode,
				err,
			))
			return testResult{
				context:     c,
				localErr:    err,
				newAPIError: types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusInternalServerError),
			}
		}
	}
	usageA, respErr := adaptor.DoResponse(c, httpResp, info)
	if respErr != nil {
		return testResult{
			context:     c,
			localErr:    respErr,
			newAPIError: respErr,
		}
	}
	usage, usageErr := coerceTestUsage(usageA, isStream, info.GetEstimatePromptTokens())
	if usageErr != nil {
		return testResult{
			context:     c,
			localErr:    usageErr,
			newAPIError: types.NewOpenAIError(usageErr, types.ErrorCodeBadResponseBody, http.StatusInternalServerError),
		}
	}
	result := w.Result()
	respBody, err := readTestResponseBody(result.Body, isStream)
	if err != nil {
		return testResult{
			context:     c,
			localErr:    err,
			newAPIError: types.NewOpenAIError(err, types.ErrorCodeReadResponseBodyFailed, http.StatusInternalServerError),
		}
	}
	if bodyErr := validateTestResponseBody(respBody, isStream); bodyErr != nil {
		return testResult{
			context:     c,
			localErr:    bodyErr,
			newAPIError: types.NewOpenAIError(bodyErr, types.ErrorCodeBadResponseBody, http.StatusInternalServerError),
		}
	}
	info.SetEstimatePromptTokens(usage.PromptTokens)

	quota, tieredResult := settleTestQuota(info, priceData, usage)
	tok := time.Now()
	milliseconds := tok.Sub(tik).Milliseconds()
	consumedTime := float64(milliseconds) / 1000.0
	other := buildTestLogOther(c, info, priceData, usage, tieredResult)
	model.RecordConsumeLog(c, testUserID, model.RecordConsumeLogParams{
		ChannelId:        channel.Id,
		PromptTokens:     usage.PromptTokens,
		CompletionTokens: usage.CompletionTokens,
		ModelName:        info.OriginModelName,
		TokenName:        "模型测试",
		Quota:            quota,
		Content:          "模型测试",
		UseTimeSeconds:   int(consumedTime),
		IsStream:         info.IsStream,
		Group:            info.UsingGroup,
		Other:            other,
	})
	var testMessage string
	if info.RelayMode == relayconstant.RelayModeAudioTranscription {
		var sttRes struct {
			Text       string `json:"text"`
			Transcript string `json:"transcript"`
			Result     struct {
				Text       string `json:"text"`
				Transcript string `json:"transcript"`
				Results    struct {
					Text       string `json:"text"`
					Transcript string `json:"transcript"`
					Channels   []struct {
						Alternatives []struct {
							Transcript string `json:"transcript"`
						} `json:"alternatives"`
					} `json:"channels"`
				} `json:"results"`
				Channels []struct {
					Alternatives []struct {
						Transcript string `json:"transcript"`
					} `json:"alternatives"`
				} `json:"channels"`
			} `json:"result"`
			Results struct {
				Text       string `json:"text"`
				Transcript string `json:"transcript"`
				Channels   []struct {
					Alternatives []struct {
						Transcript string `json:"transcript"`
					} `json:"alternatives"`
				} `json:"channels"`
			} `json:"results"`
		}
		_ = json.Unmarshal(respBody, &sttRes)
		transcription := strings.TrimSpace(sttRes.Text)
		if transcription == "" {
			transcription = strings.TrimSpace(sttRes.Transcript)
		}
		if transcription == "" {
			transcription = strings.TrimSpace(sttRes.Result.Text)
		}
		if transcription == "" {
			transcription = strings.TrimSpace(sttRes.Result.Transcript)
		}
		if transcription == "" {
			transcription = strings.TrimSpace(sttRes.Result.Results.Text)
		}
		if transcription == "" {
			transcription = strings.TrimSpace(sttRes.Result.Results.Transcript)
		}
		if transcription == "" {
			for _, ch := range sttRes.Result.Results.Channels {
				for _, alt := range ch.Alternatives {
					if t := strings.TrimSpace(alt.Transcript); t != "" {
						transcription = t
						break
					}
				}
				if transcription != "" {
					break
				}
			}
		}
		if transcription == "" {
			transcription = strings.TrimSpace(sttRes.Results.Text)
		}
		if transcription == "" {
			transcription = strings.TrimSpace(sttRes.Results.Transcript)
		}
		if transcription == "" {
			for _, ch := range sttRes.Result.Channels {
				for _, alt := range ch.Alternatives {
					if t := strings.TrimSpace(alt.Transcript); t != "" {
						transcription = t
						break
					}
				}
				if transcription != "" {
					break
				}
			}
		}
		if transcription == "" {
			for _, ch := range sttRes.Results.Channels {
				for _, alt := range ch.Alternatives {
					if t := strings.TrimSpace(alt.Transcript); t != "" {
						transcription = t
						break
					}
				}
				if transcription != "" {
					break
				}
			}
		}
		if transcription == "" {
			var rawMap any
			if err := json.Unmarshal(respBody, &rawMap); err == nil {
				transcription = findNestedTextOrTranscript(rawMap)
			}
		}
		if transcription == "" {
			transcription = strings.TrimSpace(string(respBody))
		}
		testMessage = fmt.Sprintf("Gönderilen sesteki cümleler: Hello, this is a test audio message for speech recognition. Everything is functioning properly.\nModelin anladığı cümleler: %s", transcription)
	} else if info.RelayMode == relayconstant.RelayModeImagesGenerations ||
		constant.EndpointType(endpointType) == constant.EndpointTypeOpenAIVideo ||
		constant.EndpointType(endpointType) == constant.EndpointTypeImageGeneration {
		mediaURL := extractMediaURLFromTestResponse(respBody)
		if mediaURL == "" {
			err := errors.New("görsel veya video modeli test yanıtında medya bağlantısı/verisi döndürmedi")
			return testResult{
				context:     c,
				localErr:    err,
				newAPIError: types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError),
			}
		}
		lowerModel := strings.ToLower(testModel)
		lowerURL := strings.ToLower(strings.Split(mediaURL, "?")[0])
		isVideo := constant.EndpointType(endpointType) == constant.EndpointTypeOpenAIVideo ||
			strings.Contains(lowerModel, "video") ||
			strings.Contains(lowerModel, "sora") ||
			strings.Contains(lowerModel, "veo") ||
			strings.Contains(lowerModel, "kling") ||
			strings.Contains(lowerModel, "runway") ||
			strings.Contains(lowerModel, "cogvideo") ||
			strings.HasSuffix(lowerURL, ".mp4") ||
			strings.HasSuffix(lowerURL, ".webm")
		if isVideo {
			testMessage = fmt.Sprintf("Model: %s\nOluşturulan video bağlantısı: %s", testModel, mediaURL)
		} else {
			testMessage = fmt.Sprintf("Model: %s\nOluşturulan görsel bağlantısı: %s", testModel, mediaURL)
		}
	}
	common.SysLog(fmt.Sprintf("testing channel #%d, response: \n%s", channel.Id, string(respBody)))
	return testResult{
		context:     c,
		localErr:    nil,
		newAPIError: nil,
		message:     testMessage,
		respBody:    respBody,
	}
}

func findNestedTextOrTranscript(data any) string {
	switch v := data.(type) {
	case map[string]any:
		for _, key := range []string{"transcript", "text"} {
			if val, ok := v[key]; ok {
				if s, ok := val.(string); ok && strings.TrimSpace(s) != "" {
					return strings.TrimSpace(s)
				}
			}
		}
		for _, val := range v {
			if s := findNestedTextOrTranscript(val); s != "" {
				return s
			}
		}
	case []any:
		for _, item := range v {
			if s := findNestedTextOrTranscript(item); s != "" {
				return s
			}
		}
	}
	return ""
}

type cachedTestMediaItem struct {
	contentType string
	data        []byte
	expiresAt   time.Time
}

var (
	channelTestMediaMu    sync.Mutex
	channelTestMediaMap   = make(map[string]cachedTestMediaItem)
	channelTestMediaOrder = make([]string, 0, 100)
)

func storeChannelTestMedia(contentType string, data []byte) string {
	if len(data) == 0 {
		return ""
	}
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	token := hex.EncodeToString(buf)

	now := time.Now()
	channelTestMediaMu.Lock()
	defer channelTestMediaMu.Unlock()

	for len(channelTestMediaOrder) >= 100 {
		oldest := channelTestMediaOrder[0]
		channelTestMediaOrder = channelTestMediaOrder[1:]
		delete(channelTestMediaMap, oldest)
	}
	channelTestMediaMap[token] = cachedTestMediaItem{
		contentType: contentType,
		data:        data,
		expiresAt:   now.Add(15 * time.Minute),
	}
	channelTestMediaOrder = append(channelTestMediaOrder, token)
	return "/api/test-media/" + token
}

func GetChannelTestMedia(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	now := time.Now()
	channelTestMediaMu.Lock()
	item, ok := channelTestMediaMap[id]
	if ok && now.After(item.expiresAt) {
		delete(channelTestMediaMap, id)
		ok = false
	}
	channelTestMediaMu.Unlock()
	if !ok {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, item.contentType, item.data)
}

func decodeBase64TestMedia(raw string) (string, []byte) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	contentType := ""
	if strings.HasPrefix(raw, "data:") {
		if idx := strings.Index(raw, ","); idx != -1 {
			meta := strings.TrimPrefix(raw[:idx], "data:")
			if semi := strings.Index(meta, ";"); semi != -1 {
				contentType = strings.TrimSpace(meta[:semi])
			}
			raw = raw[idx+1:]
		}
	}
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(decoded) == 0 {
		return "", nil
	}
	if contentType == "" {
		contentType = http.DetectContentType(decoded)
	}
	return contentType, decoded
}

func findNestedMediaURL(data any) string {
	switch v := data.(type) {
	case map[string]any:
		for _, key := range []string{"video_url", "image_url", "url", "file_url"} {
			if val, ok := v[key]; ok {
				if s, ok := val.(string); ok {
					trimmed := strings.TrimSpace(s)
					if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") || strings.HasPrefix(trimmed, "/files/") {
						return trimmed
					}
				}
			}
		}
		for _, val := range v {
			if s := findNestedMediaURL(val); s != "" {
				return s
			}
		}
	case []any:
		for _, item := range v {
			if s := findNestedMediaURL(item); s != "" {
				return s
			}
		}
	}
	return ""
}

func findNestedBase64Media(data any) string {
	switch v := data.(type) {
	case map[string]any:
		for _, key := range []string{"b64_json", "image", "bytesBase64Encoded"} {
			if val, ok := v[key]; ok {
				if s, ok := val.(string); ok && len(strings.TrimSpace(s)) > 32 {
					return strings.TrimSpace(s)
				}
			}
		}
		for _, val := range v {
			if s := findNestedBase64Media(val); s != "" {
				return s
			}
		}
	case []any:
		for _, item := range v {
			if s := findNestedBase64Media(item); s != "" {
				return s
			}
		}
	}
	return ""
}

func extractMediaURLFromTestResponse(respBody []byte) string {
	var parsed struct {
		Url      string `json:"url"`
		VideoUrl string `json:"video_url"`
		B64Json  string `json:"b64_json"`
		Output   struct {
			Url      string `json:"url"`
			VideoUrl string `json:"video_url"`
		} `json:"output"`
		Result struct {
			Url      string `json:"url"`
			VideoUrl string `json:"video_url"`
		} `json:"result"`
		Data []struct {
			Url      string `json:"url"`
			VideoUrl string `json:"video_url"`
			B64Json  string `json:"b64_json"`
		} `json:"data"`
	}
	_ = json.Unmarshal(respBody, &parsed)
	for _, candidate := range []string{
		func() string {
			if len(parsed.Data) > 0 {
				return parsed.Data[0].VideoUrl
			}
			return ""
		}(),
		func() string {
			if len(parsed.Data) > 0 {
				return parsed.Data[0].Url
			}
			return ""
		}(),
		parsed.VideoUrl,
		parsed.Url,
		parsed.Output.VideoUrl,
		parsed.Output.Url,
		parsed.Result.VideoUrl,
		parsed.Result.Url,
	} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return trimmed
		}
	}

	var rawMap any
	if err := json.Unmarshal(respBody, &rawMap); err == nil {
		if nested := findNestedMediaURL(rawMap); nested != "" {
			return nested
		}
	}

	var b64 string
	if len(parsed.Data) > 0 && strings.TrimSpace(parsed.Data[0].B64Json) != "" {
		b64 = parsed.Data[0].B64Json
	} else if strings.TrimSpace(parsed.B64Json) != "" {
		b64 = parsed.B64Json
	} else if rawMap != nil {
		b64 = findNestedBase64Media(rawMap)
	}
	if b64 != "" {
		if ct, decoded := decodeBase64TestMedia(b64); len(decoded) > 0 {
			return storeChannelTestMedia(ct, decoded)
		}
	}
	return ""
}

func isAepiImageTestModel(lowerModel string) bool {
	if taskaepi.IsImageModel(lowerModel) {
		return true
	}
	for _, kw := range []string{"gpt-image", "nano-banana", "seedream", "flux-2", "flux-3-image", "flux-3-klein", "flux-pro-kontext", "ideogram", "recraft", "qwen-image", "krea", "dalle", "davinci-ultra", "microsoft-mai-image", "meta-muse-image"} {
		if strings.Contains(lowerModel, kw) {
			return true
		}
	}
	return false
}

func buildAepiTestPNG() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	bg := color.RGBA{R: 240, G: 130, B: 60, A: 255}
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, bg)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func uploadAepiTestSource(ctx context.Context, client *http.Client, baseURL, key string) (string, error) {
	pngBytes := buildAepiTestPNG()
	uploadURL := fmt.Sprintf("%s/v1/uploads?name=test.png", baseURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, uploadURL, bytes.NewReader(pngBytes))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("X-API-Key", key)
	req.Header.Set("Content-Type", "image/png")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, readErr := readChannelTestJSON(resp.Body)
	if readErr != nil {
		return "", readErr
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("Aepi kaynak yükleme başarısız (HTTP %d): %s", resp.StatusCode, string(body))
	}
	var upRes taskaepi.AepiUploadResponse
	if err := json.Unmarshal(body, &upRes); err != nil || strings.TrimSpace(upRes.Id) == "" {
		return "", fmt.Errorf("Aepi kaynak yükleme kimliği alınamadı: %s", string(body))
	}
	return strings.TrimSpace(upRes.Id), nil
}

func extractAepiJobErrorMessage(body []byte) string {
	var parsed struct {
		Error   any    `json:"error"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(body, &parsed)
	switch e := parsed.Error.(type) {
	case string:
		if strings.TrimSpace(e) != "" {
			return strings.TrimSpace(e)
		}
	case map[string]any:
		if msg, ok := e["message"].(string); ok && strings.TrimSpace(msg) != "" {
			return strings.TrimSpace(msg)
		}
	}
	if strings.TrimSpace(parsed.Message) != "" {
		return strings.TrimSpace(parsed.Message)
	}
	return strings.TrimSpace(string(body))
}

func testAepiChannel(ctx context.Context, channel *model.Channel, testUserID int, testModel string, endpointType string, tik time.Time) testResult {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancelTest := context.WithTimeout(ctx, channelTestBudget(channel, testModel, endpointType))
	defer cancelTest()
	if err := ctx.Err(); err != nil {
		return testResult{localErr: err}
	}
	baseURL := channel.GetBaseURL()
	if baseURL == "" {
		baseURL = "https://videoapi.aerobox.eu.cc"
	}
	baseURL = strings.TrimRight(baseURL, "/")

	key, _, apiErr := channel.GetNextEnabledKey()
	if apiErr != nil {
		return testResult{
			localErr: fmt.Errorf("Aepi API anahtarı alınamadı: %w", apiErr),
		}
	}
	key = strings.TrimSpace(key)

	resolvedModel := strings.TrimSpace(testModel)
	if resolvedModel == "" {
		if channel.TestModel != nil && strings.TrimSpace(*channel.TestModel) != "" {
			resolvedModel = strings.TrimSpace(*channel.TestModel)
		} else {
			models := channel.GetModels()
			if len(models) > 0 {
				resolvedModel = strings.TrimSpace(models[0])
			}
			if resolvedModel == "" {
				resolvedModel = "gpt-image-2.6-sunburst"
			}
		}
	}
	upstreamModel := resolvedModel
	if mappingStr := strings.TrimSpace(channel.GetModelMapping()); mappingStr != "" {
		var mappingMap map[string]string
		if err := json.Unmarshal([]byte(mappingStr), &mappingMap); err == nil {
			if mapped, ok := mappingMap[resolvedModel]; ok && strings.TrimSpace(mapped) != "" {
				upstreamModel = strings.TrimSpace(mapped)
			}
		}
	}
	lowerModel := strings.ToLower(upstreamModel)

	operation := "create"
	reqModel := upstreamModel
	needsSource := false
	prompt := "A gentle slow cinematic pan over calm ocean waves at sunset"

	switch {
	case lowerModel == "music":
		operation = "music"
		reqModel = ""
		prompt = "Warm ambient synth drone with a gentle steady pulse"
	case lowerModel == "rescale":
		operation = "rescale"
		reqModel = ""
		needsSource = true
		prompt = "Rescale cleanly to 1:1"
	case endpointType == string(constant.EndpointTypeImageGeneration):
		operation = "image"
		prompt = "A minimalist warm paper poster with a subtle orange sun accent"
		if strings.Contains(lowerModel, "upscale") {
			operation = "image_upscale"
			needsSource = true
		}
	case endpointType == string(constant.EndpointTypeOpenAIVideo):
		operation = "create"
	default:
		if isAepiImageTestModel(lowerModel) && !taskaepi.IsVideoModel(lowerModel) && lowerModel != "grok" && lowerModel != "adobe-firefly" {
			operation = "image"
			prompt = "A minimalist warm paper poster with a subtle orange sun accent"
		}
	}

	client, err := service.NewProxyHttpClient(channel.GetSetting().Proxy)
	if err != nil {
		return testResult{
			localErr: fmt.Errorf("Aepi HTTP istemcisi hatası: %w", err),
		}
	}

	testClient := *client
	testClient.Timeout = 0
	client = &testClient

	jobReq := taskaepi.AepiJobRequest{
		Operation: operation,
		Model:     reqModel,
		Prompt:    prompt,
	}
	if operation == "create" {
		jobReq.Duration = 4
	}
	if needsSource {
		uploadCtx, cancelUpload := context.WithTimeout(ctx, time.Minute)
		sourceID, upErr := uploadAepiTestSource(uploadCtx, client, baseURL, key)
		cancelUpload()
		if upErr != nil {
			return testResult{localErr: upErr}
		}
		if operation == "image" {
			// Official image editing: the photo goes in referenceImages.
			jobReq.ReferenceImages = []string{sourceID}
		} else {
			jobReq.Source = sourceID
		}
	}

	submitJob := func(payload taskaepi.AepiJobRequest) (int, []byte, error) {
		bodyBytes, mErr := common.Marshal(payload)
		if mErr != nil {
			return 0, nil, mErr
		}
		submitCtx, cancelSubmit := context.WithTimeout(ctx, 90*time.Second)
		defer cancelSubmit()
		req, rErr := http.NewRequestWithContext(submitCtx, http.MethodPost, baseURL+"/v1/jobs", bytes.NewReader(bodyBytes))
		if rErr != nil {
			return 0, nil, rErr
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("X-API-Key", key)

		resp, dErr := client.Do(req)
		if dErr != nil {
			return 0, nil, dErr
		}
		defer resp.Body.Close()
		rb, readErr := readChannelTestJSON(resp.Body)
		return resp.StatusCode, rb, readErr
	}

	statusCode, respBody, submitErr := submitJob(jobReq)
	if submitErr != nil {
		return testResult{
			localErr: fmt.Errorf("Aepi sunucusuna bağlanılamadı: %w", submitErr),
		}
	}
	if statusCode == http.StatusBadRequest && endpointType == "" {
		lowerErr := strings.ToLower(string(respBody))
		if strings.Contains(lowerErr, "requires a source") || strings.Contains(lowerErr, "source is required") {
			uploadCtx, cancelUpload := context.WithTimeout(ctx, time.Minute)
			sourceID, upErr := uploadAepiTestSource(uploadCtx, client, baseURL, key)
			cancelUpload()
			if upErr == nil {
				if jobReq.Operation == "image" {
					jobReq.ReferenceImages = []string{sourceID}
				} else {
					jobReq.Source = sourceID
				}
				statusCode, respBody, submitErr = submitJob(jobReq)
			}
		} else if strings.Contains(lowerErr, "wrong kind") || strings.Contains(lowerErr, "not a video model") || strings.Contains(lowerErr, "not an image model") {
			if jobReq.Operation == "create" {
				jobReq.Operation = "image"
				jobReq.Duration = 0
				jobReq.Prompt = "A minimalist warm paper poster with a subtle orange sun accent"
			} else if jobReq.Operation == "image" {
				jobReq.Operation = "create"
				jobReq.Duration = 4
				jobReq.Prompt = "A gentle slow cinematic pan over calm ocean waves at sunset"
			}
			statusCode, respBody, submitErr = submitJob(jobReq)
		}
		if submitErr != nil {
			return testResult{
				localErr: fmt.Errorf("Aepi sunucusuna bağlanılamadı: %w", submitErr),
			}
		}
	}

	if statusCode != http.StatusOK && statusCode != http.StatusCreated && statusCode != http.StatusAccepted {
		return testResult{
			localErr: fmt.Errorf("Aepi işi başlatılamadı (HTTP %d): %s", statusCode, extractAepiJobErrorMessage(respBody)),
		}
	}

	var createdJob struct {
		Id     string                  `json:"id"`
		Status string                  `json:"status"`
		Output *taskaepi.AepiJobOutput `json:"output"`
	}
	if err := common.Unmarshal(respBody, &createdJob); err != nil || strings.TrimSpace(createdJob.Id) == "" {
		return testResult{
			localErr: fmt.Errorf("Aepi iş yanıtı okunamadı: %s", string(respBody)),
		}
	}

	resolveOutputURL := func(raw string) string {
		u := strings.TrimSpace(raw)
		if u != "" && strings.HasPrefix(u, "/") {
			u = baseURL + u
		}
		return u
	}

	formatMediaMessage := func(outURL string) string {
		switch {
		case jobReq.Operation == "music":
			return fmt.Sprintf("Model: %s\nOluşturulan ses bağlantısı: %s", resolvedModel, outURL)
		case jobReq.Operation == "image" || jobReq.Operation == "image_upscale":
			return fmt.Sprintf("Model: %s\nOluşturulan görsel bağlantısı: %s", resolvedModel, outURL)
		case jobReq.Operation == "rescale":
			if strings.HasSuffix(strings.ToLower(strings.Split(outURL, "?")[0]), ".mp4") {
				return fmt.Sprintf("Model: %s\nOluşturulan video bağlantısı: %s", resolvedModel, outURL)
			}
			return fmt.Sprintf("Model: %s\nOluşturulan görsel bağlantısı: %s", resolvedModel, outURL)
		default:
			return fmt.Sprintf("Model: %s\nOluşturulan video bağlantısı: %s", resolvedModel, outURL)
		}
	}

	if err := ctx.Err(); err != nil {
		return testResult{localErr: err}
	}
	if strings.EqualFold(createdJob.Status, "done") && createdJob.Output != nil {
		if outURL := resolveOutputURL(createdJob.Output.Url); outURL != "" {
			return testResult{
				localErr: nil,
				message:  formatMediaMessage(outURL),
				respBody: respBody,
			}
		}
	}

	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()
	pollURL := fmt.Sprintf("%s/v1/jobs/%s", baseURL, createdJob.Id)

	for {
		select {
		case <-ctx.Done():
			return testResult{
				localErr: fmt.Errorf("Aepi model (%s) test stopped: %w", resolvedModel, ctx.Err()),
			}
		case <-ticker.C:
			pollCtx, cancelPoll := context.WithTimeout(ctx, 30*time.Second)
			pReq, pErr := http.NewRequestWithContext(pollCtx, http.MethodGet, pollURL, nil)
			if pErr != nil {
				cancelPoll()
				continue
			}
			pReq.Header.Set("Authorization", "Bearer "+key)
			pReq.Header.Set("X-API-Key", key)
			pReq.Header.Set("Accept", "application/json")

			pResp, dErr := client.Do(pReq)
			if dErr != nil {
				cancelPoll()
				continue
			}
			pBody, readErr := readChannelTestJSON(pResp.Body)
			pResp.Body.Close()
			cancelPoll()
			if err := ctx.Err(); err != nil {
				return testResult{localErr: err}
			}
			if readErr != nil {
				return testResult{localErr: readErr}
			}

			if pResp.StatusCode >= 400 {
				return testResult{
					localErr: fmt.Errorf("Aepi iş sorgulama hatası (HTTP %d): %s", pResp.StatusCode, extractAepiJobErrorMessage(pBody)),
				}
			}

			var pollJob struct {
				Status string                  `json:"status"`
				Output *taskaepi.AepiJobOutput `json:"output"`
			}
			if err := common.Unmarshal(pBody, &pollJob); err != nil {
				continue
			}
			status := strings.ToLower(strings.TrimSpace(pollJob.Status))
			if status == "done" {
				outURL := ""
				if pollJob.Output != nil {
					outURL = resolveOutputURL(pollJob.Output.Url)
				}
				if outURL == "" {
					outURL = extractMediaURLFromTestResponse(pBody)
					if outURL != "" && strings.HasPrefix(outURL, "/") && !strings.HasPrefix(outURL, "/api/") {
						outURL = baseURL + outURL
					}
				}
				if outURL == "" {
					return testResult{
						localErr: fmt.Errorf("Aepi işi tamamlandı (%s) ancak medya URL'si dönmedi", createdJob.Id),
						respBody: pBody,
					}
				}
				return testResult{
					localErr: nil,
					message:  formatMediaMessage(outURL),
					respBody: pBody,
				}
			}
			if status == "error" || status == "failed" {
				return testResult{
					localErr: fmt.Errorf("Aepi üretimi başarısız: %s", extractAepiJobErrorMessage(pBody)),
					respBody: pBody,
				}
			}
		}
	}
}

func readChannelTestJSON(body io.Reader) ([]byte, error) {
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, errors.New("channel test response exceeds 1 MiB")
	}
	return data, nil
}

func attachTestBillingRequestInput(info *relaycommon.RelayInfo, request dto.Request) error {
	if info == nil {
		return nil
	}

	input, err := helper.BuildBillingExprRequestInputFromRequest(request, info.RequestHeaders)
	if err != nil {
		return err
	}
	info.BillingRequestInput = &input
	return nil
}

func settleTestQuota(info *relaycommon.RelayInfo, priceData hosttypes.PriceData, usage *dto.Usage) (int, *billingexpr.TieredResult) {
	if usage != nil && info != nil && info.TieredBillingSnapshot != nil {
		isClaudeUsageSemantic := usage.UsageSemantic == "anthropic" || info.GetFinalRequestRelayFormat() == types.RelayFormatClaude
		usedVars := billingexpr.UsedVars(info.TieredBillingSnapshot.ExprString)
		if ok, quota, result := service.TryTieredSettle(info, service.BuildTieredTokenParams(usage, isClaudeUsageSemantic, usedVars)); ok {
			return quota, result
		}
	}

	quota := 0
	if !priceData.UsePrice {
		quota = usage.PromptTokens + int(math.Round(float64(usage.CompletionTokens)*priceData.CompletionRatio))
		quota = int(math.Round(float64(quota) * priceData.ModelRatio))
		if priceData.ModelRatio != 0 && quota <= 0 {
			quota = 1
		}
		return quota, nil
	}

	return int(priceData.ModelPrice * common.QuotaPerUnit), nil
}

func buildTestLogOther(c *gin.Context, info *relaycommon.RelayInfo, priceData hosttypes.PriceData, usage *dto.Usage, tieredResult *billingexpr.TieredResult) map[string]interface{} {
	other := service.GenerateTextOtherInfo(c, info, priceData.ModelRatio, priceData.GroupRatioInfo.GroupRatio, priceData.CompletionRatio,
		usage.PromptTokensDetails.CachedTokens, priceData.CacheRatio, priceData.ModelPrice, priceData.GroupRatioInfo.GroupSpecialRatio)
	if tieredResult != nil {
		service.InjectTieredBillingInfo(other, info, tieredResult)
	}
	return other
}

func coerceTestUsage(usageAny any, isStream bool, estimatePromptTokens int) (*dto.Usage, error) {
	switch u := usageAny.(type) {
	case *dto.Usage:
		return u, nil
	case dto.Usage:
		return &u, nil
	case nil:
		if !isStream {
			return nil, errors.New("usage is nil")
		}
		usage := &dto.Usage{
			PromptTokens: estimatePromptTokens,
		}
		usage.TotalTokens = usage.PromptTokens
		return usage, nil
	default:
		if !isStream {
			return nil, fmt.Errorf("invalid usage type: %T", usageAny)
		}
		usage := &dto.Usage{
			PromptTokens: estimatePromptTokens,
		}
		usage.TotalTokens = usage.PromptTokens
		return usage, nil
	}
}

func readTestResponseBody(body io.ReadCloser, isStream bool) ([]byte, error) {
	defer func() { _ = body.Close() }()
	const maxStreamLogBytes = 8 << 10
	if isStream {
		return io.ReadAll(io.LimitReader(body, maxStreamLogBytes))
	}
	return io.ReadAll(body)
}

func detectErrorFromTestResponseBody(respBody []byte) error {
	b := bytes.TrimSpace(respBody)
	if len(b) == 0 {
		return nil
	}
	if message := detectErrorMessageFromJSONBytes(b); message != "" {
		return fmt.Errorf("upstream error: %s", message)
	}

	for _, line := range bytes.Split(b, []byte{'\n'}) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		if !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		payload := bytes.TrimSpace(bytes.TrimPrefix(line, []byte("data:")))
		if len(payload) == 0 || bytes.Equal(payload, []byte("[DONE]")) {
			continue
		}
		if message := detectErrorMessageFromJSONBytes(payload); message != "" {
			return fmt.Errorf("upstream error: %s", message)
		}
	}

	return nil
}

func validateStreamTestResponseBody(respBody []byte) error {
	b := bytes.TrimSpace(respBody)
	if len(b) == 0 {
		return errors.New("stream response body is empty")
	}

	for _, line := range bytes.Split(b, []byte{'\n'}) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 || !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		payload := bytes.TrimSpace(bytes.TrimPrefix(line, []byte("data:")))
		if len(payload) == 0 || bytes.Equal(payload, []byte("[DONE]")) {
			continue
		}

		return nil
	}

	return errors.New("stream response body does not contain a valid stream event")
}

func validateTestResponseBody(respBody []byte, isStream bool) error {
	if bodyErr := detectErrorFromTestResponseBody(respBody); bodyErr != nil {
		return bodyErr
	}
	if isStream {
		return validateStreamTestResponseBody(respBody)
	}
	return nil
}

func shouldUseStreamForAutomaticChannelTest(channel *model.Channel) bool {
	return channel != nil && channel.Type == constant.ChannelTypeCodex
}

func detectErrorMessageFromJSONBytes(jsonBytes []byte) string {
	if len(jsonBytes) == 0 {
		return ""
	}
	if jsonBytes[0] != '{' && jsonBytes[0] != '[' {
		return ""
	}
	errVal := gjson.GetBytes(jsonBytes, "error")
	if !errVal.Exists() || errVal.Type == gjson.Null {
		return ""
	}

	message := gjson.GetBytes(jsonBytes, "error.message").String()
	if message == "" {
		message = gjson.GetBytes(jsonBytes, "error.error.message").String()
	}
	if message == "" && errVal.Type == gjson.String {
		message = errVal.String()
	}
	if message == "" {
		message = errVal.Raw
	}
	message = strings.TrimSpace(message)
	if message == "" {
		return "upstream returned error payload"
	}
	return message
}

func buildTestRequest(model string, endpointType string, channel *model.Channel, isStream bool, overrideVoice string, customPrompt ...string) dto.Request {
	userMsg := "hi"
	maxTokensVal := uint(16)
	if len(customPrompt) > 0 && strings.TrimSpace(customPrompt[0]) != "" {
		userMsg = strings.TrimSpace(customPrompt[0])
		maxTokensVal = uint(512)
	}
	testResponsesInput := json.RawMessage(fmt.Sprintf(`[{"role":"user","content":%s}]`, strconv.Quote(userMsg)))

	// 根据端点类型构建不同的测试请求
	if endpointType != "" {
		switch constant.EndpointType(endpointType) {
		case constant.EndpointTypeEmbeddings:
			// 返回 EmbeddingRequest
			return &dto.EmbeddingRequest{
				Model: model,
				Input: []any{"hello world"},
			}
		case constant.EndpointTypeImageGeneration:
			// 返回 ImageRequest
			return &dto.ImageRequest{
				Model:  model,
				Prompt: "a cute cat",
				N:      lo.ToPtr(uint(1)),
				Size:   "1024x1024",
			}
		case constant.EndpointTypeJinaRerank:
			// 返回 RerankRequest
			return &dto.RerankRequest{
				Model:     model,
				Query:     "What is Deep Learning?",
				Documents: []any{"Deep Learning is a subset of machine learning.", "Machine learning is a field of artificial intelligence."},
				TopN:      lo.ToPtr(2),
			}
		case constant.EndpointTypeOpenAIVideo:
			return &dto.ImageRequest{
				Model:  model,
				Prompt: "a cute cat",
			}
		case constant.EndpointTypeOpenAIRealtime:
			return &dto.GeneralOpenAIRequest{
				Model: model,
			}
		case constant.EndpointTypeAudioSpeech:
			voice := "alloy"
			input := "Hello, this is a test audio message."
			lowerM := strings.ToLower(model)
			if channel != nil && (channel.Type == constant.ChannelTypeGemini || channel.Type == constant.ChannelTypeVertexAi) {
				voice = "Puck"
			} else if (channel != nil && channel.Type == constant.ChannelTypeMistral) || strings.Contains(lowerM, "voxtral") || strings.Contains(lowerM, "mistral") {
				voice = "en_paul_neutral"
			} else if strings.Contains(lowerM, "kurdish") || strings.Contains(lowerM, "ckb") || strings.Contains(lowerM, "ku") {
				voice = "male"
				input = "سڵاو، ئەمە پەیامێکی دەنگی تاقیکارییە."
			}
			if overrideVoice != "" {
				voice = overrideVoice
			}
			return &dto.AudioRequest{
				Model: model,
				Input: input,
				Voice: voice,
			}
		case constant.EndpointTypeAudioTranscription:
			return &dto.AudioRequest{
				Model: model,
			}
		case constant.EndpointTypeOpenAIResponse:
			// 返回 OpenAIResponsesRequest
			return &dto.OpenAIResponsesRequest{
				Model:  model,
				Input:  json.RawMessage(`[{"role":"user","content":"hi"}]`),
				Stream: lo.ToPtr(isStream),
			}
		case constant.EndpointTypeOpenAIResponseCompact:
			// 返回 OpenAIResponsesCompactionRequest
			return &dto.OpenAIResponsesCompactionRequest{
				Model: model,
				Input: testResponsesInput,
			}
		case constant.EndpointTypeAnthropic:
			return &dto.ClaudeRequest{
				Model:     model,
				Stream:    lo.ToPtr(isStream),
				MaxTokens: lo.ToPtr(maxTokensVal),
				Messages: []dto.ClaudeMessage{
					{
						Role:    "user",
						Content: userMsg,
					},
				},
			}
		case constant.EndpointTypeGemini:
			geminiMaxTokens := uint(3000)
			if maxTokensVal > 16 {
				geminiMaxTokens = maxTokensVal
			}
			return &dto.GeminiChatRequest{
				Contents: []dto.GeminiChatContent{
					{
						Role:  "user",
						Parts: []dto.GeminiPart{{Text: userMsg}},
					},
				},
				GenerationConfig: dto.GeminiChatGenerationConfig{
					MaxOutputTokens: lo.ToPtr(geminiMaxTokens),
				},
			}
		case constant.EndpointTypeOpenAI:
			req := &dto.GeneralOpenAIRequest{
				Model:  model,
				Stream: lo.ToPtr(isStream),
				Messages: []dto.Message{
					{
						Role:    "user",
						Content: userMsg,
					},
				},
				MaxTokens: lo.ToPtr(maxTokensVal),
			}
			if isStream {
				req.StreamOptions = &dto.StreamOptions{IncludeUsage: true}
			}
			return req
		}
	}

	// 自动检测逻辑（保持原有行为）
	if strings.Contains(strings.ToLower(model), "rerank") {
		return &dto.RerankRequest{
			Model:     model,
			Query:     "What is Deep Learning?",
			Documents: []any{"Deep Learning is a subset of machine learning.", "Machine learning is a field of artificial intelligence."},
			TopN:      lo.ToPtr(2),
		}
	}

	// 先判断是否为 Embedding 模型
	if strings.Contains(strings.ToLower(model), "embedding") ||
		strings.HasPrefix(model, "m3e") ||
		strings.Contains(model, "bge-") {
		// 返回 EmbeddingRequest
		return &dto.EmbeddingRequest{
			Model: model,
			Input: []any{"hello world"},
		}
	}

	lowerModel := strings.ToLower(model)
	if strings.Contains(lowerModel, "whisper") || strings.Contains(lowerModel, "transcription") || strings.Contains(lowerModel, "transcribe") || strings.HasPrefix(lowerModel, "stt") || strings.Contains(lowerModel, "voxtral") || strings.Contains(lowerModel, "deepgram") || strings.Contains(lowerModel, "nova-2") || strings.Contains(lowerModel, "nova-3") {
		return &dto.AudioRequest{
			Model: model,
		}
	}

	if strings.Contains(lowerModel, "tts") || strings.Contains(lowerModel, "speech") || strings.Contains(lowerModel, "cosyvoice") || strings.Contains(lowerModel, "fish-audio") {
		voice := "alloy"
		if channel != nil && (channel.Type == constant.ChannelTypeGemini || channel.Type == constant.ChannelTypeVertexAi) {
			voice = "Puck"
		} else if (channel != nil && channel.Type == constant.ChannelTypeMistral) || strings.Contains(lowerModel, "voxtral") || strings.Contains(lowerModel, "mistral") {
			voice = "en_paul_neutral"
		} else if strings.Contains(lowerModel, "kurdish") || strings.Contains(lowerModel, "ckb") || strings.Contains(lowerModel, "ku") {
			voice = "male"
		}
		if overrideVoice != "" {
			voice = overrideVoice
		}
		return &dto.AudioRequest{
			Model: model,
			Input: "Hello, this is a test audio message.",
			Voice: voice,
		}
	}

	if strings.Contains(lowerModel, "realtime") || strings.Contains(lowerModel, "live-preview") || strings.Contains(lowerModel, "live-exp") {
		return &dto.GeneralOpenAIRequest{
			Model: model,
		}
	}

	if strings.Contains(lowerModel, "video") || strings.Contains(lowerModel, "sora") || strings.Contains(lowerModel, "kling") || strings.Contains(lowerModel, "runway") || strings.Contains(lowerModel, "cogvideo") {
		return &dto.ImageRequest{
			Model:  model,
			Prompt: "a cinematic view of ocean waves",
		}
	}

	if strings.Contains(lowerModel, "dall-e") || strings.Contains(lowerModel, "midjourney") || strings.Contains(lowerModel, "flux") || strings.HasPrefix(lowerModel, "imagen") {
		return &dto.ImageRequest{
			Model:  model,
			Prompt: "a cute cat",
			N:      lo.ToPtr(uint(1)),
			Size:   "1024x1024",
		}
	}

	// Responses-only models (e.g. codex series)
	if strings.Contains(strings.ToLower(model), "codex") {
		return &dto.OpenAIResponsesRequest{
			Model:  model,
			Input:  testResponsesInput,
			Stream: lo.ToPtr(isStream),
		}
	}

	// Chat/Completion 请求 - 返回 GeneralOpenAIRequest
	testRequest := &dto.GeneralOpenAIRequest{
		Model:  model,
		Stream: lo.ToPtr(isStream),
		Messages: []dto.Message{
			{
				Role:    "user",
				Content: userMsg,
			},
		},
	}
	if isStream {
		testRequest.StreamOptions = &dto.StreamOptions{IncludeUsage: true}
	}

	if dto.IsOpenAIReasoningOModel(model) {
		testRequest.MaxCompletionTokens = lo.ToPtr(maxTokensVal)
	} else if strings.Contains(model, "thinking") {
		if !strings.Contains(model, "claude") {
			thinkingTokens := uint(50)
			if maxTokensVal > 50 {
				thinkingTokens = maxTokensVal
			}
			testRequest.MaxTokens = lo.ToPtr(thinkingTokens)
		}
	} else if strings.Contains(model, "gemini") {
		testRequest.MaxTokens = lo.ToPtr(uint(3000))
	} else {
		testRequest.MaxTokens = lo.ToPtr(maxTokensVal)
	}

	return testRequest
}

func TestChannel(c *gin.Context) {
	channelId, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	channel, err := model.CacheGetChannel(channelId)
	if err != nil {
		channel, err = model.GetChannelById(channelId, true)
		if err != nil {
			common.ApiError(c, err)
			return
		}
	}
	//defer func() {
	//	if channel.ChannelInfo.IsMultiKey {
	//		go func() { _ = channel.SaveChannelInfo() }()
	//	}
	//}()
	testModel := c.Query("model")
	endpointType := c.Query("endpoint_type")
	isStream, _ := strconv.ParseBool(c.Query("stream"))
	testUserID, err := resolveChannelTestUserID(c)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	tik := time.Now()
	requestCtx := context.Background()
	if c.Request != nil {
		requestCtx = c.Request.Context()
	}
	requestCtx, cancelTest := context.WithTimeout(requestCtx, channelTestBudget(channel, testModel, endpointType))
	defer cancelTest()
	result := testChannel(requestCtx, channel, testUserID, testModel, endpointType, isStream)
	if channel.ChannelInfo.IsMultiKey && result.newAPIError != nil && result.newAPIError.StatusCode == http.StatusTooManyRequests {
		rawKeys := strings.Split(strings.TrimSpace(channel.Key), "\n")
		for idx, rawKey := range rawKeys {
			if requestCtx.Err() != nil {
				break
			}
			k := strings.TrimSpace(rawKey)
			if k == "" {
				continue
			}
			if status, ok := channel.ChannelInfo.MultiKeyStatusList[idx]; ok && status != common.ChannelStatusEnabled {
				continue
			}
			candidate := *channel
			candidate.ChannelInfo.IsMultiKey = false
			candidate.Key = k
			retryRes := testChannel(requestCtx, &candidate, testUserID, testModel, endpointType, isStream)
			result = retryRes
			if retryRes.localErr == nil && (retryRes.newAPIError == nil || retryRes.newAPIError.StatusCode != http.StatusTooManyRequests) {
				break
			}
		}
	}
	if err := requestCtx.Err(); err != nil {
		code := "test_timeout"
		if errors.Is(err, context.Canceled) {
			code = "test_canceled"
		}
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error(), "error_code": code, "time": 0})
		return
	}
	if result.localErr != nil {
		resp := gin.H{
			"success": false,
			"message": withUpstreamModelEntitlementHint(result.localErr.Error()),
			"time":    0.0,
		}
		if result.newAPIError != nil {
			resp["error_code"] = result.newAPIError.GetErrorCode()
		}
		c.JSON(http.StatusOK, resp)
		return
	}
	tok := time.Now()
	milliseconds := tok.Sub(tik).Milliseconds()
	go channel.UpdateResponseTime(milliseconds)
	consumedTime := float64(milliseconds) / 1000.0
	if result.newAPIError != nil {
		errMsg := result.newAPIError.Error()
		if raw := result.newAPIError.Unwrap(); raw != nil {
			rawMsg := strings.TrimSpace(raw.Error())
			if rawMsg != "" && !strings.Contains(errMsg, rawMsg) {
				errMsg = fmt.Sprintf("%s: %s", errMsg, rawMsg)
			}
		}
		c.JSON(http.StatusOK, gin.H{
			"success":    false,
			"message":    errMsg,
			"time":       consumedTime,
			"error_code": result.newAPIError.GetErrorCode(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": result.message,
		"time":    consumedTime,
	})
}

// channelTestSummary records the outcome of one channel test cycle so the
// system task can persist a per-run result for history.
type channelTestSummary struct {
	Tested    int `json:"tested"`
	Succeeded int `json:"succeeded"`
	Failed    int `json:"failed"`
	Disabled  int `json:"disabled"`
	Enabled   int `json:"enabled"`
}

func testChannelForHealthCheck(ctx context.Context, channel *model.Channel, testUserID int, allowDisable bool, disableThreshold int64) channelTestSummary {
	summary := channelTestSummary{}
	isChannelEnabled := channel.Status == common.ChannelStatusEnabled
	tik := time.Now()
	result := testChannel(ctx, channel, testUserID, "", "", shouldUseStreamForAutomaticChannelTest(channel))
	milliseconds := time.Since(tik).Milliseconds()
	if ctx.Err() != nil {
		return summary
	}

	summary.Tested++

	shouldBanChannel := false
	newAPIError := result.newAPIError
	if newAPIError != nil {
		shouldBanChannel = service.ShouldDisableChannel(result.newAPIError, channel.Type)
	}

	if common.AutomaticDisableChannelEnabled && !shouldBanChannel {
		if milliseconds > disableThreshold {
			err := fmt.Errorf("响应时间 %.2fs 超过阈值 %.2fs", float64(milliseconds)/1000.0, float64(disableThreshold)/1000.0)
			newAPIError = types.NewOpenAIError(err, types.ErrorCodeChannelResponseTimeExceeded, http.StatusRequestTimeout)
			shouldBanChannel = true
		}
	}

	if newAPIError == nil {
		summary.Succeeded++
	} else {
		summary.Failed++
	}

	if allowDisable && isChannelEnabled && shouldBanChannel && channel.GetAutoBan() {
		processChannelError(result.context, *types.NewChannelError(channel.Id, channel.Type, channel.Name, channel.ChannelInfo.IsMultiKey, common.GetContextKeyString(result.context, constant.ContextKeyChannelKey), channel.GetAutoBan()), newAPIError)
		summary.Disabled++
	}

	if result.localErr == nil && !isChannelEnabled && service.ShouldEnableChannel(newAPIError, channel.Status) {
		service.EnableChannel(channel.Id, common.GetContextKeyString(result.context, constant.ContextKeyChannelKey), channel.Name)
		summary.Enabled++
	}

	channel.UpdateResponseTime(milliseconds)
	return summary
}

// runChannelTestWorkers executes independent channel tests with bounded
// concurrency. Results and progress are reduced by the caller goroutine, so
// summary counts and the progress reporter remain serialized.
func runChannelTestWorkers(
	ctx context.Context,
	channels []*model.Channel,
	concurrency int,
	run func(context.Context, *model.Channel) channelTestSummary,
	report func(processed, total int),
) channelTestSummary {
	if ctx == nil {
		ctx = context.Background()
	}
	total := len(channels)
	if report != nil {
		report(0, total)
	}
	if total == 0 {
		return channelTestSummary{}
	}

	workerCount := min(operation_setting.NormalizeChannelTestConcurrency(concurrency), total)
	jobs := make(chan *model.Channel)
	results := make(chan channelTestSummary)

	var workers sync.WaitGroup
	workers.Add(workerCount)
	for range workerCount {
		go func() {
			defer workers.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case channel, ok := <-jobs:
					if !ok {
						return
					}
					if ctx.Err() != nil {
						return
					}

					result := channelTestSummary{}
					if channel != nil && channel.Status != common.ChannelStatusManuallyDisabled {
						result = run(ctx, channel)
					}

					results <- result

					if common.RequestInterval > 0 {
						select {
						case <-ctx.Done():
							return
						case <-time.After(common.RequestInterval):
						}
					}
				}
			}
		}()
	}

	go func() {
		defer close(jobs)
		for _, channel := range channels {
			select {
			case <-ctx.Done():
				return
			case jobs <- channel:
			}
		}
	}()

	go func() {
		workers.Wait()
		close(results)
	}()

	summary := channelTestSummary{}
	processed := 0
	for result := range results {
		summary.Tested += result.Tested
		summary.Succeeded += result.Succeeded
		summary.Failed += result.Failed
		summary.Disabled += result.Disabled
		summary.Enabled += result.Enabled
		processed++
		if report != nil && ctx.Err() == nil {
			report(processed, total)
		}
	}
	return summary
}

// performChannelTests runs channel health checks with the configured bounded
// concurrency and honors cancellation when a system-task runner loses its
// lease.
func performChannelTests(ctx context.Context, channels []*model.Channel, testUserID int, allowDisable bool, concurrency int, report func(processed, total int)) channelTestSummary {
	if ctx == nil {
		ctx = context.Background()
	}
	disableThreshold := int64(common.ChannelDisableThreshold * 1000)
	if disableThreshold == 0 {
		disableThreshold = 10000000 // an impossible value
	}
	return runChannelTestWorkers(
		ctx,
		channels,
		concurrency,
		func(ctx context.Context, channel *model.Channel) channelTestSummary {
			return testChannelForHealthCheck(ctx, channel, testUserID, allowDisable, disableThreshold)
		},
		report,
	)
}

// runChannelTestTask runs one synchronous channel test cycle for the system task
// runner (both the scheduled job and the manual "test all channels" trigger go
// through here). It honors ctx cancellation so a runner that loses its lease
// stops promptly. mode selects the channel set: an empty mode falls back to the
// configured monitor ChannelTestMode (scheduled behavior), while a manual
// trigger passes ChannelTestModeScheduledAll to test every channel. When notify
// is set the root user is notified on completion. Cross-instance execution is
// guarded by the system task per-type lock, so no process-local guard is needed.
func runChannelTestTask(ctx context.Context, mode string, notify bool, report func(processed, total int)) (channelTestSummary, error) {
	testUserID, err := resolveChannelTestUserID(nil)
	if err != nil {
		return channelTestSummary{}, err
	}
	channels, err := model.GetAllChannels(0, 0, true, false)
	if err != nil {
		return channelTestSummary{}, err
	}
	if strings.TrimSpace(mode) == "" {
		mode = operation_setting.GetMonitorSetting().ChannelTestMode
	}
	selected := selectChannelsForAutomaticTest(channels, mode)
	allowDisable := mode != operation_setting.ChannelTestModePassiveRecovery
	concurrency := operation_setting.GetMonitorSetting().ChannelTestConcurrency
	summary := performChannelTests(ctx, selected, testUserID, allowDisable, concurrency, report)
	if notify && (ctx == nil || ctx.Err() == nil) {
		service.NotifyRootUser(dto.NotifyTypeChannelTest, "通道测试完成", "所有通道测试已完成")
	}
	return summary, nil
}

func selectChannelsForAutomaticTest(channels []*model.Channel, mode string) []*model.Channel {
	selected := make([]*model.Channel, 0, len(channels))
	for _, channel := range channels {
		if channel.Status == common.ChannelStatusManuallyDisabled {
			continue
		}
		if mode == operation_setting.ChannelTestModeAutoBanOnly && !channel.GetAutoBan() {
			continue
		}
		if mode == operation_setting.ChannelTestModePassiveRecovery && channel.Status != common.ChannelStatusAutoDisabled {
			continue
		}
		selected = append(selected, channel)
	}
	return selected
}

// TestAllChannels enqueues a channel_test system task instead of running the
// test loop inline. If any channel_test task is already active, the manual run is
// rejected so the caller does not mistake a scheduled run for this manual one.
func TestAllChannels(c *gin.Context) {
	task, created, err := service.EnqueueSystemTask(model.SystemTaskTypeChannelTest, channelTestTaskPayload{
		Mode:   operation_setting.ChannelTestModeScheduledAll,
		Notify: true,
	})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !created {
		c.JSON(http.StatusConflict, gin.H{
			"success": false,
			"message": "已有通道测试任务正在运行或等待中，不能启动本次手动任务",
			"data": gin.H{
				"task_id": task.TaskID,
				"status":  task.Status,
				"type":    task.Type,
			},
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"task_id": task.TaskID,
			"status":  task.Status,
		},
	})
}

type KeyTestOutcome struct {
	Index     int    `json:"index"`
	Key       string `json:"key"`
	MaskedKey string `json:"masked_key"`
	Status    string `json:"status"` // "success" or "error"
	LatencyMs int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

func maskChannelKey(k string) string {
	k = strings.TrimSpace(k)
	if len(k) <= 8 {
		return k
	}
	return k[:4] + "..." + k[len(k)-4:]
}

func TestAllKeysOfChannel(c *gin.Context) {
	channelId, err := strconv.Atoi(c.Param("id"))
	if err != nil || channelId <= 0 {
		common.ApiErrorMsg(c, "invalid channel id")
		return
	}
	channel, err := model.GetChannelById(channelId, true)
	if err != nil || channel == nil {
		common.ApiErrorMsg(c, "channel not found")
		return
	}
	keys := channel.GetKeys()
	if len(keys) == 0 {
		common.ApiErrorMsg(c, "channel has no keys")
		return
	}

	testModel := c.Query("model")
	endpointType := c.Query("endpoint_type")
	testUserID, err := resolveChannelTestUserID(c)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	outcomes := make([]KeyTestOutcome, len(keys))
	var wg sync.WaitGroup
	// Concurrency limit of 5 parallel key tests
	sem := make(chan struct{}, 5)

	requestCtx := context.Background()
	if c.Request != nil {
		requestCtx = c.Request.Context()
	}

	for i, k := range keys {
		outcomes[i] = KeyTestOutcome{
			Index:     i,
			Key:       k,
			MaskedKey: maskChannelKey(k),
			Status:    "pending",
		}
		wg.Add(1)
		go func(idx int, keyStr string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			chCopy := *channel
			chCopy.Key = keyStr
			chCopy.ChannelInfo.IsMultiKey = false

			tik := time.Now()
			res := testChannel(requestCtx, &chCopy, testUserID, testModel, endpointType, false)
			tok := time.Now()
			latency := tok.Sub(tik).Milliseconds()

			if res.localErr != nil {
				outcomes[idx].Status = "error"
				outcomes[idx].Error = withUpstreamModelEntitlementHint(res.localErr.Error())
				outcomes[idx].LatencyMs = latency
			} else {
				outcomes[idx].Status = "success"
				outcomes[idx].LatencyMs = latency
			}
		}(i, k)
	}
	wg.Wait()

	common.ApiSuccess(c, outcomes)
}
