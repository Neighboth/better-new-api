package controller

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	hostdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/tidwall/gjson"
	"golang.org/x/net/proxy"
)

const (
	deepgramNativeHTTPTimeout     = 5 * time.Minute
	deepgramNativeURLFetchTimeout = 30 * time.Second
	deepgramNativeWSSessionLimit  = time.Hour
	deepgramNativeWSWriteTimeout  = 10 * time.Second
	deepgramNativeWSFrameLimit    = 32 << 20
)

var deepgramNativeUpgrader = websocket.Upgrader{
	CheckOrigin: checkDeepgramNativeOrigin,
}

func deepgramNativeRelay(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	if info == nil {
		return types.NewErrorWithStatusCode(errors.New("missing relay info"), types.ErrorCodeGenRelayInfoFailed, http.StatusInternalServerError)
	}
	nativeReq, ok := info.Request.(*hostdto.DeepgramNativeRequest)
	if !ok || nativeReq == nil {
		return types.NewErrorWithStatusCode(errors.New("invalid Deepgram native request"), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	if !info.PriceData.UsePrice || info.PriceData.ModelPrice < 0 {
		return types.NewErrorWithStatusCode(
			errors.New("Deepgram native models require an explicit per-request ModelPrice"),
			types.ErrorCodeModelPriceError,
			http.StatusBadRequest,
			types.ErrOptionWithSkipRetry(),
		)
	}

	info.InitChannelMeta(c)
	if err := helper.ModelMappedHelper(c, info, nativeReq); err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeChannelModelMappedError, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}

	upstreamPath := nativeReq.UpstreamPath
	if upstreamPath == "" {
		var found bool
		upstreamPath, found = relayconstant.DeepgramNativeEndpoint(c.Request.URL.Path)
		if !found {
			return types.NewErrorWithStatusCode(errors.New("unsupported Deepgram native path"), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		}
	}
	query, err := helper.BuildDeepgramNativeUpstreamQuery(c, upstreamPath, info.UpstreamModelName)
	if err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	var targetURL *url.URL
	if upstreamPath == relayconstant.DeepgramNativeAgentV1 {
		targetURL, err = deepgramNativeAgentTargetURL(info.ChannelBaseUrl)
	} else {
		targetURL, err = deepgramNativeTargetURL(info.ChannelBaseUrl, upstreamPath, query)
	}
	if err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}

	keyIndex := -1
	if info.ChannelIsMultiKey {
		keyIndex = info.ChannelMultiKeyIndex
	}
	route, routeErr := service.AcquireRelayProxy(info.ChannelId, keyIndex, false, info.ChannelSetting.Proxy)
	if routeErr != nil {
		return types.NewErrorWithStatusCode(routeErr, types.ErrorCodeDoRequestFailed, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
	}
	if route.Release != nil {
		defer route.Release()
	}
	if route.Worker {
		return types.NewErrorWithStatusCode(
			errors.New("worker proxy transport is not supported for native Deepgram sessions"),
			types.ErrorCodeDoRequestFailed,
			http.StatusServiceUnavailable,
			types.ErrOptionWithSkipRetry(),
		)
	}

	if nativeReq.WebSocket {
		if upstreamPath == relayconstant.DeepgramNativeAgentV1 {
			return deepgramNativeAgentWebsocket(c, info, targetURL, route)
		}
		return deepgramNativeWebsocket(c, info, nativeReq, targetURL, route)
	}
	return deepgramNativeHTTP(c, info, nativeReq, targetURL, route)
}

func deepgramNativeTargetURL(baseURL, upstreamPath string, query url.Values) (*url.URL, error) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = constant.GetChannelBaseURL(constant.ChannelTypeDeepGram)
	}
	base = strings.TrimSuffix(base, "/v1")
	parsed, err := url.Parse(base)
	if err != nil || parsed.Host == "" {
		return nil, errors.New("invalid Deepgram channel base URL")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + upstreamPath
	parsed.RawQuery = query.Encode()
	return parsed, nil
}

func deepgramNativeAgentTargetURL(baseURL string) (*url.URL, error) {
	parsed, err := deepgramNativeTargetURL(baseURL, relayconstant.DeepgramNativeAgentV1, nil)
	if err != nil {
		return nil, err
	}
	// The public REST/Listen API uses api.deepgram.com, while the Voice Agent
	// WebSocket is served from agent.deepgram.com. An operator-configured
	// non-Deepgram base is preserved for loopback/self-hosted compatibility.
	if strings.EqualFold(parsed.Hostname(), "api.deepgram.com") {
		port := parsed.Port()
		if port == "" || port == "443" {
			parsed.Host = "agent.deepgram.com"
		} else {
			parsed.Host = "agent.deepgram.com:" + port
		}
	}
	return parsed, nil
}

func deepgramNativeHTTP(
	c *gin.Context,
	info *relaycommon.RelayInfo,
	req *hostdto.DeepgramNativeRequest,
	target *url.URL,
	route service.RelayProxy,
) *types.NewAPIError {
	if req.UpstreamPath == relayconstant.DeepgramNativeListenV1 && strings.EqualFold(c.Query("async"), "true") {
		return deepgramNativeSubmitAsync(c, info, req, route)
	}
	body, contentType, prepErr := deepgramNativePreparedHTTPBody(c, req)
	if prepErr != nil {
		return types.NewErrorWithStatusCode(prepErr, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}

	requestCtx, cancel := context.WithTimeout(c.Request.Context(), deepgramNativeHTTPTimeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(requestCtx, http.MethodPost, target.String(), bytes.NewReader(body))
	if err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeDoRequestFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	httpReq.ContentLength = int64(len(body))
	httpReq.Header.Set("Authorization", "Token "+strings.TrimSpace(info.ApiKey))
	httpReq.Header.Set("Content-Type", contentType)
	httpReq.Header.Set("Accept", "*/*")

	client, err := service.GetHttpClientWithProxySettings(route.URL, info.ChannelSetting)
	if err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeDoRequestFailed, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		if requestCtx.Err() != nil && c.Request.Context().Err() == nil {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeDoRequestFailed, http.StatusGatewayTimeout)
		}
		return types.NewErrorWithStatusCode(err, types.ErrorCodeDoRequestFailed, http.StatusBadGateway)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errorBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		preview := strings.TrimSpace(string(errorBody))
		if len(preview) > 500 {
			preview = preview[:500]
		}
		if preview == "" {
			preview = http.StatusText(resp.StatusCode)
		}
		apiErr := types.NewErrorWithStatusCode(
			fmt.Errorf("Deepgram upstream HTTP %d: %s", resp.StatusCode, preview),
			types.ErrorCodeBadResponseStatusCode,
			resp.StatusCode,
		)
		return apiErr
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, helper.DeepgramNativeMaxResponse+1))
	if err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeReadResponseBodyFailed, http.StatusBadGateway)
	}
	if len(data) > helper.DeepgramNativeMaxResponse {
		return types.NewErrorWithStatusCode(
			fmt.Errorf("Deepgram response exceeds %d bytes", helper.DeepgramNativeMaxResponse),
			types.ErrorCodeBadResponseBody,
			http.StatusBadGateway,
			types.ErrOptionWithSkipRetry(),
		)
	}

	upstreamRequestID := deepgramNativeRequestID(resp.Header, data)
	deepgramNativeSettle(c, info, upstreamRequestID)
	responseContentType := resp.Header.Get("Content-Type")
	if responseContentType == "" {
		responseContentType = "application/json"
	}
	c.Data(resp.StatusCode, responseContentType, data)
	return nil
}

