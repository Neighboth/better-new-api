package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/QuantumNous/new-api/common"
	hostdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/system_setting"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const deepgramCallbackMaxBody = 32 << 20

var deepgramRequestID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// The generated credentials are alphanumeric, so only JSON Unicode escapes
// can hide their bytes. Inspect escaped strings before persisting raw results.
func deepgramCallbackExposesCredentials(body []byte, token, secret string) bool {
	if bytes.Contains(body, []byte(secret)) || bytes.Contains(body, []byte(token)) {
		return true
	}
	if !bytes.Contains(body, []byte(`\u`)) {
		return false
	}
	for i := 0; i < len(body); i++ {
		if body[i] != '"' {
			continue
		}
		start := i
		for i++; i < len(body) && body[i] != '"'; i++ {
			if body[i] == '\\' {
				i++
			}
		}
		if i >= len(body) {
			return true
		}
		raw := body[start : i+1]
		if bytes.Contains(raw, []byte(`\u`)) {
			value := gjson.ParseBytes(raw).Str
			if strings.Contains(value, secret) || strings.Contains(value, token) {
				return true
			}
		}
	}
	return false
}

// DeepgramNativeCallback receives Deepgram's server-to-server callback.
// The route is public because Deepgram cannot carry the gateway user's token;
// possession of the random path token plus HTTP Basic secret authorizes it.
func DeepgramNativeCallback(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	token := strings.TrimSpace(c.Param("callback_token"))
	if token == "" {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "callback not found"})
		return
	}
	job, err := model.GetDeepgramAsyncJobByCallbackToken(token)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "callback not found"})
		return
	}
	username, secret, hasBasicAuth := c.Request.BasicAuth()
	if !hasBasicAuth || username != job.JobID || !job.CheckCallbackSecret(secret) {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "invalid callback credentials"})
		return
	}

	if job.Status != model.DeepgramAsyncJobPending {
		c.JSON(http.StatusOK, gin.H{"success": true, "duplicate": true, "job_id": job.JobID, "status": job.Status})
		return
	}
	// A provider can race its submission acknowledgement. Ask it to retry
	// until the request ID returned by the upstream has been persisted.
	if job.UpstreamRequestID == "" {
		c.Header("Retry-After", "2")
		c.Status(http.StatusServiceUnavailable)
		return
	}
	if c.Request.ContentLength > deepgramCallbackMaxBody {
		c.Status(http.StatusRequestEntityTooLarge)
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, deepgramCallbackMaxBody+1))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid callback body"})
		return
	}
	if len(body) > deepgramCallbackMaxBody {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"success": false, "message": "invalid callback body"})
		return
	}

	if !gjson.ValidBytes(body) || deepgramCallbackExposesCredentials(body, token, secret) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid callback body"})
		return
	}

	metadataID := gjson.GetBytes(body, "metadata.request_id")
	topID := gjson.GetBytes(body, "request_id")
	if metadataID.Exists() && topID.Exists() && metadataID.Str != topID.Str {
		c.Status(http.StatusBadRequest)
		return
	}
	requestID := metadataID.Str
	if !metadataID.Exists() {
		requestID = topID.Str
	}
	if !deepgramRequestID.MatchString(requestID) {
		c.Status(http.StatusBadRequest)
		return
	}
	if requestID != job.UpstreamRequestID {
		c.Status(http.StatusConflict)
		return
	}
	errorCode := gjson.GetBytes(body, "err_code").String()
	errorMessage := gjson.GetBytes(body, "err_msg").String()
	if errorMessage == "" {
		errorMessage = gjson.GetBytes(body, "error.message").String()
	}
	status := model.DeepgramAsyncJobSuccess
	if errorCode != "" || errorMessage != "" {
		status = model.DeepgramAsyncJobFailed
		if len(errorCode) > 128 {
			errorCode = "provider_error"
		}
	} else if !gjson.GetBytes(body, "results").IsObject() {
		c.Status(http.StatusBadRequest)
		return
	}
	var result json.RawMessage = body
	updated, err := model.CompleteDeepgramAsyncJob(job.Id, requestID, status, errorCode, errorMessage, result)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "callback could not be stored"})
		return
	}
	if !updated {
		c.JSON(http.StatusOK, gin.H{"success": true, "duplicate": true, "job_id": job.JobID})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "job_id": job.JobID, "status": status})
}

func GetDeepgramAsyncJob(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	jobID := strings.TrimSpace(c.Param("job_id"))
	job, err := model.GetDeepgramAsyncJobForUser(jobID, c.GetInt("id"))
	if err != nil || job.TokenId != c.GetInt("token_id") || job.TokenId <= 0 {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "job not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": job})
}

func deepgramNativeCallbackBaseURL() *url.URL {
	base, err := url.Parse(strings.TrimSpace(system_setting.ServerAddress))
	if err != nil || base.Hostname() == "" || base.User != nil || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" || base.RawPath != "" {
		return nil
	}
	if base.Scheme != "https" && !(base.Scheme == "http" && net.ParseIP(base.Hostname()).IsLoopback()) {
		return nil
	}
	return base
}

