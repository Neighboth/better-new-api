package discordbot

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/bwmarrin/discordgo"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func discordRelayFixture(t *testing.T, handler http.HandlerFunc) (*Bot, *discordgo.MessageCreate, *[]string) {
	t.Helper()
	previousQueue := generations
	generations = newGenerationQueue()
	t.Cleanup(func() { generations = previousQueue })
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB; _ = conn.Close() })
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Token{}, &model.StudioItem{}, &model.Task{}, &model.VideoAsset{}, &model.DiscordMedia{}, &model.DiscordMediaFile{}))
	require.NoError(t, db.Create(&[]model.User{{Id: 1, Username: "fixture-root", Role: common.RoleRootUser, AffCode: "a"}, {Id: 2, Username: "fixture-user", DiscordId: "8", AffCode: "b"}, {Id: 3, Username: "fixture-bot", AffCode: "c"}}).Error)
	require.NoError(t, db.Create(&[]model.Token{{UserId: 1, Key: "fixtureRoot", RemainQuota: 1}, {UserId: 2, Key: "fixturePrivate", Name: "other", RemainQuota: 1}, {UserId: 3, Key: "fixtureShared", RemainQuota: 1, Name: "discord-bot"}}).Error)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	t.Setenv("PORT", strings.TrimPrefix(server.URL, "http://127.0.0.1:"))
	t.Setenv("DISCORD_RELAY_API_KEY", "")
	var responses []string
	var responseMu sync.Mutex
	var discordMessageSeq atomic.Int64
	discordMessageSeq.Store(21)
	b := instructionBot(t, 0, func(r *http.Request) (int, string) {
		data, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		if len(strings.TrimSpace(string(data))) > 0 {
			responseMu.Lock()
			responses = append(responses, string(data))
			responseMu.Unlock()
		}
		if r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/messages") {
			id := discordMessageSeq.Add(1) - 1
			return 200, fmt.Sprintf(`{"id":"%d","channel_id":"12"}`, id)
		}
		return 200, `{"id":"21","channel_id":"12"}`
	})
	m := &discordgo.MessageCreate{Message: &discordgo.Message{ID: "20", Author: &discordgo.User{ID: "8", Username: "discord-fixture"}, Content: "!imagine blue --model image", ChannelID: "12", GuildID: "23"}}
	return b, m, &responses
}

func TestDiscordRelayRequiresExplicitBillingIdentity(t *testing.T) {
	var calls atomic.Int32
	var authHeaders []string
	b, m, replies := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		authHeaders = append(authHeaders, r.Header.Get("Authorization"))
		w.WriteHeader(403)
		_, _ = w.Write([]byte(`{"error":{"message":"sensitive fixture"}}`))
	})
	settings := currentSettings()
	settings.OnlyLinkedAccounts = true
	setCurrentSettings(settings)
	// A linked Discord account is billed through its own site account without
	// any hand-made discord-bot:<ID> API key or administrator ENV key.
	b.handleCommand(b.Session, m, settings)
	assert.Equal(t, int32(1), calls.Load())
	require.Len(t, authHeaders, 1)
	assert.True(t, strings.HasPrefix(authHeaders[0], "Bearer sk-"))
	assert.NotEqual(t, "Bearer sk-fixturePrivate", authHeaders[0])
	var tokens []model.Token
	require.NoError(t, model.DB.Where("user_id = ? AND name = ?", 2, "discord-bot:8").Find(&tokens).Error)
	require.Len(t, tokens, 1)
	assert.True(t, tokens[0].UnlimitedQuota)
	// Unlinked Discord users cannot use AI features while the switch is on.
	m.Author.ID = "99"
	b.handleCommand(b.Session, m, settings)
	assert.Equal(t, int32(1), calls.Load())
	// A disabled linked account is rejected as well.
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", 2).Update("status", common.UserStatusDisabled).Error)
	m.Author.ID = "8"
	b.handleCommand(b.Session, m, settings)
	assert.Equal(t, int32(1), calls.Load())
	assert.NotContains(t, strings.Join(*replies, ""), "sensitive fixture")
}

func TestDiscordPinnedNoticeIsDeletedAutomatically(t *testing.T) {
	var deleted string
	b := instructionBot(t, discordgo.PermissionManageMessages, func(r *http.Request) (int, string) {
		if r.Method == http.MethodDelete {
			deleted = r.URL.Path
			return 204, ""
		}
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		return 400, "{}"
	})
	b.messageCreate(b.Session, &discordgo.MessageCreate{Message: &discordgo.Message{
		ID:        "30",
		ChannelID: "12",
		GuildID:   "23",
		Type:      discordgo.MessageTypeChannelPinnedMessage,
		Author:    &discordgo.User{ID: "7", Bot: true},
	}})
	assert.Equal(t, "/api/v9/channels/12/messages/30", deleted)
}

func TestDiscordRelayRejectsUnconfiguredMediaChannels(t *testing.T) {
	var calls atomic.Int32
	b, m, replies := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(403) })
	settings := currentSettings()
	settings.ChatChannelID = "12"
	settings.ImageChannelID = ""
	settings.VideoChannelID = ""
	setCurrentSettings(settings)
	for _, command := range []string{"!imagine blue", "!video sky"} {
		m.Content = command
		b.handleCommand(b.Session, m, settings)
	}
	assert.Zero(t, calls.Load())
	assert.Contains(t, strings.Join(*replies, ""), "configured image channel")
	assert.Contains(t, strings.Join(*replies, ""), "configured video channel")
}

