package controller

import (
	"context"
	"io"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

type relayPayloadCapture struct {
	ctx            context.Context
	requestContext *gin.Context
	requestID      string
	request        *service.RelayLogPayloadCapture
	response       *service.LogPayloadResponseWriter
}

// Snapshot the original submission once, before mapping, prompt injection or
// retries. Discord media has its own expiry journal; never create a second
// untracked copy of those assets under the bot's billing account.
func beginRelayPayloadCapture(c *gin.Context, observeConversation bool) *relayPayloadCapture {
	settings, _ := common.GetContextKeyType[dto.UserSetting](c, constant.ContextKeyUserSetting)
	if settings.DisableRequestLogging || c.GetString(discordMediaIDContextKey) != "" {
		return nil
	}
	id := c.GetString(common.RequestIdKey)
	uid := c.GetInt("id")
	if id == "" && (!observeConversation || uid <= 0) {
		return nil
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil || storage == nil {
		return nil
	}
	reader, err := storage.NewReader()
	if err != nil {
		return nil
	}
	defer reader.Close()
	// Only the existing abuse observer needs a short prefix. The payload
	// inspector must parse a complete bounded document, never that prefix.
	if observeConversation && uid > 0 {
		if prefix, err := storage.NewReader(); err == nil {
			data, readErr := io.ReadAll(io.LimitReader(prefix, 256<<10))
			_ = prefix.Close()
			if readErr == nil && len(data) > 0 {
				go model.ObserveRelayConversationForAbuse(uid, c.GetString("username"), common.RealClientIP(c), data)
			}
		}
	}
	if id == "" {
		return nil
	}
	capture := &relayPayloadCapture{
		ctx:            c.Request.Context(),
		requestContext: c,
		requestID:      id,
		request:        service.CaptureRelayLogRequest(id, uid, c.GetHeader("Content-Type"), reader),
		response:       service.NewLogPayloadResponseWriter(c.Writer),
	}
	c.Writer = capture.response
	return capture
}

func (capture *relayPayloadCapture) finish(modelName string) {
	response := capture.response
	data, truncated := response.TakeCapturedResponse()
	if capture.ctx.Err() != nil && len(data) == 0 {
		service.DiscardRelayLogPayloadCapture(capture.request)
		return
	}
	if capture.request != nil && capture.requestContext != nil && capture.requestContext.GetBool("prompt_model_prompt_applied") {
		capture.request.HiddenModelPrompt = true
	}
	service.EnqueueSaveCapturedRelayLogPayload(capture.requestID, modelName, capture.request,
		data, response.Header().Get("Content-Type"), truncated, response.Status())
}
