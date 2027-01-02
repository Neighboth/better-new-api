package middleware

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/byog"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

type ModelRequest struct {
	Model string `json:"model"`
	Group string `json:"group,omitempty"`
}

func Distribute() func(c *gin.Context) {
	dispatch := func(c *gin.Context) {
		// A resumed SSE replay does not make a new upstream request, so it must
		// not re-run channel selection (which could fail if the original
		// channel is temporarily unavailable).
		if service.CanResumeStream(c.GetHeader("Last-Event-ID"), c.GetInt("id")) {
			c.Next()
			return
		}
		var channel *model.Channel
		channelId, ok := common.GetContextKey(c, constant.ContextKeyTokenSpecificChannelId)
		modelRequest, shouldSelectChannel, err := getModelRequest(c)
		if err != nil {
			abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidRequest, map[string]any{"Error": err.Error()}))
			return
		}
		// The virtual model "auto" is rewritten here, before a channel is
		// selected: the rest of the relay works on the model the router chose.
		if shouldSelectChannel {
			if !ModelAccessAllowed(c, modelRequest.Model, true) {
				return
			}
			isAutoRequest, autoErr := resolveAutoModelRequest(c, modelRequest)
			if autoErr != nil {
				autoModelAbort(c, autoErr)
				return
			}
			if isAutoRequest {
				if !ModelAccessAllowed(c, modelRequest.Model, true) {
					return
				}
				c.Set(service.AutoModelRequestedContextKey, true)
			}
		}
		if ok {
			id, err := strconv.Atoi(channelId.(string))
			if err != nil {
				abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidChannelId))
				return
			}
			channel, err = model.GetChannelById(id, true)
			if err != nil {
				abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidChannelId))
				return
			}
			if channel.Status != common.ChannelStatusEnabled {
				abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorChannelDisabled))
				return
			}
		} else {
			// Select a channel for the user
			// check token model mapping
			modelLimitEnable := common.GetContextKeyBool(c, constant.ContextKeyTokenModelLimitEnabled)
			if modelLimitEnable {
				s, ok := common.GetContextKey(c, constant.ContextKeyTokenModelLimit)
				if !ok {
					// token model limit is empty, all models are not allowed
					abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorTokenNoModelAccess))
					return
				}
				var tokenModelLimit map[string]bool
				tokenModelLimit, ok = s.(map[string]bool)
				if !ok {
					tokenModelLimit = map[string]bool{}
				}
				matchName := ratio_setting.FormatMatchingModelName(modelRequest.Model) // match gpts & thinking-*
				if _, ok := tokenModelLimit[matchName]; !ok {
					// A token that grants the virtual model grants whatever the
					// router chose for it.
					if !(autoModelRequested(c) && tokenAllowsAutoModel(tokenModelLimit)) {
						abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorTokenModelForbidden, map[string]any{"Model": modelRequest.Model}))
						return
					}
				}
			}

			if shouldSelectChannel {
				if modelRequest.Model == "" {
					abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorModelNameRequired))
					return
				}
				var selectGroup string
				usingGroup := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)

				// Resolve per-user private Auto Model alias (e.g. "auto-myapp" -> "opus-5.5")
				// and inject its optional system prompt BEFORE relay token counting & billing
				// so the user is accurately billed for the injected prompt tokens.
				if aliasRec, ok := model.ResolveUserModelAliasFull(c.GetInt("id"), modelRequest.Model); ok && aliasRec != nil {
					if !ModelAccessAllowed(c, aliasRec.TargetModel, true) {
						return
					}
					modelRequest.Model = aliasRec.TargetModel
					common.SetContextKey(c, constant.ContextKeyOriginalModel, aliasRec.TargetModel)
					if rawBody, rErr := readReusableBody(c); rErr == nil && len(rawBody) > 0 {
						if rewritten, contentType, rwErr := rewriteRequestModel(c, rawBody, aliasRec.TargetModel); rwErr == nil {
							if strings.TrimSpace(aliasRec.SystemPrompt) != "" {
								rewritten = injectAliasSystemPrompt(c.Request.URL.Path, rewritten, aliasRec.SystemPrompt)
							}
							if replaceReusableBody(c, rewritten) == nil && contentType != "" {
								c.Request.Header.Set("Content-Type", contentType)
							}
						}
					}
				}

				// A prompt model is virtual: bootstrap from its backend even when no
				// channel advertises the visible ID. Keep the original request intact;
				// Relay owns prompt injection and the unprompted restoration phase.
				selectionModel := modelRequest.Model
				promptConfig, isPromptModel := model.GetPromptModelConfig(modelRequest.Model)
				if isPromptModel && strings.TrimSpace(promptConfig.SystemPrompt) != "" {
					selectionModel = promptConfig.Backend
				}

				// Route to the user's own actively hosted fine-tuned model if matched.
				// Strictly isolated to owning userId; other users never match.
				if !isPromptModel && service.TryHandleUserFineTunedRelay(c, c.GetInt("id"), modelRequest.Model) {
					c.Abort()
					return
				}

				// A continuation request deliberately bypasses channel affinity:
				// the pinned channel just failed mid-stream and the client is
				// asking another channel to finish the answer.
				if !isPromptModel && !isStreamContinuationRequest(c) {
					if preferredChannelID, found := service.GetPreferredChannelByAffinity(c, modelRequest.Model, usingGroup); found {
						affinityUsable := false
						preferred, err := model.CacheGetChannel(preferredChannelID)
						if err == nil && preferred != nil && preferred.Status == common.ChannelStatusEnabled &&
							channelSupportsRequestPath(c, preferred, c.Request.URL.Path, modelRequest.Model) {
							if usingGroup == "auto" {
								userGroup := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
								autoGroups := service.GetRequestAutoGroups(c, userGroup)
								for _, g := range autoGroups {
									if model.IsChannelEnabledForGroupModel(g, modelRequest.Model, preferred.Id) {
										selectGroup = g
										common.SetContextKey(c, constant.ContextKeyAutoGroup, g)
										channel = preferred
										affinityUsable = true
										service.MarkChannelAffinityUsed(c, g, preferred.Id)
										break
									}
								}
							} else if model.IsChannelEnabledForGroupModel(usingGroup, modelRequest.Model, preferred.Id) {
								channel = preferred
								selectGroup = usingGroup
								affinityUsable = true
								service.MarkChannelAffinityUsed(c, usingGroup, preferred.Id)
							}
						}
						if !affinityUsable && !service.ShouldKeepChannelAffinityOnChannelDisabled() {
							service.ClearCurrentChannelAffinityCache(c)
						}
					}
				}

				// Check if BYOG DePIN network can serve this request directly
				if !isPromptModel && byog.TryHandleByogRelay(c, modelRequest.Model) {
					c.Abort()
					return
				}

				if !isPromptModel && service.ShouldPreferDeployments() && service.TryHandleDeploymentRelay(c, modelRequest.Model, usingGroup) {
					c.Abort()
					return
				}

				if channel == nil {
					blockedChannels := []int{}
					if refSet := operation_setting.GetReferralSetting(); refSet != nil && len(refSet.ExcludedChannelIds) > 0 {
						// A request that (may) spend the referral reward
						// balance may never take the excluded channels.
						if refQuota, refErr := model.GetReferralQuota(c.GetInt("id")); refErr == nil && refQuota > 0 {
							blockedChannels = append(blockedChannels, refSet.ExcludedChannelIds...)
						}
					}
					channel, selectGroup, err = service.CacheGetRandomSatisfiedChannel(&service.RetryParam{
						Ctx:               c,
						ModelName:         selectionModel,
						TokenGroup:        usingGroup,
						RequestPath:       c.Request.URL.Path,
						Retry:             common.GetPointer(0),
						BlockedChannelIds: blockedChannels,
					})
					if isPromptModel && (err != nil || channel == nil) {
						channel, selectGroup, err = service.CacheGetRandomSatisfiedChannel(&service.RetryParam{
							Ctx: c, ModelName: modelRequest.Model, TokenGroup: usingGroup,
							RequestPath: c.Request.URL.Path, Retry: common.GetPointer(0), BlockedChannelIds: blockedChannels,
						})
					}
					if errors.Is(err, service.ErrAgentClientRequired) {
						abortWithOpenAiMessage(c, http.StatusBadRequest, err.Error(), "agent_client_required")
						return
					}
					if err != nil {
						if !isPromptModel && service.TryHandleDeploymentRelay(c, modelRequest.Model, usingGroup) {
							c.Abort()
							return
						}
						showGroup := usingGroup
						if usingGroup == "auto" {
							showGroup = fmt.Sprintf("auto(%s)", selectGroup)
						}
						message := i18n.T(c, i18n.MsgDistributorGetChannelFailed, map[string]any{"Group": showGroup, "Model": modelRequest.Model, "Error": err.Error()})
						// 如果错误，但是渠道不为空，说明是数据库一致性问题
						//if channel != nil {
						//	common.SysError(fmt.Sprintf("渠道不存在：%d", channel.Id))
						//	message = "数据库一致性已被破坏，请联系管理员"
						//}
						abortWithOpenAiMessage(c, http.StatusServiceUnavailable, message, types.ErrorCodeModelNotFound)
						return
					}
					if channel == nil {
						if !isPromptModel && service.TryHandleDeploymentRelay(c, modelRequest.Model, usingGroup) {
							c.Abort()
							return
						}
						abortWithOpenAiMessage(c, http.StatusServiceUnavailable, i18n.T(c, i18n.MsgDistributorNoAvailableChannel, map[string]any{"Group": usingGroup, "Model": modelRequest.Model}), types.ErrorCodeModelNotFound)
						return
					}
				}
			}
		}
		common.SetContextKey(c, constant.ContextKeyRequestStartTime, time.Now())
		SetupContextForSelectedChannel(c, channel, modelRequest.Model)
		c.Next()
		if channel != nil && c.Writer != nil && c.Writer.Status() < http.StatusBadRequest {
			service.RecordChannelAffinity(c, channel.Id)
		}
	}
	limited := modelRequestConcurrencyHandler(dispatch)
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		// Dispatch also handles task polling/downloads and notifications. Only
		// actual inference or a live AI connection occupies a request slot.
		generation := c.Request.Method == http.MethodPost && !strings.Contains(path, "/fetch") && !strings.Contains(path, "/notify") && !strings.HasSuffix(path, "/cancel") && !strings.Contains(path, "/fine-tunes") && !strings.Contains(path, "/count_tokens") && !strings.Contains(path, ":countTokens") && !strings.HasSuffix(path, "/task/list-by-condition") && !strings.HasSuffix(path, "/submit/upload-discord-images")
		live := relayconstant.IsDeepgramNativePath(path) || strings.HasSuffix(path, "/realtime") || strings.Contains(path, "BidiGenerateContent")
		if generation || live {
			limited(c)
			return
		}
		dispatch(c)
	}
}

