package discordbot

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/bwmarrin/discordgo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAnonymousDiscordRelayDoesNotOwnBillingAccountsStudio(t *testing.T) {
	b, _, _ := discordRelayFixture(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(403) })
	t.Setenv("DISCORD_RELAY_API_KEY", "sk-fixtureShared")
	relay, err := b.relayFor("99", currentSettings())
	require.NoError(t, err)
	assert.Zero(t, relay.accountID, "a shared billing token is not an anonymous Discord user's site account")
}

func TestAnonymousDiscordImageJournalsOwnerBeforeProviderAndPersistsFile(t *testing.T) {
	t.Chdir(t.TempDir())
	var submitted bool
	b, m, replies := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		submitted = true
		assert.Len(t, r.Header.Get(model.DiscordMediaRelayHeader), 48, "provenance must exist before dispatch")
		var media model.DiscordMedia
		require.NoError(t, model.DB.Where("discord_user_id = ?", "99").First(&media).Error)
		assert.Equal(t, "discord-fixture", media.DiscordUsername)
		assert.Zero(t, media.SiteUserID)
		assert.Equal(t, 3, media.BillingUserID)
		assert.EqualValues(t, 72*3600, media.ExpiresAt-media.CreatedAt)
		_, _ = io.WriteString(w, `{"data":[{"b64_json":"iVBORw0KGgph"}]}`)
	})
	t.Setenv("DISCORD_RELAY_API_KEY", "sk-fixtureShared")
	m.Author.ID = "99"
	b.handleCommand(b.Session, m, currentSettings())
	require.True(t, submitted)
	var files []model.DiscordMediaFile
	require.NoError(t, model.DB.Find(&files).Error)
	require.NotEmpty(t, files, "anonymous images must have durable physical-file ownership")
	var found bool
	for _, file := range files {
		if filepath.Ext(file.Path) == ".png" {
			data, err := os.ReadFile(file.Path)
			require.NoError(t, err)
			assert.Equal(t, "\x89PNG\r\n\x1a\na", string(data))
			found = true
		}
	}
	assert.True(t, found)
	assert.Contains(t, strings.Join(*replies, ""), botText("en", "media.retention"))
}

func TestDiscordVideoComponentsRequireExactBackendBindingAndDeliverPrivateFile(t *testing.T) {
	t.Chdir(t.TempDir())
	discordRelayFixture(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(403) })
	media := model.DiscordMedia{Kind: "video", DiscordUserID: "99", DiscordUsername: "discord-fixture", BillingUserID: 3, TokenID: 3, GuildID: "23", ChannelID: "12", Prompt: "private scene"}
	_, err := model.CreateDiscordMedia(&media)
	require.NoError(t, err)
	require.NoError(t, model.BindDiscordMediaMessages(media.ID, "12", "panel", "file-panel"))
	path := filepath.Join("uploads", "videos", "3", "private.mp4")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	require.NoError(t, os.WriteFile(path, []byte("private-video-bytes"), 0600))
	task := model.Task{TaskID: media.TaskID, UserId: 3, Status: model.TaskStatusSuccess, PrivateData: model.TaskPrivateData{DiscordMediaID: media.ID, ResultURL: "/uploads/videos/3/private.mp4"}}
	require.NoError(t, model.DB.Create(&task).Error)
	require.NoError(t, model.DB.Create(&model.VideoAsset{UserId: 3, TaskId: media.TaskID, FileName: "private.mp4", Size: 19, Kind: "video", ExpiresAt: time.Now().Add(time.Hour).Unix()}).Error)
	for _, tc := range []struct{ name, user, guild, channel, panel, action string }{
		{"owner-dm", "99", "23", "12", "panel", "dm"},
		{"owner-delete", "99", "23", "12", "panel", "del"},
		{"forged-user", "88", "23", "12", "panel", "del"},
		{"other-guild", "99", "24", "12", "panel", "del"},
		{"other-channel", "99", "23", "13", "panel", "del"},
		{"copied-panel", "99", "23", "12", "victim", "del"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var deletes []string
			var sent string
			var response struct {
				Type discordgo.InteractionResponseType `json:"type"`
			}
			b := instructionBot(t, 0, func(r *http.Request) (int, string) {
				raw, readErr := io.ReadAll(r.Body)
				require.NoError(t, readErr)
				if r.Method == http.MethodDelete {
					deletes = append(deletes, r.URL.Path)
					return 204, ""
				}
				if strings.HasSuffix(r.URL.Path, "/callback") {
					require.NoError(t, common.Unmarshal(raw, &response))
				}
				if strings.HasSuffix(r.URL.Path, "/users/@me/channels") {
					return 200, `{"id":"dm99"}`
				}
				if strings.Contains(r.URL.Path, "/channels/dm99/messages") {
					sent = string(raw)
				}
				return 200, `{"id":"response","channel_id":"12"}`
			})
			i := componentInteraction(tc.user, tc.channel, tc.guild, "dv:"+tc.action+":"+tc.user+":"+media.ID, nil)
			i.Message = &discordgo.Message{ID: tc.panel, ChannelID: tc.channel}
			b.HandleInteraction(b.Session, i)
			if tc.name == "owner-dm" {
				assert.Equal(t, discordgo.InteractionResponseDeferredChannelMessageWithSource, response.Type)
				assert.Contains(t, sent, "private-video-bytes")
				assert.NotContains(t, sent, "/v1/videos/")
				return
			}
			if tc.name == "owner-delete" {
				assert.Equal(t, []string{"/api/v9/channels/12/messages/panel", "/api/v9/channels/12/messages/file-panel"}, deletes)
				return
			}
			assert.Empty(t, deletes)
			assert.Empty(t, sent)
			assert.Equal(t, discordgo.InteractionResponseChannelMessageWithSource, response.Type)
		})
	}
}

func TestDiscordVideoComponentRejectsForgedCreatorAndUnboundPanel(t *testing.T) {
	discordRelayFixture(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(403) })
	var deletes []string
	var responses []discordgo.InteractionResponse
	b := instructionBot(t, discordgo.PermissionManageMessages, func(r *http.Request) (int, string) {
		if r.Method == http.MethodDelete {
			deletes = append(deletes, r.URL.Path)
			return 204, ""
		}
		if strings.HasSuffix(r.URL.Path, "/callback") {
			raw, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			var response discordgo.InteractionResponse
			require.NoError(t, common.Unmarshal(raw, &response))
			responses = append(responses, response)
		}
		return 200, `{}`
	})
	// No backend-owned media record exists. A creator embedded in a custom ID
	// must not authorize deleting the message on which the button was copied.
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		ID: "42", AppID: "7", Token: "fixture", Type: discordgo.InteractionMessageComponent,
		GuildID: "23", ChannelID: "12", Member: &discordgo.Member{User: &discordgo.User{ID: "99"}},
		Message: &discordgo.Message{ID: "victim", ChannelID: "12"},
		Data:    discordgo.MessageComponentInteractionData{CustomID: "dv:del:99:discord-task_private"},
	}}
	b.HandleInteraction(b.Session, i)
	assert.Empty(t, deletes, strings.Join(deletes, ","))
	require.Len(t, responses, 1)
	assert.Equal(t, discordgo.InteractionResponseChannelMessageWithSource, responses[0].Type)
	require.NotNil(t, responses[0].Data)
	assert.Equal(t, discordgo.MessageFlagsEphemeral, responses[0].Data.Flags)
	assert.Contains(t, responses[0].Data.Content, botText("en", "owner.only"))
}
