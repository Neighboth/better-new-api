package controller

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestStudioReferenceNormalizationAppliesCurrentLimitsAndRejectsKindSpoofing(t *testing.T) {
	settings := operation_setting.GetPlaygroundSetting()
	previous := settings.VideoModels
	t.Cleanup(func() { settings.VideoModels = previous })
	require.NoError(t, common.UnmarshalJsonStr(`[{"model":"limited","reference_file_limits":{"image_max_mib":1,"video_max_mib":1}}]`, &settings.VideoModels))
	oldRoot := studioReferenceRoot
	studioReferenceRoot = t.TempDir()
	t.Cleanup(func() { studioReferenceRoot = oldRoot })
	dir := filepath.Join(studioReferenceRoot, "42")
	require.NoError(t, os.MkdirAll(dir, 0755))
	large := make([]byte, (1<<20)+1)
	copy(large, []byte("\x89PNG\r\n\x1a\n"))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "large.png"), large, 0644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "valid.png"), large[:512], 0644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "valid.mp4"), []byte("\x00\x00\x00\x18ftypisom"), 0644))
	for _, test := range []struct {
		name, raw string
		valid     bool
	}{
		{"valid image", `{"model":"limited","metadata":{"reference_images":["/uploads/videos/42/valid.png"]}}`, true},
		{"changed model limit", `{"model":"limited","metadata":{"reference_images":["/uploads/videos/42/large.png"]}}`, false},
		{"spoofed modality", `{"model":"limited","metadata":{"reference_images":["/uploads/videos/42/valid.mp4"]}}`, false},
		{"foreign upload", `{"model":"limited","metadata":{"reference_images":["/uploads/videos/43/valid.png"]}}`, false},
		{"oversize frame", `{"model":"limited","start_frame":"/uploads/videos/42/large.png"}`, false},
		{"oversize legacy frame", `{"model":"limited","metadata":{"startFrame":"/uploads/videos/42/large.png"}}`, false},
		{"oversize metadata source", `{"model":"limited","metadata":{"source":"/uploads/videos/42/large.png"}}`, false},
		{"wrong source kind", `{"model":"limited","image_url":"/uploads/videos/42/valid.mp4"}`, false},
		{"valid edit source", `{"model":"limited","image_url":"/uploads/videos/42/valid.mp4","metadata":{"operation":"edit"}}`, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var req relaycommon.TaskSubmitReq
			require.NoError(t, common.UnmarshalJsonStr(test.raw, &req))
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Set("id", 42)
			c.Request = httptest.NewRequest(http.MethodPost, "/pg/videos/generations", nil)
			err := normalizeStudioRequestMedia(c, &req, "video")
			if test.valid {
				assert.NoError(t, err)
			} else {
				assert.Error(t, err)
			}
		})
	}
}

func TestStudioReferenceNormalizationReturnsAbsoluteProviderFetchableURLs(t *testing.T) {
	oldRoot, oldAddress := studioReferenceRoot, system_setting.ServerAddress
	studioReferenceRoot = t.TempDir()
	system_setting.ServerAddress = "https://studio.example"
	t.Cleanup(func() { studioReferenceRoot = oldRoot; system_setting.ServerAddress = oldAddress })
	dir := filepath.Join(studioReferenceRoot, "42")
	require.NoError(t, os.MkdirAll(dir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "valid.png"), []byte("\x89PNG\r\n\x1a\n"), 0644))
	var req relaycommon.TaskSubmitReq
	require.NoError(t, common.UnmarshalJsonStr(`{"image_url":"/uploads/videos/42/valid.png","metadata":{"reference_images":["/uploads/videos/42/valid.png"],"endFrame":"/uploads/videos/42/valid.png","source":"/uploads/videos/42/valid.png"}}`, &req))
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("id", 42)
	c.Request = httptest.NewRequest(http.MethodPost, "/pg/videos/generations", nil)
	require.NoError(t, normalizeStudioRequestMedia(c, &req, "video"))
	want := "https://studio.example/uploads/videos/42/valid.png"
	assert.Equal(t, want, req.InputReference)
	assert.Equal(t, []string{want}, metadataReferenceImages(req.Metadata))
	assert.Equal(t, want, req.Metadata["end_frame"])
	assert.NotContains(t, req.Metadata, "endFrame")
	assert.Equal(t, want, req.Metadata["source"])
}