// isPlaygroundPath reports whether the request targets a playground relay route,
// whose body carries an extra group field used for channel selection.
func isPlaygroundPath(path string) bool {
	return strings.HasPrefix(path, "/pg/")
}

// isStreamContinuationRequest reports that the client is asking a fresh
// channel to continue an interrupted stream, so channel affinity must not pin
// the request back to the channel that just failed mid-stream.
func isStreamContinuationRequest(c *gin.Context) bool {
	value := strings.ToLower(strings.TrimSpace(c.GetHeader("X-Stream-Continuation")))
	return value == "1" || value == "true"
}

// channelSupportsRequestPath reports whether a channel can serve the request
// path and model under its configured capabilities (Advanced Custom routes,
// endpoint mode, agent/stream restrictions and context ceiling).
func channelSupportsRequestPath(c *gin.Context, channel *model.Channel, requestPath string, requestModel string) bool {
	if channel == nil {
		return false
	}
	opts := model.ChannelSelectionOptions{
		RequestPath: requestPath,
		Model:       requestModel,
	}
	if c != nil {
		if c.Request != nil {
			opts.IsAgentClient = model.IsAgentRequest(c.Request) || c.GetBool("playground_agent_request")
			opts.AllowChatToResponses = c.Request.URL.Path == "/pg/chat/completions"
		}
		if isStream, ok := c.Get(string(constant.ContextKeyIsStream)); ok {
			if streamVal, ok := isStream.(bool); ok {
				opts.StreamRequest = streamVal
			}
		}
	}
	return model.ChannelSupportsSelection(channel, opts)
}

