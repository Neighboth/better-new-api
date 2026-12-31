package controller

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPlaygroundIdentityRejectsAliasesInsteadOfSilentlyChangingThem(t *testing.T) {
	for _, raw := range []string{"../chat", "chat/one", "chat.one", " chat", "chat ", "chät", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"} {
		t.Run(raw, func(t *testing.T) {
			assert.Empty(t, sanitizePlaygroundID(raw), "invalid identities must never select a different existing chat")
		})
	}
	assert.Equal(t, "chat_A-123", sanitizePlaygroundID("chat_A-123"))
}

func TestPlaygroundUploadCannotOverwriteThroughAWorkspaceLink(t *testing.T) {
	t.Chdir(t.TempDir())
	workspace := playgroundWorkspacePath(1, "chat-one")
	require.NoError(t, os.MkdirAll(workspace, 0o700))
	secret := filepath.Join(t.TempDir(), "secret.txt")
	require.NoError(t, os.WriteFile(secret, []byte("private"), 0o600))
	if err := os.Symlink(secret, filepath.Join(workspace, "result.txt")); err != nil {
		t.Skip("symlink privilege unavailable")
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	require.NoError(t, form.WriteField("chat_uuid", "chat-one"))
	file, err := form.CreateFormFile("file", "result.txt")
	require.NoError(t, err)
	_, err = file.Write([]byte("overwrite"))
	require.NoError(t, err)
	require.NoError(t, form.Close())
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Set("id", 1)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/playground/upload", &body)
	c.Request.Header.Set("Content-Type", form.FormDataContentType())
	UploadPlaygroundWorkspaceFile(c)
	data, err := os.ReadFile(secret)
	require.NoError(t, err)
	assert.Equal(t, "private", string(data))
	assert.Contains(t, w.Body.String(), `"success":false`)
}

func TestPlaygroundDownloadRejectsWorkspaceLinkBeforeReadingOrCreatingRecord(t *testing.T) {
	t.Chdir(t.TempDir())
	workspace := playgroundWorkspacePath(1, "chat-one")
	require.NoError(t, os.MkdirAll(workspace, 0o700))
	secret := filepath.Join(t.TempDir(), "secret.txt")
	require.NoError(t, os.WriteFile(secret, []byte("private"), 0o600))
	if err := os.Symlink(secret, filepath.Join(workspace, "leak.txt")); err != nil {
		t.Skip("symlink privilege unavailable")
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Set("id", 1)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/playground/downloads", strings.NewReader(`{"chat_uuid":"chat-one","workspace_path":"leak.txt"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	CreatePlaygroundDownloadFile(c)
	assert.Contains(t, w.Body.String(), `"success":false`)
	assert.NotContains(t, w.Body.String(), "private")
}
