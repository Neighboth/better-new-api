package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

const (
	MaxBatchFileBytes  = 100 * 1024 * 1024 // 100 MB
	MaxBatchRequests   = 50000
	BatchStorageSubdir = "uploads/batch_files"
)

var (
	batchCancelMu  sync.Mutex
	batchCancels   = map[string]context.CancelFunc{}
	batchSyncLocks sync.Map // map[string]*sync.Mutex
)

func lockBatchSync(batchID string) func() {
	val, _ := batchSyncLocks.LoadOrStore(batchID, &sync.Mutex{})
	mu := val.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func GenerateBatchFileID() string {
	return "file-" + strings.ReplaceAll(common.GetUUID(), "-", "")[:24]
}

func GenerateBatchJobID() string {
	return "batch_" + strings.ReplaceAll(common.GetUUID(), "-", "")[:24]
}

// BatchInputLine represents one OpenAI Batch API JSONL request line.
type BatchInputLine struct {
	Model    string          `json:"-"`
	CustomID string          `json:"custom_id"`
	Method   string          `json:"method"`
	URL      string          `json:"url"`
	Body     json.RawMessage `json:"body"`
}

// BatchOutputLine represents one OpenAI Batch API JSONL output line.
type BatchOutputLine struct {
	ID       string               `json:"id"`
	CustomID string               `json:"custom_id"`
	Response *BatchOutputResponse `json:"response,omitempty"`
	Error    *BatchOutputError    `json:"error,omitempty"`
}

type BatchOutputResponse struct {
	StatusCode int             `json:"status_code"`
	RequestID  string          `json:"request_id,omitempty"`
	Body       json.RawMessage `json:"body"`
}

type BatchOutputError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// SaveBatchFileContent writes raw bytes to disk under uploads/batch_files/<id>.jsonl.
func SaveBatchFileContent(fileID string, content []byte) (string, error) {
	if int64(len(content)) > MaxBatchFileBytes {
		return "", fmt.Errorf("file size exceeds limit (%d bytes)", MaxBatchFileBytes)
	}
	if err := os.MkdirAll(BatchStorageSubdir, 0o755); err != nil {
		return "", err
	}
	cleanName := filepath.Base(strings.TrimSpace(fileID)) + ".jsonl"
	fullPath := filepath.Join(BatchStorageSubdir, cleanName)
	if err := os.WriteFile(fullPath, content, 0o600); err != nil {
		return "", err
	}
	return fullPath, nil
}

// ParseBatchInputJSONL validates and extracts lines and the primary target model.
func ParseBatchInputJSONL(data []byte) ([]BatchInputLine, string, error) {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	lines := make([]BatchInputLine, 0)
	seenIDs := make(map[string]bool)
	primaryModel := ""
	lineNo := 0

	for scanner.Scan() {
		raw := strings.TrimSpace(scanner.Text())
		if raw == "" {
			continue
		}
		lineNo++
		if lineNo > MaxBatchRequests {
			return nil, "", fmt.Errorf("batch exceeds maximum allowed requests (%d)", MaxBatchRequests)
		}
		var item BatchInputLine
		if err := common.UnmarshalJsonStr(raw, &item); err != nil {
			return nil, "", fmt.Errorf("invalid JSON on line %d: %w", lineNo, err)
		}
		item.CustomID = strings.TrimSpace(item.CustomID)
		if item.CustomID == "" {
			return nil, "", fmt.Errorf("line %d missing required field custom_id", lineNo)
		}
		if seenIDs[item.CustomID] {
			return nil, "", fmt.Errorf("duplicate custom_id %q on line %d", item.CustomID, lineNo)
		}
		seenIDs[item.CustomID] = true
		if strings.TrimSpace(item.Method) == "" {
			item.Method = http.MethodPost
		}
		if len(item.Body) == 0 {
			return nil, "", fmt.Errorf("line %d missing required field body", lineNo)
		}
		var bodyObj struct {
			Model string `json:"model"`
		}
		if err := common.Unmarshal(item.Body, &bodyObj); err != nil {
			return nil, "", fmt.Errorf("line %d body must be a JSON object", lineNo)
		}
		item.Model = strings.TrimSpace(bodyObj.Model)
		if primaryModel == "" {
			primaryModel = item.Model
		}
		lines = append(lines, item)
	}
	if err := scanner.Err(); err != nil {
		return nil, "", err
	}
	if len(lines) == 0 {
		return nil, "", errors.New("batch input file contains no requests")
	}
	if primaryModel == "" {
		return nil, "", errors.New("batch input requests must specify a model")
	}
	return lines, primaryModel, nil
}

// ResolveBatchChannelBaseURL returns the effective base URL for a channel.
func ResolveBatchChannelBaseURL(ch *model.Channel) string {
	if ch == nil {
		return ""
	}
	base := strings.TrimRight(strings.TrimSpace(ch.GetBaseURL()), "/")
	if base != "" {
		return base
	}
	if ch.Type >= 0 && ch.Type < len(constant.ChannelBaseURLs) {
		return strings.TrimRight(constant.ChannelBaseURLs[ch.Type], "/")
	}
	return ""
}

// ResolveBatchMappedModel applies channel model mapping if configured.
func ResolveBatchMappedModel(ch *model.Channel, modelName string) string {
	if ch == nil {
		return modelName
	}
	raw := strings.TrimSpace(ch.GetModelMapping())
	if raw == "" {
		return modelName
	}
	var m map[string]string
	if err := common.UnmarshalJsonStr(raw, &m); err != nil {
		return modelName
	}
	if mapped := strings.TrimSpace(m[modelName]); mapped != "" {
		return mapped
	}
	return modelName
}

func resolveBatchChannelKey(ch *model.Channel) string {
	if ch == nil {
		return ""
	}
	if key, _, apiErr := ch.GetNextEnabledKey(); apiErr == nil && strings.TrimSpace(key) != "" {
		return strings.TrimSpace(key)
	}
	return strings.TrimSpace(ch.Key)
}

func getBatchHTTPClient(ch *model.Channel) (*http.Client, error) {
	if ch == nil {
		return http.DefaultClient, nil
	}
	settings := ch.GetSetting()
	// Native batch jobs have no key index and use the channel proxy.
	if delay := ProxyCooldownSeconds(settings.Proxy); delay > 0 {
		return nil, &WebRateLimitError{Seconds: delay}
	}
	client, err := GetHttpClientWithProxySettings(settings.Proxy, settings)
	if err != nil {
		return nil, err
	}
	cp := *client
	cp.Timeout = 120 * time.Second
	base := cp.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	cp.Transport = batchProviderTransport{base: base, proxy: settings.Proxy, channelID: ch.Id}
	cp.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &cp, nil
}

type batchProviderTransport struct {
	base      http.RoundTripper
	proxy     string
	channelID int
}

func (t batchProviderTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if delay := ProxyCooldownSeconds(t.proxy); delay > 0 {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, &WebRateLimitError{Seconds: delay}
	}
	guard := webLimitTransport{base: t.base, limits: providerLimits, provider: providerKey(req.URL)}
	resp, err := guard.RoundTrip(req)
	var limit *WebRateLimitError
	if errors.As(err, &limit) && !limit.observedDeadline.IsZero() {
		recordProxyDeadline(t.proxy, t.channelID, limit.observedDeadline)
	}
	return resp, err
}

// SubmitBatchJob dispatches a newly created BatchJob via native upstream Batch API
// when supported by the selected channel, falling back cleanly to local_async execution.
func SubmitBatchJob(job *model.BatchJob, ch *model.Channel, inputData []byte, lines []BatchInputLine) error {
	if ch == nil {
		return errors.New("no available channel for batch model")
	}
	baseURL := ResolveBatchChannelBaseURL(ch)
	if target, err := url.Parse(baseURL); err == nil {
		if limit := ProviderCooldown(target); limit != nil {
			return limit
		}
	}
	if delay := ProxyCooldownSeconds(ch.GetSetting().Proxy); delay > 0 {
		return &WebRateLimitError{Seconds: delay}
	}
	apiKey := resolveBatchChannelKey(ch)
	if baseURL == "" || apiKey == "" {
		return errors.New("channel missing base URL or API key")
	}

	var limited *WebRateLimitError
	// Attempt native Anthropic Message Batches API for Claude channels.
	if ch.Type == constant.ChannelTypeAnthropic && job.Endpoint == "/v1/chat/completions" {
		upstreamID, err := submitNativeAnthropicBatch(ch, baseURL, apiKey, lines)
		if errors.As(err, &limited) {
			return limited
		}
		if err == nil && upstreamID != "" {
			job.ExecutionMode = "native_anthropic"
			job.UpstreamBatchId = upstreamID
			job.Status = "in_progress"
			job.InProgressAt = time.Now().Unix()
			return model.SaveBatchJob(job)
		}
	}

	// Attempt native OpenAI /v1/files + /v1/batches forwarding for OpenAI-compatible channels.
	if ch.Type != constant.ChannelTypeAnthropic && ch.Type != constant.ChannelTypeGemini {
		rewritten := rewriteBatchJSONLModels(lines, ch)
		upFileID, upBatchID, status, err := submitNativeOpenAIBatch(ch, baseURL, apiKey, job, rewritten)
		if errors.As(err, &limited) {
			return limited
		}
		if err == nil && upBatchID != "" {
			job.ExecutionMode = "native_openai"
			job.UpstreamInputFileId = upFileID
			job.UpstreamBatchId = upBatchID
			if status != "" {
				job.Status = status
			} else {
				job.Status = "validating"
			}
			job.InProgressAt = time.Now().Unix()
			return model.SaveBatchJob(job)
		}
	}

	// Fallback: local asynchronous execution against the upstream channel's standard API.
	job.ExecutionMode = "local_async"
	job.Status = "in_progress"
	job.InProgressAt = time.Now().Unix()
	if err := model.SaveBatchJob(job); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	batchCancelMu.Lock()
	batchCancels[job.Id] = cancel
	batchCancelMu.Unlock()

	go runLocalAsyncBatch(ctx, job.Id, ch.Id, lines)
	return nil
}

func rewriteBatchJSONLModels(lines []BatchInputLine, ch *model.Channel) []byte {
	var buf bytes.Buffer
	for _, line := range lines {
		var bodyMap map[string]any
		if err := common.Unmarshal(line.Body, &bodyMap); err == nil {
			if m, ok := bodyMap["model"].(string); ok && m != "" {
				mapped := ResolveBatchMappedModel(ch, m)
				if mapped != m {
					bodyMap["model"] = mapped
					if encoded, mErr := common.Marshal(bodyMap); mErr == nil {
						line.Body = encoded
					}
				}
			}
		}
		if b, err := common.Marshal(line); err == nil {
			buf.Write(b)
			buf.WriteByte('\n')
		}
	}
	return buf.Bytes()
}

func submitNativeOpenAIBatch(ch *model.Channel, baseURL, apiKey string, job *model.BatchJob, jsonlBytes []byte) (string, string, string, error) {
	client, err := getBatchHTTPClient(ch)
	if err != nil {
		return "", "", "", err
	}
	var formBuf bytes.Buffer
	mw := multipart.NewWriter(&formBuf)
	_ = mw.WriteField("purpose", "batch")
	fw, err := mw.CreateFormFile("file", job.InputFileId+".jsonl")
	if err != nil {
		return "", "", "", err
	}
	if _, err := fw.Write(jsonlBytes); err != nil {
		return "", "", "", err
	}
	_ = mw.Close()

	filesURL := strings.TrimRight(baseURL, "/") + "/v1/files"
	if strings.HasSuffix(strings.TrimRight(baseURL, "/"), "/v1") {
		filesURL = strings.TrimRight(baseURL, "/") + "/files"
	}
	reqFile, err := http.NewRequest(http.MethodPost, filesURL, &formBuf)
	if err != nil {
		return "", "", "", err
	}
	reqFile.Header.Set("Authorization", "Bearer "+apiKey)
	reqFile.Header.Set("Content-Type", mw.FormDataContentType())

	respFile, err := client.Do(reqFile)
	if err != nil {
		return "", "", "", err
	}
	defer respFile.Body.Close()
	if respFile.StatusCode < 200 || respFile.StatusCode >= 300 {
		return "", "", "", fmt.Errorf("upstream /v1/files status %d", respFile.StatusCode)
	}
	bodyFile, err := io.ReadAll(io.LimitReader(respFile.Body, 1<<20))
	if err != nil {
		return "", "", "", err
	}
	var fileRes struct {
		ID string `json:"id"`
	}
	if err := common.Unmarshal(bodyFile, &fileRes); err != nil || fileRes.ID == "" {
		return "", "", "", errors.New("upstream /v1/files missing id")
	}

	batchPayload := map[string]any{
		"input_file_id":     fileRes.ID,
		"endpoint":          job.Endpoint,
		"completion_window": job.CompletionWindow,
	}
	payloadBytes, err := common.Marshal(batchPayload)
	if err != nil {
		return "", "", "", err
	}

	batchesURL := strings.TrimRight(baseURL, "/") + "/v1/batches"
	if strings.HasSuffix(strings.TrimRight(baseURL, "/"), "/v1") {
		batchesURL = strings.TrimRight(baseURL, "/") + "/batches"
	}
	reqBatch, err := http.NewRequest(http.MethodPost, batchesURL, bytes.NewReader(payloadBytes))
	if err != nil {
		return "", "", "", err
	}
	reqBatch.Header.Set("Authorization", "Bearer "+apiKey)
	reqBatch.Header.Set("Content-Type", "application/json")

	respBatch, err := client.Do(reqBatch)
	if err != nil {
		return "", "", "", err
	}
	defer respBatch.Body.Close()
	if respBatch.StatusCode < 200 || respBatch.StatusCode >= 300 {
		return "", "", "", fmt.Errorf("upstream /v1/batches status %d", respBatch.StatusCode)
	}
	bodyBatch, err := io.ReadAll(io.LimitReader(respBatch.Body, 1<<20))
	if err != nil {
		return "", "", "", err
	}
	var batchRes struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if err := common.Unmarshal(bodyBatch, &batchRes); err != nil || batchRes.ID == "" {
		return "", "", "", errors.New("upstream /v1/batches missing id")
	}
	return fileRes.ID, batchRes.ID, batchRes.Status, nil
}

func submitNativeAnthropicBatch(ch *model.Channel, baseURL, apiKey string, lines []BatchInputLine) (string, error) {
	client, err := getBatchHTTPClient(ch)
	if err != nil {
		return "", err
	}
	requests := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		var body struct {
			Model       string   `json:"model"`
			MaxTokens   int      `json:"max_tokens"`
			Temperature *float64 `json:"temperature,omitempty"`
			Messages    []struct {
				Role    string `json:"role"`
				Content any    `json:"content"`
			} `json:"messages"`
		}
		if err := common.Unmarshal(line.Body, &body); err != nil {
			return "", err
		}
		maxTok := body.MaxTokens
		if maxTok <= 0 {
			maxTok = 1024
		}
		var systemParts []string
		claudeMsgs := make([]map[string]any, 0, len(body.Messages))
		for _, m := range body.Messages {
			if m.Role == "system" {
				if s, ok := m.Content.(string); ok && s != "" {
					systemParts = append(systemParts, s)
				}
				continue
			}
			claudeMsgs = append(claudeMsgs, map[string]any{
				"role":    m.Role,
				"content": m.Content,
			})
		}
		params := map[string]any{
			"model":      ResolveBatchMappedModel(ch, body.Model),
			"max_tokens": maxTok,
			"messages":   claudeMsgs,
		}
		if len(systemParts) > 0 {
			params["system"] = strings.Join(systemParts, "\n")
		}
		if body.Temperature != nil {
			params["temperature"] = *body.Temperature
		}
		requests = append(requests, map[string]any{
			"custom_id": line.CustomID,
			"params":    params,
		})
	}
	payloadBytes, err := common.Marshal(map[string]any{"requests": requests})
	if err != nil {
		return "", err
	}
	urlStr := strings.TrimRight(baseURL, "/") + "/v1/messages/batches"
	if strings.HasSuffix(strings.TrimRight(baseURL, "/"), "/v1") {
		urlStr = strings.TrimRight(baseURL, "/") + "/messages/batches"
	}
	req, err := http.NewRequest(http.MethodPost, urlStr, bytes.NewReader(payloadBytes))
	if err != nil {
		return "", err
	}
	req.Header.Set("x-api-key", apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("anthropic batches status %d", resp.StatusCode)
	}
	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	var res struct {
		ID string `json:"id"`
	}
	if err := common.Unmarshal(bodyBytes, &res); err != nil || res.ID == "" {
		return "", errors.New("anthropic batches missing id")
	}
	return res.ID, nil
}

