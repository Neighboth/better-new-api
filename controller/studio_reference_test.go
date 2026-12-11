package controller

import (
	"bytes"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestUploadStudioReferenceStoresSmallMediaAndReturnsPublicURL(t *testing.T) {
	gin.SetMode(gin.TestMode)
	originalRoot := studioReferenceRoot
	studioReferenceRoot = t.TempDir()
	t.Cleanup(func() { studioReferenceRoot = originalRoot })

	content := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89\x00\x00\x00\x0bIDAT\x08\xd7c\x60\x00\x02\x00\x00\x05\x00\x01\xa5\xf6\x45\x40\x00\x00\x00\x00IEND\xaeB`\x82")
	body := new(bytes.Buffer)
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile("file", "reference.png")
	require.NoError(t, err)
	_, err = part.Write(content)
	require.NoError(t, err)
	require.NoError(t, writer.Close())

	request := httptest.NewRequest(http.MethodPost, "https://studio.example/api/studio/references", body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(response)
	context.Set("id", 42)
	context.Request = request
	UploadStudioReference(context)

	require.Equal(t, http.StatusOK, response.Code)
	var result struct {
		Success bool `json:"success"`
		Data    struct {
			URL  string `json:"url"`
			Kind string `json:"kind"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &result))
	require.True(t, result.Success)
	assert.Equal(t, "image", result.Data.Kind)
	assert.True(t, strings.Contains(result.Data.URL, "/uploads/videos/42/studio-ref-"))

	entries, err := os.ReadDir(filepath.Join(studioReferenceRoot, "42"))
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.True(t, strings.HasSuffix(entries[0].Name(), ".png"))
	saved, err := os.ReadFile(filepath.Join(studioReferenceRoot, "42", entries[0].Name()))
	require.NoError(t, err)
	assert.Equal(t, content, saved)
}

func TestUploadStudioReferenceRejectsMismatchedContentType(t *testing.T) {
	gin.SetMode(gin.TestMode)
	body := new(bytes.Buffer)
	writer := multipart.NewWriter(body)
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", `form-data; name="file"; filename="reference.png"`)
	header.Set("Content-Type", "text/html")
	part, err := writer.CreatePart(header)
	require.NoError(t, err)
	_, err = part.Write([]byte("<script>alert(1)</script>"))
	require.NoError(t, err)
	require.NoError(t, writer.Close())

	request := httptest.NewRequest(http.MethodPost, "/api/studio/references", body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(response)
	context.Set("id", 42)
	context.Request = request
	UploadStudioReference(context)

	assert.Equal(t, http.StatusUnsupportedMediaType, response.Code)
}

func TestUploadStudioReferenceRejectsUnknownBytesDespiteAllowedExtension(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		status        int
	}{
		{"reference.png", "\x01\x02\x03\x04\x05", http.StatusUnsupportedMediaType},
		{"reference.m4a", "\x00\x00\x00\x18ftypM4A ", http.StatusOK},
		{"reference.wav", "RIFF\x00\x00\x00\x00WAVEfmt ", http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			oldRoot := studioReferenceRoot
			studioReferenceRoot = t.TempDir()
			t.Cleanup(func() { studioReferenceRoot = oldRoot })
			body := new(bytes.Buffer)
			writer := multipart.NewWriter(body)
			part, err := writer.CreateFormFile("file", tc.name)
			require.NoError(t, err)
			_, err = part.Write([]byte(tc.content))
			require.NoError(t, err)
			require.NoError(t, writer.Close())
			response := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(response)
			c.Set("id", 42)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/studio/references", body)
			c.Request.Header.Set("Content-Type", writer.FormDataContentType())
			UploadStudioReference(c)
			assert.Equal(t, tc.status, response.Code)
		})
	}
}

func TestCleanupUnusedStudioReferencesKeepsSharedFilesUntilLastItemIsRemoved(t *testing.T) {
	originalRoot := studioReferenceRoot
	studioReferenceRoot = t.TempDir()
	t.Cleanup(func() { studioReferenceRoot = originalRoot })
	originalDB := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.StudioItem{}))
	model.DB = db
	t.Cleanup(func() { model.DB = originalDB })

	referenceURL := "https://studio.example/uploads/videos/42/studio-ref-shared.png"
	referencePath := filepath.Join(studioReferenceRoot, "42", "studio-ref-shared.png")
	require.NoError(t, os.MkdirAll(filepath.Dir(referencePath), 0o755))
	require.NoError(t, os.WriteFile(referencePath, []byte("reference"), 0o644))
	require.NoError(t, model.UpsertStudioItem(42, "item-a", `{"id":"item-a","details":{"referenceImages":["`+referenceURL+`"]}}`, 100))

	cleanupUnusedStudioReferences(42, []string{referenceURL})
	_, err = os.Stat(referencePath)
	require.NoError(t, err, "another saved item still references the upload")

	require.NoError(t, model.DeleteStudioItem(42, "item-a"))
	cleanupUnusedStudioReferences(42, []string{referenceURL})
	_, err = os.Stat(referencePath)
	assert.True(t, errors.Is(err, os.ErrNotExist))
}