func deepgramNativePreparedHTTPBody(c *gin.Context, req *hostdto.DeepgramNativeRequest) ([]byte, string, error) {
	contentType := req.ContentType
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	if !strings.HasPrefix(strings.ToLower(contentType), "application/json") {
		return req.Raw, contentType, nil
	}

	var envelope struct {
		URL string `json:"url"`
	}
	if err := common.Unmarshal(req.Raw, &envelope); err != nil {
		return nil, "", err
	}
	if strings.TrimSpace(envelope.URL) == "" {
		return req.Raw, contentType, nil
	}

	fetched, fetchedContentType, err := deepgramNativeFetchURLSnapshot(c, envelope.URL, req.UpstreamPath)
	if err != nil {
		return nil, "", err
	}
	if req.UpstreamPath == relayconstant.DeepgramNativeReadV1 {
		payload, marshalErr := common.Marshal(map[string]string{"text": string(fetched)})
		if marshalErr != nil {
			return nil, "", marshalErr
		}
		return payload, "application/json", nil
	}
	if fetchedContentType == "" || strings.HasPrefix(fetchedContentType, "text/") {
		fetchedContentType = "audio/mpeg"
	}
	return fetched, fetchedContentType, nil
}

func deepgramNativeFetchURLSnapshot(c *gin.Context, rawURL, upstreamPath string) ([]byte, string, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, "", errors.New("Deepgram url must be a valid http(s) URL")
	}
	if err := service.ValidateSSRFProtectedFetchURL(parsed.String()); err != nil {
		return nil, "", err
	}
	client := service.GetSSRFProtectedHTTPClient()
	if client == nil {
		return nil, "", errors.New("protected URL fetch client is unavailable")
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), deepgramNativeURLFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Accept", "*/*")
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("Deepgram url fetch returned HTTP %d", resp.StatusCode)
	}
	limit := helper.DeepgramNativeMaxAudioBody
	if upstreamPath == relayconstant.DeepgramNativeReadV1 {
		limit = helper.DeepgramNativeMaxTextBody
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > limit {
		return nil, "", fmt.Errorf("Deepgram url content exceeds %d bytes", limit)
	}
	return data, resp.Header.Get("Content-Type"), nil
}

func deepgramNativeWebsocket(
	c *gin.Context,
	info *relaycommon.RelayInfo,
	req *hostdto.DeepgramNativeRequest,
	target *url.URL,
	route service.RelayProxy,
) *types.NewAPIError {
	switch target.Scheme {
	case "http":
		target.Scheme = "ws"
	case "https":
		target.Scheme = "wss"
	default:
		return types.NewErrorWithStatusCode(errors.New("invalid Deepgram WebSocket URL"), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}

	dialer, err := deepgramNativeWebsocketDialer(route.URL)
	if err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeDoRequestFailed, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
	}
	header := http.Header{}
	header.Set("Authorization", "Token "+strings.TrimSpace(info.ApiKey))
	header.Set("Accept", "*/*")

	dialCtx, cancelDial := context.WithTimeout(c.Request.Context(), 20*time.Second)
	upstream, resp, err := dialer.DialContext(dialCtx, target.String(), header)
	cancelDial()
	if err != nil {
		status := http.StatusBadGateway
		if resp != nil {
			status = resp.StatusCode
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
			_ = resp.Body.Close()
		}
		if c.Request.Context().Err() != nil {
			return types.NewErrorWithStatusCode(errors.New("client request canceled"), types.ErrorCodeDoRequestFailed, 499, types.ErrOptionWithSkipRetry())
		}
		return types.NewErrorWithStatusCode(err, types.ErrorCodeDoRequestFailed, status)
	}

	// The upstream session is now accepted. A later client disconnect or
	// browser upgrade failure must not turn it into a refundable pre-handshake
	// error. Settle the bounded flat session exactly once.
	deepgramNativeSettle(c, info, "")

	clientConn, upgradeErr := deepgramNativeUpgrader.Upgrade(c.Writer, c.Request, nil)
	if upgradeErr != nil {
		logger.LogError(c, "Deepgram native client WebSocket upgrade failed: "+upgradeErr.Error())
		_ = upstream.Close()
		return nil
	}

	sessionCtx, cancelSession := context.WithTimeout(c.Request.Context(), deepgramNativeWSSessionLimit)
	defer cancelSession()
	go func() {
		<-sessionCtx.Done()
		_ = upstream.Close()
		_ = clientConn.Close()
	}()

	upstream.SetReadLimit(deepgramNativeWSFrameLimit)
	clientConn.SetReadLimit(deepgramNativeWSFrameLimit)
	_ = upstream.SetReadDeadline(time.Now().Add(deepgramNativeWSSessionLimit))
	_ = clientConn.SetReadDeadline(time.Now().Add(deepgramNativeWSSessionLimit))

	var wg sync.WaitGroup
	var closeOnce sync.Once
	closeSessions := func() {
		closeOnce.Do(func() {
			cancelSession()
			_ = clientConn.Close()
			_ = upstream.Close()
		})
	}
	wg.Add(2)
	go func() {
		defer wg.Done()
		deepgramNativePump(sessionCtx, clientConn, upstream)
		closeSessions()
	}()
	go func() {
		defer wg.Done()
		deepgramNativePump(sessionCtx, upstream, clientConn)
		closeSessions()
	}()
	wg.Wait()
	closeSessions()
	return nil
}

