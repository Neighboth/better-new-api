package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupPromptModelMetaDB(t *testing.T) {
	t.Helper()
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousMainType, previousLogType := common.MainDatabaseType(), common.LogDatabaseType()
	previousRedis := common.RedisEnabled
	setupModelListControllerTestDB(t)
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousMainType, previousLogType)
		common.RedisEnabled = previousRedis
		model.InvalidatePromptModelCache()
	})
}

func TestPromptModelMetaPreservesLongUnicodePromptOnCreateAndUpdate(t *testing.T) {
	setupPromptModelMetaDB(t)
	r := gin.New()
	r.POST("/models", CreateModelMeta)
	r.PUT("/models", UpdateModelMeta)
	text := "  \n" + strings.Repeat("Türkçe 日本語 🧭\t", 6000) + "\n  "
	entry := model.Model{ModelName: "long-prompt", Status: 1, PromptModelEnabled: true, PromptModelBackend: "backend", PromptModelSystemPrompt: text}
	t.Cleanup(model.InvalidatePromptModelCache)
	for _, method := range []string{http.MethodPost, http.MethodPut} {
		if method == http.MethodPut {
			entry.PromptModelSystemPrompt = "\t" + text + "\n"
		}
		body, err := common.Marshal(entry)
		require.NoError(t, err)
		req := httptest.NewRequest(method, "/models", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var result struct{ Success bool }
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &result))
		require.True(t, result.Success, w.Body.String())
		var saved model.Model
		require.NoError(t, model.DB.Where("model_name = ?", entry.ModelName).First(&saved).Error)
		assert.Equal(t, entry.PromptModelSystemPrompt, saved.PromptModelSystemPrompt)
		cfg, ok := model.GetPromptModelConfig(entry.ModelName)
		require.True(t, ok)
		assert.Equal(t, entry.PromptModelSystemPrompt, cfg.SystemPrompt, "the cached relay config must not trim administrator text")
		entry.Id = saved.Id
	}
}

func TestPromptModelMetaRejectsOversizedPromptWithHTTP400WithoutSaving(t *testing.T) {
	setupPromptModelMetaDB(t)
	r := gin.New()
	r.POST("/models", CreateModelMeta)
	r.PUT("/models", UpdateModelMeta)
	existing := model.Model{ModelName: "saved-prompt", Status: 1, PromptModelEnabled: true, PromptModelBackend: "backend", PromptModelSystemPrompt: "keep this prompt"}
	require.NoError(t, model.DB.Create(&existing).Error)
	for _, tc := range []struct {
		name, method string
		enabled      bool
		id           int
	}{
		{"oversized-enabled-create", http.MethodPost, true, 0},
		{"oversized-disabled-create", http.MethodPost, false, 0},
		{"oversized-enabled-update", http.MethodPut, true, existing.Id},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := model.Model{Id: tc.id, ModelName: tc.name, PromptModelEnabled: tc.enabled, PromptModelBackend: "backend", PromptModelSystemPrompt: strings.Repeat("界", (2*1024*1024)/3+1)}
			body, err := common.Marshal(entry)
			require.NoError(t, err)
			req := httptest.NewRequest(tc.method, "/models", strings.NewReader(string(body)))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			assert.Equal(t, http.StatusBadRequest, w.Code)
			assert.Contains(t, w.Body.String(), "Prompt model system prompt exceeds the 2 MiB UTF-8 limit.")
			var count int64
			require.NoError(t, model.DB.Model(&model.Model{}).Where("model_name = ?", entry.ModelName).Count(&count).Error)
			assert.Zero(t, count)
		})
	}
	var saved model.Model
	require.NoError(t, model.DB.First(&saved, existing.Id).Error)
	assert.Equal(t, existing.ModelName, saved.ModelName)
	assert.Equal(t, existing.PromptModelSystemPrompt, saved.PromptModelSystemPrompt)
}

func TestPromptModelMetaAcceptsExactByteLimitAndRejectsWhitespaceOnly(t *testing.T) {
	setupPromptModelMetaDB(t)
	r := gin.New()
	r.POST("/models", CreateModelMeta)
	for _, tc := range []struct {
		name, text string
		success    bool
	}{
		{"exact-limit", strings.Repeat("界", (2*1024*1024)/3) + "ab", true},
		{"whitespace-only", " \t\n\u3000", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := model.Model{ModelName: tc.name, PromptModelEnabled: true, PromptModelBackend: "backend", PromptModelSystemPrompt: tc.text}
			body, err := common.Marshal(entry)
			require.NoError(t, err)
			req := httptest.NewRequest(http.MethodPost, "/models", strings.NewReader(string(body)))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			var result struct{ Success bool }
			require.NoError(t, common.Unmarshal(w.Body.Bytes(), &result))
			assert.Equal(t, tc.success, result.Success)
			var count int64
			require.NoError(t, model.DB.Model(&model.Model{}).Where("model_name = ?", tc.name).Count(&count).Error)
			if tc.success {
				assert.EqualValues(t, 1, count)
			} else {
				assert.Zero(t, count)
			}
		})
	}
}
