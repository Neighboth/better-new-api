package discordbot

import (
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMissingOrDifferentGuildCannotRunGuildChatOrMedia(t *testing.T) {
	var calls atomic.Int32
	b, m, _ := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(403) })
	settings := currentSettings()
	settings.GuildID = ""
	settings.ChatChannelID = "12"
	setCurrentSettings(settings)
	m.Content = "<@7> hello"
	b.messageCreate(b.Session, m)
	m.Content = "!imagine hello"
	b.messageCreate(b.Session, m)
	assert.Zero(t, calls.Load(), "missing guild must not allow guild-bound features")
	settings.GuildID = "other"
	setCurrentSettings(settings)
	b.messageCreate(b.Session, m)
	assert.Zero(t, calls.Load(), "a different guild must not use the configured channels")
}
