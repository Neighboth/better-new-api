package service

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func discordMediaStorageFixture(t *testing.T) *gorm.DB {
	t.Helper()
	t.Chdir(t.TempDir())
	previousDB := model.DB
	db, err := gorm.Open(sqlite.Open("discord.sqlite"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	model.DB = db
	t.Cleanup(func() { model.DB = previousDB; _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&model.DiscordMedia{}, &model.DiscordMediaFile{}, &model.Task{}, &model.VideoAsset{}, &model.StudioItem{}))
	return db
}

func discordStorageMedia(t *testing.T, kind string, siteUser int) *model.DiscordMedia {
	t.Helper()
	media := &model.DiscordMedia{Kind: kind, DiscordUserID: "99", DiscordUsername: "discord-fixture", BillingUserID: 3, SiteUserID: siteUser, TokenID: 3, ChannelID: "12"}
	_, err := model.CreateDiscordMedia(media)
	require.NoError(t, err)
	return media
}

func TestDiscordMediaExpiryRemovesJournaledFilesAfterDatabaseReopen(t *testing.T) {
	db := discordMediaStorageFixture(t)
	image := discordStorageMedia(t, "image", 0)
	require.NoError(t, StoreDiscordImage(image, []byte("image-result"), ".png"))
	video := discordStorageMedia(t, "video", 0)
	videoPath := filepath.Join("uploads", "videos", "3", "owned.mp4")
	paths := []string{videoPath, videoPath + ".part", videoPath + ".part.wm.mp4", filepath.Join("uploads", "media_cache", video.ID+"_old.mp4"), filepath.Join("uploads", "media_cache", video.ID+"_old.mp4.tmp.wm.mp4")}
	require.NoError(t, model.WithDiscordMediaFiles(video.ID, paths, func() error {
		for _, path := range paths {
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				return err
			}
			if err := os.WriteFile(path, []byte("video"), 0600); err != nil {
				return err
			}
		}
		return nil
	}))
	task := model.Task{TaskID: video.TaskID, UserId: 3, Status: model.TaskStatusSuccess, PrivateData: model.TaskPrivateData{DiscordMediaID: video.ID, ResultURL: "/uploads/videos/3/owned.mp4"}}
	require.NoError(t, db.Create(&task).Error)
	asset := model.VideoAsset{UserId: 3, TaskId: task.TaskID, FileName: "owned.mp4", Kind: "video", Size: 5, ExpiresAt: time.Now().Add(time.Hour).Unix()}
	require.NoError(t, db.Create(&asset).Error)
	require.NoError(t, db.Model(&model.DiscordMedia{}).Where("id IN ?", []string{image.ID, video.ID}).Updates(map[string]any{"expires_at": time.Now().Unix() - 1, "active_until": 0}).Error)
	// No in-memory list is available to the reopened connection.
	reopened, err := gorm.Open(sqlite.Open("discord.sqlite"), &gorm.Config{})
	require.NoError(t, err)
	connection, err := reopened.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = connection.Close() })
	model.DB = reopened
	staleTask := task
	staleTask.PrivateData.VideoStorage = &model.VideoStorageJob{FileName: "owned.mp4"}
	staleAsset := model.VideoAsset{UserId: 3, TaskId: video.TaskID, FileName: "owned.mp4", Size: 5, Kind: "video"}
	sweepVideoAssets()
	won, finishErr := staleTask.FinishVideoStorage(time.Now().Unix()+240, &staleAsset, 1<<30)
	require.NoError(t, finishErr)
	assert.False(t, won, "an expired ledger must not let a delayed worker publish the file")
	paths = append(paths, filepath.Join("uploads", "discord", image.ID, "image.png"))
	for _, path := range paths {
		assert.NoFileExists(t, path)
	}
	require.NoError(t, db.First(&asset, asset.ID).Error)
	assert.True(t, asset.Deleted)
	require.NoError(t, db.First(&task, task.ID).Error)
	assert.Empty(t, task.GetResultURL())
	for _, id := range []string{image.ID, video.ID} {
		var media model.DiscordMedia
		require.NoError(t, db.First(&media, "id = ?", id).Error)
		assert.Positive(t, media.DeletedAt)
		assert.Positive(t, media.CleanedAt)
		wrote := false
		err := model.WithDiscordMediaFiles(id, []string{filepath.Join("uploads", "discord", id, "late.png")}, func() error { wrote = true; return nil })
		assert.ErrorIs(t, err, model.ErrDiscordMediaUnavailable)
		assert.False(t, wrote, "expired writers cannot resurrect files")
	}
}

func TestDiscordMediaExpiryPreservesActiveLinkedAndSharedFiles(t *testing.T) {
	db := discordMediaStorageFixture(t)
	active := discordStorageMedia(t, "image", 0)
	linked := discordStorageMedia(t, "video", 7)
	shared := discordStorageMedia(t, "video", 0)
	require.NoError(t, StoreDiscordImage(active, []byte("active"), ".png"))
	sharedPath := filepath.Join("uploads", "videos", "3", "shared.mp4")
	require.NoError(t, model.WithDiscordMediaFiles(shared.ID, []string{sharedPath}, func() error {
		if err := os.MkdirAll(filepath.Dir(sharedPath), 0700); err != nil {
			return err
		}
		return os.WriteFile(sharedPath, []byte("shared"), 0600)
	}))
	require.NoError(t, db.Create(&model.StudioItem{ItemId: "other-owner", UserId: 7, Payload: `{"mode":"video","urls":["/uploads/videos/3/shared.mp4"]}`}).Error)
	require.NoError(t, db.Model(&model.DiscordMedia{}).Where("id IN ?", []string{active.ID, shared.ID, linked.ID}).Update("expires_at", time.Now().Unix()-1).Error)
	require.NoError(t, db.Model(shared).Update("active_until", 0).Error)
	sweepVideoAssets()
	assert.FileExists(t, filepath.Join("uploads", "discord", active.ID, "image.png"))
	assert.FileExists(t, sharedPath)
	for _, item := range []*model.DiscordMedia{active, linked} {
		require.NoError(t, db.First(item, "id = ?", item.ID).Error)
		assert.Zero(t, item.DeletedAt)
	}
	// Shared protection is retryable: once the last reference disappears, the
	// next background sweep removes the file from the durable tombstone.
	require.NoError(t, db.Where("item_id = ?", "other-owner").Delete(&model.StudioItem{}).Error)
	sweepVideoAssets()
	assert.NoFileExists(t, sharedPath)
}
