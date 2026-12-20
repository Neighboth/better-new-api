package controller

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func watermarkPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 2, 2))))
	return buf.Bytes()
}

func watermarkRequest(t *testing.T, handler gin.HandlerFunc, body any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := common.Marshal(body)
	require.NoError(t, err)
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodPost, "/watermark", bytes.NewReader(raw))
	handler(c)
	return response
}

func TestWatermarkInvalidRenderDoesNotAlterActiveFiles(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.MkdirAll(service.VideoWatermarkDir, 0755))
	for _, name := range []string{service.VideoWatermarkLogoFile, service.VideoWatermarkTextFile, service.VideoWatermarkCombinedFile} {
		require.NoError(t, os.WriteFile(filepath.Join(service.VideoWatermarkDir, name), []byte("active stamp"), 0644))
	}
	response := watermarkRequest(t, SaveVideoWatermarkRender, gin.H{
		"logo_png": base64.StdEncoding.EncodeToString(watermarkPNG(t)), "text_png": "invalid PNG",
	})
	assert.Contains(t, response.Body.String(), `"success":false`)
	for _, name := range []string{service.VideoWatermarkLogoFile, service.VideoWatermarkTextFile, service.VideoWatermarkCombinedFile} {
		data, err := os.ReadFile(filepath.Join(service.VideoWatermarkDir, name))
		require.NoError(t, err)
		assert.Equal(t, "active stamp", string(data))
	}
}

func TestWatermarkStagedRenderSurvivesCommitAndFailedSaveKeepsActiveAssets(t *testing.T) {
	for _, fail := range []bool{true, false} {
		t.Run(fmt.Sprint("db_failure_", fail), func(t *testing.T) {
			t.Chdir(t.TempDir())
			setupStudioGenerationDB(t)
			oldOptions := common.OptionMap
			common.OptionMap = make(map[string]string)
			t.Cleanup(func() { common.OptionMap = oldOptions })
			oldRedis, oldLogDB := common.RedisEnabled, model.LOG_DB
			common.RedisEnabled, model.LOG_DB = false, model.DB
			t.Cleanup(func() { common.RedisEnabled, model.LOG_DB = oldRedis, oldLogDB })
			require.NoError(t, model.DB.AutoMigrate(&model.User{}, &model.Log{}))
			require.NoError(t, model.DB.AutoMigrate(&model.Option{}))
			setting := operation_setting.GetVideoStorageSetting()
			previous := setting.WatermarkConfig
			t.Cleanup(func() { setting.WatermarkConfig = previous })
			require.NoError(t, os.MkdirAll(service.VideoWatermarkDir, 0755))
			for _, name := range []string{"logo_old.png", "logo_new.png", "unrelated.txt", service.VideoWatermarkLogoFile} {
				require.NoError(t, os.WriteFile(filepath.Join(service.VideoWatermarkDir, name), []byte("active asset"), 0644))
			}
			setting.WatermarkConfig = `{"logo_url":"/uploads/videos/watermark/logo_old.png"}`
			response := watermarkRequest(t, SaveVideoWatermarkRender, gin.H{"logo_png": base64.StdEncoding.EncodeToString(watermarkPNG(t))})
			var staged struct {
				Success bool `json:"success"`
				Data    struct {
					LogoFile string `json:"logo_file"`
				} `json:"data"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &staged))
			require.True(t, staged.Success)
			require.NotEmpty(t, staged.Data.LogoFile, "render must return an immutable draft, not overwrite the live stamp")
			if fail {
				require.NoError(t, model.DB.Callback().Create().Before("gorm:create").Register("reject_watermark_save", func(tx *gorm.DB) { tx.AddError(fmt.Errorf("database unavailable")) }))
			}
			config := `{"logo_url":"/uploads/videos/watermark/logo_new.png","logo_file":"` + staged.Data.LogoFile + `","layout_mode":"independent"}`
			response = watermarkRequest(t, UpdateOptionsBulk, gin.H{"options": gin.H{videoWatermarkConfigOptionKey: config}})
			assert.Contains(t, response.Body.String(), fmt.Sprintf(`"success":%t`, !fail))
			_, err := os.Stat(filepath.Join(service.VideoWatermarkDir, "logo_old.png"))
			if fail {
				assert.NoError(t, err)
				assert.Contains(t, setting.WatermarkConfig, "logo_old.png")
			} else {
				assert.True(t, os.IsNotExist(err))
				assert.Contains(t, setting.WatermarkConfig, staged.Data.LogoFile)
			}
			for _, name := range []string{"logo_new.png", "unrelated.txt", staged.Data.LogoFile} {
				_, err := os.Stat(filepath.Join(service.VideoWatermarkDir, name))
				assert.NoError(t, err)
			}
			data, err := os.ReadFile(filepath.Join(service.VideoWatermarkDir, service.VideoWatermarkLogoFile))
			if fail {
				require.NoError(t, err)
				assert.Equal(t, "active asset", string(data))
			} else {
				assert.True(t, os.IsNotExist(err))
			}
		})
	}
}

func TestWatermarkStorageFailureDoesNotDiscloseServerPath(t *testing.T) {
	t.Chdir(t.TempDir())
	// A file at the uploads root cannot be repaired (the uploads root itself is
	// never renamed), so the handler must fail with a path-free message.
	require.NoError(t, os.WriteFile("uploads", []byte("not a directory"), 0644))
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "logo.png")
	require.NoError(t, err)
	_, err = part.Write(watermarkPNG(t))
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodPost, "/watermark/logo", &body)
	c.Request.Header.Set("Content-Type", writer.FormDataContentType())
	UploadVideoWatermarkLogo(c)
	assert.Contains(t, response.Body.String(), `"success":false`)
	assert.NotContains(t, strings.ReplaceAll(response.Body.String(), `\\`, "/"), "uploads/videos")
}

func TestWatermarkLogoUploadCreatesExclusiveFileInWatermarkStorage(t *testing.T) {
	t.Chdir(t.TempDir())
	raw := watermarkPNG(t)
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "logo.png")
	require.NoError(t, err)
	_, err = part.Write(raw)
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodPost, "/watermark/logo", &body)
	c.Request.Header.Set("Content-Type", writer.FormDataContentType())

	UploadVideoWatermarkLogo(c)

	require.Contains(t, response.Body.String(), `"success":true`)
	files, err := os.ReadDir(service.VideoWatermarkDir)
	require.NoError(t, err)
	require.Len(t, files, 1, "the write probe must be removed after upload")
	assert.True(t, strings.HasPrefix(files[0].Name(), "logo_"))
	stored, err := os.ReadFile(filepath.Join(service.VideoWatermarkDir, files[0].Name()))
	require.NoError(t, err)
	assert.Equal(t, raw, stored)
}