// SyncBatchJob refreshes a native upstream batch job's status and downloads output/error files upon completion.
func SyncBatchJob(job *model.BatchJob) (*model.BatchJob, error) {
	if job == nil {
		return nil, errors.New("nil batch job")
	}
	if job.ExecutionMode == "local_async" || job.UpstreamBatchId == "" {
		return job, nil
	}
	switch job.Status {
	case "completed", "failed", "expired", "cancelled":
		if job.Status == "completed" && job.QuotaCharged == 0 && job.OutputFileId != "" {
			_ = settleBatchBilling(job)
		}
		return job, nil
	}

	unlock := lockBatchSync(job.Id)
	defer unlock()

	// Reload fresh copy under lock
	fresh, err := model.GetBatchJobByIDForUser(job.Id, job.UserId)
	if err == nil && fresh != nil {
		job = fresh
	}
	ch, err := model.GetChannelById(job.ChannelId, true)
	if err != nil || ch == nil {
		return job, nil
	}
	baseURL := ResolveBatchChannelBaseURL(ch)
	apiKey := resolveBatchChannelKey(ch)
	client, err := getBatchHTTPClient(ch)
	if err != nil {
		return job, nil
	}

	if job.ExecutionMode == "native_openai" {
		syncNativeOpenAIBatch(job, client, baseURL, apiKey)
	} else if job.ExecutionMode == "native_anthropic" {
		syncNativeAnthropicBatch(job, client, baseURL, apiKey)
	}
	_ = model.SaveBatchJob(job)
	if job.Status == "completed" && job.QuotaCharged == 0 && job.OutputFileId != "" {
		_ = settleBatchBilling(job)
	}
	return job, nil
}