// getModelFromRequest 从请求中读取模型信息
// 根据 Content-Type 自动处理：
// - application/json
// - application/x-www-form-urlencoded
// - multipart/form-data
func getModelFromRequest(c *gin.Context) (*ModelRequest, error) {
	if strings.HasPrefix(c.Request.Header.Get("Content-Type"), "application/json") {
		modelRequest, err := getModelFromJSONBody(c)
		if err != nil {
			return nil, errors.New(i18n.T(c, i18n.MsgDistributorInvalidRequest, map[string]any{"Error": err.Error()}))
		}
		return modelRequest, nil
	}

	var modelRequest ModelRequest
	err := common.UnmarshalBodyReusable(c, &modelRequest)
	if err != nil {
		return nil, errors.New(i18n.T(c, i18n.MsgDistributorInvalidRequest, map[string]any{"Error": err.Error()}))
	}
	return &modelRequest, nil
}

func getModelFromJSONBody(c *gin.Context) (*ModelRequest, error) {
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return nil, err
	}
	requestBody, err := storage.Bytes()
	if err != nil {
		return nil, err
	}
	if !gjson.ValidBytes(requestBody) {
		return nil, errors.New("invalid JSON request body")
	}

	values := gjson.GetManyBytes(requestBody, "model", "group", "stream", "tools")
	if c.Request.URL.Path == "/pg/chat/completions" && values[3].IsArray() && len(values[3].Array()) > 0 {
		c.Set("playground_agent_request", true)
	}
	if values[2].Type == gjson.True {
		common.SetContextKey(c, constant.ContextKeyIsStream, true)
	}
	model, err := getJSONStringValue(values[0], "model")
	if err != nil {
		return nil, err
	}
	group, err := getJSONStringValue(values[1], "group")
	if err != nil {
		return nil, err
	}

	if _, seekErr := storage.Seek(0, io.SeekStart); seekErr != nil {
		return nil, seekErr
	}
	c.Request.Body = io.NopCloser(storage)

	return &ModelRequest{
		Model: model,
		Group: group,
	}, nil
}

