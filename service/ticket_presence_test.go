package service

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUserPresenceCarriesSanitizedDraftAttachmentPreviews(t *testing.T) {
	hub := NewTicketHub()
	preview := "data:image/jpeg;base64," + strings.Repeat("A", 64)

	hub.SetUserPresence(42, "/support", true, "hello", true, []TicketPresenceAttachment{
		{Name: "  photo.jpg  ", Kind: "image", Size: 1234, Preview: preview},
		{Name: "notes.txt", Kind: "file", Size: 10, Preview: preview},
		{Name: "evil", Kind: "image", Preview: "javascript:alert(1)"},
		{Name: strings.Repeat("x", 200), Kind: "video", Size: -5},
	}, 0)

	got := hub.GetUserPresence(42)
	require.Len(t, got.Attachments, 4)
	assert.Equal(t, 4, got.AttachmentsCount)
	assert.Equal(t, "photo.jpg", got.Attachments[0].Name)
	assert.Equal(t, "image", got.Attachments[0].Kind)
	assert.Equal(t, int64(1234), got.Attachments[0].Size)
	assert.Equal(t, preview, got.Attachments[0].Preview)
	assert.Empty(t, got.Attachments[1].Preview, "non-media attachments carry no preview")
	assert.Empty(t, got.Attachments[2].Preview, "non image data URLs are rejected")
	assert.Len(t, got.Attachments[3].Name, 120)
	assert.Equal(t, int64(0), got.Attachments[3].Size)
	assert.True(t, got.IsTyping)
}

func TestUserPresenceCapsDraftAttachmentCount(t *testing.T) {
	hub := NewTicketHub()
	items := make([]TicketPresenceAttachment, 10)
	for i := range items {
		items[i] = TicketPresenceAttachment{Name: "file", Kind: "file", Size: 1}
	}
	hub.SetUserPresence(43, "/support", true, "", false, items, 0)

	got := hub.GetUserPresence(43)
	assert.Len(t, got.Attachments, ticketPresenceMaxAttachments)
	assert.Equal(t, ticketPresenceMaxAttachments, got.AttachmentsCount)
}
