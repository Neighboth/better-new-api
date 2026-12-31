package controller

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupPlaygroundWorkspaceAccessDB(t *testing.T) *gorm.DB {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := "file:playground_workspace_access_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.PlaygroundChat{}, &model.PlaygroundDownloadFile{}))
	previous := model.DB
	model.DB = db
	t.Cleanup(func() {
		model.DB = previous
		sqlDB, err := db.DB()
		if err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

func playgroundDownloadContext(t *testing.T, userID int, uuid string) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Set("id", userID)
	c.Params = gin.Params{{Key: "file_uuid", Value: uuid}}
	c.Request = httptest.NewRequest(http.MethodGet, "/api/playground/downloads/"+uuid, nil)
	return c, w
}

func TestDownloadPlaygroundFileEnforcesOwnerAndContainedStoragePath(t *testing.T) {
	t.Chdir(t.TempDir())
	db := setupPlaygroundWorkspaceAccessDB(t)

	outsideDir := t.TempDir()
	outsidePath := filepath.Join(outsideDir, "outside-secret.txt")
	require.NoError(t, os.WriteFile(outsidePath, []byte("outside-secret"), 0o600))

	ownerDir := filepath.Join("uploads", "playground_downloads", "1")
	require.NoError(t, os.MkdirAll(ownerDir, 0o700))
	ownerPath := filepath.Join(ownerDir, "owned.txt")
	require.NoError(t, os.WriteFile(ownerPath, []byte("owned-secret"), 0o600))

	other := model.PlaygroundDownloadFile{
		UserId:      2,
		ChatUUID:    "other-chat",
		FileUUID:    "other-file-uuid-0001",
		Filename:    "secret.txt",
		StoragePath: outsidePath,
		SizeBytes:   int64(len("outside-secret")),
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	}
	escaped := model.PlaygroundDownloadFile{
		UserId:      1,
		ChatUUID:    "own-chat",
		FileUUID:    "escaped-file-uuid-01",
		Filename:    "escape.txt",
		StoragePath: outsidePath,
		SizeBytes:   int64(len("outside-secret")),
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	}
	owned := model.PlaygroundDownloadFile{
		UserId:      1,
		ChatUUID:    "own-chat",
		FileUUID:    "owned-file-uuid-001",
		Filename:    "owned.txt",
		StoragePath: ownerPath,
		SizeBytes:   int64(len("owned-secret")),
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	}
	require.NoError(t, db.Create(&other).Error)
	require.NoError(t, db.Create(&escaped).Error)
	require.NoError(t, db.Create(&owned).Error)

	c, w := playgroundDownloadContext(t, 1, other.FileUUID)
	DownloadPlaygroundFile(c)
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.NotContains(t, w.Body.String(), "outside-secret")

	c, w = playgroundDownloadContext(t, 1, escaped.FileUUID)
	DownloadPlaygroundFile(c)
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.NotContains(t, w.Body.String(), "outside-secret")

	c, w = playgroundDownloadContext(t, 1, owned.FileUUID)
	DownloadPlaygroundFile(c)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "owned-secret")
}

func TestPublicArtifactRenderRejectsMalformedAndOversizedJSONBeforeExecution(t *testing.T) {
	setupPlaygroundWorkspaceAccessDB(t)
	chat := model.PlaygroundChat{
		UserId:            1,
		ChatUUID:          "public-chat",
		ShareId:           "public-share",
		Title:             "Public",
		ArtifactFilesJSON: `{"index.php":"<?php echo 'public';"}`,
		LastAccessedAt:    time.Now().Unix(),
	}
	require.NoError(t, model.DB.Create(&chat).Error)

	t.Run("malformed json", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: "share_id", Value: chat.ShareId}}
		c.Request = httptest.NewRequest(http.MethodPost, "/api/public/artifacts/"+chat.ShareId+"/render", strings.NewReader("{bad json"))
		c.Request.Header.Set("Content-Type", "application/json")

		RenderPublicPlaygroundArtifact(c)

		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Contains(t, w.Body.String(), `"code":"sandbox_invalid_request"`)
	})

	t.Run("oversized json", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: "share_id", Value: chat.ShareId}}
		body := strings.NewReader(`{"entry":"index.php","query":{"padding":"` + strings.Repeat("x", 17*1024*1024) + `"}}`)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/public/artifacts/"+chat.ShareId+"/render", body)
		c.Request.Header.Set("Content-Type", "application/json")

		RenderPublicPlaygroundArtifact(c)

		assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
		assert.Contains(t, w.Body.String(), `"code":"sandbox_payload_too_large"`)
	})
}