func TestStudioReferenceURLSnapshotsEnforceFormatLimitsOnActualBytes(t *testing.T) {
	oldFetch, oldRoot := fetchStudioReference, studioReferenceRoot
	settings := operation_setting.GetPlaygroundSetting()
	oldModels := settings.ImageModels
	settings.ImageModels = []operation_setting.MediaModel{{Model: "limited", ReferenceFileLimits: operation_setting.ReferenceFileLimits{ImageMaxMiB: 1, FormatMaxMiB: map[string]int{"png": 2}}}}
	t.Cleanup(func() {
		fetchStudioReference = oldFetch
		studioReferenceRoot = oldRoot
		settings.ImageModels = oldModels
	})
	for _, test := range []struct {
		name   string
		bytes  int
		length int64
		status int
		valid  bool
	}{
		{"exact format boundary", 2 << 20, 2 << 20, 200, true},
		{"unknown length oversized body", (2 << 20) + 1, -1, 200, false},
		{"dishonest small length", (2 << 20) + 1, 8, 200, false},
		{"oversized declared length", 8, (2 << 20) + 1, 200, false},
		{"rate limited response not saved", 8, 8, 429, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			studioReferenceRoot = t.TempDir()
			data := make([]byte, test.bytes)
			copy(data, []byte("\x89PNG\r\n\x1a\n"))
			calls := 0
			fetchStudioReference = func(ctx context.Context, rawURL string) (*http.Response, error) {
				calls++
				assert.Equal(t, "https://media.example/reference.png", rawURL)
				return &http.Response{StatusCode: test.status, ContentLength: test.length, Header: http.Header{"Content-Type": {"image/png"}}, Body: io.NopCloser(bytes.NewReader(data))}, nil
			}
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Set("id", 42)
			c.Request = httptest.NewRequest(http.MethodPost, "https://studio.example/pg/images/generations", nil)
			var created []string
			saved, err := normalizeStudioReference(c, "limited", "image", "https://media.example/reference.png", "image", &created)
			assert.Equal(t, 1, calls)
			if test.valid {
				require.NoError(t, err)
				assert.Contains(t, saved, "/uploads/videos/42/studio-ref-")
				url := saved[strings.LastIndex(saved, "/")+1:]
				content, err := os.ReadFile(filepath.Join(studioReferenceRoot, "42", url))
				require.NoError(t, err)
				assert.Equal(t, data, content)
			} else {
				assert.Error(t, err)
				files, globErr := filepath.Glob(filepath.Join(studioReferenceRoot, "42", "*"))
				require.NoError(t, globErr)
				assert.Empty(t, files, "failed snapshots must not leave partial uploads")
			}
		})
	}
}

func TestStudioReferenceAllowlistRejectsDisallowedFormatBeforeFetch(t *testing.T) {
	oldFetch, oldRoot := fetchStudioReference, studioReferenceRoot
	settings := operation_setting.GetPlaygroundSetting()
	oldModels := settings.ImageModels
	settings.ImageModels = []operation_setting.MediaModel{{Model: "png-only", ReferenceFileLimits: operation_setting.ReferenceFileLimits{AllowedFormats: []string{"png"}}}}
	studioReferenceRoot = t.TempDir()
	t.Cleanup(func() {
		fetchStudioReference = oldFetch
		studioReferenceRoot = oldRoot
		settings.ImageModels = oldModels
	})
	calls := 0
	fetchStudioReference = func(context.Context, string) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusOK, ContentLength: 8, Header: http.Header{"Content-Type": {"image/jpeg"}}, Body: io.NopCloser(bytes.NewReader([]byte("\xff\xd8\xff\xe0fixture")))}, nil
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("id", 42)
	c.Request = httptest.NewRequest(http.MethodPost, "https://studio.example/pg/images/generations", nil)
	var created []string
	_, err := normalizeStudioReference(c, "png-only", "image", "https://media.example/reference.jpg", "image", &created)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not allowed")
	assert.Zero(t, calls, "a known disallowed extension must be rejected before downloading")

	_, err = normalizeStudioReference(c, "png-only", "image", "https://media.example/reference", "image", &created)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not allowed")
	assert.Equal(t, 1, calls, "content sniffing still happens when the URL has no extension")
	files, globErr := filepath.Glob(filepath.Join(studioReferenceRoot, "42", "*"))
	require.NoError(t, globErr)
	assert.Empty(t, files)
}

