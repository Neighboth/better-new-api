package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestAdminListVideosShowsAnonymousDiscordUsername(t *testing.T) {
	t.Chdir(t.TempDir())
	oldDB := model.DB
	db, err := gorm.Open(sqlite.Open("admin-discord.sqlite"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB; _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Task{}, &model.VideoAsset{}, &model.StudioItem{}, &model.DiscordMedia{}, &model.DiscordMediaFile{}))
	require.NoError(t, db.Create(&model.User{Id: 3, Username: "shared-bot", Role: 1}).Error)

	media := model.DiscordMedia{Kind: "video", DiscordUserID: "99", DiscordUsername: "discord-fixture", BillingUserID: 3, TokenID: 3, ChannelID: "12"}
	_, err = model.CreateDiscordMedia(&media)
	require.NoError(t, err)
	path := filepath.Join("uploads", "videos", "3", "discord-anon.mp4")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	require.NoError(t, os.WriteFile(path, []byte("video"), 0600))
	resultURL := "/uploads/videos/3/discord-anon.mp4"
	task := model.Task{TaskID: media.TaskID, UserId: 3, Status: model.TaskStatusSuccess, Progress: "100%", CreatedAt: time.Now().Unix()}
	task.PrivateData.ResultURL = resultURL
	task.PrivateData.DiscordMediaID = media.ID
	require.NoError(t, db.Create(&task).Error)
	require.NoError(t, db.Create(&model.VideoAsset{UserId: 3, TaskId: media.TaskID, FileName: "discord-anon.mp4", Size: 5, Kind: "video", ExpiresAt: time.Now().Add(time.Hour).Unix()}).Error)

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/admin/video/list?page=1&page_size=10", nil)
	AdminListVideos(c)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var response struct {
		Success bool `json:"success"`
		Data    struct {
			Items []adminVideoRow `json:"items"`
			Total int             `json:"total"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	require.True(t, response.Success)
	require.Equal(t, 1, response.Data.Total)
	require.Len(t, response.Data.Items, 1)
	assert.Equal(t, "discord-fixture", response.Data.Items[0].Username)
	assert.Equal(t, media.TaskID, response.Data.Items[0].TaskID)
}
