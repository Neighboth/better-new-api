package model

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestCleanupOrphanUploadFilesRemovesOrphansWithoutSelectingContentBlob(t *testing.T) {
	origDB := DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&ManagedFile{}, &User{}, &Vendor{}))
	DB = db
	defer func() { DB = origDB }()

	common.OptionMapRWMutex.Lock()
	if common.OptionMap == nil {
		common.OptionMap = make(map[string]string)
	}
	origCustomAds := common.OptionMap["CustomAds"]
	common.OptionMap["CustomAds"] = `[{"image":"/uploads/ads/ad_keep.png"}]`
	common.OptionMapRWMutex.Unlock()
	defer func() {
		common.OptionMapRWMutex.Lock()
		common.OptionMap["CustomAds"] = origCustomAds
		common.OptionMapRWMutex.Unlock()
	}()

	require.NoError(t, db.Create(&User{Username: "u1", AvatarUrl: "/uploads/avatars/keep.png"}).Error)
	require.NoError(t, db.Create(&Vendor{Name: "v1", Icon: "/uploads/vendors/vkeep.png"}).Error)

	seed := []ManagedFile{
		{Path: "uploads/avatars/keep.png", Name: "keep.png", Content: []byte("avatar-bytes")},
		{Path: "uploads/avatars/orphan.png", Name: "orphan.png", Content: []byte("orphan-avatar-bytes")},
		{Path: "uploads/vendors/vkeep.png", Name: "vkeep.png", Content: []byte("vendor-bytes")},
		{Path: "uploads/ads/ad_keep.png", Name: "ad_keep.png", Content: []byte("ad-bytes")},
		{Path: "uploads/ads/ad_orphan.png", Name: "ad_orphan.png", Content: []byte("orphan-ad-bytes")},
		{Path: "uploads/log_payloads/2026-12-01/aa/req1.json", Name: "req1.json", Content: []byte("huge-payload-blob")},
		{Path: "uploads/playground_workspaces/chat1/index.html", Name: "index.html", Content: []byte("workspace-blob")},
		{Path: "blog-images/hero.png", Name: "hero.png", Content: []byte("blog-bytes")},
	}
	require.NoError(t, db.Create(&seed).Error)

	// Guard: CleanupOrphanUploadFiles MUST NEVER select the content LONGBLOB column.
	require.NoError(t, db.Callback().Query().After("gorm:query").Register("test:forbid_managed_file_content_select", func(tx *gorm.DB) {
		sql := strings.ToLower(tx.Statement.SQL.String())
		if !strings.Contains(sql, "managed_files") {
			return
		}
		selectPart := sql
		if idx := strings.Index(sql, " from "); idx > 0 {
			selectPart = sql[:idx]
		}
		if strings.Contains(selectPart, "*") || strings.Contains(selectPart, "content") {
			t.Errorf("CleanupOrphanUploadFiles selected BLOB content column: %s", tx.Statement.SQL.String())
		}
	}))

	CleanupOrphanUploadFiles()

	var remaining []string
	require.NoError(t, db.Model(&ManagedFile{}).Order("path ASC").Pluck("path", &remaining).Error)
	assert.Equal(t, []string{
		"blog-images/hero.png",
		"uploads/ads/ad_keep.png",
		"uploads/avatars/keep.png",
		"uploads/vendors/vkeep.png",
	}, remaining)
}