func deepgramNativePump(ctx context.Context, dst, src *websocket.Conn) {
	for {
		if ctx.Err() != nil {
			return
		}
		messageType, data, err := src.ReadMessage()
		if err != nil {
			return
		}
		_ = dst.SetWriteDeadline(time.Now().Add(deepgramNativeWSWriteTimeout))
		if err := dst.WriteMessage(messageType, data); err != nil {
			return
		}
	}
}

func deepgramNativeAgentWebsocket(
	c *gin.Context,
	info *relaycommon.RelayInfo,
	target *url.URL,
	route service.RelayProxy,
) *types.NewAPIError {
	switch target.Scheme {
	case "http":
		target.Scheme = "ws"
	case "https":
		target.Scheme = "wss"
	default:
		return types.NewErrorWithStatusCode(errors.New("invalid Deepgram Voice Agent WebSocket URL"), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}

	dialer, err := deepgramNativeWebsocketDialer(route.URL)
	if err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeDoRequestFailed, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
	}
	header := http.Header{}
	header.Set("Authorization", "Token "+strings.TrimSpace(info.ApiKey))
	header.Set("Accept", "*/*")

	dialCtx, cancelDial := context.WithTimeout(c.Request.Context(), 20*time.Second)
	upstream, resp, err := dialer.DialContext(dialCtx, target.String(), header)
	cancelDial()
	if err != nil {
		status := http.StatusBadGateway
		if resp != nil {
			status = resp.StatusCode
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
			_ = resp.Body.Close()
		}
		if c.Request.Context().Err() != nil {
			return types.NewErrorWithStatusCode(errors.New("client request canceled"), types.ErrorCodeDoRequestFailed, 499, types.ErrOptionWithSkipRetry())
		}
		return types.NewErrorWithStatusCode(err, types.ErrorCodeDoRequestFailed, status)
	}

	clientConn, upgradeErr := deepgramNativeUpgrader.Upgrade(c.Writer, c.Request, nil)
	if upgradeErr != nil {
		logger.LogError(c, "Deepgram Voice Agent client WebSocket upgrade failed: "+upgradeErr.Error())
		_ = upstream.Close()
		return types.NewErrorWithStatusCode(upgradeErr, types.ErrorCodeDoRequestFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}

	closeAgent := func(policy string) {
		if policy != "" {
			_ = clientConn.WriteControl(
				websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.ClosePolicyViolation, policy),
				time.Now().Add(2*time.Second),
			)
		}
		_ = clientConn.Close()
		_ = upstream.Close()
	}

	clientConn.SetReadLimit(deepgramNativeWSFrameLimit)
	upstream.SetReadLimit(deepgramNativeWSFrameLimit)
	_ = clientConn.SetReadDeadline(time.Now().Add(15 * time.Second))
	messageType, settings, err := clientConn.ReadMessage()
	if err != nil {
		deepgramNativeRefund(c, info)
		closeAgent("Voice Agent settings are required")
		return nil
	}
	if messageType != websocket.TextMessage {
		deepgramNativeRefund(c, info)
		closeAgent("Voice Agent Settings must be a JSON text frame")
		return nil
	}
	if err := helper.ValidateDeepgramAgentClientMessage(settings, true); err != nil {
		deepgramNativeRefund(c, info)
		closeAgent(err.Error())
		return nil
	}

	_ = upstream.SetWriteDeadline(time.Now().Add(deepgramNativeWSWriteTimeout))
	if err := upstream.WriteMessage(messageType, settings); err != nil {
		deepgramNativeRefund(c, info)
		closeAgent("Voice Agent settings could not be forwarded")
		return nil
	}

	// A valid Settings message has reached the provider. The bounded session
	// is now billable even if the client disconnects during the conversation.
	deepgramNativeSettle(c, info, "")

	sessionCtx, cancelSession := context.WithTimeout(c.Request.Context(), deepgramNativeWSSessionLimit)
	defer cancelSession()
	go func() {
		<-sessionCtx.Done()
		closeAgent("")
	}()
	_ = clientConn.SetReadDeadline(time.Now().Add(deepgramNativeWSSessionLimit))
	_ = upstream.SetReadDeadline(time.Now().Add(deepgramNativeWSSessionLimit))

	var wg sync.WaitGroup
	var closeOnce sync.Once
	closeSessions := func() {
		closeOnce.Do(func() {
			cancelSession()
			closeAgent("")
		})
	}
	wg.Add(2)
	go func() {
		defer wg.Done()
		deepgramNativeAgentPump(sessionCtx, clientConn, upstream, false)
		closeSessions()
	}()
	go func() {
		defer wg.Done()
		deepgramNativeAgentPump(sessionCtx, upstream, clientConn, true)
		closeSessions()
	}()
	wg.Wait()
	closeSessions()
	return nil
}