func getJSONStringValue(result gjson.Result, field string) (string, error) {
	if !result.Exists() || result.Type == gjson.Null {
		return "", nil
	}
	if result.Type != gjson.String {
		return "", fmt.Errorf("field %s must be a string", field)
	}
	return result.String(), nil
}

func getModelRequest(c *gin.Context) (*ModelRequest, bool, error) {
	var modelRequest ModelRequest
	shouldSelectChannel := true
	var err error
	if relayconstant.IsDeepgramNativePath(c.Request.URL.Path) {
		modelRequest.Model = strings.TrimSpace(c.Query("model"))
		if modelRequest.Model == "" {
			return nil, false, errors.New(i18n.T(c, i18n.MsgDistributorModelNameRequired))
		}
		return &modelRequest, true, nil
	}
	if strings.Contains(c.Request.URL.Path, "/mj/") {
		relayMode := relayconstant.Path2RelayModeMidjourney(c.Request.URL.Path)
		if relayMode == relayconstant.RelayModeMidjourneyTaskFetch ||
			relayMode == relayconstant.RelayModeMidjourneyTaskFetchByCondition ||
			relayMode == relayconstant.RelayModeMidjourneyNotify ||
			relayMode == relayconstant.RelayModeMidjourneyTaskImageSeed {
			shouldSelectChannel = false
		} else {
			midjourneyRequest := taskdto.MidjourneyRequest{}
			err = common.UnmarshalBodyReusable(c, &midjourneyRequest)
			if err != nil {
				return nil, false, errors.New(i18n.T(c, i18n.MsgDistributorInvalidMidjourney, map[string]any{"Error": err.Error()}))
			}
			midjourneyModel, mjErr, success := service.GetMjRequestModel(relayMode, &midjourneyRequest)
			if mjErr != nil {
				return nil, false, fmt.Errorf("%s", mjErr.Description)
			}
			if midjourneyModel == "" {
				if !success {
					return nil, false, fmt.Errorf("%s", i18n.T(c, i18n.MsgDistributorInvalidParseModel))
				} else {
					// task fetch, task fetch by condition, notify
					shouldSelectChannel = false
				}
			}
			modelRequest.Model = midjourneyModel
		}
		c.Set("relay_mode", relayMode)
	} else if strings.Contains(c.Request.URL.Path, "/suno/") {
		relayMode := relayconstant.Path2RelaySuno(c.Request.Method, c.Request.URL.Path)
		if relayMode == relayconstant.RelayModeSunoFetch ||
			relayMode == relayconstant.RelayModeSunoFetchByID {
			shouldSelectChannel = false
		} else {
			modelName := service.CoverTaskActionToModelName(constant.TaskPlatformSuno, c.Param("action"))
			modelRequest.Model = modelName
		}
		c.Set("platform", string(constant.TaskPlatformSuno))
		c.Set("relay_mode", relayMode)
	} else if strings.Contains(c.Request.URL.Path, "/v1/videos/") && strings.HasSuffix(c.Request.URL.Path, "/remix") {
		relayMode := relayconstant.RelayModeVideoSubmit
		c.Set("relay_mode", relayMode)
		shouldSelectChannel = false
	} else if strings.Contains(c.Request.URL.Path, "/v1/videos") || strings.Contains(c.Request.URL.Path, "/pg/videos") {
		//curl https://api.openai.com/v1/videos \
		//  -H "Authorization: Bearer $OPENAI_API_KEY" \
		//  -F "model=sora-2" \
		//  -F "prompt=A calico cat playing a piano on stage"
		//	-F input_reference="@image.jpg"
		relayMode := relayconstant.RelayModeUnknown
		if c.Request.Method == http.MethodPost {
			relayMode = relayconstant.RelayModeVideoSubmit
			req, err := getModelFromRequest(c)
			if err != nil {
				return nil, false, err
			}
			if req != nil {
				modelRequest.Model = req.Model
			}
		} else if c.Request.Method == http.MethodGet {
			relayMode = relayconstant.RelayModeVideoFetchByID
			shouldSelectChannel = false
			modelRequest.Model = getTaskOriginModelName(c)
		}
		c.Set("relay_mode", relayMode)
	} else if strings.Contains(c.Request.URL.Path, "/v1/video/generations") || strings.Contains(c.Request.URL.Path, "/pg/video/generations") {
		relayMode := relayconstant.RelayModeUnknown
		if c.Request.Method == http.MethodPost {
			req, err := getModelFromRequest(c)
			if err != nil {
				return nil, false, err
			}
			modelRequest.Model = req.Model
			relayMode = relayconstant.RelayModeVideoSubmit
		} else if c.Request.Method == http.MethodGet {
			relayMode = relayconstant.RelayModeVideoFetchByID
			shouldSelectChannel = false
			modelRequest.Model = getTaskOriginModelName(c)
		}
		if _, ok := c.Get("relay_mode"); !ok {
			c.Set("relay_mode", relayMode)
		}
	} else if strings.Contains(c.Request.URL.Path, "/jobs") {
		relayMode := relayconstant.RelayModeUnknown
		if c.Request.Method == http.MethodPost {
			req, err := getModelFromRequest(c)
			if err != nil {
				return nil, false, err
			}
			if req != nil {
				modelRequest.Model = req.Model
			}
			if modelRequest.Model == "" {
				var jobReq struct {
					Operation string `json:"operation"`
					Model     string `json:"model"`
				}
				if err := common.UnmarshalBodyReusable(c, &jobReq); err == nil {
					if jobReq.Model != "" {
						modelRequest.Model = jobReq.Model
					} else if jobReq.Operation == "music" {
						modelRequest.Model = "music"
					} else if jobReq.Operation == "rescale" {
						modelRequest.Model = "rescale"
					} else if strings.HasPrefix(jobReq.Operation, "image") {
						modelRequest.Model = "gpt-image-2.6-sunburst"
					} else {
						modelRequest.Model = "seedance-2.0-fast"
					}
				}
			}
			relayMode = relayconstant.RelayModeVideoSubmit
		} else if c.Request.Method == http.MethodGet {
			relayMode = relayconstant.RelayModeVideoFetchByID
			shouldSelectChannel = false
			modelRequest.Model = getTaskOriginModelName(c)
		}
		if _, ok := c.Get("relay_mode"); !ok {
			c.Set("relay_mode", relayMode)
		}
	} else if strings.HasPrefix(c.Request.URL.Path, "/v1beta/models/") || strings.HasPrefix(c.Request.URL.Path, "/v1/models/") {
		// Gemini API 路径处理: /v1beta/models/gemini-2.0-flash:generateContent
		relayMode := relayconstant.RelayModeGemini
		modelName := extractModelNameFromGeminiPath(c.Request.URL.Path)
		if modelName != "" {
			modelRequest.Model = modelName
		}
		c.Set("relay_mode", relayMode)
	} else if !strings.HasPrefix(c.Request.URL.Path, "/v1/audio/transcriptions") && !strings.Contains(c.Request.Header.Get("Content-Type"), "multipart/form-data") {
		req, err := getModelFromRequest(c)
		if err != nil {
			return nil, false, err
		}
		modelRequest.Model = req.Model
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/realtime") ||
		strings.HasSuffix(c.Request.URL.Path, "/GenerativeService.BidiGenerateContent") {
		//wss://api.openai.com/v1/realtime?model=gpt-4o-realtime-preview-2024-10-01
		// The clients of the live protocol of Gemini put the model into the
		// setup message, the model of the query has the priority over it.
		modelRequest.Model = strings.TrimPrefix(c.Query("model"), "models/")
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/moderations") {
		if modelRequest.Model == "" {
			modelRequest.Model = "text-moderation-stable"
		}
	}
	if strings.HasSuffix(c.Request.URL.Path, "embeddings") {
		if modelRequest.Model == "" {
			modelRequest.Model = c.Param("model")
		}
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/images/generations") ||
		strings.HasPrefix(c.Request.URL.Path, "/pg/images/generations") {
		modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "dall-e")
	} else if strings.HasPrefix(c.Request.URL.Path, "/v1/images/edits") {
		//modelRequest.Model = common.GetStringIfEmpty(c.PostForm("model"), "gpt-image-1")
		contentType := c.ContentType()
		if slices.Contains([]string{gin.MIMEPOSTForm, gin.MIMEMultipartPOSTForm}, contentType) {
			req, err := getModelFromRequest(c)
			if err == nil && req.Model != "" {
				modelRequest.Model = req.Model
			}
		}
	}
	path := c.Request.URL.Path
	if strings.HasPrefix(path, "/v1/audio") || strings.HasPrefix(path, "/audio") || strings.HasPrefix(path, "/v1/speech") || strings.HasPrefix(path, "/speech") {
		relayMode := relayconstant.RelayModeAudioSpeech
		if strings.HasPrefix(path, "/v1/audio/speech") || strings.HasPrefix(path, "/audio/speech") || strings.HasPrefix(path, "/v1/speech") || strings.HasPrefix(path, "/speech") {
			modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "tts-1")
		} else if strings.HasPrefix(path, "/v1/audio/translations") || strings.HasPrefix(path, "/audio/translations") {
			// 先尝试从请求读取
			if req, err := getModelFromRequest(c); err == nil && req.Model != "" {
				modelRequest.Model = req.Model
			}
			modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "whisper-1")
			relayMode = relayconstant.RelayModeAudioTranslation
		} else if strings.HasPrefix(path, "/v1/audio/transcriptions") || strings.HasPrefix(path, "/audio/transcriptions") {
			// 先尝试从请求读取
			if req, err := getModelFromRequest(c); err == nil && req.Model != "" {
				modelRequest.Model = req.Model
			}
			modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "whisper-1")
			relayMode = relayconstant.RelayModeAudioTranscription
		}
		c.Set("relay_mode", relayMode)
	}
	if isPlaygroundPath(c.Request.URL.Path) {
		// playground relay requests carry model and group in the body
		req, err := getModelFromRequest(c)
		if err != nil {
			return nil, false, err
		}
		modelRequest.Model = req.Model
		modelRequest.Group = req.Group
		common.SetContextKey(c, constant.ContextKeyTokenGroup, modelRequest.Group)
	}

	return &modelRequest, shouldSelectChannel, nil
}

