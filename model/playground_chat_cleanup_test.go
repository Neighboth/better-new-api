package model

import (
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupPlaygroundChatCleanupDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&PlaygroundChat{}, &PlaygroundDownloadFile{}))
	previous := DB
	DB = db
	t.Cleanup(func() {
		DB = previous
		sqlDB, err := db.DB()
		if err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

func TestStaleArtifactCleanupCannotClearATouchedChat(t *testing.T) {
	setupPlaygroundChatCleanupDB(t)
	now := time.Now().Unix()
	cutoff := now - 3*24*60*60

	stale := &PlaygroundChat{
		UserId:            1,
		ChatUUID:          "stale-chat",
		ShareId:           "stale-share",
		ArtifactFilesJSON: `{"index.php":"<?php echo 1;"}`,
		LastAccessedAt:    now - 4*24*60*60,
	}
	require.NoError(t, DB.Create(stale).Error)

	touched, err := TouchPlaygroundChatArtifact(stale.Id)
	require.NoError(t, err)
	require.True(t, touched)

	cleared, err := ClearStalePlaygroundArtifacts(stale.Id, cutoff)
	require.NoError(t, err)
	require.False(t, cleared, "an access that won the race must prevent cleanup")

	var reloaded PlaygroundChat
	require.NoError(t, DB.First(&reloaded, stale.Id).Error)
	require.NotEmpty(t, reloaded.ArtifactFilesJSON)
	require.NotEmpty(t, reloaded.ShareId)

	untouched := &PlaygroundChat{
		UserId:            1,
		ChatUUID:          "untouched-stale-chat",
		ShareId:           "untouched-share",
		ArtifactFilesJSON: `{"index.php":"<?php echo 2;"}`,
		LastAccessedAt:    now - 4*24*60*60,
	}
	require.NoError(t, DB.Create(untouched).Error)

	cleared, err = ClearStalePlaygroundArtifacts(untouched.Id, cutoff)
	require.NoError(t, err)
	require.True(t, cleared)

	var clearedReloaded PlaygroundChat
	require.NoError(t, DB.First(&clearedReloaded, untouched.Id).Error)
	require.Empty(t, clearedReloaded.ArtifactFilesJSON)
	require.Empty(t, clearedReloaded.ArtifactEnvJSON)
	require.Empty(t, clearedReloaded.ShareId)
}
