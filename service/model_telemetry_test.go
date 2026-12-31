package service

import (
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/config"
	perfmetricssetting "github.com/QuantumNous/new-api/setting/perf_metrics_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestRelayTelemetryCapturesOriginalUsageAtResponseBoundary(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.PerfTelemetry{}, &model.User{}, &model.Channel{}))

	oldDB, oldLog := model.DB, common.LogConsumeEnabled
	oldEnabled := perfMetricsEnabled(t)
	model.DB, common.LogConsumeEnabled = db, false
	setPerfMetricsEnabled(t, true)
	t.Cleanup(func() {
		model.DB, common.LogConsumeEnabled = oldDB, oldLog
		setPerfMetricsEnabled(t, oldEnabled)
		perfmetrics.ResetAll()
		_ = sqlDB.Close()
	})

	for _, kind := range []string{"text", "audio"} {
		t.Run(kind, func(t *testing.T) {
			perfmetrics.ResetAll()
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			startedAt := time.Now().Add(-1200 * time.Millisecond)
			info := &relaycommon.RelayInfo{
				RequestedModelName: "chat-a",
				OriginModelName:    "served-a",
				UsingGroup:         "default",
				StartTime:          startedAt,
				AttemptStartTime:   startedAt,
				ChannelMeta:        &relaycommon.ChannelMeta{ChannelId: 11},
				Billing:            &recordingBillingSettler{},
			}
			usage := &dto.Usage{
				PromptTokens:     40,
				CompletionTokens: 10,
				CompletionTokenDetails: dto.OutputTokenDetails{
					ReasoningTokens: 3,
				},
			}

			if kind == "text" {
				PostTextConsumeQuota(ctx, info, usage, nil)
			} else {
				PostAudioConsumeQuota(ctx, info, usage, "")
			}

			var result perfmetrics.TelemetryResult
			require.Eventually(t, func() bool {
				var queryErr error
				result, queryErr = perfmetrics.QueryTelemetry("chat-a", []string{"default"}, 1)
				return queryErr == nil && result.Total.Requests == 1
			}, 2*time.Second, 5*time.Millisecond)

			assert.Equal(t, int64(1), result.Total.Requests, "one completed relay request is recorded once")
			assert.Equal(t, int64(40), result.Total.PromptTokens, "original prompt usage is preserved")
			assert.Equal(t, int64(3), result.Total.ReasoningTokens, "original reasoning usage is preserved")
			assert.Equal(t, int64(7), result.Total.CompletionTokens, "reasoning is separated from completion output")
			require.NotNil(t, result.Total.Percentiles.LatencyMs["50"])
			assert.GreaterOrEqual(t, *result.Total.Percentiles.LatencyMs["50"], 1000.0, "billing/log queue time is not added to serving latency")
			assert.GreaterOrEqual(t, *result.Total.Percentiles.EndToEndMs["50"], 1000.0)
		})
	}
}

func perfMetricsEnabled(_ *testing.T) bool {
	return perfmetricssetting.GetSetting().Enabled
}

func setPerfMetricsEnabled(t *testing.T, enabled bool) {
	t.Helper()
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"perf_metrics_setting.enabled": strconv.FormatBool(enabled),
	}))
}