// 修复 #4834: GET /v1/video/generations/:task_id && /v1/video/:task_id 此前不解析 model，
// 当 token 启用「可用模型限制」时，下游 modelLimitEnable 校验会因
// modelRequest.Model 为空而误报 "This token has no access to model"。
// 从已存储的任务记录中回填 OriginModelName 即可让校验走在正确的模型上。
func getTaskOriginModelName(c *gin.Context) string {
	if !common.GetContextKeyBool(c, constant.ContextKeyTokenModelLimitEnabled) {
		return ""
	}

	taskId := c.Param("task_id")
	if taskId == "" {
		// jimeng adapter
		taskId = c.GetString("task_id")
	}
	if taskId == "" {
		return ""
	}

	userId := c.GetInt("id")
	if task, exist, err := model.GetByTaskId(userId, taskId); err == nil && exist && task != nil {
		return task.Properties.OriginModelName
	}
	return ""
}

func SetupContextForSelectedChannel(c *gin.Context, channel *model.Channel, modelName string) *types.NewAPIError {
	return SetupContextForSelectedChannelWithKeyExclusions(c, channel, modelName, nil)
}

// SetupContextForSelectedChannelWithKeyExclusions avoids keys already attempted
// for the current combined-model variant, while retaining normal key selection.
func SetupContextForSelectedChannelWithKeyExclusions(c *gin.Context, channel *model.Channel, modelName string, excluded []int) *types.NewAPIError {
	c.Set("original_model", modelName) // for retry
	if channel == nil {
		return types.NewError(errors.New("channel is nil"), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
	}
	common.SetContextKey(c, constant.ContextKeyChannelId, channel.Id)
	common.SetContextKey(c, constant.ContextKeyChannelName, channel.Name)
	common.SetContextKey(c, constant.ContextKeyChannelType, channel.Type)
	common.SetContextKey(c, constant.ContextKeyChannelCreateTime, channel.CreatedTime)
	common.SetContextKey(c, constant.ContextKeyChannelSetting, channel.GetSetting())
	common.SetContextKey(c, constant.ContextKeyChannelOtherSetting, channel.GetOtherSettings())
	paramOverride := channel.GetParamOverride()
	headerOverride := channel.GetHeaderOverride()
	if mergedParam, applied := service.ApplyChannelAffinityOverrideTemplate(c, paramOverride); applied {
		paramOverride = mergedParam
	}
	common.SetContextKey(c, constant.ContextKeyChannelParamOverride, paramOverride)
	common.SetContextKey(c, constant.ContextKeyChannelHeaderOverride, headerOverride)
	if nil != channel.OpenAIOrganization && *channel.OpenAIOrganization != "" {
		common.SetContextKey(c, constant.ContextKeyChannelOrganization, *channel.OpenAIOrganization)
	}
	common.SetContextKey(c, constant.ContextKeyChannelAutoBan, channel.GetAutoBan())
	common.SetContextKey(c, constant.ContextKeyChannelModelMapping, channel.GetModelMapping())
	common.SetContextKey(c, constant.ContextKeyChannelStatusCodeMapping, channel.GetStatusCodeMapping())

	key, index, newAPIError := channel.GetNextEnabledKeyExcluding(excluded)
	if newAPIError != nil {
		return newAPIError
	}
	if channel.ChannelInfo.IsMultiKey {
		common.SetContextKey(c, constant.ContextKeyChannelIsMultiKey, true)
		common.SetContextKey(c, constant.ContextKeyChannelMultiKeyIndex, index)
	} else {
		// 必须设置为 false，否则在重试到单个 key 的时候会导致日志显示错误
		common.SetContextKey(c, constant.ContextKeyChannelIsMultiKey, false)
	}
	// c.Request.Header.Set("Authorization", fmt.Sprintf("Bearer %s", key))
	common.SetContextKey(c, constant.ContextKeyChannelKey, key)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, channel.GetBaseURL())

	common.SetContextKey(c, constant.ContextKeySystemPromptOverride, false)

	// TODO: api_version统一
	switch channel.Type {
	case constant.ChannelTypeAzure:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeVertexAi:
		c.Set("region", channel.Other)
	case constant.ChannelTypeXunfei:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeGemini:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeAli:
		c.Set("plugin", channel.Other)
	case constant.ChannelCloudflare:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeMokaAI:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeCoze:
		c.Set("bot_id", channel.Other)
	}
	return nil
}

// extractModelNameFromGeminiPath 从 Gemini API URL 路径中提取模型名
// 输入格式: /v1beta/models/gemini-2.0-flash:generateContent
// 输出: gemini-2.0-flash
func extractModelNameFromGeminiPath(path string) string {
	// 查找 "/models/" 的位置
	modelsPrefix := "/models/"
	modelsIndex := strings.Index(path, modelsPrefix)
	if modelsIndex == -1 {
		return ""
	}

	// 从 "/models/" 之后开始提取
	startIndex := modelsIndex + len(modelsPrefix)
	if startIndex >= len(path) {
		return ""
	}

	// The final colon separates the RPC action; public model IDs can contain
	// suffixes such as ":free" that must survive access and billing checks.
	colonIndex := strings.LastIndex(path[startIndex:], ":")
	if colonIndex == -1 {
		// 如果没有找到 ":"，返回从 "/models/" 到路径结尾的部分
		return path[startIndex:]
	}

	// 返回模型名部分
	return path[startIndex : startIndex+colonIndex]
}