func TestUploadStudioReferenceRejectsDisallowedFormatForModel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	settings := operation_setting.GetPlaygroundSetting()
	previous := settings.ImageModels
	oldRoot := studioReferenceRoot
	settings.ImageModels = []operation_setting.MediaModel{{Model: "png-only", ReferenceFileLimits: operation_setting.ReferenceFileLimits{AllowedFormats: []string{"png"}}}}
	studioReferenceRoot = t.TempDir()
	t.Cleanup(func() {
		settings.ImageModels = previous
		studioReferenceRoot = oldRoot
	})
	for _, test := range []struct {
		name, format string
		content      []byte
		status       int
	}{
		{"disallowed jpeg", "jpg", []byte("\xff\xd8\xff\xe0fixture"), http.StatusUnsupportedMediaType},
		{"allowed png", "png", []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), http.StatusOK},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := new(bytes.Buffer)
			writer := multipart.NewWriter(body)
			part, err := writer.CreateFormFile("file", "reference."+test.format)
			require.NoError(t, err)
			_, err = part.Write(test.content)
			require.NoError(t, err)
			require.NoError(t, writer.Close())
			response := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(response)
			c.Set("id", 42)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/studio/references?mode=image&model=png-only", body)
			c.Request.Header.Set("Content-Type", writer.FormDataContentType())
			UploadStudioReference(c)
			assert.Equal(t, test.status, response.Code, response.Body.String())
		})
	}
}

func TestStudioGenerationHandlersRejectOversizeMediaBeforeOptimizerAndRelay(t *testing.T) {
	oldRoot := studioReferenceRoot
	studioReferenceRoot = t.TempDir()
	settings := operation_setting.GetPlaygroundSetting()
	oldSettings := *settings
	t.Cleanup(func() { studioReferenceRoot = oldRoot; *settings = oldSettings })
	configured := operation_setting.MediaModel{Model: "limited", ReferenceImage: true, ReferenceFileLimits: operation_setting.ReferenceFileLimits{ImageMaxMiB: 1}}
	settings.ImageModels, settings.VideoModels = []operation_setting.MediaModel{configured}, []operation_setting.MediaModel{configured}
	dir := filepath.Join(studioReferenceRoot, "42")
	require.NoError(t, os.MkdirAll(dir, 0755))
	data := make([]byte, (1<<20)+1)
	copy(data, []byte("\x89PNG\r\n\x1a\n"))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "large.png"), data, 0644))
	for _, test := range []struct {
		name    string
		handler gin.HandlerFunc
	}{{"image", PlaygroundImages}, {"video", PlaygroundVideo}} {
		t.Run(test.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(response)
			setStudioSessionFixture(c, 42)
			c.Request = httptest.NewRequest(http.MethodPost, "/pg/"+test.name+"s/generations", strings.NewReader(`{"model":"limited","prompt":"fixture","metadata":{"studio_optimize":true,"reference_images":["/uploads/videos/42/large.png"]}}`))
			test.handler(c)
			assert.Contains(t, response.Body.String(), "Studio reference exceeds the selected model's size limit (1 MiB)")
		})
	}
}

func TestStudioReferenceMessagesDistinguishMissingFromSizeLimit(t *testing.T) {
	oldRoot := studioReferenceRoot
	studioReferenceRoot = t.TempDir()
	settings := operation_setting.GetPlaygroundSetting()
	oldSettings := *settings
	t.Cleanup(func() { studioReferenceRoot = oldRoot; *settings = oldSettings })
	settings.ImageModels = []operation_setting.MediaModel{{
		Model:               "limited",
		ReferenceImage:      true,
		ReferenceFileLimits: operation_setting.ReferenceFileLimits{ImageMaxMiB: 1},
	}}
	dir := filepath.Join(studioReferenceRoot, "42")
	require.NoError(t, os.MkdirAll(dir, 0755))

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("id", 42)
	created := []string{}

	_, err := normalizeStudioReference(c, "limited", "image", "/uploads/videos/42/missing.png", "image", &created)
	require.EqualError(t, err, "Studio reference is missing")

	large := make([]byte, (1<<20)+1)
	copy(large, []byte("\x89PNG\r\n\x1a\n"))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "large.png"), large, 0644))
	_, err = normalizeStudioReference(c, "limited", "image", "/uploads/videos/42/large.png", "image", &created)
	require.EqualError(t, err, "Studio reference exceeds the selected model's size limit (1 MiB)")
}

