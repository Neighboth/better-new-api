package controller

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/discordbot"
	"github.com/gin-gonic/gin"
)

func batchAPIError(c *gin.Context, status int, errType, message string) {
	c.JSON(status, gin.H{
		"error": gin.H{
			"message": message,
			"type":    errType,
		},
	})
}

func formatOpenAIFileObject(f *model.BatchFile) gin.H {
	return gin.H{
		"id":         f.Id,
		"object":     "file",
		"bytes":      f.Bytes,
		"created_at": f.CreatedAt,
		"filename":   f.Filename,
		"purpose":    f.Purpose,
		"status":     f.Status,
	}
}

// UploadBatchFile handles POST /v1/files (multipart form upload).
func UploadBatchFile(c *gin.Context) {
	userId := c.GetInt("id")
	tokenId := c.GetInt("token_id")
	if userId <= 0 {
		batchAPIError(c, http.StatusUnauthorized, "authentication_error", "authentication required")
		return
	}
	purpose := strings.TrimSpace(c.PostForm("purpose"))
	if purpose == "" {
		purpose = "batch"
	}
	fileHeader, err := c.FormFile("file")
	if err != nil || fileHeader == nil {
		batchAPIError(c, http.StatusBadRequest, "invalid_request_error", "file multipart field is required")
		return
	}
	if fileHeader.Size > service.MaxBatchFileBytes {
		batchAPIError(c, http.StatusRequestEntityTooLarge, "invalid_request_error", fmt.Sprintf("file exceeds maximum size of %d bytes", service.MaxBatchFileBytes))
		return
	}
	opened, err := fileHeader.Open()
	if err != nil {
		batchAPIError(c, http.StatusBadRequest, "invalid_request_error", "failed to read uploaded file")
		return
	}
	defer opened.Close()
	data, err := io.ReadAll(io.LimitReader(opened, service.MaxBatchFileBytes+1))
	if err != nil {
		batchAPIError(c, http.StatusBadRequest, "invalid_request_error", "failed to read file bytes")
		return
	}
	if int64(len(data)) > service.MaxBatchFileBytes {
		batchAPIError(c, http.StatusRequestEntityTooLarge, "invalid_request_error", "file size limit exceeded")
		return
	}
	if strings.EqualFold(purpose, "batch") {
		if _, _, err := service.ParseBatchInputJSONL(data); err != nil {
			batchAPIError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
			return
		}
	}

	fileID := service.GenerateBatchFileID()
	storagePath, err := service.SaveBatchFileContent(fileID, data)
	if err != nil {
		batchAPIError(c, http.StatusInternalServerError, "server_error", "failed to persist file")
		return
	}
	bf := &model.BatchFile{
		Id:          fileID,
		UserId:      userId,
		TokenId:     tokenId,
		Filename:    fileHeader.Filename,
		Purpose:     purpose,
		Bytes:       int64(len(data)),
		StoragePath: storagePath,
		Status:      "processed",
		CreatedAt:   time.Now().Unix(),
	}
	if err := model.CreateBatchFile(bf); err != nil {
		_ = os.Remove(storagePath)
		batchAPIError(c, http.StatusInternalServerError, "server_error", err.Error())
		return
	}
	c.JSON(http.StatusOK, formatOpenAIFileObject(bf))
}

// ListBatchFiles handles GET /v1/files.
func ListBatchFiles(c *gin.Context) {
	userId := c.GetInt("id")
	limit, _ := strconv.Atoi(c.Query("limit"))
	items, err := model.ListBatchFilesByUser(userId, c.Query("purpose"), limit)
	if err != nil {
		batchAPIError(c, http.StatusInternalServerError, "server_error", err.Error())
		return
	}
	out := make([]gin.H, 0, len(items))
	for i := range items {
		out = append(out, formatOpenAIFileObject(&items[i]))
	}
	c.JSON(http.StatusOK, gin.H{
		"object": "list",
		"data":   out,
	})
}

