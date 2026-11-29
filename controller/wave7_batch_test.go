package controller

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupWave7BatchTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&model.BatchFile{},
		&model.BatchJob{},
		&model.User{},
		&model.Channel{},
		&model.Log{},
	))
	prevDB := model.DB
	prevLogDB := model.LOG_DB
	model.DB = db
	model.LOG_DB = db
	t.Cleanup(func() {
		model.DB = prevDB
		model.LOG_DB = prevLogDB
		_ = os.RemoveAll(service.BatchStorageSubdir)
	})
	return db
}

func TestWave7BatchFilesAndNativeOpenAIBatchFlow(t *testing.T) {
	db := setupWave7BatchTestDB(t)
	gin.SetMode(gin.TestMode)

	// Fake upstream OpenAI server supporting /v1/files, /v1/batches, and output content
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/files":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"file-upstream-in","object":"file","status":"processed"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/batches":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"batch_upstream_123","object":"batch","status":"in_progress"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/batches/batch_upstream_123":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"batch_upstream_123","status":"completed","output_file_id":"file-upstream-out","request_counts":{"total":1,"completed":1,"failed":0},"completed_at":1795900000}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/files/file-upstream-out/content":
			w.Header().Set("Content-Type", "application/jsonl")
			_, _ = w.Write([]byte(`{"id":"batch_req_1","custom_id":"req-1","response":{"status_code":200,"body":{"id":"chatcmpl-1","choices":[{"index":0,"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":100,"completion_tokens":50}}}}` + "\n"))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/batches/batch_upstream_123/cancel":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"batch_upstream_123","status":"cancelling"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	baseURL := upstream.URL
	ch := &model.Channel{
		Name:    "Test OpenAI Batch",
		Type:    constant.ChannelTypeOpenAI,
		Status:  common.ChannelStatusEnabled,
		Key:     "sk-upstream-test",
		BaseURL: &baseURL,
		Models:  "gpt-4o-mini",
		Group:   "default",
	}
	require.NoError(t, db.Create(ch).Error)

	user := &model.User{
		Username: "batch_tester",
		Password: "pw",
		AffCode:  "batch1",
		Quota:    500000,
		Group:    "default",
		Status:   common.UserStatusEnabled,
	}
	require.NoError(t, db.Create(user).Error)

	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("id", user.Id)
		c.Set("token_id", 1)
		c.Set("token_name", "batch-key")
		c.Set("group", "default")
		c.Next()
	})
	r.POST("/v1/files", UploadBatchFile)
	r.GET("/v1/files", ListBatchFiles)
	r.GET("/v1/files/:id", RetrieveBatchFile)
	r.GET("/v1/files/:id/content", RetrieveBatchFileContent)
	r.DELETE("/v1/files/:id", DeleteBatchFile)
	r.GET("/v1/batches/:batch_id", RetrieveBatch)

	// 1. Upload valid batch JSONL file
	jsonlLine := `{"custom_id":"req-1","method":"POST","url":"/v1/chat/completions","body":{"model":"gpt-4o-mini","messages":[{"role":"user","content":"Hello"}]}}` + "\n"
	var formBuf bytes.Buffer
	mw := multipart.NewWriter(&formBuf)
	require.NoError(t, mw.WriteField("purpose", "batch"))
	fw, err := mw.CreateFormFile("file", "requests.jsonl")
	require.NoError(t, err)
	_, err = fw.Write([]byte(jsonlLine))
	require.NoError(t, err)
	require.NoError(t, mw.Close())

	reqUpload := httptest.NewRequest(http.MethodPost, "/v1/files", &formBuf)
	reqUpload.Header.Set("Content-Type", mw.FormDataContentType())
	wUpload := httptest.NewRecorder()
	r.ServeHTTP(wUpload, reqUpload)
	require.Equal(t, http.StatusOK, wUpload.Code, wUpload.Body.String())

	var fileObj struct {
		ID      string `json:"id"`
		Object  string `json:"object"`
		Purpose string `json:"purpose"`
	}
	require.NoError(t, common.Unmarshal(wUpload.Body.Bytes(), &fileObj))
	assert.Equal(t, "file", fileObj.Object)
	assert.Equal(t, "batch", fileObj.Purpose)
	require.NotEmpty(t, fileObj.ID)

	// 2. Submit native batch directly through service (bypasses channel cache initialization)
	lines, primaryModel, err := service.ParseBatchInputJSONL([]byte(jsonlLine))
	require.NoError(t, err)
	assert.Equal(t, "gpt-4o-mini", primaryModel)

	job := &model.BatchJob{
		Id:                 service.GenerateBatchJobID(),
		UserId:             user.Id,
		TokenId:            1,
		TokenName:          "batch-key",
		ChannelId:          ch.Id,
		GroupName:          "default",
		ModelName:          primaryModel,
		Endpoint:           "/v1/chat/completions",
		InputFileId:        fileObj.ID,
		CompletionWindow:   "24h",
		Status:             "validating",
		RequestCountsTotal: len(lines),
		CreatedAt:          time.Now().Unix(),
	}
	require.NoError(t, model.CreateBatchJob(job))
	require.NoError(t, service.SubmitBatchJob(job, ch, []byte(jsonlLine), lines))
	assert.Equal(t, "native_openai", job.ExecutionMode)
	assert.Equal(t, "batch_upstream_123", job.UpstreamBatchId)

	// 3. Retrieve batch via HTTP -> syncs upstream status, downloads output file, and bills quota
	reqGet := httptest.NewRequest(http.MethodGet, "/v1/batches/"+job.Id, nil)
	wGet := httptest.NewRecorder()
	r.ServeHTTP(wGet, reqGet)
	require.Equal(t, http.StatusOK, wGet.Code)

	var batchResp map[string]any
	require.NoError(t, common.Unmarshal(wGet.Body.Bytes(), &batchResp))
	assert.Equal(t, "completed", batchResp["status"])
	outFileID, _ := batchResp["output_file_id"].(string)
	require.NotEmpty(t, outFileID)

	// 4. Download output file content
	reqContent := httptest.NewRequest(http.MethodGet, "/v1/files/"+outFileID+"/content", nil)
	wContent := httptest.NewRecorder()
	r.ServeHTTP(wContent, reqContent)
	require.Equal(t, http.StatusOK, wContent.Code)
	assert.Contains(t, wContent.Body.String(), `"custom_id":"req-1"`)
}