func TestUploadStudioReferenceUsesSelectedModelAndFormatMiBLimits(t *testing.T) {
	settings := operation_setting.GetPlaygroundSetting()
	previous := settings.ImageModels
	t.Cleanup(func() { settings.ImageModels = previous })
	require.NoError(t, common.UnmarshalJsonStr(`[{"model":"limited","reference_file_limits":{"image_max_mib":1,"format_max_mib":{"png":2}}},{"model":"large","reference_file_limits":{"image_max_mib":10}}]`, &settings.ImageModels))
	oldRoot := studioReferenceRoot
	studioReferenceRoot = t.TempDir()
	t.Cleanup(func() { studioReferenceRoot = oldRoot })
	for _, test := range []struct {
		name, model, format string
		size, status        int
	}{
		{"format override exact boundary", "limited", "png", 2 << 20, http.StatusOK},
		{"format override exceeded", "limited", "png", (2 << 20) + 1, http.StatusRequestEntityTooLarge},
		{"kind default exceeded", "limited", "jpg", (1 << 20) + 1, http.StatusRequestEntityTooLarge},
		{"above old eight MiB", "large", "png", 9 << 20, http.StatusOK},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := make([]byte, test.size)
			copy(data, []byte("\x89PNG\r\n\x1a\n"))
			body := new(bytes.Buffer)
			writer := multipart.NewWriter(body)
			part, err := writer.CreateFormFile("file", "reference."+test.format)
			require.NoError(t, err)
			_, err = part.Write(data)
			require.NoError(t, err)
			require.NoError(t, writer.Close())
			response := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(response)
			c.Set("id", 42)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/studio/references?mode=image&model="+test.model, body)
			c.Request.Header.Set("Content-Type", writer.FormDataContentType())
			UploadStudioReference(c)
			assert.Equal(t, test.status, response.Code, response.Body.String())
		})
	}
}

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

func TestUploadStudioReferenceReportsStorageFailureAsClassifiedServerError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	root := t.TempDir()
	blocked := filepath.Join(root, "blocked")
	require.NoError(t, os.WriteFile(blocked, []byte("not a directory"), 0o644))
	oldRoot := studioReferenceRoot
	studioReferenceRoot = filepath.Join(blocked, "nested")
	t.Cleanup(func() { studioReferenceRoot = oldRoot })

	body := new(bytes.Buffer)
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile("file", "reference.png")
	require.NoError(t, err)
	_, err = part.Write([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"))
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Set("id", 42)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/studio/references", body)
	c.Request.Header.Set("Content-Type", writer.FormDataContentType())
	UploadStudioReference(c)

	assert.Equal(t, http.StatusInternalServerError, response.Code)
	var payload struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
	assert.False(t, payload.Success)
	assert.Contains(t, payload.Message, "could not be saved")
	assert.NotContains(t, payload.Message, root, "storage paths must not leak to the client")
}

func TestStudioReferenceStorageErrorClassification(t *testing.T) {
	for _, test := range []struct {
		name    string
		err     error
		status  int
		message string
	}{
		{"permission", &os.PathError{Op: "open", Path: "x", Err: fs.ErrPermission}, http.StatusInternalServerError, "not writable"},
		{"disk full", &os.PathError{Op: "write", Path: "x", Err: syscall.ENOSPC}, http.StatusInsufficientStorage, "storage is full"},
		{"read-only", &os.PathError{Op: "open", Path: "x", Err: syscall.EROFS}, http.StatusInternalServerError, "read-only"},
		{"unknown", errors.New("unexpected"), http.StatusInternalServerError, "server logs"},
	} {
		t.Run(test.name, func(t *testing.T) {
			status, message := studioReferenceStorageResponse(test.err)
			assert.Equal(t, test.status, status)
			assert.Contains(t, message, test.message)
		})
	}
}

func TestStoreStudioReferenceRejectsOversizedStreamWithSizeError(t *testing.T) {
	oldRoot := studioReferenceRoot
	studioReferenceRoot = t.TempDir()
	t.Cleanup(func() { studioReferenceRoot = oldRoot })

	payload := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte("x"), 64)...)
	_, err := storeStudioReference(42, bytes.NewReader(payload), "png", 16)
	require.ErrorIs(t, err, errStudioReferenceSize)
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

