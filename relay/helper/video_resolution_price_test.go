package helper

import (
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestVideoResolutionPriceChargesSecondsAndChannelMultiplierOnce(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	previous := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = previous; sqlDB, _ := db.DB(); _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&model.Model{}))
	require.NoError(t, db.Create(&model.Model{ModelName: "priced-video", Status: 1, VideoSecondPrices: map[string]float64{"1080p": .08, "2160p": .2}}).Error)
	for _, tc := range []struct {
		size     string
		duration int
		want     float64
		valid    bool
	}{
		{"1920x1080", 5, .4, true}, {"1080x1920", 5, .4, true}, {"4k", 5, 1, true},
		{"720p", 5, 0, false}, {"1080p", 0, 0, false}, {"1080p", relaycommon.MaxTaskDurationSeconds + 1, 0, false},
	} {
		t.Run(tc.size+"/"+strconv.Itoa(tc.duration), func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Set("task_request", relaycommon.TaskSubmitReq{Size: tc.size, Duration: tc.duration})
			info := &relaycommon.RelayInfo{OriginModelName: "priced-video", UserGroup: "default", UsingGroup: "default"}
			info.PriceData.AddOtherRatio("channel_discount", .5)
			info.PriceData.AddOtherRatio("n", 2)
			info.PriceData.AddOtherRatio("quality", 3)
			info.PriceData.AddOtherRatio("seconds", 100)
			price, err := ModelPriceHelperPerCall(ctx, info)
			if !tc.valid {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, int(tc.want*common.QuotaPerUnit*price.GroupRatioInfo.GroupRatio), price.Quota)
			assert.NotContains(t, price.OtherRatios(), "quality")
			assert.Equal(t, .5, price.OtherRatios()["channel_discount"])
			assert.True(t, ctx.GetBool("video_resolution_pricing"))
		})
	}
	t.Run("remix inherits original resolution and seconds", func(t *testing.T) {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Set("task_request", relaycommon.TaskSubmitReq{})
		ctx.Set("origin_video_resolution", "1080p")
		ctx.Set("origin_video_seconds", 5)
		info := &relaycommon.RelayInfo{
			OriginModelName: "priced-video", UserGroup: "default", UsingGroup: "default",
			TaskRelayInfo: &relaycommon.TaskRelayInfo{Action: constant.TaskActionRemix},
		}
		price, err := ModelPriceHelperPerCall(ctx, info)
		require.NoError(t, err)
		assert.Equal(t, int(.4*common.QuotaPerUnit*price.GroupRatioInfo.GroupRatio), price.Quota)
		assert.Equal(t, "1080p", ctx.GetString("video_resolution"))
		assert.Equal(t, 5, ctx.GetInt("video_seconds"))
	})
}
