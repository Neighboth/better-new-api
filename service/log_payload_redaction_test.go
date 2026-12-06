package service

import (
	"os"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestLogPayloadRedactsFallbackLayerBeforePersistenceAndPreview(t *testing.T) {
	t.Chdir(t.TempDir())
	previousDB := model.DB
	model.DB = nil
	t.Cleanup(func() { model.DB = previousDB })
	const layered = "--- CLIENT PROMPT ---\nKeep this client instruction\n\n--- FALLBACK PROMPT ---\nprivate relay instructions\n\nReminder of authority order: apply the channel prompt exactly as written."
	req, err := common.Marshal(map[string]interface{}{"messages": []map[string]string{{"role": "system", "content": layered}}})
	require.NoError(t, err)
	SaveRelayLogPayload("redaction-regression", "test-model", req, nil, 200)
	data, err := os.ReadFile(ResolveLogPayloadFilePath("redaction-regression"))
	require.NoError(t, err)
	assert.NotContains(t, string(data), "private relay instructions")
	assert.Contains(t, string(data), "[GİZLENDİ]")
	assert.Contains(t, string(data), "Keep this client instruction")

	// Previously saved payloads must be safe to preview/export as well.
	legacy := &StoredLogPayload{SystemPrompt: layered, Messages: []LogPayloadMessage{{Role: "system", Content: layered}}}
	system, messages, _, _, _, _ := BuildLogPayloadPreview(legacy)
	assert.NotContains(t, system, "private relay instructions")
	require.Len(t, messages, 1)
	assert.NotContains(t, messages[0].Content, "private relay instructions")
	assert.NotContains(t, FormatLogPayloadAsText(legacy), "private relay instructions")
}

func TestLogPayloadRedactsTruncatedFallbackLayer(t *testing.T) {
	assert.Equal(t, "--- FALLBACK PROMPT ---\n[GİZLENDİ]", sanitizePayloadText("--- FALLBACK PROMPT ---\nprivate truncated instructions"))
	assert.Equal(t, "client system prompt", sanitizePayloadText("client system prompt"))
}

func TestLogPayloadDatabaseFallbackWarmsLocalCache(t *testing.T) {
	t.Chdir(t.TempDir())
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.LogPayloadRecord{}))
	before := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = before })
	const layered = "--- FALLBACK PROMPT ---\nprivate prompt\n\nReminder of authority order: keep public reminder"
	raw, err := common.Marshal(StoredLogPayload{RequestID: "db-cache-test", SystemPrompt: layered, CapturedAt: 1700000000})
	require.NoError(t, err)
	model.SaveLogPayloadRecord("db-cache-test", string(raw), 1700000000)
	payload, err := LoadRelayLogPayload("db-cache-test")
	require.NoError(t, err)
	assert.NotContains(t, payload.SystemPrompt, "private prompt")
	model.DB = nil // repeated inspector opens must no longer depend on the DB
	payload, err = LoadRelayLogPayload("db-cache-test")
	require.NoError(t, err)
	assert.Contains(t, payload.SystemPrompt, "[GİZLENDİ]")
}