func syncNativeOpenAIBatch(job *model.BatchJob, client *http.Client, baseURL, apiKey string) {
	batchesURL := strings.TrimRight(baseURL, "/") + "/v1/batches/" + job.UpstreamBatchId
	if strings.HasSuffix(strings.TrimRight(baseURL, "/"), "/v1") {
		batchesURL = strings.TrimRight(baseURL, "/") + "/batches/" + job.UpstreamBatchId
	}
	req, err := http.NewRequest(http.MethodGet, batchesURL, nil)
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return
	}
	var up struct {
		Status        string `json:"status"`
		OutputFileID  string `json:"output_file_id"`
		ErrorFileID   string `json:"error_file_id"`
		RequestCounts struct {
			Total     int `json:"total"`
			Completed int `json:"completed"`
			Failed    int `json:"failed"`
		} `json:"request_counts"`
		CompletedAt int64 `json:"completed_at"`
		FailedAt    int64 `json:"failed_at"`
		CancelledAt int64 `json:"cancelled_at"`
	}
	if err := common.Unmarshal(raw, &up); err != nil {
		return
	}
	if up.Status != "" {
		job.Status = up.Status
	}
	if up.RequestCounts.Total > 0 {
		job.RequestCountsTotal = up.RequestCounts.Total
	}
	job.RequestCountsCompleted = up.RequestCounts.Completed
	job.RequestCountsFailed = up.RequestCounts.Failed
	if up.CompletedAt > 0 {
		job.CompletedAt = up.CompletedAt
	}
	if up.FailedAt > 0 {
		job.FailedAt = up.FailedAt
	}
	if up.CancelledAt > 0 {
		job.CancelledAt = up.CancelledAt
	}
	if up.OutputFileID != "" && job.OutputFileId == "" {
		job.UpstreamOutputFileId = up.OutputFileID
		if data, err := fetchUpstreamOpenAIFile(client, baseURL, apiKey, up.OutputFileID); err == nil {
			if localID, err := persistDerivedBatchFile(job, "batch_output", data); err == nil {
				job.OutputFileId = localID
			}
		}
	}
	if up.ErrorFileID != "" && job.ErrorFileId == "" {
		job.UpstreamErrorFileId = up.ErrorFileID
		if data, err := fetchUpstreamOpenAIFile(client, baseURL, apiKey, up.ErrorFileID); err == nil {
			if localID, err := persistDerivedBatchFile(job, "batch_error", data); err == nil {
				job.ErrorFileId = localID
			}
		}
	}
}

