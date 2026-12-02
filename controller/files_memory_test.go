package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func openManagedFileTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.ManagedFile{}))
	return db
}

func assertNoManagedFileContentSelect(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Callback().Query().After("gorm:query").Register("test:forbid_content_blob", func(tx *gorm.DB) {
		sql := strings.ToLower(tx.Statement.SQL.String())
		if !strings.Contains(sql, "managed_files") {
			return
		}
		selectPart := sql
		if idx := strings.Index(sql, " from "); idx > 0 {
			selectPart = sql[:idx]
		}
		if strings.Contains(selectPart, "*") || strings.Contains(selectPart, "content") {
			t.Errorf("unexpected BLOB content select on managed_files: %s", tx.Statement.SQL.String())
		}
	}))
}

func TestSyncDiskDirToDBSkipsPrivateUploadBuckets(t *testing.T) {
	origDB := model.DB
	db := openManagedFileTestDB(t)
	model.DB = db
	defer func() { model.DB = origDB }()

	tmpDir := t.TempDir()
	filesToCreate := []string{
		"avatars/u1.png",
		"ads/banner.png",
		"log_payloads/2026-12-02/aa/req1.json",
		"playground_workspaces/chat1/app.js",
		"ticket_medias/99/img.png",
		"fine_tuning/job1/data.jsonl",
	}
	for _, rel := range filesToCreate {
		full := filepath.Join(tmpDir, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte("sample"), 0o644))
	}

	syncDiskDirToDB(tmpDir, "uploads")

	var paths []string
	require.NoError(t, db.Model(&model.ManagedFile{}).Order("path ASC").Pluck("path", &paths).Error)
	assert.Contains(t, paths, "uploads/avatars/u1.png")
	assert.Contains(t, paths, "uploads/ads/banner.png")
	for _, p := range paths {
		assert.False(t, strings.HasPrefix(p, "uploads/log_payloads"), "log_payloads must never be indexed into managed_files: %s", p)
		assert.False(t, strings.HasPrefix(p, "uploads/playground_workspaces"), "playground_workspaces must never be indexed into managed_files: %s", p)
		assert.False(t, strings.HasPrefix(p, "uploads/ticket_medias"), "ticket_medias must never be indexed into managed_files: %s", p)
		assert.False(t, strings.HasPrefix(p, "uploads/fine_tuning"), "fine_tuning must never be indexed into managed_files: %s", p)
	}
}

func TestFindManagedFileWithProtectionOmitsContentBlob(t *testing.T) {
	origDB := model.DB
	db := openManagedFileTestDB(t)
	model.DB = db
	defer func() { model.DB = origDB }()

	require.NoError(t, db.Create(&model.ManagedFile{
		Path:     "docs",
		Name:     "docs",
		IsDir:    true,
		Password: "secret",
	}).Error)
	require.NoError(t, db.Create(&model.ManagedFile{
		Path:    "docs/guide.pdf",
		Name:    "guide.pdf",
		Size:    1024,
		Content: []byte("huge-pdf-blob"),
	}).Error)

	assertNoManagedFileContentSelect(t, db)

	mf, exists := findManagedFileWithProtection("docs/guide.pdf")
	require.True(t, exists)
	assert.Equal(t, "secret", mf.Password)
	assert.Empty(t, mf.Content, "protection lookup must omit content BLOB")
}

func TestFileManagerAPIRenameOmitsContentAndPreservesChildBlob(t *testing.T) {
	gin.SetMode(gin.TestMode)
	origDB := model.DB
	db := openManagedFileTestDB(t)
	model.DB = db
	defer func() { model.DB = origDB }()

	require.NoError(t, db.Create(&model.ManagedFile{Path: "docs", Name: "docs", IsDir: true}).Error)
	require.NoError(t, db.Create(&model.ManagedFile{
		Path:    "docs/a.bin",
		Name:    "a.bin",
		Size:    11,
		Content: []byte("binary-data"),
	}).Error)

	assertNoManagedFileContentSelect(t, db)

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/files/rename", bytes.NewBufferString(`{"old_path":"docs","new_path":"archive"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	FileManagerAPIRename(c)

	require.Equal(t, http.StatusOK, rec.Code)

	// Verify moved child kept its original BLOB intact (use a fresh query without guard).
	_ = db.Callback().Query().Remove("test:forbid_content_blob")
	var moved model.ManagedFile
	require.NoError(t, db.Where("path = ?", "archive/a.bin").First(&moved).Error)
	assert.Equal(t, []byte("binary-data"), moved.Content)
}

func TestTicketUploadSlotConcurrencyLimit(t *testing.T) {
	ip := "198.51.100.42"
	rel1, ok1 := acquireTicketUploadSlot(ip, true)
	require.True(t, ok1)
	defer rel1()

	rel2, ok2 := acquireTicketUploadSlot(ip, true)
	require.True(t, ok2)
	defer rel2()

	// 3rd concurrent guest upload from same IP must be rejected.
	_, ok3 := acquireTicketUploadSlot(ip, true)
	assert.False(t, ok3)

	// Once a slot is released, a new upload can proceed.
	rel2()
	rel4, ok4 := acquireTicketUploadSlot(ip, true)
	require.True(t, ok4)
	rel4()
}
