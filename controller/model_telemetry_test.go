package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestGetModelTelemetryFiltersModelAndPublishedGroups(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	oldDB := model.DB
	model.DB = db
	perfmetrics.ResetAll()
	t.Cleanup(func() { model.DB = oldDB; _ = sqlDB.Close(); perfmetrics.ResetAll() })
	require.NoError(t, db.AutoMigrate(&model.PerfTelemetry{}))
	oldRatios := ratio_setting.GetGroupRatioCopy()
	value, err := common.Marshal(oldRatios)
	require.NoError(t, err)
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"premium":2}`))
	t.Cleanup(func() { _ = ratio_setting.UpdateGroupRatioByJSONString(string(value)) })
	ts := time.Now().Add(-time.Hour).Unix() / 3600 * 3600
	require.NoError(t, db.Create(&[]model.PerfTelemetry{
		{ID: "a", Model: "chat-a", Group: "default", Channel: 11, BucketTs: ts, Counters: model.TelemetryCounters{Requests: 3, Failed: 1, UsageRequests: 2, PromptTokens: 40, ReasoningTokens: 3, CompletionTokens: 7}},
		{ID: "b", Model: "chat-a", Group: "premium", Channel: 12, BucketTs: ts, Counters: model.TelemetryCounters{Requests: 7}},
		{ID: "private", Model: "chat-a", Group: "removed", Channel: 13, BucketTs: ts, Counters: model.TelemetryCounters{Requests: 100}},
		{ID: "other", Model: "chat-b", Group: "default", Channel: 11, BucketTs: ts, Counters: model.TelemetryCounters{Requests: 200}},
	}).Error)
	for _, tc := range []struct {
		query     string
		requests  int64
		providers int
	}{
		{"model=chat-a", 10, 2},
		{"model=chat-a&group=default", 3, 1},
		{"model=chat-a&group=removed", 0, 0},
		{"model=unknown", 0, 0},
	} {
		t.Run(tc.query, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodGet, "/api/model/telemetry?"+tc.query, nil)
			GetModelTelemetry(c)
			require.Equal(t, http.StatusOK, recorder.Code)
			var payload struct {
				Success bool                        `json:"success"`
				Data    perfmetrics.TelemetryResult `json:"data"`
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
			assert.True(t, payload.Success)
			assert.Equal(t, tc.requests, payload.Data.Total.Requests)
			assert.Len(t, payload.Data.Providers, tc.providers)
			assert.Nil(t, payload.Data.Total.Percentiles.TtftMs["99"])
			assert.Equal(t, "persisted_completed_hours_plus_current_process", payload.Data.Scope)
		})
	}
}