func fetchUpstreamOpenAIFile(client *http.Client, baseURL, apiKey, fileID string) ([]byte, error) {
	urlStr := strings.TrimRight(baseURL, "/") + "/v1/files/" + fileID + "/content"
	if strings.HasSuffix(strings.TrimRight(baseURL, "/"), "/v1") {
		urlStr = strings.TrimRight(baseURL, "/") + "/files/" + fileID + "/content"
	}
	req, err := http.NewRequest(http.MethodGet, urlStr, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("upstream file content status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, MaxBatchFileBytes))
}

func syncNativeAnthropicBatch(job *model.BatchJob, client *http.Client, baseURL, apiKey string) {
	urlStr := strings.TrimRight(baseURL, "/") + "/v1/messages/batches/" + job.UpstreamBatchId
	if strings.HasSuffix(strings.TrimRight(baseURL, "/"), "/v1") {
		urlStr = strings.TrimRight(baseURL, "/") + "/messages/batches/" + job.UpstreamBatchId
	}
	req, err := http.NewRequest(http.MethodGet, urlStr, nil)
	if err != nil {
		return
	}
	req.Header.Set("x-api-key", apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return
	}
	var up struct {
		ProcessingStatus string `json:"processing_status"`
		ResultsURL       string `json:"results_url"`
		RequestCounts    struct {
			Processing int `json:"processing"`
			Succeeded  int `json:"succeeded"`
			Errored    int `json:"errored"`
			Canceled   int `json:"canceled"`
			Expired    int `json:"expired"`
		} `json:"request_counts"`
	}
	if err := common.Unmarshal(raw, &up); err != nil {
		return
	}
	job.RequestCountsCompleted = up.RequestCounts.Succeeded
	job.RequestCountsFailed = up.RequestCounts.Errored + up.RequestCounts.Canceled + up.RequestCounts.Expired
	switch up.ProcessingStatus {
	case "in_progress":
		job.Status = "in_progress"
	case "canceling":
		job.Status = "cancelling"
	case "ended":
		if up.RequestCounts.Canceled > 0 && up.RequestCounts.Succeeded == 0 {
			job.Status = "cancelled"
			job.CancelledAt = time.Now().Unix()
		} else {
			job.Status = "completed"
			job.CompletedAt = time.Now().Unix()
		}
		if up.ResultsURL != "" && job.OutputFileId == "" {
			if converted, err := fetchAndConvertAnthropicResults(client, apiKey, up.ResultsURL, job.ModelName); err == nil {
				if localID, err := persistDerivedBatchFile(job, "batch_output", converted); err == nil {
					job.OutputFileId = localID
				}
			}
		}
	}
}

func fetchAndConvertAnthropicResults(client *http.Client, apiKey, resultsURL, modelName string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, resultsURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-api-key", apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("anthropic results status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxBatchFileBytes))
	if err != nil {
		return nil, err
	}
	var outBuf bytes.Buffer
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var item struct {
			CustomID string `json:"custom_id"`
			Result   struct {
				Type    string `json:"type"`
				Message struct {
					ID      string `json:"id"`
					Model   string `json:"model"`
					Content []struct {
						Type string `json:"type"`
						Text string `json:"text"`
					} `json:"content"`
					Usage struct {
						InputTokens  int `json:"input_tokens"`
						OutputTokens int `json:"output_tokens"`
					} `json:"usage"`
				} `json:"message"`
				Error struct {
					Type    string `json:"type"`
					Message string `json:"message"`
				} `json:"error"`
			} `json:"result"`
		}
		if err := common.UnmarshalJsonStr(line, &item); err != nil {
			continue
		}
		outLine := BatchOutputLine{
			ID:       "batch_req_" + strings.ReplaceAll(common.GetUUID(), "-", "")[:16],
			CustomID: item.CustomID,
		}
		if item.Result.Type == "succeeded" {
			var textParts []string
			for _, part := range item.Result.Message.Content {
				if part.Text != "" {
					textParts = append(textParts, part.Text)
				}
			}
			mName := item.Result.Message.Model
			if mName == "" {
				mName = modelName
			}
			openaiBody, _ := common.Marshal(map[string]any{
				"id":      item.Result.Message.ID,
				"object":  "chat.completion",
				"created": time.Now().Unix(),
				"model":   mName,
				"choices": []map[string]any{
					{
						"index": 0,
						"message": map[string]any{
							"role":    "assistant",
							"content": strings.Join(textParts, ""),
						},
						"finish_reason": "stop",
					},
				},
				"usage": map[string]any{
					"prompt_tokens":     item.Result.Message.Usage.InputTokens,
					"completion_tokens": item.Result.Message.Usage.OutputTokens,
					"total_tokens":      item.Result.Message.Usage.InputTokens + item.Result.Message.Usage.OutputTokens,
				},
			})
			outLine.Response = &BatchOutputResponse{
				StatusCode: http.StatusOK,
				RequestID:  item.Result.Message.ID,
				Body:       openaiBody,
			}
		} else {
			outLine.Error = &BatchOutputError{
				Code:    item.Result.Error.Type,
				Message: item.Result.Error.Message,
			}
		}
		if b, err := common.Marshal(outLine); err == nil {
			outBuf.Write(b)
			outBuf.WriteByte('\n')
		}
	}
	return outBuf.Bytes(), nil
}