func deepgramNativeAgentPump(ctx context.Context, dst, src *websocket.Conn, inspectClient bool) {
	for {
		if ctx.Err() != nil {
			return
		}
		messageType, data, err := src.ReadMessage()
		if err != nil {
			return
		}
		if inspectClient && messageType == websocket.TextMessage {
			if err := helper.ValidateDeepgramAgentClientMessage(data, false); err != nil {
				_ = dst.WriteControl(
					websocket.CloseMessage,
					websocket.FormatCloseMessage(websocket.ClosePolicyViolation, err.Error()),
					time.Now().Add(2*time.Second),
				)
				return
			}
		}
		_ = dst.SetWriteDeadline(time.Now().Add(deepgramNativeWSWriteTimeout))
		if err := dst.WriteMessage(messageType, data); err != nil {
			return
		}
	}
}

func deepgramNativeRefund(c *gin.Context, info *relaycommon.RelayInfo) {
	if info != nil && info.Billing != nil {
		info.Billing.Refund(c)
	}
}

func deepgramNativeWebsocketDialer(rawProxy string) (*websocket.Dialer, error) {
	dialer := &websocket.Dialer{
		HandshakeTimeout: 15 * time.Second,
		NetDialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
	}
	if common.TLSInsecureSkipVerify {
		dialer.TLSClientConfig = common.InsecureTLSConfig
	}
	rawProxy = strings.TrimSpace(rawProxy)
	if rawProxy == "" {
		dialer.Proxy = http.ProxyFromEnvironment
		return dialer, nil
	}
	proxyURL, err := url.Parse(rawProxy)
	if err != nil || proxyURL.Host == "" {
		return nil, errors.New("invalid Deepgram proxy URL")
	}
	switch strings.ToLower(proxyURL.Scheme) {
	case "http", "https":
		dialer.Proxy = http.ProxyURL(proxyURL)
	case "socks5", "socks5h", "socks4", "socks4a":
		forward := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
		socksDialer, err := proxy.FromURL(proxyURL, forward)
		if err != nil {
			return nil, err
		}
		contextDialer, ok := socksDialer.(proxy.ContextDialer)
		if !ok {
			return nil, errors.New("SOCKS proxy dialer does not support context cancellation")
		}
		dialer.NetDialContext = contextDialer.DialContext
	default:
		return nil, fmt.Errorf("unsupported Deepgram proxy scheme: %s", proxyURL.Scheme)
	}
	return dialer, nil
}

func checkDeepgramNativeOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return false
	}
	return strings.EqualFold(parsed.Host, r.Host)
}

func deepgramNativeRequestID(header http.Header, body []byte) string {
	if id := strings.TrimSpace(header.Get("x-dg-request-id")); id != "" {
		return id
	}
	if id := strings.TrimSpace(header.Get("x-request-id")); id != "" {
		return id
	}
	if id := gjson.GetBytes(body, "metadata.request_id").String(); id != "" {
		return id
	}
	return gjson.GetBytes(body, "request_id").String()
}

func deepgramNativeFlatQuota(info *relaycommon.RelayInfo) (int, *common.QuotaClamp) {
	if info == nil {
		return 0, nil
	}
	baseQuota := info.PriceData.ModelPrice * common.QuotaPerUnit * info.PriceData.GroupRatioInfo.GroupRatio
	finalQuota := info.PriceData.ApplyOtherRatiosToFloat(baseQuota)
	quota, clamp := common.QuotaFromFloatChecked(finalQuota)
	if quota < 0 {
		quota = 0
	}
	return quota, clamp
}

func deepgramNativeSettle(c *gin.Context, info *relaycommon.RelayInfo, upstreamRequestID string) {
	if info == nil || info.PriceData.ModelPrice <= 0 {
		return
	}
	if upstreamRequestID != "" {
		c.Set(common.UpstreamRequestIdKey, upstreamRequestID)
	}
	quota, clamp := deepgramNativeFlatQuota(info)
	if clamp != nil {
		info.QuotaClamp = clamp
	}
	if err := service.SettleBilling(c, info, quota); err != nil {
		logger.LogError(c, "Deepgram native billing settlement failed: "+err.Error())
	}
	model.UpdateUserUsedQuotaAndRequestCount(info.UserId, quota)
	model.UpdateChannelUsedQuota(info.ChannelId, quota)

	other := map[string]any{
		"deepgram_native": true,
		"billing_mode":    "flat_per_request_or_session",
		"model_price":     info.PriceData.ModelPrice,
		"group_ratio":     info.PriceData.GroupRatioInfo.GroupRatio,
	}
	if ratios := info.PriceData.OtherRatios(); len(ratios) > 0 {
		other["other_ratios"] = ratios
	}
	if clamp != nil {
		other["quota_saturation"] = clamp
	}
	model.RecordConsumeLog(c, info.UserId, model.RecordConsumeLogParams{
		ChannelId:      info.ChannelId,
		ModelName:      info.RequestedModelName,
		TokenName:      c.GetString("token_name"),
		Quota:          quota,
		Content:        "Deepgram native flat request",
		TokenId:        info.TokenId,
		UseTimeSeconds: int(time.Since(info.StartTime).Seconds()),
		IsStream:       info.IsStream,
		Group:          info.UsingGroup,
		Other:          other,
	})
}