func deepgramNativeSubmitAsync(
	c *gin.Context,
	info *relaycommon.RelayInfo,
	req *hostdto.DeepgramNativeRequest,
	route service.RelayProxy,
) *types.NewAPIError {
	baseURL := deepgramNativeCallbackBaseURL()
	if baseURL == nil {
		return types.NewErrorWithStatusCode(
			errors.New("async Deepgram callbacks require a valid public server address in system settings"),
			types.ErrorCodeInvalidRequest,
			http.StatusNotImplemented,
			types.ErrOptionWithSkipRetry(),
		)
	}

	body, contentType, prepErr := deepgramNativePreparedHTTPBody(c, req)
	if prepErr != nil {
		return types.NewErrorWithStatusCode(prepErr, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}

	jobID, err := common.GenerateRandomCharsKey(24)
	if err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeUpdateDataError, http.StatusInternalServerError)
	}
	callbackToken, err := common.GenerateRandomCharsKey(32)
	if err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeUpdateDataError, http.StatusInternalServerError)
	}
	callbackSecret, err := common.GenerateRandomCharsKey(32)
	if err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeUpdateDataError, http.StatusInternalServerError)
	}
	quota, _ := deepgramNativeFlatQuota(info)
	job := &model.DeepgramAsyncJob{
		JobID:              "dgjob_" + jobID,
		UserId:             info.UserId,
		TokenId:            info.TokenId,
		ChannelId:          info.ChannelId,
		ModelName:          info.RequestedModelName,
		CallbackTokenHash:  model.DeepgramCallbackDigest(callbackToken),
		CallbackSecretHash: model.DeepgramCallbackDigest(callbackSecret),
		Status:             model.DeepgramAsyncJobPending,
		Quota:              quota,
	}
	callback := baseURL.JoinPath("deepgram/v1/callbacks", callbackToken)
	callback.User = url.UserPassword(job.JobID, callbackSecret)
	query, err := helper.BuildDeepgramNativeUpstreamQuery(c, req.UpstreamPath, info.UpstreamModelName)
	if err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	query.Set("callback", callback.String())
	query.Set("callback_method", http.MethodPost)
	target, err := deepgramNativeTargetURL(info.ChannelBaseUrl, req.UpstreamPath, query)
	if err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}

	requestCtx, cancel := context.WithTimeout(c.Request.Context(), deepgramNativeHTTPTimeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(requestCtx, http.MethodPost, target.String(), bytes.NewReader(body))
	if err != nil {
		return types.NewErrorWithStatusCode(errors.New("invalid Deepgram submit request"), types.ErrorCodeDoRequestFailed, http.StatusBadRequest)
	}
	httpReq.ContentLength = int64(len(body))
	httpReq.Header.Set("Authorization", "Token "+strings.TrimSpace(info.ApiKey))
	httpReq.Header.Set("Content-Type", contentType)
	httpReq.Header.Set("Accept", "application/json")

	client, err := service.GetHttpClientWithProxySettings(route.URL, info.ChannelSetting)
	if err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeDoRequestFailed, http.StatusServiceUnavailable)
	}
	if err := model.CreateDeepgramAsyncJob(job); err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeUpdateDataError, http.StatusInternalServerError)
	}
	// The callback contains credentials. Do not follow redirects or expose
	// the URL (including via url.Error or echoed upstream bodies).
	submitClient := *client
	submitClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := submitClient.Do(httpReq)
	if err != nil {
		_, _ = model.CompleteDeepgramAsyncJob(job.Id, "", model.DeepgramAsyncJobFailed, "transport_error", "Deepgram transport failed", nil)
		return types.NewErrorWithStatusCode(errors.New("Deepgram transport failed"), types.ErrorCodeDoRequestFailed, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
	}
	defer resp.Body.Close()
	respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = model.CompleteDeepgramAsyncJob(job.Id, "", model.DeepgramAsyncJobFailed, "upstream_error", "Deepgram submission rejected", nil)
		if resp.StatusCode < 400 {
			resp.StatusCode = http.StatusBadGateway
		}
		return types.NewErrorWithStatusCode(
			errors.New("Deepgram async submission failed"),
			types.ErrorCodeBadResponseStatusCode,
			resp.StatusCode,
		)
	}

	requestID := gjson.GetBytes(respBody, "request_id").Str
	if readErr != nil || len(respBody) > 1<<20 || !gjson.ValidBytes(respBody) || !deepgramRequestID.MatchString(requestID) || strings.Contains(requestID, callbackSecret) || strings.Contains(requestID, callbackToken) {
		_, _ = model.CompleteDeepgramAsyncJob(job.Id, "", model.DeepgramAsyncJobFailed, "invalid_response", "invalid Deepgram submission response", nil)
		return types.NewErrorWithStatusCode(errors.New("invalid Deepgram submission response"), types.ErrorCodeBadResponseStatusCode, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
	}
	if err := model.BindDeepgramRequestID(job.Id, requestID); err != nil {
		return types.NewErrorWithStatusCode(errors.New("cannot store Deepgram request ID"), types.ErrorCodeUpdateDataError, http.StatusInternalServerError, types.ErrOptionWithSkipRetry())
	}
	deepgramNativeSettle(c, info, requestID)
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusAccepted, gin.H{
		"success":    true,
		"job_id":     job.JobID,
		"request_id": requestID,
		"status":     model.DeepgramAsyncJobPending,
	})
	return nil
}
