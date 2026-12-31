package service

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestPayloadTextIncludesRetainedToolsRawRequestAndStatus(t *testing.T) {
	p := &StoredLogPayload{
		RequestID: "archive-tools", StatusCode: 201,
		Tools:      []byte(`[{"type":"function","function":{"name":"weather"}}]`),
		RawRequest: []byte(`{"messages":[{"role":"assistant","tool_calls":[{"id":"call_1","function":{"arguments":"{\"city\":\"Istanbul\"}"}}]},{"role":"tool","tool_call_id":"call_1","content":"sunny"}]}`),
		Messages:   []LogPayloadMessage{{Role: "user", Content: strings.Repeat("retained message ", 2000)}},
		Response:   "retained response",
	}
	text := FormatLogPayloadAsText(p)
	// The archive re-encodes retained JSON after redaction. The complete
	// object and array contents matter, not the ordering of object keys.
	_, retained, ok := strings.Cut(text, "CLIENT TOOLS (RETAINED JSON) ================\n")
	require.True(t, ok)
	tools, retained, ok := strings.Cut(retained, "\n\n================ FULL RETAINED REQUEST JSON ================\n")
	require.True(t, ok)
	request, _, ok := strings.Cut(retained, "\n\n================ RESPONSE ================\n")
	require.True(t, ok)
	assert.JSONEq(t, string(p.Tools), tools)
	assert.JSONEq(t, string(p.RawRequest), request)
	assert.Contains(t, text, "Status Code: 201")
	assert.Contains(t, text, p.Messages[0].Content)
	assert.Contains(t, text, p.Response)
}

func setupUserArchiveDB(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	oldDB, oldLog := model.DB, model.LOG_DB
	oldPath, oldMaster := common.SQLitePath, common.IsMasterNode
	t.Setenv("SQL_DSN", "local")
	common.SQLitePath, common.IsMasterNode = filepath.Join(t.TempDir(), "account.db"), true
	err := model.InitDB()
	common.SQLitePath, common.IsMasterNode = oldPath, oldMaster
	require.NoError(t, err)
	db := model.DB
	logDB, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "logs.db")), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, logDB.AutoMigrate(&model.Log{}))
	model.LOG_DB = logDB
	t.Cleanup(func() {
		sqlDB, _ := db.DB()
		_ = sqlDB.Close()
		sqlLog, _ := logDB.DB()
		_ = sqlLog.Close()
		model.DB, model.LOG_DB = oldDB, oldLog
	})
	require.NoError(t, db.Create(&model.User{Id: 41, Username: "archive-owner", AffCode: "archive-owner"}).Error)
}

func readUserArchive(t *testing.T, archive *UserArchive, format string) map[string]string {
	t.Helper()
	entries := make(map[string]string)
	if format == "zip" {
		r, err := zip.OpenReader(archive.Path)
		require.NoError(t, err)
		defer r.Close()
		for _, f := range r.File {
			assert.NotContains(t, f.Name, "..")
			_, duplicate := entries[f.Name]
			assert.False(t, duplicate, "duplicate archive entry: %s", f.Name)
			reader, err := f.Open()
			require.NoError(t, err)
			data, err := io.ReadAll(reader)
			require.NoError(t, err)
			require.NoError(t, reader.Close())
			entries[f.Name] = string(data)
		}
		return entries
	}
	f, err := os.Open(archive.Path)
	require.NoError(t, err)
	defer f.Close()
	var input io.Reader = f
	if format == "tar.gz" {
		gz, e := gzip.NewReader(f)
		require.NoError(t, e)
		defer gz.Close()
		input = gz
	}
	r := tar.NewReader(input)
	for {
		header, e := r.Next()
		if e == io.EOF {
			break
		}
		require.NoError(t, e)
		data, e := io.ReadAll(r)
		require.NoError(t, e)
		entries[header.Name] = string(data)
	}
	return entries
}