func TestStudioHistoryRetainsNormalizedMediaAfterOptimizerFailureAndReleasesLastUse(t *testing.T) {
	setupStudioGenerationDB(t)
	settings := operation_setting.GetPlaygroundSetting()
	oldOptimizer, oldFetch, oldRoot, oldAddress := settings.PromptOptimizerModel, fetchStudioReference, studioReferenceRoot, system_setting.ServerAddress
	settings.PromptOptimizerModel = ""
	studioReferenceRoot = t.TempDir()
	system_setting.ServerAddress = "https://studio.example"
	t.Cleanup(func() {
		settings.PromptOptimizerModel = oldOptimizer
		fetchStudioReference = oldFetch
		studioReferenceRoot = oldRoot
		system_setting.ServerAddress = oldAddress
	})
	fetchStudioReference = func(_ context.Context, raw string) (*http.Response, error) {
		body := "\x89PNG\r\n\x1a\n"
		if strings.HasSuffix(raw, ".mp4") {
			body = "\x00\x00\x00\x18ftypisom"
		}
		if strings.HasSuffix(raw, ".wav") {
			body = "RIFF\x00\x00\x00\x00WAVE"
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	}
	body := `{"model":"fixture","prompt":"sunrise","start_frame":"https://remote.example/a.png","end_frame":"https://remote.example/b.png","image_url":"https://remote.example/source.png","reference_images":["https://remote.example/a.png","https://remote.example/a.wav","https://remote.example/a.mp4"],"metadata":{"studio_async":true,"studio_item_id":"mixed","studio_optimize":true,"reference_image_count":1,"reference_audio_count":1,"reference_video_count":1}}`
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Set("id", 42)
	c.Set("group", "default")
	c.Request = httptest.NewRequest(http.MethodPost, "/pg/videos/generations", strings.NewReader(body))
	setStudioSessionFixture(c, 42)
	PlaygroundVideo(c)
	require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
	require.Eventually(t, func() bool {
		row, err := model.GetStudioItem(42, "mixed")
		return err == nil && row.GenerationState == "error"
	}, 5*time.Second, 10*time.Millisecond)
	history := httptest.NewRecorder()
	c, _ = gin.CreateTestContext(history)
	c.Set("id", 42)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/studio/items?item_id=mixed", nil)
	GetStudioItems(c)
	require.Contains(t, history.Body.String(), "Prompt optimizer is not configured")
	require.NotContains(t, history.Body.String(), "remote.example")
	row, err := model.GetStudioItem(42, "mixed")
	require.NoError(t, err)
	var item struct {
		Details map[string]any `json:"details"`
		Inputs  struct {
			Details map[string]any `json:"details"`
		} `json:"inputs"`
	}
	require.NoError(t, common.UnmarshalJsonStr(row.Payload, &item))
	assert.Equal(t, item.Details, item.Inputs.Details)
	source, ok := item.Details["sourceMedia"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "image", source["type"])
	assert.Contains(t, source["url"], "https://studio.example/uploads/videos/42/studio-ref-")
	assert.Contains(t, item.Details["endFrame"], "https://studio.example/uploads/videos/42/studio-ref-")
	for key, ext := range map[string]string{"referenceImages": ".png", "referenceAudios": ".wav", "referenceVideos": ".mp4"} {
		refs, ok := item.Details[key].([]any)
		require.True(t, ok, key)
		require.Len(t, refs, 1)
		assert.Contains(t, refs[0], ext)
	}
	dir := filepath.Join(studioReferenceRoot, "42")
	files, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, files, 5)
	start, ok := item.Details["startFrame"].(string)
	require.True(t, ok)
	assert.Contains(t, start, "https://studio.example/uploads/videos/42/studio-ref-")
	require.NoError(t, model.UpsertStudioItem(42, "second", `{"inputs":{"details":{"endFrame":"`+start+`"}}}`, 2))
	for _, id := range []string{"mixed", "second"} {
		w := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(w)
		ctx.Set("id", 42)
		ctx.Params = gin.Params{{Key: "id", Value: id}}
		DeleteStudioItem(ctx)
		require.Equal(t, http.StatusOK, w.Code)
		left, err := os.ReadDir(dir)
		require.NoError(t, err)
		if id == "mixed" {
			require.Len(t, left, 1)
			assert.Equal(t, filepath.Base(start), left[0].Name())
		} else {
			assert.Empty(t, left)
		}
	}
}