func persistDerivedBatchFile(job *model.BatchJob, purpose string, data []byte) (string, error) {
	fileID := GenerateBatchFileID()
	path, err := SaveBatchFileContent(fileID, data)
	if err != nil {
		return "", err
	}
	bf := &model.BatchFile{
		Id:          fileID,
		UserId:      job.UserId,
		TokenId:     job.TokenId,
		Filename:    fmt.Sprintf("%s_%s.jsonl", job.Id, purpose),
		Purpose:     purpose,
		Bytes:       int64(len(data)),
		StoragePath: path,
		Status:      "processed",
		CreatedAt:   time.Now().Unix(),
	}
	if err := model.CreateBatchFile(bf); err != nil {
		return "", err
	}
	return fileID, nil
}

func runLocalAsyncBatch(ctx context.Context, batchID string, channelID int, lines []BatchInputLine) {
	defer func() {
		batchCancelMu.Lock()
		delete(batchCancels, batchID)
		batchCancelMu.Unlock()
	}()

	var job model.BatchJob
	if err := model.DB.Where("id = ?", batchID).First(&job).Error; err != nil {
		return
	}
	ch, err := model.GetChannelById(channelID, true)
	if err != nil || ch == nil {
		job.Status = "failed"
		job.FailedAt = time.Now().Unix()
		_ = model.SaveBatchJob(&job)
		return
	}
	client, err := getBatchHTTPClient(ch)
	if err != nil {
		job.Status = "failed"
		job.FailedAt = time.Now().Unix()
		_ = model.SaveBatchJob(&job)
		return
	}
	baseURL := ResolveBatchChannelBaseURL(ch)
	apiKey := resolveBatchChannelKey(ch)

	const workers = 4
	type resultItem struct {
		idx int
		out BatchOutputLine
		ok  bool
	}
	jobsCh := make(chan int, len(lines))
	resultsCh := make(chan resultItem, len(lines))
	for i := range lines {
		jobsCh <- i
	}
	close(jobsCh)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobsCh {
				if ctx.Err() != nil {
					return
				}
				line := lines[idx]
				out, ok := executeSingleLocalBatchLine(ctx, client, ch, baseURL, apiKey, job.Endpoint, line)
				resultsCh <- resultItem{idx: idx, out: out, ok: ok}
			}
		}()
	}
	wg.Wait()
	close(resultsCh)

	if ctx.Err() != nil {
		job.Status = "cancelled"
		job.CancelledAt = time.Now().Unix()
		_ = model.SaveBatchJob(&job)
		return
	}

	ordered := make([]BatchOutputLine, len(lines))
	completed := 0
	failed := 0
	for res := range resultsCh {
		ordered[res.idx] = res.out
		if res.ok {
			completed++
		} else {
			failed++
		}
	}

	var outBuf, errBuf bytes.Buffer
	for _, row := range ordered {
		b, err := common.Marshal(row)
		if err != nil {
			continue
		}
		if row.Error != nil {
			errBuf.Write(b)
			errBuf.WriteByte('\n')
		} else {
			outBuf.Write(b)
			outBuf.WriteByte('\n')
		}
	}

	job.RequestCountsCompleted = completed
	job.RequestCountsFailed = failed
	if outBuf.Len() > 0 {
		if id, err := persistDerivedBatchFile(&job, "batch_output", outBuf.Bytes()); err == nil {
			job.OutputFileId = id
		}
	}
	if errBuf.Len() > 0 {
		if id, err := persistDerivedBatchFile(&job, "batch_error", errBuf.Bytes()); err == nil {
			job.ErrorFileId = id
		}
	}
	now := time.Now().Unix()
	if completed == 0 && failed > 0 {
		job.Status = "failed"
		job.FailedAt = now
	} else {
		job.Status = "completed"
		job.CompletedAt = now
	}
	_ = model.SaveBatchJob(&job)
	if job.Status == "completed" {
		_ = settleBatchBilling(&job)
	}
}