func TestUserArchiveFormatsExportOwnedPayloadOnceAndAllUsageMetadata(t *testing.T) {
	setupUserArchiveDB(t)
	request := "20261229000000archive-1"
	for _, log := range []model.Log{
		{Id: 1, UserId: 41, RequestId: request, ModelName: "visible-model", Ip: "203.0.113.7", Quota: 24, PromptTokens: 6, CompletionTokens: 14, Other: `{"request_domain":"client.example","ttft":0.25,"balance_before":100,"balance_after":76,"admin_info":{"fallback_chain":[{"model":"served-model","channel_id":9}]}}`},
		{Id: 2, UserId: 41, RequestId: request, Content: "second-owned-log-row"},
		{Id: 3, UserId: 42, RequestId: "other-request", Content: "other-user-content"},
	} {
		require.NoError(t, model.LOG_DB.Create(&log).Error)
	}
	SaveRelayLogPayload(request, "served-model", []byte(`{"messages":[{"role":"user","content":"all retained turns"}],"tools":[{"type":"function","function":{"name":"weather"}}]}`), []byte(`{"choices":[{"message":{"content":"retained assistant answer"}}]}`), 200)
	for _, format := range []string{"zip", "tar", "tar.gz"} {
		t.Run(format, func(t *testing.T) {
			archive, err := BuildUserArchive(context.Background(), 41, format)
			require.NoError(t, err)
			entries := readUserArchive(t, archive, format)
			payloadCount, usageCount := 0, 0
			for name, content := range entries {
				assert.NotContains(t, content, "other-user-content")
				if strings.HasPrefix(name, "log_payloads/") {
					payloadCount++
					assert.Contains(t, content, "all retained turns")
					assert.Contains(t, content, "weather")
					assert.Contains(t, content, "retained assistant answer")
					assert.Contains(t, content, "second-owned-log-row")
					assert.Contains(t, content, "client.example")
					assert.Contains(t, content, "balance_before")
				}
				if strings.HasPrefix(name, "usage_logs/") {
					usageCount++
					assert.Contains(t, content, "For the retained request and response, see log_payloads/")
					assert.NotContains(t, content, "all retained turns")
				}
			}
			assert.Equal(t, 1, payloadCount)
			assert.Equal(t, 2, usageCount)
			assert.Contains(t, entries["usage_logs/log-1.txt"], "IP: 203.0.113.7\n")
			assert.Contains(t, entries["log_payloads/request-1.txt"], "IP: 203.0.113.7\n")
			assert.Contains(t, entries["usage_logs/log-2.txt"], "IP: Not retained\n")
			assert.Contains(t, entries["manifest.json"], "256 KiB")
			assert.Contains(t, entries["records/account.jsonl"], "archive-owner")
			dir := filepath.Dir(archive.Path)
			require.NoError(t, archive.Close())
			_, err = os.Stat(dir)
			assert.True(t, os.IsNotExist(err))
		})
	}
}

func TestUserArchiveNeverLoadsSharedRequestIDPayloadAndDisclosesMissingData(t *testing.T) {
	setupUserArchiveDB(t)
	for _, log := range []model.Log{{UserId: 41, RequestId: "shared-id"}, {UserId: 42, RequestId: "shared-id"}, {UserId: 41, RequestId: "missing-id"}} {
		require.NoError(t, model.LOG_DB.Create(&log).Error)
	}
	SaveRelayLogPayload("shared-id", "model", []byte(`{"messages":[{"role":"user","content":"foreign secret payload"}]}`), nil, 200)
	archive, err := BuildUserArchive(context.Background(), 41, "zip")
	require.NoError(t, err)
	defer archive.Close()
	entries := readUserArchive(t, archive, "zip")
	var all strings.Builder
	for _, data := range entries {
		all.WriteString(data)
	}
	assert.NotContains(t, all.String(), "foreign secret payload")
	assert.Contains(t, all.String(), "ambiguous_owner")
	assert.Contains(t, all.String(), "not_retained")
}

