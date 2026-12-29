package router

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type interruptedArchiveResponse struct {
	*httptest.ResponseRecorder
	beforeWrite func()
}

func (w *interruptedArchiveResponse) Write(p []byte) (int, error) {
	w.beforeWrite()
	n, _ := w.ResponseRecorder.Write(p[:min(8, len(p))])
	return n, io.ErrClosedPipe
}

func TestUserArchiveAuthenticatedRoutePermissionsFormatsAndPrivateDelivery(t *testing.T) {
	t.Chdir(t.TempDir())
	engine, _, _ := publicAuthRouter(t)
	common.RedisEnabled = false
	previousDB, previousLog := model.DB, model.LOG_DB
	previousPath, previousMaster := common.SQLitePath, common.IsMasterNode
	common.SQLitePath, common.IsMasterNode = filepath.Join(t.TempDir(), "archive-route.db"), true
	t.Setenv("SQL_DSN", "local")
	require.NoError(t, model.InitDB())
	db := model.DB
	model.LOG_DB = db
	require.NoError(t, authz.Init(db))
	common.SQLitePath, common.IsMasterNode = previousPath, previousMaster
	t.Cleanup(func() {
		sqlDB, _ := db.DB()
		_ = sqlDB.Close()
		model.DB, model.LOG_DB = previousDB, previousLog
	})
	tokens := make(map[int]string)
	for _, user := range []model.User{
		{Id: 11, Username: "archive-root", Role: common.RoleRootUser},
		{Id: 12, Username: "archive-admin", Role: common.RoleAdminUser},
		{Id: 13, Username: "archive-common", Role: common.RoleCommonUser},
		{Id: 41, Username: "archive-target", Role: common.RoleCommonUser, Password: "excluded-password"},
		{Id: 42, Username: "archive-equal-admin", Role: common.RoleAdminUser},
		{Id: 43, Username: "archive-equal-root", Role: common.RoleRootUser},
	} {
		user.AffCode, user.Status, user.AuthVersion = user.Username, common.UserStatusEnabled, 1
		require.NoError(t, db.Create(&user).Error)
		if user.Id <= 13 {
			session, err := service.CreateLoginSession(user.Id, "password", "192.0.2.10", "archive-test")
			require.NoError(t, err)
			tokens[user.Id] = session.AccessToken
		}
	}
	require.NoError(t, db.Delete(&model.User{}, 41).Error)
	require.NoError(t, db.Create(&model.Log{UserId: 41, RequestId: "archive-route-request", ModelName: "served-model", Other: `{"request_domain":"client.example","balance_before":100,"balance_after":76}`}).Error)
	require.NoError(t, db.Create(&model.LogPayloadRecord{RequestId: "archive-route-request", Payload: `{"request_id":"archive-route-request","raw_request":{"messages":[{"role":"user","content":"retained all turns"}],"tools":[{"name":"weather"}]},"tools":[{"name":"weather"}],"response":"retained answer"}`}).Error)
	request := func(caller int, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		req.Header.Set("Accept-Language", "en")
		if caller != 0 {
			req.Header.Set("Authorization", "Bearer "+tokens[caller])
		}
		res := httptest.NewRecorder()
		engine.ServeHTTP(res, req)
		return res
	}
	t.Run("authentication_and_permissions", func(t *testing.T) {
		assert.Equal(t, http.StatusUnauthorized, request(0, "/api/user/41/archive?format=zip").Code)
		assert.Equal(t, http.StatusForbidden, request(13, "/api/user/41/archive?format=zip").Code)
		for _, grants := range []authz.PermissionsMap{
			{"user": {"read": true}, "log": {"read": false}},
			{"user": {"read": false}, "log": {"read": true}},
		} {
			require.NoError(t, authz.SetUserPermissions(12, grants))
			assert.Equal(t, http.StatusForbidden, request(12, "/api/user/41/archive?format=zip").Code)
		}
		require.NoError(t, authz.SetUserPermissions(12, authz.PermissionsMap{"user": {"read": true}, "log": {"read": true}}))
		for _, tc := range []struct{ caller, target int }{{12, 42}, {12, 43}, {11, 43}, {11, 11}} {
			res := request(tc.caller, "/api/user/"+strconv.Itoa(tc.target)+"/archive?format=zip")
			assert.Equal(t, http.StatusForbidden, res.Code, res.Body.String())
		}
	})
	t.Run("validation", func(t *testing.T) {
		for _, path := range []string{"/api/user/41/archive?format=rar", "/api/user/41/archive?format=7z", "/api/user/41/archive?format=zip&format=tar", "/api/user/not-an-id/archive?format=zip"} {
			assert.Equal(t, http.StatusBadRequest, request(12, path).Code, path)
		}
		assert.Equal(t, http.StatusNotFound, request(12, "/api/user/99999/archive?format=zip").Code)
	})
	for _, format := range []string{"zip", "tar", "tar.gz"} {
		t.Run(format, func(t *testing.T) {
			res := request(12, "/api/user/41/archive?format="+format)
			require.Equal(t, http.StatusOK, res.Code, res.Body.String())
			assert.Empty(t, res.Header().Get("Content-Encoding"), "archives must not be recompressed by API gzip middleware")
			assert.Contains(t, res.Header().Get("Cache-Control"), "no-store")
			assert.Equal(t, "nosniff", res.Header().Get("X-Content-Type-Options"))
			assert.Contains(t, res.Header().Get("Content-Disposition"), "attachment;")
			assert.Equal(t, strconv.Itoa(res.Body.Len()), res.Header().Get("Content-Length"))
			entries := make(map[string]string)
			if format == "zip" {
				r, err := zip.NewReader(bytes.NewReader(res.Body.Bytes()), int64(res.Body.Len()))
				require.NoError(t, err)
				for _, f := range r.File {
					input, err := f.Open()
					require.NoError(t, err)
					data, err := io.ReadAll(input)
					require.NoError(t, err)
					require.NoError(t, input.Close())
					entries[f.Name] = string(data)
				}
			} else {
				var input io.Reader = bytes.NewReader(res.Body.Bytes())
				if format == "tar.gz" {
					gz, err := gzip.NewReader(input)
					require.NoError(t, err)
					defer gz.Close()
					input = gz
				}
				r := tar.NewReader(input)
				for {
					h, err := r.Next()
					if err == io.EOF {
						break
					}
					require.NoError(t, err)
					data, err := io.ReadAll(r)
					require.NoError(t, err)
					entries[h.Name] = string(data)
				}
			}
			assert.Contains(t, entries["records/account.jsonl"], "archive-target")
			assert.NotContains(t, entries["records/account.jsonl"], "excluded-password")
			assert.Contains(t, entries["log_payloads/request-1.txt"], "retained all turns")
			assert.Contains(t, entries["log_payloads/request-1.txt"], "weather")
			assert.Contains(t, entries["log_payloads/request-1.txt"], "client.example")
			assert.Contains(t, entries["usage_logs/log-1.txt"], "see log_payloads/request-1.txt")
			assert.NotContains(t, entries["usage_logs/log-1.txt"], "retained all turns")
			assert.NotEmpty(t, entries["manifest.json"])
		})
	}
	var audit []model.Log
	require.NoError(t, db.Where("user_id = ? AND type = ?", 12, model.LogTypeManage).Find(&audit).Error)
	var downloads int
	for _, log := range audit {
		if bytes.Contains([]byte(log.Other), []byte("user.archive_download")) {
			downloads++
		}
	}
	assert.Equal(t, 3, downloads, "successful sensitive downloads must audit the operator and target")
	t.Run("interrupted_delivery_audits_release_and_closes_private_files", func(t *testing.T) {
		parent := t.TempDir()
		for _, key := range []string{"TMP", "TEMP", "TMPDIR"} {
			t.Setenv(key, parent)
		}
		req := httptest.NewRequest(http.MethodGet, "/api/user/41/archive?format=zip", nil)
		req.Header.Set("Authorization", "Bearer "+tokens[12])
		res := &interruptedArchiveResponse{ResponseRecorder: httptest.NewRecorder()}
		var releasedPath string
		res.beforeWrite = func() {
			var logs []model.Log
			require.NoError(t, db.Where("user_id = ? AND type = ?", 12, model.LogTypeManage).Find(&logs).Error)
			var releases int
			for _, log := range logs {
				if bytes.Contains([]byte(log.Other), []byte("user.archive_download")) {
					releases++
				}
			}
			assert.Equal(t, 4, releases, "the release audit must already exist before any sensitive bytes leave")
			paths, err := filepath.Glob(filepath.Join(parent, "new-api-user-archive-*", "user-41-*.zip"))
			require.NoError(t, err)
			require.Len(t, paths, 1)
			releasedPath = paths[0]
			archive, err := service.BuildUserArchive(context.Background(), 41, "zip")
			assert.ErrorIs(t, err, service.ErrUserArchiveBusy, "the export slot must remain held during delivery")
			if archive != nil {
				require.NoError(t, archive.Close())
			}
		}
		engine.ServeHTTP(res, req)
		assert.Equal(t, http.StatusOK, res.Code)
		assert.Equal(t, 8, res.Body.Len(), "simulate a client receiving sensitive bytes before disconnecting")
		require.NotEmpty(t, releasedPath)
		assert.NoFileExists(t, releasedPath)
		entries, err := os.ReadDir(parent)
		require.NoError(t, err)
		assert.Empty(t, entries, "the opened file and private directory must be cleaned on interrupted delivery")
		archive, err := service.BuildUserArchive(context.Background(), 41, "zip")
		require.NoError(t, err, "interrupted delivery must release the export slot")
		require.NoError(t, archive.Close())
	})
	t.Run("audit_failure_releases_no_sensitive_bytes", func(t *testing.T) {
		require.NoError(t, db.Callback().Create().Before("gorm:create").Register("archive:audit_failure", func(tx *gorm.DB) {
			if log, ok := tx.Statement.Dest.(*model.Log); ok && log.Type == model.LogTypeManage {
				_ = tx.AddError(errors.New("private audit database failure"))
			}
		}))
		t.Cleanup(func() { _ = db.Callback().Create().Remove("archive:audit_failure") })
		res := request(12, "/api/user/41/archive?format=zip")
		assert.Equal(t, http.StatusInternalServerError, res.Code)
		assert.Empty(t, res.Header().Get("Content-Disposition"))
		assert.Contains(t, res.Body.String(), "USER_ARCHIVE_FAILED")
		assert.NotContains(t, res.Body.String(), "private audit database failure")
		assert.Equal(t, "application/json; charset=utf-8", res.Header().Get("Content-Type"))
		archive, err := service.BuildUserArchive(context.Background(), 41, "zip")
		require.NoError(t, err, "audit failure must release the export slot")
		require.NoError(t, archive.Close())
	})
	t.Run("busy_and_storage_failure", func(t *testing.T) {
		archive, err := service.BuildUserArchive(context.Background(), 41, "zip")
		require.NoError(t, err)
		t.Cleanup(func() { _ = archive.Close() })
		assert.Equal(t, http.StatusTooManyRequests, request(12, "/api/user/41/archive?format=zip").Code)
		require.NoError(t, archive.Close())
		require.NoError(t, db.Callback().Query().Before("gorm:query").Register("archive:read_failure", func(tx *gorm.DB) {
			if tx.Statement.Table == "log_payloads" {
				_ = tx.AddError(errors.New("private/database/path credential-fixture"))
			}
		}))
		res := request(12, "/api/user/41/archive?format=zip")
		assert.Equal(t, http.StatusInternalServerError, res.Code)
		assert.Equal(t, "application/json; charset=utf-8", res.Header().Get("Content-Type"))
		assert.NotContains(t, res.Body.String(), "private/database/path")
		assert.NotContains(t, res.Body.String(), "credential-fixture")
		assert.Empty(t, res.Header().Get("Content-Disposition"))
	})
}
