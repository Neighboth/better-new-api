package router

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPlaygroundFileRouteBindsDashboardOwner(t *testing.T) {
	t.Chdir(t.TempDir())
	engine, _ := dashboardRouterFixture(t)
	owner, other := strings.Repeat("a", 32), strings.Repeat("b", 32)
	require.NoError(t, model.DB.AutoMigrate(&model.PlaygroundDownloadFile{}))
	require.NoError(t, model.DB.Create(&[]model.User{
		{Id: 1, Username: "file-owner", AffCode: "owner", AccessToken: &owner},
		{Id: 2, Username: "file-reader", AffCode: "reader", AccessToken: &other},
	}).Error)
	path := filepath.Join("uploads", "playground_downloads", "1", "example.txt")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	require.NoError(t, os.WriteFile(path, []byte("owned download"), 0600))
	file := model.PlaygroundDownloadFile{UserId: 1, FileUUID: "download-123", ChatUUID: "chat-one", Filename: "example.txt", StoragePath: path, ExpiresAt: time.Now().Add(time.Hour).Unix()}
	require.NoError(t, model.CreatePlaygroundDownloadFile(&file))
	get := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/playground/downloads/"+file.FileUUID, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		return w
	}
	assert.Equal(t, http.StatusUnauthorized, get("").Code)
	assert.Equal(t, http.StatusNotFound, get(other).Code)
	res := get(owner)
	require.Equal(t, http.StatusOK, res.Code)
	assert.Equal(t, "owned download", res.Body.String())
	assert.Contains(t, res.Header().Get("Content-Disposition"), "attachment")
	assert.Contains(t, res.Header().Get("Cache-Control"), "no-store")
	require.NoError(t, model.DB.Model(&file).Update("expires_at", time.Now().Add(-time.Minute).Unix()).Error)
	assert.Equal(t, http.StatusGone, get(owner).Code)
}