func TestUserArchiveFailuresRemovePartialFilesAndReleaseExportSlot(t *testing.T) {
	setupUserArchiveDB(t)
	for _, tc := range []struct {
		name, format string
		bytes        int64
		entries      int
		deadline     time.Duration
		want         error
	}{
		{"unsupported", "rar", 1 << 20, 1000, time.Minute, ErrUserArchiveFormat},
		{"zip_input_budget", "zip", 32, 1000, time.Minute, ErrUserArchiveLimit},
		{"tar_output_budget", "tar", 4096, 1000, time.Minute, ErrUserArchiveLimit},
		{"entry_budget", "tar.gz", 1 << 20, 2, time.Minute, ErrUserArchiveLimit},
		{"expired_deadline", "zip", 1 << 20, 1000, -time.Second, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parent := t.TempDir()
			archive, err := buildUserArchive(context.Background(), 41, tc.format, userArchiveLimits{
				maxBytes: tc.bytes, maxEntries: tc.entries, maxPayloadBytes: 1024, deadline: tc.deadline, tempParent: parent,
			})
			require.ErrorIs(t, err, tc.want)
			assert.Nil(t, archive)
			entries, err := os.ReadDir(parent)
			require.NoError(t, err)
			assert.Empty(t, entries, "failed exports must not leave sensitive partial files")
			archive, err = BuildUserArchive(context.Background(), 41, "zip")
			require.NoError(t, err, "failed exports must release the export slot")
			require.NoError(t, archive.Close())
		})
	}
}

func TestUserArchiveCancellationDuringDatabaseReadCleansUp(t *testing.T) {
	setupUserArchiveDB(t)
	parent := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	require.NoError(t, model.LOG_DB.Callback().Query().After("gorm:query").Register("archive:cancel", func(tx *gorm.DB) {
		if tx.Statement.Table == "logs" {
			cancel()
		}
	}))
	archive, err := buildUserArchive(ctx, 41, "zip", userArchiveLimits{
		maxBytes: 1 << 20, maxPayloadBytes: 1024, maxEntries: 1000, deadline: time.Minute, tempParent: parent,
	})
	require.ErrorIs(t, err, context.Canceled)
	assert.Nil(t, archive)
	entries, err := os.ReadDir(parent)
	require.NoError(t, err)
	assert.Empty(t, entries)
	require.NoError(t, model.LOG_DB.Callback().Query().Remove("archive:cancel"))
	archive, err = BuildUserArchive(context.Background(), 41, "zip")
	require.NoError(t, err)
	require.NoError(t, archive.Close())
	require.NoError(t, archive.Close(), "cleanup is idempotent")
}

func TestUserArchiveCompletedDownloadHoldsSlotUntilClosed(t *testing.T) {
	setupUserArchiveDB(t)
	archive, err := BuildUserArchive(context.Background(), 41, "zip")
	require.NoError(t, err)
	t.Cleanup(func() { _ = archive.Close() })
	blocked, err := BuildUserArchive(context.Background(), 41, "tar")
	require.ErrorIs(t, err, ErrUserArchiveBusy)
	assert.Nil(t, blocked)
	require.NoError(t, archive.Close())
	next, err := BuildUserArchive(context.Background(), 41, "tar")
	require.NoError(t, err)
	require.NoError(t, next.Close())
}