// RetrieveBatchFile handles GET /v1/files/:id.
func RetrieveBatchFile(c *gin.Context) {
	userId := c.GetInt("id")
	bf, err := model.GetBatchFileByIDForUser(c.Param("id"), userId)
	if err != nil || bf == nil {
		batchAPIError(c, http.StatusNotFound, "invalid_request_error", "No such File object")
		return
	}
	c.JSON(http.StatusOK, formatOpenAIFileObject(bf))
}

// RetrieveBatchFileContent handles GET /v1/files/:id/content.
func RetrieveBatchFileContent(c *gin.Context) {
	userId := c.GetInt("id")
	bf, err := model.GetBatchFileByIDForUser(c.Param("id"), userId)
	if err != nil || bf == nil {
		batchAPIError(c, http.StatusNotFound, "invalid_request_error", "No such File object")
		return
	}
	data, err := os.ReadFile(bf.StoragePath)
	if err != nil {
		batchAPIError(c, http.StatusNotFound, "invalid_request_error", "File content is unavailable")
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", bf.Filename))
	c.Data(http.StatusOK, "application/jsonl; charset=utf-8", data)
}

// DeleteBatchFile handles DELETE /v1/files/:id.
func DeleteBatchFile(c *gin.Context) {
	userId := c.GetInt("id")
	bf, err := model.DeleteBatchFileForUser(c.Param("id"), userId)
	if err != nil || bf == nil {
		batchAPIError(c, http.StatusNotFound, "invalid_request_error", "No such File object")
		return
	}
	if bf.StoragePath != "" {
		_ = os.Remove(bf.StoragePath)
	}
	c.JSON(http.StatusOK, gin.H{
		"id":      bf.Id,
		"object":  "file",
		"deleted": true,
	})
}

// CreateBatch handles POST /v1/batches.
func CreateBatch(c *gin.Context) {
	userId := c.GetInt("id")
	tokenId := c.GetInt("token_id")
	tokenName := c.GetString("token_name")
	groupName := c.GetString("group")
	if groupName == "" {
		groupName = "default"
	}

	var req struct {
		InputFileID      string         `json:"input_file_id"`
		Endpoint         string         `json:"endpoint"`
		CompletionWindow string         `json:"completion_window"`
		Metadata         map[string]any `json:"metadata"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		batchAPIError(c, http.StatusBadRequest, "invalid_request_error", "Invalid JSON body")
		return
	}
	req.InputFileID = strings.TrimSpace(req.InputFileID)
	req.Endpoint = strings.TrimSpace(req.Endpoint)
	req.CompletionWindow = strings.TrimSpace(req.CompletionWindow)
	if req.CompletionWindow == "" {
		req.CompletionWindow = "24h"
	}
	if req.InputFileID == "" {
		batchAPIError(c, http.StatusBadRequest, "invalid_request_error", "input_file_id is required")
		return
	}
	switch req.Endpoint {
	case "/v1/chat/completions", "/v1/embeddings", "/v1/responses", "/v1/completions":
	default:
		batchAPIError(c, http.StatusBadRequest, "invalid_request_error", "unsupported batch endpoint; allowed: /v1/chat/completions, /v1/embeddings, /v1/responses, /v1/completions")
		return
	}

	inputFile, err := model.GetBatchFileByIDForUser(req.InputFileID, userId)
	if err != nil || inputFile == nil {
		batchAPIError(c, http.StatusNotFound, "invalid_request_error", "input_file_id not found")
		return
	}
	inputData, err := os.ReadFile(inputFile.StoragePath)
	if err != nil {
		batchAPIError(c, http.StatusNotFound, "invalid_request_error", "input file content not found")
		return
	}
	lines, primaryModel, err := service.ParseBatchInputJSONL(inputData)
	if err != nil {
		batchAPIError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}

	gate := discordbot.CurrentModelGate()
	for _, line := range lines {
		if gate.IsModelGated(line.Model) {
			// All matches require the same guild; verify once for the job.
			if !middleware.ModelAccessAllowed(c, line.Model, true) {
				return
			}
			break
		}
	}
	userQuota, qErr := model.GetUserQuota(userId, false)
	if qErr == nil && userQuota <= 0 {
		batchAPIError(c, http.StatusForbidden, "insufficient_quota", "insufficient user balance to create batch job")
		return
	}

	ch, chErr := model.GetRandomSatisfiedChannel(groupName, primaryModel, nil, req.Endpoint)
	if chErr != nil || ch == nil {
		batchAPIError(c, http.StatusServiceUnavailable, "model_not_available", fmt.Sprintf("no available channel for model %q in group %q", primaryModel, groupName))
		return
	}

	metaJSON := "{}"
	if req.Metadata != nil {
		if b, mErr := common.Marshal(req.Metadata); mErr == nil {
			metaJSON = string(b)
		}
	}
	now := time.Now().Unix()
	job := &model.BatchJob{
		Id:                 service.GenerateBatchJobID(),
		UserId:             userId,
		TokenId:            tokenId,
		TokenName:          tokenName,
		ChannelId:          ch.Id,
		GroupName:          groupName,
		ModelName:          primaryModel,
		Endpoint:           req.Endpoint,
		InputFileId:        inputFile.Id,
		CompletionWindow:   req.CompletionWindow,
		Status:             "validating",
		RequestCountsTotal: len(lines),
		Metadata:           metaJSON,
		CreatedAt:          now,
		ExpiresAt:          now + 86400,
		UpdatedAt:          now,
	}
	if err := model.CreateBatchJob(job); err != nil {
		batchAPIError(c, http.StatusInternalServerError, "server_error", err.Error())
		return
	}
	if err := service.SubmitBatchJob(job, ch, inputData, lines); err != nil {
		job.Status = "failed"
		job.FailedAt = time.Now().Unix()
		_ = model.SaveBatchJob(job)
		var limited *service.WebRateLimitError
		if errors.As(err, &limited) {
			c.Header("Retry-After", strconv.FormatInt(limited.Seconds, 10))
			batchAPIError(c, http.StatusTooManyRequests, "rate_limit_error", limited.Error())
			return
		}
		batchAPIError(c, http.StatusBadGateway, "upstream_error", err.Error())
		return
	}
	c.JSON(http.StatusOK, service.FormatOpenAIBatchJob(job))
}

// ListBatches handles GET /v1/batches.
func ListBatches(c *gin.Context) {
	userId := c.GetInt("id")
	limit, _ := strconv.Atoi(c.Query("limit"))
	after := c.Query("after")
	items, hasMore, err := model.ListBatchJobsByUser(userId, after, limit)
	if err != nil {
		batchAPIError(c, http.StatusInternalServerError, "server_error", err.Error())
		return
	}
	out := make([]map[string]any, 0, len(items))
	for i := range items {
		synced, _ := service.SyncBatchJob(&items[i])
		if synced != nil {
			out = append(out, service.FormatOpenAIBatchJob(synced))
		}
	}
	var firstID, lastID any
	if len(items) > 0 {
		firstID = items[0].Id
		lastID = items[len(items)-1].Id
	}
	c.JSON(http.StatusOK, gin.H{
		"object":   "list",
		"data":     out,
		"first_id": firstID,
		"last_id":  lastID,
		"has_more": hasMore,
	})
}

// RetrieveBatch handles GET /v1/batches/:batch_id.
func RetrieveBatch(c *gin.Context) {
	userId := c.GetInt("id")
	job, err := model.GetBatchJobByIDForUser(c.Param("batch_id"), userId)
	if err != nil || job == nil {
		batchAPIError(c, http.StatusNotFound, "invalid_request_error", "No such Batch object")
		return
	}
	synced, _ := service.SyncBatchJob(job)
	if synced != nil {
		job = synced
	}
	c.JSON(http.StatusOK, service.FormatOpenAIBatchJob(job))
}

// CancelBatch handles POST /v1/batches/:batch_id/cancel.
func CancelBatch(c *gin.Context) {
	userId := c.GetInt("id")
	job, err := model.GetBatchJobByIDForUser(c.Param("batch_id"), userId)
	if err != nil || job == nil {
		batchAPIError(c, http.StatusNotFound, "invalid_request_error", "No such Batch object")
		return
	}
	updated, err := service.CancelBatchJob(job)
	if err != nil {
		batchAPIError(c, http.StatusInternalServerError, "server_error", err.Error())
		return
	}
	c.JSON(http.StatusOK, service.FormatOpenAIBatchJob(updated))
}