func executeSingleLocalBatchLine(ctx context.Context, client *http.Client, ch *model.Channel, baseURL, apiKey, defaultEndpoint string, line BatchInputLine) (BatchOutputLine, bool) {
	out := BatchOutputLine{
		ID:       "batch_req_" + strings.ReplaceAll(common.GetUUID(), "-", "")[:16],
		CustomID: line.CustomID,
	}
	endpoint := strings.TrimSpace(line.URL)
	if endpoint == "" {
		endpoint = defaultEndpoint
	}
	targetURL := strings.TrimRight(baseURL, "/") + endpoint
	if strings.HasSuffix(strings.TrimRight(baseURL, "/"), "/v1") && strings.HasPrefix(endpoint, "/v1/") {
		targetURL = strings.TrimRight(baseURL, "/") + strings.TrimPrefix(endpoint, "/v1")
	}

	bodyBytes := line.Body
	var bodyMap map[string]any
	if err := common.Unmarshal(line.Body, &bodyMap); err == nil {
		if m, ok := bodyMap["model"].(string); ok && m != "" {
			mapped := ResolveBatchMappedModel(ch, m)
			if mapped != m {
				bodyMap["model"] = mapped
				if encoded, mErr := common.Marshal(bodyMap); mErr == nil {
					bodyBytes = encoded
				}
			}
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(bodyBytes))
	if err != nil {
		out.Error = &BatchOutputError{Code: "request_build_error", Message: err.Error()}
		return out, false
	}
	req.Header.Set("Content-Type", "application/json")
	if ch.Type == constant.ChannelTypeAnthropic {
		req.Header.Set("x-api-key", apiKey)
		req.Header.Set("anthropic-version", "2023-06-01")
	} else {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := client.Do(req)
	if err != nil {
		out.Error = &BatchOutputError{Code: "upstream_network_error", Message: err.Error()}
		return out, false
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		out.Error = &BatchOutputError{Code: "upstream_read_error", Message: err.Error()}
		return out, false
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		out.Response = &BatchOutputResponse{
			StatusCode: resp.StatusCode,
			RequestID:  resp.Header.Get("x-request-id"),
			Body:       json.RawMessage(respBody),
		}
		return out, true
	}
	out.Error = &BatchOutputError{
		Code:    fmt.Sprintf("http_%d", resp.StatusCode),
		Message: string(respBody),
	}
	return out, false
}

// CancelBatchJob cancels either a native upstream batch or a running local_async batch.
func CancelBatchJob(job *model.BatchJob) (*model.BatchJob, error) {
	if job == nil {
		return nil, errors.New("nil batch job")
	}
	switch job.Status {
	case "completed", "failed", "expired", "cancelled":
		return job, nil
	}
	now := time.Now().Unix()
	if job.ExecutionMode == "local_async" {
		batchCancelMu.Lock()
		cancel := batchCancels[job.Id]
		delete(batchCancels, job.Id)
		batchCancelMu.Unlock()
		if cancel != nil {
			cancel()
		}
		job.Status = "cancelled"
		job.CancellingAt = now
		job.CancelledAt = now
		return job, model.SaveBatchJob(job)
	}

	ch, err := model.GetChannelById(job.ChannelId, true)
	if err == nil && ch != nil && job.UpstreamBatchId != "" {
		if client, cErr := getBatchHTTPClient(ch); cErr == nil {
			baseURL := ResolveBatchChannelBaseURL(ch)
			apiKey := resolveBatchChannelKey(ch)
			if job.ExecutionMode == "native_openai" {
				urlStr := strings.TrimRight(baseURL, "/") + "/v1/batches/" + job.UpstreamBatchId + "/cancel"
				if strings.HasSuffix(strings.TrimRight(baseURL, "/"), "/v1") {
					urlStr = strings.TrimRight(baseURL, "/") + "/batches/" + job.UpstreamBatchId + "/cancel"
				}
				if req, rErr := http.NewRequest(http.MethodPost, urlStr, nil); rErr == nil {
					req.Header.Set("Authorization", "Bearer "+apiKey)
					if resp, dErr := client.Do(req); dErr == nil {
						_ = resp.Body.Close()
					}
				}
			} else if job.ExecutionMode == "native_anthropic" {
				urlStr := strings.TrimRight(baseURL, "/") + "/v1/messages/batches/" + job.UpstreamBatchId + "/cancel"
				if strings.HasSuffix(strings.TrimRight(baseURL, "/"), "/v1") {
					urlStr = strings.TrimRight(baseURL, "/") + "/messages/batches/" + job.UpstreamBatchId + "/cancel"
				}
				if req, rErr := http.NewRequest(http.MethodPost, urlStr, nil); rErr == nil {
					req.Header.Set("x-api-key", apiKey)
					req.Header.Set("anthropic-version", "2023-06-01")
					if resp, dErr := client.Do(req); dErr == nil {
						_ = resp.Body.Close()
					}
				}
			}
		}
	}
	job.Status = "cancelling"
	job.CancellingAt = now
	return job, model.SaveBatchJob(job)
}

// ComputeBatchQuotaFromOutput scans output JSONL usage tokens and computes a safe,
// overflow-protected quota charge via common.QuotaRoundChecked.
func ComputeBatchQuotaFromOutput(modelName, groupName string, outputJSONL []byte) (quota int, promptTokens int, completionTokens int) {
	scanner := bufio.NewScanner(bytes.NewReader(outputJSONL))
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		raw := strings.TrimSpace(scanner.Text())
		if raw == "" {
			continue
		}
		var row BatchOutputLine
		if err := common.UnmarshalJsonStr(raw, &row); err != nil || row.Response == nil {
			continue
		}
		var body struct {
			Usage struct {
				PromptTokens     int `json:"prompt_tokens"`
				CompletionTokens int `json:"completion_tokens"`
				InputTokens      int `json:"input_tokens"`
				OutputTokens     int `json:"output_tokens"`
			} `json:"usage"`
		}
		if err := common.Unmarshal(row.Response.Body, &body); err != nil {
			continue
		}
		pt := body.Usage.PromptTokens
		if pt == 0 {
			pt = body.Usage.InputTokens
		}
		ct := body.Usage.CompletionTokens
		if ct == 0 {
			ct = body.Usage.OutputTokens
		}
		if pt > 0 {
			promptTokens += pt
		}
		if ct > 0 {
			completionTokens += ct
		}
	}
	if promptTokens == 0 && completionTokens == 0 {
		return 0, 0, 0
	}
	modelRatio, _, _ := ratio_setting.GetModelRatio(modelName)
	if modelRatio <= 0 {
		modelRatio = 1
	}
	completionRatio := ratio_setting.GetCompletionRatio(modelName)
	if completionRatio <= 0 {
		completionRatio = 1
	}
	groupRatio := ratio_setting.GetGroupRatio(groupName)
	if groupRatio <= 0 {
		groupRatio = 1
	}
	rawQuota := (float64(promptTokens) + float64(completionTokens)*completionRatio) * modelRatio * groupRatio
	rounded, _ := common.QuotaRoundChecked(rawQuota)
	if rounded < 0 {
		rounded = 0
	}
	return rounded, promptTokens, completionTokens
}

func settleBatchBilling(job *model.BatchJob) error {
	if job == nil || job.OutputFileId == "" || job.QuotaCharged > 0 {
		return nil
	}
	outFile, err := model.GetBatchFileByIDForUser(job.OutputFileId, job.UserId)
	if err != nil || outFile == nil || outFile.StoragePath == "" {
		return err
	}
	data, err := os.ReadFile(outFile.StoragePath)
	if err != nil {
		return err
	}
	quota, pt, ct := ComputeBatchQuotaFromOutput(job.ModelName, job.GroupName, data)
	if quota <= 0 {
		return nil
	}
	// Atomic idempotency guard so concurrent GET /v1/batches/:id never double-charges.
	res := model.DB.Model(&model.BatchJob{}).
		Where("id = ? AND quota_charged = 0", job.Id).
		Updates(map[string]any{
			"quota_charged":     quota,
			"prompt_tokens":     pt,
			"completion_tokens": ct,
			"updated_at":        time.Now().Unix(),
		})
	if res.Error != nil || res.RowsAffected == 0 {
		return res.Error
	}
	job.QuotaCharged = quota
	job.PromptTokens = pt
	job.CompletionTokens = ct
	if err := model.DecreaseUserQuota(job.UserId, quota, true); err != nil {
		return err
	}
	model.RecordConsumeLog(nil, job.UserId, model.RecordConsumeLogParams{
		ChannelId:        job.ChannelId,
		PromptTokens:     pt,
		CompletionTokens: ct,
		ModelName:        job.ModelName,
		TokenName:        job.TokenName,
		Quota:            quota,
		Content:          fmt.Sprintf("Batch API %s (%s)", job.Id, job.ExecutionMode),
		TokenId:          job.TokenId,
		Group:            job.GroupName,
	})
	return nil
}

// FormatOpenAIBatchJob formats a BatchJob in the standard OpenAI Batch API JSON shape.
func FormatOpenAIBatchJob(job *model.BatchJob) map[string]any {
	var metadata any = nil
	if strings.TrimSpace(job.Metadata) != "" && job.Metadata != "{}" {
		var m map[string]any
		if common.UnmarshalJsonStr(job.Metadata, &m) == nil {
			metadata = m
		}
	}
	var errObj any = nil
	if strings.TrimSpace(job.Errors) != "" {
		var e any
		if common.UnmarshalJsonStr(job.Errors, &e) == nil {
			errObj = e
		}
	}
	optInt64 := func(v int64) any {
		if v <= 0 {
			return nil
		}
		return v
	}
	optStr := func(v string) any {
		if strings.TrimSpace(v) == "" {
			return nil
		}
		return v
	}
	return map[string]any{
		"id":                job.Id,
		"object":            "batch",
		"endpoint":          job.Endpoint,
		"errors":            errObj,
		"input_file_id":     job.InputFileId,
		"completion_window": job.CompletionWindow,
		"status":            job.Status,
		"output_file_id":    optStr(job.OutputFileId),
		"error_file_id":     optStr(job.ErrorFileId),
		"created_at":        job.CreatedAt,
		"in_progress_at":    optInt64(job.InProgressAt),
		"expires_at":        optInt64(job.ExpiresAt),
		"finalizing_at":     optInt64(job.FinalizingAt),
		"completed_at":      optInt64(job.CompletedAt),
		"failed_at":         optInt64(job.FailedAt),
		"cancelling_at":     optInt64(job.CancellingAt),
		"cancelled_at":      optInt64(job.CancelledAt),
		"request_counts": map[string]int{
			"total":     job.RequestCountsTotal,
			"completed": job.RequestCountsCompleted,
			"failed":    job.RequestCountsFailed,
		},
		"metadata": metadata,
	}
}