func TestUserArchivePayloadStorageErrorsMismatchAndOversizeFailClosed(t *testing.T) {
	setupUserArchiveDB(t)
	require.NoError(t, model.LOG_DB.Create(&model.Log{UserId: 41, RequestId: "checked-payload"}).Error)
	for _, tc := range []struct {
		name, raw string
		limit     int64
		want      error
	}{
		{"request_id_mismatch", `{"request_id":"another-request","response":"must not leak"}`, 1024, nil},
		{"invalid_json", `{`, 1024, nil},
		{"oversized_bytes", `{"request_id":"checked-payload","response":"` + strings.Repeat("界", 100) + `"}`, 200, ErrUserArchiveLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, model.DB.Save(&model.LogPayloadRecord{RequestId: "checked-payload", Payload: tc.raw}).Error)
			payload, status, err := loadUserArchivePayload(context.Background(), 41, "checked-payload", tc.limit)
			require.Error(t, err)
			if tc.want != nil {
				assert.ErrorIs(t, err, tc.want)
			}
			assert.Nil(t, payload)
			assert.Empty(t, status)
		})
	}
	// A valid local file must not hide an unavailable durable database.
	require.NoError(t, os.MkdirAll(logPayloadDir, 0o700))
	require.NoError(t, os.WriteFile(legacyLogPayloadPath("checked-payload"), []byte(`{"request_id":"checked-payload"}`), 0o600))
	dbErr := errors.New("synthetic durable payload read failure")
	require.NoError(t, model.DB.Callback().Query().Before("gorm:query").Register("archive:db_error", func(tx *gorm.DB) {
		if tx.Statement.Table == "log_payloads" {
			_ = tx.AddError(dbErr)
		}
	}))
	payload, _, err := loadUserArchivePayload(context.Background(), 41, "checked-payload", 1024)
	require.ErrorIs(t, err, dbErr)
	assert.Nil(t, payload)
	parent := t.TempDir()
	archive, err := buildUserArchive(context.Background(), 41, "zip", userArchiveLimits{
		maxBytes: 1 << 20, maxPayloadBytes: 1024, maxEntries: 1000, deadline: time.Minute, tempParent: parent,
	})
	require.ErrorIs(t, err, dbErr)
	assert.Nil(t, archive)
	entries, err := os.ReadDir(parent)
	require.NoError(t, err)
	assert.Empty(t, entries)
}

func TestUserArchiveFileFallbackRequiresExactIdentityAndConfinesSymlinks(t *testing.T) {
	setupUserArchiveDB(t)
	requestID := "legacy-file"
	require.NoError(t, model.LOG_DB.Create(&model.Log{UserId: 41, RequestId: requestID}).Error)
	require.NoError(t, os.MkdirAll(logPayloadDir, 0o700))
	path := legacyLogPayloadPath(requestID)
	require.NoError(t, os.WriteFile(path, []byte(`{"request_id":"another-id","response":"foreign content"}`), 0o600))
	payload, _, err := loadUserArchivePayload(context.Background(), 41, requestID, 1024)
	require.ErrorContains(t, err, "request ID mismatch")
	assert.Nil(t, payload)
	raw := []byte(`{"request_id":"legacy-file","response":"retained legacy response"}`)
	require.NoError(t, os.WriteFile(path, raw, 0o600))
	payload, status, err := loadUserArchivePayload(context.Background(), 41, requestID, 1024)
	require.NoError(t, err)
	assert.Equal(t, "legacy_partial", status)
	assert.Equal(t, "retained legacy response", payload.Response)
	_, _, err = loadUserArchivePayload(context.Background(), 41, requestID, 8)
	require.ErrorIs(t, err, ErrUserArchiveLimit)
	require.NoError(t, os.Remove(path))
	outside := filepath.Join(t.TempDir(), "outside.json")
	require.NoError(t, os.WriteFile(outside, raw, 0o600))
	if err := os.Symlink(outside, path); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	payload, _, err = loadUserArchivePayload(context.Background(), 41, requestID, 1024)
	require.Error(t, err, "a payload symlink outside the confined root must not be followed")
	assert.Nil(t, payload)
	require.NoError(t, os.Remove(path))
	require.NoError(t, os.Remove(logPayloadDir))
	require.NoError(t, os.Symlink(filepath.Dir(outside), logPayloadDir))
	payload, _, err = loadUserArchivePayload(context.Background(), 41, requestID, 1024)
	require.ErrorContains(t, err, "unsafe archive payload directory")
	assert.Nil(t, payload)
}