func TestDiscordMediaDispatchUsesAttachmentBytesAndDeliversFiles(t *testing.T) {
	const frame = "data:image/png;base64,iVBORw0KGgph"
	const ref = "data:image/png;base64,iVBORw0KGgpi"
	const videoBytes = "\x00\x00\x00\x18ftypisom"
	for _, tc := range []struct {
		command      string
		slash, start bool
	}{
		{"imagine", false, false}, {"imagine", true, false}, {"video", false, false}, {"video", true, false}, {"video-start", false, true}, {"video", true, true},
	} {
		name := "!" + tc.command
		if tc.slash {
			name = "slash-" + tc.command
			if tc.start {
				name += "-start"
			}
		}
		t.Run(name, func(t *testing.T) {
			var submissions atomic.Int32
			b, m, replies := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/images/generations", "/v1/videos":
					submissions.Add(1)
					assert.Equal(t, http.MethodPost, r.Method)
					var body map[string]any
					assert.NoError(t, common.DecodeJson(r.Body, &body))
					if tc.command == "imagine" {
						assert.Equal(t, map[string]any{"model": "image", "prompt": "blue", "n": float64(1), "images": []any{ref}}, body)
						_, _ = io.WriteString(w, `{"data":[{"b64_json":"iVBORw0KGgph"}]}`)
						return
					}
					expected := map[string]any{"prompt": "blue", "model": "video", "reference_images": []any{ref}}
					if tc.start {
						expected["image_url"] = frame
						expected["start_frame"] = frame
					}
					assert.Equal(t, expected, body)
					w.WriteHeader(202)
					_, _ = io.WriteString(w, `{"id":"task_public","status":"queued"}`)
				case "/v1/videos/task_public":
					_, _ = io.WriteString(w, `{"id":"task_public","status":"completed"}`)
				case "/v1/videos/task_public/content":
					_, _ = io.WriteString(w, videoBytes)
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					w.WriteHeader(400)
				}
			})
			t.Setenv("DISCORD_RELAY_API_KEY", "sk-fixtureShared")
			b.fetchImage = func(ctx context.Context, raw string) (*http.Response, error) {
				data := "\x89PNG\r\n\x1a\n" + raw[len(raw)-1:]
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data)), ContentLength: -1}, nil
			}
			a := &discordgo.MessageAttachment{URL: "https://cdn.discordapp.com/attachments/1/2.png?signature=a", ContentType: "image/png"}
			z := &discordgo.MessageAttachment{URL: "https://cdn.discordapp.com/attachments/1/3.png?signature=b", ContentType: "image/png"}
			if tc.slash {
				data := discordgo.ApplicationCommandInteractionData{Name: tc.command, Options: []*discordgo.ApplicationCommandInteractionDataOption{{Name: "prompt", Type: discordgo.ApplicationCommandOptionString, Value: "blue"}, {Name: "reference", Type: discordgo.ApplicationCommandOptionAttachment, Value: "3"}}, Resolved: &discordgo.ApplicationCommandInteractionDataResolved{Attachments: map[string]*discordgo.MessageAttachment{"2": a, "3": z}}}
				modelName := "video"
				if tc.command == "imagine" {
					modelName = "image"
				}
				data.Options = append(data.Options, &discordgo.ApplicationCommandInteractionDataOption{Name: "model", Type: discordgo.ApplicationCommandOptionString, Value: modelName})
				if tc.start {
					data.Options = append(data.Options, &discordgo.ApplicationCommandInteractionDataOption{Name: "start_frame", Type: discordgo.ApplicationCommandOptionAttachment, Value: "2"})
				}
				b.HandleInteraction(b.Session, &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{Type: discordgo.InteractionApplicationCommand, ID: "42", AppID: "7", Token: "fixture", ChannelID: m.ChannelID, GuildID: m.GuildID, Member: &discordgo.Member{User: m.Author}, Data: data}})
			} else {
				m.Content = "!" + tc.command + " blue"
				if tc.command == "imagine" {
					m.Content += " --model image"
				} else {
					m.Content += " --model video"
				}
				if tc.start {
					m.Attachments = append(m.Attachments, a)
				}
				m.Attachments = append(m.Attachments, z)
				b.handleCommand(b.Session, m, currentSettings())
			}
			require.EqualValues(t, 1, submissions.Load())
			if tc.command == "imagine" {
				require.Len(t, *replies, 2)
				last := (*replies)[1]
				assert.NotContains(t, last, "signature=")
				assert.Contains(t, last, "image.png")
				assert.Contains(t, last, "\x89PNG\r\n\x1a\na")
				return
			}
			// Video: generating panel, then the same panel is edited with the
			// result embed and the attached file (slash commands add one ack).
			want := 2
			if tc.slash {
				want = 3
			}
			require.Len(t, *replies, want)
			last := (*replies)[want-1]
			assert.Contains(t, last, "Delete")
			assert.Contains(t, last, "Change Language")
			assert.NotContains(t, last, "signature=")
			assert.Contains(t, last, "video.mp4")
			assert.Contains(t, last, videoBytes)
			var studioItem model.StudioItem
			require.NoError(t, model.DB.Where("user_id = ? AND item_id = ?", 2, "discord-task_public").First(&studioItem).Error)
			assert.Contains(t, studioItem.Payload, `"taskId":"task_public"`)
			assert.Contains(t, studioItem.Payload, `"source":"discord"`)
		})
	}
}