func TestStudioCleanupChecksHistoryBeyondDisplayWindowAndRetainsOnUnreadableRows(t *testing.T) {
	setupStudioGenerationDB(t)
	oldRoot := studioReferenceRoot
	studioReferenceRoot = t.TempDir()
	t.Cleanup(func() { studioReferenceRoot = oldRoot })
	dir := filepath.Join(studioReferenceRoot, "42")
	require.NoError(t, os.MkdirAll(dir, 0755))
	path := filepath.Join(dir, "studio-ref-last.png")
	require.NoError(t, os.WriteFile(path, []byte("fixture"), 0600))
	candidates := []string{"/uploads/videos/42/studio-ref-last.png"}
	require.NoError(t, model.UpsertStudioItem(42, "older", `{"details":{"startFrame":"`+candidates[0]+`"}}`, 1))
	history := make([]model.StudioItem, 500)
	for i := range history {
		history[i] = model.StudioItem{UserId: 42, ItemId: strconv.Itoa(i), Payload: `{}`, CreatedAt: 2, UpdatedAt: 2}
	}
	require.NoError(t, model.DB.CreateInBatches(&history, 50).Error)
	cleanupUnusedStudioReferences(42, candidates)
	require.FileExists(t, path)
	require.NoError(t, model.DeleteStudioItem(42, "older"))
	cleanupUnusedStudioReferences(42, candidates)
	require.NoFileExists(t, path)
	require.NoError(t, os.WriteFile(path, []byte("fixture"), 0600))
	require.NoError(t, model.DB.Where("user_id = ?", 42).Delete(&model.StudioItem{}).Error)
	require.NoError(t, model.DB.Create(&model.StudioItem{UserId: 42, ItemId: "incomplete", Payload: `{"details":`}).Error)
	cleanupUnusedStudioReferences(42, candidates)
	assert.FileExists(t, path)
}

func TestStudioFailedSnapshotBatchReleasesOnlyNewFiles(t *testing.T) {
	setupStudioGenerationDB(t)
	oldRoot, oldFetch := studioReferenceRoot, fetchStudioReference
	studioReferenceRoot = t.TempDir()
	t.Cleanup(func() { studioReferenceRoot = oldRoot; fetchStudioReference = oldFetch })
	fetchStudioReference = func(_ context.Context, raw string) (*http.Response, error) {
		if strings.HasSuffix(raw, "missing.png") {
			return nil, errors.New("missing")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("\x89PNG\r\n\x1a\n"))}, nil
	}
	owned, err := storeStudioReference(42, strings.NewReader("\x89PNG\r\n\x1a\n"), "png", 512)
	require.NoError(t, err)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("id", 42)
	c.Request = httptest.NewRequest(http.MethodPost, "/pg/images/generations", nil)
	req := &relaycommon.TaskSubmitReq{Metadata: map[string]any{"reference_images": []string{owned, "https://remote.example/ok.png", "https://remote.example/missing.png"}}}
	require.Error(t, normalizeStudioRequestMedia(c, req, "image"))
	files, err := os.ReadDir(filepath.Join(studioReferenceRoot, "42"))
	require.NoError(t, err)
	require.Len(t, files, 1)
	assert.Equal(t, filepath.Base(owned), files[0].Name())
}
