package service

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestLogPayloadSurvivesLocalFileLossThroughDatabase(t *testing.T) {
	t.Chdir(t.TempDir())

	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "payloads.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&model.LogPayloadRecord{}))

	previousDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = previousDB })

	reqID := "20261205123456abc123-payload"
	reqJSON := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"Say hi"}]}`)
	sseResp := []byte("data: {\"choices\":[{\"delta\":{\"content\":\"Hello!\"}}]}\n\ndata: [DONE]\n\n")

	SaveRelayLogPayload(reqID, "gpt-4o", reqJSON, sseResp, 200)

	// Simulate a wiped uploads directory / another node without the file.
	path := ResolveLogPayloadFilePath(reqID)
	require.NotEmpty(t, path)
	require.NoError(t, os.Remove(path))

	loaded, err := LoadRelayLogPayload(reqID)
	require.NoError(t, err)
	assert.Equal(t, "Hello!", loaded.Response)
	require.Len(t, loaded.Messages, 1)
	assert.Equal(t, "Say hi", loaded.Messages[0].Content)

	// Retention removes the durable copy as well.
	deleted, err := model.DeleteLogPayloadRecordsBefore(time.Now().Unix() + 60)
	require.NoError(t, err)
	assert.EqualValues(t, 1, deleted)

	// A restored file is the read cache: database eviction alone must not
	// break reads while it exists. Retention clears both storage tiers.
	cached, err := LoadRelayLogPayload(reqID)
	require.NoError(t, err)
	assert.Equal(t, loaded.Response, cached.Response)
	_, err = CleanupLogPayloads(0)
	require.NoError(t, err)
	_, err = LoadRelayLogPayload(reqID)
	assert.Error(t, err)
}
