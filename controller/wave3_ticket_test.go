package controller

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestTicketReplyTemplatesPerAdminIsolation(t *testing.T) {
	origDB := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.TicketReplyTemplate{}))
	model.DB = db
	defer func() { model.DB = origDB }()

	t1, err := model.CreateTicketReplyTemplate(10, "Greeting", "Hello from Admin 10")
	require.NoError(t, err)
	t2, err := model.CreateTicketReplyTemplate(20, "Refund", "Hello from Admin 20")
	require.NoError(t, err)

	list10, err := model.ListTicketReplyTemplates(10)
	require.NoError(t, err)
	require.Len(t, list10, 1)
	assert.Equal(t, t1.Id, list10[0].Id)

	list20, err := model.ListTicketReplyTemplates(20)
	require.NoError(t, err)
	require.Len(t, list20, 1)
	assert.Equal(t, t2.Id, list20[0].Id)

	// Admin 10 MUST NOT update or delete Admin 20's template
	_, err = model.UpdateTicketReplyTemplate(10, t2.Id, "Hack", "Nope")
	require.Error(t, err)
	err = model.DeleteTicketReplyTemplate(10, t2.Id)
	require.Error(t, err)

	// Admin 10 CAN update and delete their own template
	updated, err := model.UpdateTicketReplyTemplate(10, t1.Id, "Updated Greeting", "Hi again")
	require.NoError(t, err)
	assert.Equal(t, "Updated Greeting", updated.Title)
	require.NoError(t, model.DeleteTicketReplyTemplate(10, t1.Id))
}

func TestTicketTimezoneAndMediaCleanupAndResolve(t *testing.T) {
	service.GlobalTicketHub.SetTicketTimezone(777, "Europe/Istanbul", -180, true)
	tz, ok := service.GlobalTicketHub.GetTicketTimezone(777)
	require.True(t, ok)
	assert.Equal(t, "Europe/Istanbul", tz.IANA)
	assert.Equal(t, -180, tz.OffsetMin)

	// Verify resolveMediaInput resolves /api/ticket/media/:ticketId/:filename -> local file
	dir := filepath.Join("uploads", "ticket_medias", "999991")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	defer os.RemoveAll(dir)
	sample := filepath.Join(dir, "abc123_demo.mp4")
	require.NoError(t, os.WriteFile(sample, []byte("fake-mp4-data"), 0o644))

	resolved, isLocal, err := resolveMediaInput("/api/ticket/media/999991/abc123_demo.mp4")
	require.NoError(t, err)
	assert.True(t, isLocal)
	assert.Contains(t, filepath.ToSlash(resolved), "uploads/ticket_medias/999991/abc123_demo.mp4")
}
